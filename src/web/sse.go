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

// handleEvents serves GET /api/v1/events. It sends the full peer list first,
// then server events, with a heartbeat to detect dead connections.
func (b *Broker) handleEvents(w http.ResponseWriter, r *http.Request, peers PeerLister) {
	if !validateSSERequest(w, r, b) {
		return
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}

	events, unsubscribe, ok := b.Subscribe()
	if !ok {
		log.Warn("event stream refused", "remote", r.RemoteAddr, "limit", maxEventClients)
		http.Error(w, "too many event streams", http.StatusServiceUnavailable)
		return
	}
	defer unsubscribe()

	setupSSEHeaders(w)
	controller := http.NewResponseController(w)

	if err := writeRetryFrame(w, flusher, controller); err != nil {
		return
	}

	if err := sendInitialPeers(w, flusher, controller, peers, b); err != nil {
		return
	}

	eventLoop(w, flusher, controller, events, r)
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
	return writeFrame(w, flusher, controller, []byte("retry: 3000\n\n"))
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
			return
		case event, open := <-events:
			if !open {
				return
			}
			if err := writeEvent(w, flusher, controller, event); err != nil {
				return
			}
		case <-ticker.C:
			frame := []byte("event: heartbeat\ndata: {}\n\n")
			if err := writeFrame(w, flusher, controller, frame); err != nil {
				return
			}
		}
	}
}

// writeEvent emits one SSE frame. data must be a single-line JSON value.
func writeEvent(w http.ResponseWriter, flusher http.Flusher, controller *http.ResponseController, event Event) error {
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
