package web

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Yarg-mirror/muh/src/log"
	"github.com/Yarg-mirror/muh/src/server"
)

const sseRetryMillis = 3000

var heartbeatFrame = []byte("event: heartbeat\ndata: {}\n\n")

// writeInitialEvents writes the replayed events, or the initial-peers
// snapshot when replay is unavailable. It reports false when the
// stream must end.
func writeInitialEvents(w http.ResponseWriter, flusher http.Flusher, controller *http.ResponseController, replay []Event, peers PeerLister, snapshotID uint64, replayOK bool, r *http.Request) bool {
	if replayOK {
		return writeReplay(w, flusher, controller, replay, r)
	}
	if err := sendInitialPeers(w, flusher, controller, peers, snapshotID); err != nil {
		log.Warn("event stream initial peers write failed", "remote", r.RemoteAddr, "error", err)
		return false
	}
	return true
}

// handleEvents serves GET /api/v1/events. It sends the full peer list first,
// then server events, with a heartbeat to detect dead connections.
func (b *Broker) handleEvents(w http.ResponseWriter, r *http.Request, peers PeerLister) {
	lastID := parseLastEventID(r.Header.Get("Last-Event-ID"))
	events, replay, snapshotID, replayOK, unsubscribe, flusher, ok := b.subscribeSSE(w, r, lastID)
	if !ok {
		return
	}
	defer unsubscribe()
	setupSSEHeaders(w)
	controller := http.NewResponseController(w)
	if err := writeRetryFrame(w, flusher, controller); err != nil {
		log.Warn("event stream setup write failed", "remote", r.RemoteAddr, "error", err)
		return
	}
	if !writeInitialEvents(w, flusher, controller, replay, peers, snapshotID, replayOK, r) {
		return
	}
	eventLoop(w, flusher, controller, events, r)
}

// parseLastEventID extracts the browser's Last-Event-ID resume cursor.
// Absent or malformed values mean a fresh client (0).
func parseLastEventID(header string) uint64 {
	id, err := strconv.ParseUint(strings.TrimSpace(header), 10, 64)
	if err != nil {
		return 0
	}
	return id
}

// writeReplay sends retained events newer than the client's cursor.
// It returns false when the stream died mid-replay.
func writeReplay(w http.ResponseWriter, flusher http.Flusher, controller *http.ResponseController, replay []Event, r *http.Request) bool {
	for _, event := range replay {
		if err := writeEvent(w, flusher, controller, event); err != nil {
			log.Warn("event stream replay write failed", "remote", r.RemoteAddr, "error", err)
			return false
		}
	}
	return true
}

// subscribeSSE validates the request, upgrades to a stream and registers a
// subscriber with its replay slice. On failure it has already written the
// HTTP error response.
func (b *Broker) subscribeSSE(w http.ResponseWriter, r *http.Request, lastID uint64) (<-chan Event, []Event, uint64, bool, func(), http.Flusher, bool) {
	if !validateSSERequest(w, r, b) {
		return nil, nil, 0, false, nil, nil, false
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return nil, nil, 0, false, nil, nil, false
	}
	events, replay, snapshotID, replayOK, unsubscribe, ok := b.subscribeReplay(lastID, true)
	if !ok {
		log.Warn("event stream refused", "remote", r.RemoteAddr, "active", b.subscriberCount(), "limit", maxEventClients)
		http.Error(w, "too many event streams", http.StatusServiceUnavailable)
		return nil, nil, 0, false, nil, nil, false
	}
	return events, replay, snapshotID, replayOK, unsubscribe, flusher, true
}

// subscriberCount reports how many streams are currently registered.
func (b *Broker) subscriberCount() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.conns)
}

func validateSSERequest(w http.ResponseWriter, r *http.Request, b *Broker) bool {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return false
	}
	if b == nil {
		http.Error(w, "event stream unavailable", http.StatusServiceUnavailable)
		return false
	}
	return true
}

