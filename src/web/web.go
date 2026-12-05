package web

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/kane/uchat/src/envelope"
	"github.com/kane/uchat/src/log"
	"github.com/kane/uchat/src/server"
	"github.com/kane/uchat/src/store"
)

const (
	defaultMessagesLimit  = 50
	maxMessagesLimit      = 200
	maxBodySize           = 1024 * 1024
	httpReadHeaderTimeout = 10 * time.Second
	httpReadTimeout       = 30 * time.Second
	httpWriteTimeout      = 45 * time.Second
)

const contentSecurityPolicy = "default-src 'self'; " +
	"script-src 'self'; " +
	"style-src 'self'; " +
	"img-src 'self' data:; " +
	"connect-src 'self'; " +
	"object-src 'none'; " +
	"base-uri 'none'; " +
	"form-action 'self'; " +
	"frame-ancestors 'none'"

// withSecurityHeaders adds browser-side hardening to every response.
func withSecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", contentSecurityPolicy)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

//go:embed static/index.html
var indexHTMLRaw []byte

//go:embed static/uchat.css
var uchatCSS []byte

//go:embed static/uchat.js
var uchatJSRaw []byte

//go:embed static/i18n.js
var i18nJS []byte

//go:embed static/logs.html
var logsHTML []byte

//go:embed static/docs.html
var docsHTML []byte

//go:embed static/peers.html
var peersHTMLRaw []byte

// inject fills the {{MAX_MESSAGE_SIZE}} placeholder from the shared constant
// so the client form's byte limit and the server-side limit never drift together,
// and the {{NODE_NAME}} placeholder with the node name.
func inject(raw []byte, name string) []byte {
	out := bytes.ReplaceAll(
		raw,
		[]byte("{{MAX_MESSAGE_SIZE}}"),
		[]byte(strconv.Itoa(server.MaxMessageSize)),
	)
	if name == "" {
		return out
	}
	return bytes.ReplaceAll(out, []byte("{{NODE_NAME}}"), []byte(name))
}

// Sender is anything able to send a message to a peer address.
type Sender interface {
	SendMsg(address, msg string) error
}

// MessageLister lists stored messages with optional pagination.
type MessageLister interface {
	Messages(limit, offset int) ([]store.Message, error)
}

// PeerLister lists known peer addresses.
type PeerLister interface {
	PeerInfos() []server.PeerInfo
	Connect(address string) error
}

// LogSource returns the most recent JSON log records, oldest first.
type LogSource interface {
	Recent(n int) []json.RawMessage
}

type messageRequest struct {
	Address string `json:"address"`
	Message string `json:"message"`
}

