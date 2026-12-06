package web

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/kane/uchat/src/server"
)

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
	events, unsubscribe, ok := b.Subscribe()
	if !ok {
		http.Error(w, "too many event streams", http.StatusServiceUnavailable)
		return
	}
	defer unsubscribe()

	headers := w.Header()
	headers.Set("Content-Type", "text/event-stream; charset=utf-8")
	headers.Set("Cache-Control", "no-cache")
	headers.Set("Connection", "keep-alive")
	headers.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	responseController := http.NewResponseController(w)
	refreshDeadline := func() {
		_ = responseController.SetWriteDeadline(time.Now().Add(eventWriteTimeout))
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
		case event, open := <-events:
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
