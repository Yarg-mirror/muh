package web

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/kane/uchat/src/server"
)

// Event and EventSink are shared with the UDP server. The aliases keep the
// web-facing API names while avoiding a server -> web import cycle.
type Event = server.Event
type EventSink = server.EventSink

const (
	maxEventClients    = 4
	eventBufferSize    = 64
	eventInboxSize     = 512
	maxPendingLogs     = 80
	eventCoalesceDelay = 250 * time.Millisecond
	eventHeartbeat     = 15 * time.Second
	eventWriteTimeout  = 4 * time.Second
)

type subscriber struct {
	events chan Event
	inbox  chan Event
	quit   chan struct{}
	once   sync.Once
}

// Broker fans server events out to a small, bounded set of SSE clients. Peer
// and log bursts are coalesced per client; messages stay immediate. It never
// blocks: a subscriber whose inbox overflows is closed and removed.
type Broker struct {
	mu     sync.Mutex
	wg     sync.WaitGroup
	nextID uint64
	conns  map[*subscriber]struct{}
	closed bool
	drops  uint64
}

// NewBroker returns an empty broker.
func NewBroker() *Broker {
	return &Broker{conns: make(map[*subscriber]struct{})}
}

// Publish assigns an event ID and enqueues it without blocking. A subscriber
// whose inbox overflows is closed and removed.
func (b *Broker) Publish(e Event) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return
	}
	b.nextID++
	e.ID = b.nextID
	for sub := range b.conns {
		select {
		case sub.inbox <- e:
		default:
			b.removeLocked(sub)
			b.drops++
		}
	}
}

func (b *Broker) removeLocked(sub *subscriber) {
	if _, exists := b.conns[sub]; !exists {
		return
	}
	delete(b.conns, sub)
	sub.once.Do(func() { close(sub.quit) })
}

// Subscribe registers a client. It returns ok=false when the broker is closed
// or already serves maxEventClients streams. unsubscribe is idempotent.
func (b *Broker) Subscribe() (ch <-chan Event, unsubscribe func(), ok bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed || len(b.conns) >= maxEventClients {
		return nil, func() {}, false
	}
	sub := &subscriber{
		events: make(chan Event, eventBufferSize),
		inbox:  make(chan Event, eventInboxSize),
		quit:   make(chan struct{}),
	}
	b.conns[sub] = struct{}{}
	b.wg.Add(1)
	go b.dispatch(sub)
	unsubscribe = func() {
		b.mu.Lock()
		b.removeLocked(sub)
		b.mu.Unlock()
	}
	return sub.events, unsubscribe, true
}

// Close removes every subscriber and waits for its dispatcher to release the
// output channel. Publish after Close is a no-op.
func (b *Broker) Close() {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return
	}
	b.closed = true
	for sub := range b.conns {
		b.removeLocked(sub)
	}
	b.mu.Unlock()
	b.wg.Wait()
}

// dispatch coalesces peer and log bursts and forwards messages immediately.
func (b *Broker) dispatch(sub *subscriber) {
	defer b.wg.Done()
	defer close(sub.events)

	ticker := time.NewTicker(eventCoalesceDelay)
	defer ticker.Stop()

	peers := make(map[string]Event)
	order := make([]string, 0)
	logs := make([]Event, 0, maxPendingLogs)

	flush := func() bool {
		for _, key := range order {
			if event, ok := peers[key]; ok {
				if !sendEvent(sub, event) {
					return false
				}
			}
		}
		clear(peers)
		order = order[:0]
		for _, event := range logs {
			if !sendEvent(sub, event) {
				return false
			}
		}
		logs = logs[:0]
		return true
	}

	for {
		select {
		case <-sub.quit:
			return
		case event := <-sub.inbox:
			switch event.Type {
			case server.EventMessage, server.EventMessageAck:
				if !sendEvent(sub, event) {
					return
				}
			case server.EventPeer:
				key := peerEventKey(event.Data)
				if _, exists := peers[key]; !exists {
					order = append(order, key)
				}
				peers[key] = event
			case server.EventLog:
				if len(logs) == maxPendingLogs {
					copy(logs, logs[1:])
					logs[len(logs)-1] = event
				} else {
					logs = append(logs, event)
				}
			default:
				if !sendEvent(sub, event) {
					return
				}
			}
			if len(sub.inbox) == 0 {
				if !flush() {
					return
				}
			}
		case <-ticker.C:
			if !flush() {
				return
			}
		}
	}
}

func sendEvent(sub *subscriber, event Event) bool {
	select {
	case sub.events <- event:
		return true
	case <-sub.quit:
		return false
	}
}

func peerEventKey(data json.RawMessage) string {
	var info struct {
		Address string `json:"address"`
	}
	if err := json.Unmarshal(data, &info); err != nil || info.Address == "" {
		return string(data)
	}
	return info.Address
}

func (b *Broker) nextEventID() uint64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.nextID++
	return b.nextID
}

// handleEvents serves GET /api/v1/events. It sends the full peer list first,
// then server events, with a heartbeat to detect dead connections.
func (b *Broker) handleEvents(w http.ResponseWriter, r *http.Request, peers PeerLister) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if b == nil {
		http.Error(w, "event stream unavailable", http.StatusServiceUnavailable)
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	ch, unsubscribe, ok := b.Subscribe()
	if !ok {
		http.Error(w, "too many event streams", http.StatusServiceUnavailable)
		return
	}
	defer unsubscribe()

	h := w.Header()
	h.Set("Content-Type", "text/event-stream; charset=utf-8")
	h.Set("Cache-Control", "no-cache")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	rc := http.NewResponseController(w)
	refreshDeadline := func() {
		_ = rc.SetWriteDeadline(time.Now().Add(eventWriteTimeout))
	}
	refreshDeadline()
	if _, err := fmt.Fprint(w, "retry: 3000\n\n"); err != nil {
		return
	}
	flusher.Flush()

	peerID := b.nextEventID()
	data, err := json.Marshal(peers.PeerInfos())
	if err == nil {
		event := Event{ID: peerID, Type: server.EventPeers, Data: data}
		refreshDeadline()
		if err := writeEvent(w, flusher, event); err != nil {
			return
		}
	}

	ticker := time.NewTicker(eventHeartbeat)
	defer ticker.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case event, open := <-ch:
			if !open {
				return
			}
			refreshDeadline()
			if err := writeEvent(w, flusher, event); err != nil {
				return
			}
		case <-ticker.C:
			refreshDeadline()
			if _, err := fmt.Fprint(w, "event: heartbeat\ndata: {}\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

// writeEvent emits one SSE frame. data must be a single-line JSON value.
func writeEvent(w http.ResponseWriter, flusher http.Flusher, event Event) error {
	var frame bytes.Buffer
	if event.ID != 0 {
		fmt.Fprintf(&frame, "id: %d\n", event.ID)
	}
	fmt.Fprintf(&frame, "event: %s\n", event.Type)
	frame.WriteString("data: ")
	if len(event.Data) == 0 {
		frame.WriteString("{}")
	} else {
		frame.Write(event.Data)
	}
	frame.WriteString("\n\n")
	if _, err := w.Write(frame.Bytes()); err != nil {
		return err
	}
	flusher.Flush()
	return nil
}