// New creates the web server:
//   - GET /                  homepage (embedded HTML/CSS/JS)
//   - GET /uchat.css         shared embedded stylesheet
//   - GET /uchat.js          embedded client script
//   - GET /i18n.js           embedded UI translations
//   - GET /logs.html         embedded log viewer
//   - GET /docs.html         embedded static API documentation
//   - GET /api/v1/messages   all stored messages as JSON
//   - GET /api/v1/peers      known peer addresses as JSON
//   - GET /api/v1/logs       the last log events as JSON
//   - GET /api/v1/events     server-sent events for messages, peers and logs
//   - POST /api/v1/message   send a message { "address": "...", "message": "..." }
//   - POST/PUT /api/v1/peer  add a peer { "address": "..." }
//
// When apiOnly is true every path outside /api/ returns 404.
func New(addr string, sender Sender, messages MessageLister, peers PeerLister,
	logs LogSource, broker *Broker, name string, apiOnly bool) *http.Server {
	indexHTML := inject(indexHTMLRaw, name)
	uchatJS := inject(uchatJSRaw, name)

	mux := http.NewServeMux()

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			log.Debug("web unknown path", "path", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(indexHTML)
	})
	mux.HandleFunc("/uchat.css", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		w.Header().Set("Cache-Control", "public, max-age=3600")
		w.Write(uchatCSS)
	})
	mux.HandleFunc("/uchat.js", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		w.Write(uchatJS)
	})
	mux.HandleFunc("/i18n.js", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		w.Write(i18nJS)
	})
	mux.HandleFunc("/logs.html", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(logsHTML)
	})
	mux.HandleFunc("/docs.html", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(docsHTML)
	})

	mux.HandleFunc("/peers.html", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(peersHTMLRaw)
	})
	mux.HandleFunc("/api/v1/messages", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		limit := defaultMessagesLimit
		offset := 0
		if q := r.URL.Query(); q.Get("limit") != "" {
			if v, err := strconv.Atoi(q.Get("limit")); err == nil && v > 0 {
				limit = min(v, maxMessagesLimit)
			}
		}
		if q := r.URL.Query(); q.Get("offset") != "" {
			if v, err := strconv.Atoi(q.Get("offset")); err == nil && v >= 0 {
				offset = v
			}
		}
		msgs, err := messages.Messages(limit, offset)
		if err != nil {
			log.Error("web api messages error", "error", err)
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
		writeJSON(w, peers.PeerInfos())
	})
	mux.HandleFunc("/api/v1/logs", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		writeJSON(w, logs.Recent(log.HistorySize))
	})
	mux.HandleFunc("/api/v1/events", func(w http.ResponseWriter, r *http.Request) {
		broker.handleEvents(w, r, peers)
	})
	mux.HandleFunc("/api/v1/peer", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost && r.Method != http.MethodPut {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if !requireJSON(w, r) {
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxBodySize) // 1 MiB limit
		var req messageRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			log.Error("web api peer decode error", "error", err)
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if req.Address == "" {
			http.Error(w, "address is required", http.StatusBadRequest)
			return
		}
		if err := peers.Connect(req.Address); err != nil {
			switch {
			case errors.Is(err, server.ErrInvalidPeerAddress):
				log.Warn("web api peer add rejected", "address", req.Address,
					"error", err)
				http.Error(w, "invalid peer address", http.StatusBadRequest)
			case errors.Is(err, server.ErrPeerLimitReached):
				log.Warn("web api peer limit reached", "address", req.Address)
				http.Error(w, "peer limit reached", http.StatusConflict)
			default:
				log.Error("web api peer add error", "address", req.Address, "error", err)
				http.Error(w, err.Error(), http.StatusInternalServerError)
			}
			return
		}
		writeJSON(w, map[string]string{"status": "added"})
	})
	mux.HandleFunc("/api/v1/message", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if !requireJSON(w, r) {
			return
		}
		// Limit request body size to prevent DoS
		r.Body = http.MaxBytesReader(w, r.Body, maxBodySize)
		var req messageRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			log.Error("web api message decode error", "error", err)
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if req.Address == "" || req.Message == "" {
			http.Error(w, "address and message are required", http.StatusBadRequest)
			return
		}
		if len(req.Message) > envelope.BinaryMaxPayload {
			log.Warn("web api message too large", "bytes", len(req.Message),
				"max", envelope.BinaryMaxPayload)
			http.Error(w, "message too large", http.StatusRequestEntityTooLarge)
			return
		}
		if err := sender.SendMsg(req.Address, req.Message); err != nil {
			switch {
			case errors.Is(err, server.ErrInvalidPeerAddress):
				log.Warn("web api message invalid address", "address", req.Address)
				http.Error(w, "invalid peer address", http.StatusBadRequest)
			case errors.Is(err, server.ErrPeerNotFound):
				log.Warn("web api message unknown peer", "address", req.Address)
				http.Error(w, "peer not found", http.StatusNotFound)
			default:
				log.Error("web api message send error", "address", req.Address, "error", err)
				http.Error(w, err.Error(), http.StatusInternalServerError)
			}
			return
		}
		writeJSON(w, map[string]string{"status": "sent"})
	})

	handler := http.Handler(mux)
	if apiOnly {
		handler = apiOnlyHandler(mux)
	}

	return &http.Server{
		Addr:              addr,
		Handler:           withSecurityHeaders(handler),
		ReadHeaderTimeout: httpReadHeaderTimeout,
		ReadTimeout:       httpReadTimeout,
		WriteTimeout:      httpWriteTimeout,
	}
}

// apiOnlyHandler refuses every path outside /api/.
func apiOnlyHandler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/") {
			http.NotFound(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// requireJSON rejects requests that are not explicitly JSON, so cross-origin
// browser "simple" requests cannot mutate state.
func requireJSON(w http.ResponseWriter, r *http.Request) bool {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		http.Error(w, "Content-Type must be application/json", http.StatusUnsupportedMediaType)
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Error("web json encode error", "error", err)
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}
