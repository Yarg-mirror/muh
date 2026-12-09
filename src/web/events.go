package web

import (
	"encoding/json"
	"sync"
	"time"

	"github.com/kane/uchat/src/server"
)

// Event is shared with the UDP server. The alias keeps the web-facing name
// while avoiding a server -> web import cycle.
type Event = server.Event

const (
	maxEventClients    = 4 // Stability: hard limit; prevents resource exhaustion
	eventBufferSize    = 64
	eventInboxSize     = 512
	maxPendingLogs     = 80 // Stability: log.HistorySize; fixed ring buffer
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
}

func NewBroker() *Broker {
	return &Broker{conns: make(map[*subscriber]struct{})}
}

// Publish assigns an event ID and enqueues it without blocking. A subscriber
// whose inbox overflows is closed and removed.
func (b *Broker) Publish(event Event) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return
	}
	b.nextID++
	event.ID = b.nextID
	for sub := range b.conns {
		select {
		case sub.inbox <- event:
		default:
			b.removeLocked(sub)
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
			case server.EventMessage, server.EventMessageAck,
				server.EventMessageFailed:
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
