package web

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"

	"github.com/kane/uchat/src/log"
	"github.com/kane/uchat/src/server"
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
		headers := w.Header()
		headers.Set("Content-Security-Policy", contentSecurityPolicy)
		headers.Set("X-Content-Type-Options", "nosniff")
		headers.Set("X-Frame-Options", "DENY")
		headers.Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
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

// requireMethod rejects requests whose method is not one of the allowed ones.
func requireMethod(w http.ResponseWriter, r *http.Request, methods ...string) bool {
	for _, method := range methods {
		if r.Method == method {
			return true
		}
	}
	http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	return false
}

// decodeJSON checks that the request is JSON, caps its body, and decodes it.
func decodeJSON(w http.ResponseWriter, r *http.Request, target any) bool {
	if !requireJSON(w, r) {
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBodySize)
	decoder := json.NewDecoder(r.Body)
	if err := decoder.Decode(target); err != nil {
		log.Error("web api decode error", "error", err)
		http.Error(w, "invalid JSON body", http.StatusBadRequest)
		return false
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		log.Error("web api trailing JSON", "error", err)
		http.Error(w, "request body must contain one JSON value",
			http.StatusBadRequest)
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(value); err != nil {
		log.Error("web json encode error", "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
	}
}

// handleMutation handles the common pattern for mutation endpoints:
// method check, JSON decode, validation, execution, error mapping, response.
// validateFn returns an error if the request is invalid (e.g., missing fields).
// executeFn performs the action and returns an error.
// onSuccess is the value to encode as JSON on success.
func handleMutation(w http.ResponseWriter, r *http.Request, methods []string, target any, validateFn func(any) error, executeFn func() error, onSuccess any) {
	if !requireMethod(w, r, methods...) {
		return
	}
	if !decodeJSON(w, r, target) {
		return
	}
	if err := validateFn(target); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err := executeFn(); err != nil {
		var status int
		var msg string
		switch {
		case errors.Is(err, server.ErrInvalidPeerAddress):
			status, msg = http.StatusBadRequest, "invalid peer address"
		case errors.Is(err, server.ErrPeerNotFound):
			status, msg = http.StatusNotFound, "peer not found"
		case errors.Is(err, server.ErrPeerLimitReached):
			status, msg = http.StatusConflict, "peer limit reached"
		case errors.Is(err, server.ErrMessageTooLarge):
			status, msg = http.StatusRequestEntityTooLarge, "message too large"
		default:
			status, msg = http.StatusInternalServerError, "internal server error"
		}
		http.Error(w, msg, status)
		return
	}
	writeJSON(w, onSuccess)
}
