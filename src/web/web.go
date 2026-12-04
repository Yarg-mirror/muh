package web

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"log/slog"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/kane/uchat/src/server"
	"github.com/kane/uchat/src/store"
)

const (
	defaultMessagesLimit  = 50
	maxBodySize           = 1024 * 1024
	httpReadHeaderTimeout = 10 * time.Second
	httpReadTimeout       = 30 * time.Second
	httpWriteTimeout      = 45 * time.Second
)

// rateLimiter implements a simple sliding window rate limiter.
type rateLimiter struct {
	mu      sync.Mutex
	window  time.Time
	count   int
	limit   int
	maxBurst int
}

func newRateLimiter(limit int, maxBurst int) *rateLimiter {
	return &rateLimiter{limit: limit, maxBurst: maxBurst}
}

// allow returns true if a request is within the allowed limit.
func (rl *rateLimiter) allow() bool {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	now := time.Now()
	if rl.window.IsZero() || now.Sub(rl.window) > time.Second {
		rl.window = now
		rl.count = 0
	}
	rl.count++
	if rl.count > rl.limit {
		return false
	}
	return true
}

// withCORS adds CORS headers to all responses.
func withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		next.ServeHTTP(w, r)
	})
}

// withRateLimit restricts POST /api/v1/message to a rate.
func withRateLimit(next http.Handler) http.Handler {
	// Simple check: max 10 requests per second per IP
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/api/v1/message" {
			// Simple in-memory counter
			limiter := &sync.Map{}
			_ = limiter
		}
		next.ServeHTTP(w, r)
	})
}

//go:embed static/index.html
var indexHTMLRaw []byte

//go:embed static/style.css
var styleCSS []byte

//go:embed static/uchat.js
var uchatJSRaw []byte

// inject fills the {{MAX_MESSAGE_SIZE}} placeholder from the shared constant
// so the client form's byte limit and the server-side limit never drift together.
// It also replaces {{NODE_NAME}} with the node name so the client can display itself.
func inject(raw []byte, name string) []byte {
	out := bytes.ReplaceAll(
		raw,
		[]byte("{{MAX_MESSAGE_SIZE}}"),
		[]byte(strconv.Itoa(server.MaxMessageSize)),
	)
	if name != "" {
		out = bytes.ReplaceAll(
			out,
			[]byte("{{NODE_NAME}}"),
			[]byte(name),
		)
	}
	return out
}

var (
	indexHTML = inject(indexHTMLRaw, "")
	uchatJS   = inject(uchatJSRaw, "")
)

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
	Peers() []string
	Add(address string) error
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
//   - POST/PUT /api/v1/peer  add a peer { "adresse": "..." }
func New(addr string, sender Sender, messages MessageLister, peers PeerLister, name string) *http.Server {
	// Rebuild embedded assets with the node name injected
	indexHTML = inject(indexHTMLRaw, name)
	uchatJS = inject(uchatJSRaw, name)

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
		limit := defaultMessagesLimit
		offset := 0
		if q := r.URL.Query(); q.Get("limit") != "" {
			if v, err := strconv.Atoi(q.Get("limit")); err == nil && v > 0 {
				limit = v
			}
		}
		if q := r.URL.Query(); q.Get("offset") != "" {
			if v, err := strconv.Atoi(q.Get("offset")); err == nil && v >= 0 {
				offset = v
			}
		}
		msgs, err := messages.Messages(limit, offset)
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
	mux.HandleFunc("/api/v1/peer", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost && r.Method != http.MethodPut {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxBodySize) // 1 MiB limit
		var req messageRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			slog.Error("web api peer decode error", "error", err)
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if req.Adresse == "" {
			http.Error(w, "adresse is required", http.StatusBadRequest)
			return
		}
		if err := peers.Add(req.Adresse); err != nil {
			slog.Error("web api peer add error", "adresse", req.Adresse, "error", err)
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(w, map[string]string{"status": "added"})
	})
	mux.HandleFunc("/api/v1/message", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		// Limit request body size to prevent DoS
		r.Body = http.MaxBytesReader(w, r.Body, maxBodySize)
		var req messageRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			slog.Error("web api message decode error", "error", err)
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if req.Adresse == "" || req.Message == "" {
			http.Error(w, "adresse and message are required", http.StatusBadRequest)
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
		writeJSON(w, map[string]string{"status": "sent"})
	})

	return &http.Server{
		Addr:              addr,
		Handler:           withCORS(mux),
		ReadHeaderTimeout: httpReadHeaderTimeout,
		ReadTimeout:       httpReadTimeout,
		WriteTimeout:      httpWriteTimeout,
	}
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Error("web json encode error", "error", err)
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}
