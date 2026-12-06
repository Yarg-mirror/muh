package web

import (
	"encoding/json"
	"mime"
	"net/http"
	"strings"
	"time"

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

	mux := http.NewServeMux()

	registerStaticRoutes(mux, name)
	registerAPIRoutes(mux, sender, messages, peers, logs, broker)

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
