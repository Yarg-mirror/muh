package web

import (
	"encoding/json"
	"sync"
	"time"

	"github.com/Yarg-mirror/muh/src/server"
)

// Event is shared with the UDP server. The alias keeps the web-facing name
// while avoiding a server -> web import cycle.
type Event = server.Event

const (
	maxEventClients    = 4
	eventBufferSize    = 64
	eventInboxSize     = 512
	maxPendingLogs     = 80
	eventCoalesceDelay = 250 * time.Millisecond
	eventHeartbeat     = 15 * time.Second
	eventWriteTimeout  = 4 * time.Second
	replayBufferSize   = 256
)

type subscriber struct {
	events chan Event
	inbox  chan Event
	quit   chan struct{}
	once   sync.Once
}

func newSubscriber() *subscriber {
	return &subscriber{
		events: make(chan Event, eventBufferSize),
		inbox:  make(chan Event, eventInboxSize),
		quit:   make(chan struct{}),
	}
}

// pendingEvents buffers coalescible peer/log events for one subscriber.
// It is only touched by that subscriber's dispatch goroutine.
type pendingEvents struct {
	peers map[string]Event
	order []string
	logs  []Event
}

func newPendingEvents() *pendingEvents {
	return &pendingEvents{
		peers: make(map[string]Event),
		order: make([]string, 0),
		logs:  make([]Event, 0, maxPendingLogs),
	}
}

func (p *pendingEvents) addPeer(event Event) {
	key := peerEventKey(event.Data)
	if _, exists := p.peers[key]; !exists {
		p.order = append(p.order, key)
	}
	p.peers[key] = event
}

func (p *pendingEvents) addLog(event Event) {
	if len(p.logs) == maxPendingLogs {
		copy(p.logs, p.logs[1:])
		p.logs[len(p.logs)-1] = event
		return
	}
	p.logs = append(p.logs, event)
}

// flush forwards buffered peers (in first-seen order) then logs.
// It returns false when the subscriber went away mid-flush.
func (p *pendingEvents) flush(sub *subscriber) bool {
	for _, key := range p.order {
		if event, ok := p.peers[key]; ok && !sendEvent(sub, event) {
			return false
		}
	}
	clear(p.peers)
	p.order = p.order[:0]
	for _, event := range p.logs {
		if !sendEvent(sub, event) {
			return false
		}
	}
	p.logs = p.logs[:0]
	return true
}

// Broker fans server events out to a small, bounded set of SSE clients. Peer
// and log bursts are coalesced per client; messages stay immediate. It never
// blocks: a subscriber whose inbox overflows is closed and removed.
type Broker struct {
	mu      sync.Mutex
	wg      sync.WaitGroup
	nextID  uint64
	conns   map[*subscriber]struct{}
	history []Event
	closed  bool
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
	b.appendHistoryLocked(event)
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
	events, _, _, _, unsubscribe, ok := b.subscribeReplay(0, false)
	return events, unsubscribe, ok
}

// registerSubscriber adds a subscriber under lock and starts its
// dispatch goroutine. Caller must hold b.mu.
func (b *Broker) registerSubscriber() *subscriber {
	sub := newSubscriber()
	b.conns[sub] = struct{}{}
	b.wg.Add(1)
	go b.dispatch(sub)
	return sub
}

// unsubscribeFunc builds the idempotent removal closure for a subscriber.
func (b *Broker) unsubscribeFunc(sub *subscriber) func() {
	return func() {
		b.mu.Lock()
		b.removeLocked(sub)
		b.mu.Unlock()
	}
}

// subscribeReplay registers a subscriber and, atomically under the same
// lock, snapshots the replay slice for lastID plus a snapshot ID reserved
// above every ID assigned so far. Events published after registration
// reach only the live inbox, never the replay slice: no gap, no dup.
// replayOK is false when lastID cannot be served from history (new
// client, evicted gap, or an ID from a previous broker incarnation);
// the caller then sends the initial-peers snapshot with snapshotID.
func (b *Broker) subscribeReplay(lastID uint64, allocateSnapshot bool) (ch <-chan Event, replay []Event, snapshotID uint64, replayOK bool, unsubscribe func(), ok bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed || len(b.conns) >= maxEventClients {
		return nil, nil, 0, false, func() {}, false
	}
	sub := b.registerSubscriber()
	unsubscribe = b.unsubscribeFunc(sub)
	if lastID > 0 {
		replay, replayOK = b.eventsAfterLocked(lastID)
	}
	if !replayOK && allocateSnapshot {
		b.nextID++
		snapshotID = b.nextID
	}
	return sub.events, replay, snapshotID, replayOK, unsubscribe, true
}

// eventsAfterLocked returns retained events with ID > lastID. ok=false
// means the client missed events that are no longer retained (or its ID
// is ahead of this broker), so it needs a fresh snapshot instead.
// Caller must hold b.mu.
func (b *Broker) eventsAfterLocked(lastID uint64) ([]Event, bool) {
	if lastID > b.nextID {
		return nil, false
	}
	if len(b.history) == 0 {
		return nil, true
	}
	if b.history[0].ID > lastID+1 {
		return nil, false
	}
	replay := make([]Event, 0, len(b.history))
	for _, event := range b.history {
		if event.ID > lastID {
			replay = append(replay, event)
		}
	}
	return replay, true
}

// appendHistoryLocked keeps the last replayBufferSize published events.
// Caller must hold b.mu.
func (b *Broker) appendHistoryLocked(event Event) {
	if len(b.history) == replayBufferSize {
		copy(b.history, b.history[1:])
		b.history[len(b.history)-1] = event
		return
	}
	b.history = append(b.history, event)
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

// dispatchInboxEvent routes one inbox event and flushes coalesced
// bursts. It returns false when the subscriber went away.
func (p *pendingEvents) dispatchInboxEvent(sub *subscriber, event Event) bool {
	if !p.handle(sub, event) {
		return false
	}
	if len(sub.inbox) == 0 && !p.flush(sub) {
		return false
	}
	return true
}

// dispatchStep handles one dispatch select iteration. It returns
// false when dispatch must end.
func (b *Broker) dispatchStep(sub *subscriber, pending *pendingEvents, ticker *time.Ticker) bool {
	select {
	case <-sub.quit:
		return false
	case event := <-sub.inbox:
		return pending.dispatchInboxEvent(sub, event)
	case <-ticker.C:
		return pending.flush(sub)
	}
}

// dispatch coalesces peer and log bursts and forwards messages immediately.
func (b *Broker) dispatch(sub *subscriber) {
	defer b.wg.Done()
	defer close(sub.events)

	ticker := time.NewTicker(eventCoalesceDelay)
	defer ticker.Stop()

	pending := newPendingEvents()
	for {
		if !b.dispatchStep(sub, pending, ticker) {
			return
		}
	}
}

// handle routes one event: immediate types are sent now, peer/log types are
// buffered. It returns false when the subscriber went away.
func (p *pendingEvents) handle(sub *subscriber, event Event) bool {
	switch event.Type {
	case server.EventPeer:
		p.addPeer(event)
	case server.EventLog:
		p.addLog(event)
	default:
		// Messages, acks, failures and unknown types stay immediate.
		return sendEvent(sub, event)
	}
	return true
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
	var peer server.PeerInfo
	if json.Unmarshal(data, &peer) == nil {
		return peer.Address
	}
	return ""
}
