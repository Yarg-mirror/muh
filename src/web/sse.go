package web

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/kane/uchat/src/log"
	"github.com/kane/uchat/src/server"
)

const sseRetryMillis = 3000

var heartbeatFrame = []byte("event: heartbeat\ndata: {}\n\n")

// handleEvents serves GET /api/v1/events. It sends the full peer list first,
// then server events, with a heartbeat to detect dead connections.
func (b *Broker) handleEvents(w http.ResponseWriter, r *http.Request, peers PeerLister) {
	events, unsubscribe, flusher, ok := b.subscribeSSE(w, r)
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
	if err := sendInitialPeers(w, flusher, controller, peers, b); err != nil {
		log.Warn("event stream initial peers write failed", "remote", r.RemoteAddr, "error", err)
		return
	}
	eventLoop(w, flusher, controller, events, r)
}

// subscribeSSE validates the request, upgrades to a stream and registers a
// subscriber. On failure it has already written the HTTP error response.
func (b *Broker) subscribeSSE(w http.ResponseWriter, r *http.Request) (<-chan Event, func(), http.Flusher, bool) {
	if !validateSSERequest(w, r, b) {
		return nil, nil, nil, false
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return nil, nil, nil, false
	}
	events, unsubscribe, ok := b.Subscribe()
	if !ok {
		log.Warn("event stream refused", "remote", r.RemoteAddr, "active", b.subscriberCount(), "limit", maxEventClients)
		http.Error(w, "too many event streams", http.StatusServiceUnavailable)
		return nil, nil, nil, false
	}
	return events, unsubscribe, flusher, true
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
	return writeFrame(w, flusher, controller, []byte(fmt.Sprintf("retry: %d\n\n", sseRetryMillis)))
}

func sendInitialPeers(w http.ResponseWriter, flusher http.Flusher, controller *http.ResponseController, peers PeerLister, b *Broker) error {
	peerID := b.nextEventID()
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
		select {
		case <-r.Context().Done():
			log.Debug("event stream closed", "reason", "client disconnected", "remote", r.RemoteAddr)
			return
		case event, open := <-events:
			if !open {
				log.Debug("event stream closed", "reason", "broker closed", "remote", r.RemoteAddr)
				return
			}
			if err := writeEvent(w, flusher, controller, event); err != nil {
				log.Warn("event stream write failed", "remote", r.RemoteAddr, "error", err)
				return
			}
		case <-ticker.C:
			if err := writeFrame(w, flusher, controller, heartbeatFrame); err != nil {
				log.Warn("event stream heartbeat write failed", "remote", r.RemoteAddr, "error", err)
				return
			}
		}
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
