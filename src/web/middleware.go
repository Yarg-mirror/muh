package web

import (
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"strings"

	"github.com/Yarg-mirror/muh/src/log"
	"github.com/Yarg-mirror/muh/src/server"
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
		w.Header().Set("Content-Security-Policy", contentSecurityPolicy)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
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
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(target); err != nil {
		http.Error(w, "invalid JSON body", http.StatusBadRequest)
		return false
	}
	if dec.More() {
		http.Error(w, "JSON body must contain a single object", http.StatusBadRequest)
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(value); err != nil {
		log.Error("failed to encode JSON response", "error", err)
	}
}

// mapErrorToStatus maps a server error to an HTTP status code and message.
func mapErrorToStatus(err error) (int, string) {
	switch {
	case errors.Is(err, server.ErrInvalidPeerAddress):
		return http.StatusBadRequest, "invalid peer address"
	case errors.Is(err, server.ErrPeerNotFound):
		return http.StatusNotFound, "peer not found"
	case errors.Is(err, server.ErrPeerLimitReached):
		return http.StatusConflict, "peer limit reached"
	case errors.Is(err, server.ErrMessageTooLarge):
		return http.StatusRequestEntityTooLarge, "message too large"
	default:
		return http.StatusInternalServerError, "internal server error"
	}
}

// handleMutation handles the common pattern for mutation endpoints:
// method check, JSON decode, validation, execution, error mapping, response.
// validateFn returns an error if the request is invalid (e.g., missing fields).
// executeFn performs the action and returns an error.
// onSuccess is the value to encode as JSON on success.
func handleMutation(w http.ResponseWriter, r *http.Request, methods []string, request *messageRequest, validateFn func(*messageRequest) error, executeFn func() error, onSuccess any) {
	if !requireMethod(w, r, methods...) {
		return
	}
	if !decodeJSON(w, r, request) {
		return
	}
	if err := validateFn(request); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err := executeFn(); err != nil {
		status, msg := mapErrorToStatus(err)
		http.Error(w, msg, status)
		return
	}
	writeJSON(w, onSuccess)
}
