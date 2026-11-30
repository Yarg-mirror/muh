package web

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/kane/uchat/src/server"
	"github.com/kane/uchat/src/store"
)

//go:embed static/index.html
var indexHTMLRaw []byte

//go:embed static/style.css
var styleCSS []byte

//go:embed static/uchat.js
var uchatJSRaw []byte

// inject fills the {{MAX_MESSAGE_SIZE}} placeholder from the shared constant
// so the client form's byte limit and the server-side limit never drift apart.
func inject(raw []byte) []byte {
	return bytes.ReplaceAll(
		raw,
		[]byte("{{MAX_MESSAGE_SIZE}}"),
		[]byte(strconv.Itoa(server.MaxMessageSize)),
	)
}

var (
	indexHTML = inject(indexHTMLRaw)
	uchatJS   = inject(uchatJSRaw)
)

// Sender is anything able to send a message to a peer address.
type Sender interface {
	SendMsg(address, msg string) error
}

// MessageLister lists stored messages.
type MessageLister interface {
	Messages() ([]store.Message, error)
}

// PeerLister lists known peer addresses.
type PeerLister interface {
	Peers() []string
}

type messageRequest struct {
	Adresse string `json:"adresse"`
	Message string `json:"message"`
}

// New creates the web server:
//   - GET /                  homepage (embedded HTML/CSS/JS)
//   - GET /style.css         embedded stylesheet
//   - GET /uchat.js          embedded client script
//   - GET /api/v1/messages   all stored messages as JSON
//   - GET /api/v1/peers      known peer addresses as JSON
//   - POST /api/v1/message   send a message { "adresse": "...", "message": "..." }
func New(addr string, sender Sender, messages MessageLister, peers PeerLister) *http.Server {
	mux := http.NewServeMux()

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			slog.Debug("web unknown path", "path", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(indexHTML)
	})
	mux.HandleFunc("/style.css", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		w.Write(styleCSS)
	})
	mux.HandleFunc("/uchat.js", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		w.Write(uchatJS)
	})
	mux.HandleFunc("/api/v1/messages", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		msgs, err := messages.Messages()
		if err != nil {
			slog.Error("web api messages error", "error", err)
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(w, msgs)
	})
	mux.HandleFunc("/api/v1/peers", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		writeJSON(w, peers.Peers())
	})
	mux.HandleFunc("/api/v1/message", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var req messageRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			slog.Error("web api message decode error", "error", err)
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if len(req.Message) > server.MaxMessageSize {
			slog.Warn("web api message too large", "bytes", len(req.Message), "max", server.MaxMessageSize)
			http.Error(w, "message too large", http.StatusRequestEntityTooLarge)
			return
		}
		if err := sender.SendMsg(req.Adresse, req.Message); err != nil {
			slog.Error("web api message send error", "adresse", req.Adresse, "error", err)
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
		fmt.Fprintln(w, "message sent")
	})

	return &http.Server{
		Addr:    addr,
		Handler: mux,
	}
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Error("web json encode error", "error", err)
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}