func setupSSEHeaders(w http.ResponseWriter) {
	headers := w.Header()
	headers.Set("Content-Type", "text/event-stream; charset=utf-8")
	headers.Set("Cache-Control", "no-cache")
	headers.Set("Connection", "keep-alive")
	headers.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
}

func writeRetryFrame(w http.ResponseWriter, flusher http.Flusher, controller *http.ResponseController) error {
	return writeFrame(w, flusher, controller, fmt.Appendf(nil, "retry: %d\n\n", sseRetryMillis))
}

// sendInitialPeers sends the peer snapshot with the ID reserved at
// subscribe time, so wire IDs on this connection never go backwards.
func sendInitialPeers(w http.ResponseWriter, flusher http.Flusher, controller *http.ResponseController, peers PeerLister, peerID uint64) error {
	data, err := json.Marshal(peers.PeerInfos())
	if err != nil {
		return nil // don't fail if marshal fails
	}
	event := Event{ID: peerID, Type: server.EventPeers, Data: data}
	return writeEvent(w, flusher, controller, event)
}

func eventLoop(w http.ResponseWriter, flusher http.Flusher, controller *http.ResponseController, events <-chan Event, r *http.Request) {
	ticker := time.NewTicker(eventHeartbeat)
	defer ticker.Stop()
	for {
		if !dispatchStreamStep(w, flusher, controller, events, r, ticker) {
			return
		}
	}
}

// handleStreamEvent writes one event to the stream. It reports false
// when the loop must end.
func handleStreamEvent(w http.ResponseWriter, flusher http.Flusher, controller *http.ResponseController, event Event, r *http.Request) bool {
	if err := writeEvent(w, flusher, controller, event); err != nil {
		log.Warn("event stream write failed", "remote", r.RemoteAddr, "error", err)
		return false
	}
	return true
}

// handleStreamHeartbeat writes one heartbeat frame. It reports false
// when the loop must end.
func handleStreamHeartbeat(w http.ResponseWriter, flusher http.Flusher, controller *http.ResponseController, r *http.Request) bool {
	if err := writeFrame(w, flusher, controller, heartbeatFrame); err != nil {
		log.Warn("event stream heartbeat write failed", "remote", r.RemoteAddr, "error", err)
		return false
	}
	return true
}

// dispatchStreamStep handles one event-loop select iteration. It
// reports false when the loop must end.
func dispatchStreamStep(w http.ResponseWriter, flusher http.Flusher, controller *http.ResponseController, events <-chan Event, r *http.Request, ticker *time.Ticker) bool {
	select {
	case <-r.Context().Done():
		log.Debug("event stream closed", "reason", "client disconnected", "remote", r.RemoteAddr)
		return false
	case event, open := <-events:
		if !open {
			log.Debug("event stream closed", "reason", "broker closed", "remote", r.RemoteAddr)
			return false
		}
		return handleStreamEvent(w, flusher, controller, event, r)
	case <-ticker.C:
		return handleStreamHeartbeat(w, flusher, controller, r)
	}
}

// writeEvent emits one SSE frame. data must be a single-line JSON value.
func writeEvent(w http.ResponseWriter, flusher http.Flusher, controller *http.ResponseController, event Event) error {
	var frame bytes.Buffer
	frame.Grow(len(event.Data) + 64)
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
	return writeFrame(w, flusher, controller, frame.Bytes())
}

// writeFrame writes and flushes one frame under a short write deadline. The
// deadline is cleared afterwards so an idle stream never keeps a stale one.
func writeFrame(w http.ResponseWriter, flusher http.Flusher, controller *http.ResponseController, frame []byte) error {
	if controller != nil {
		if err := controller.SetWriteDeadline(time.Now().Add(eventWriteTimeout)); err != nil {
			return err
		}
		defer controller.SetWriteDeadline(time.Time{})
	}
	if _, err := w.Write(frame); err != nil {
		return err
	}
	flusher.Flush()
	return nil
}
