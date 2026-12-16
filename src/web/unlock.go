package web

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/Yarg-mirror/muh/src/identity"
	"github.com/Yarg-mirror/muh/src/messaging"
)

// unlockRequest is the JSON body of POST /api/v1/unlock.
type unlockRequest struct {
	Passphrase   string `json:"passphrase"`
	NoPassphrase bool   `json:"no_passphrase"`
}

// unlockStatus is the JSON payload of GET /api/v1/unlock.
type unlockStatus struct {
	HasIdentity bool `json:"has_identity"`
}

// identityResponse is the JSON payload of GET /api/v1/identity.
type identityResponse struct {
	Pubkey      string `json:"pubkey"`
	Fingerprint string `json:"fingerprint"`
}

// unlockNode handles GET (status) and POST (attempt) on /api/v1/unlock.
func (handler apiHandler) unlockNode(w http.ResponseWriter, r *http.Request) {
	if handler.unlocker == nil {
		http.Error(w, "unlock unavailable", http.StatusServiceUnavailable)
		return
	}
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, unlockStatus{HasIdentity: handler.unlocker.HasIdentity()})
	case http.MethodPost:
		handler.unlockAttempt(w, r)
	default:
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (handler apiHandler) unlockAttempt(w http.ResponseWriter, r *http.Request) {
	var req unlockRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid JSON", http.StatusBadRequest)
		return
	}
	err := handler.unlocker.Unlock([]byte(req.Passphrase), req.NoPassphrase)
	if err != nil {
		writeUnlockError(w, err)
		return
	}
	writeJSON(w, map[string]string{"status": "unlocked"})
}

func writeUnlockError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, identity.ErrWrongPassphrase),
		errors.Is(err, messaging.ErrEmptyPassphrase):
		http.Error(w, "unlock failed", http.StatusBadRequest)
	case errors.Is(err, messaging.ErrInvalidContactState):
		http.Error(w, "identity already set", http.StatusConflict)
	case errors.Is(err, messaging.ErrUnlockTooSoon):
		http.Error(w, "too many attempts", http.StatusTooManyRequests)
	default:
		http.Error(w, "unlock failed", http.StatusInternalServerError)
	}
}

// identityInfo exposes the user's public key and fingerprint once
// unlocked (503 while locked).
func (handler apiHandler) identityInfo(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodGet) {
		return
	}
	if handler.unlocker == nil {
		http.Error(w, "identity unavailable", http.StatusServiceUnavailable)
		return
	}
	pub := handler.unlocker.UserPublicKey()
	if pub == nil {
		http.Error(w, "identity locked", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, identityResponse{
		Pubkey:      base64.StdEncoding.EncodeToString(pub),
		Fingerprint: identity.FingerprintOf(pub).Hex(),
	})
}

// lockedHandler blocks everything except the unlock page, the unlock API
// and static assets while the service is locked. Placed outside the
// api-only mux so the unlock page is served even in API-only mode.
func lockedHandler(next http.Handler, unlocker Unlocker) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !unlocker.IsLocked() {
			next.ServeHTTP(w, r)
			return
		}
		if isUnlockPageRequest(r) {
			serveUnlock(w, r)
			return
		}
		if isLockedExempt(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}
		writeLocked(w, r)
	})
}

// isUnlockPageRequest reports a GET or HEAD on the unlock page path.
func isUnlockPageRequest(r *http.Request) bool {
	return r.URL.Path == "/" && (r.Method == http.MethodGet || r.Method == http.MethodHead)
}

// writeLocked answers a locked request: 503 JSON for the API, text else.
func writeLocked(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)
		w.Write([]byte(`{"error":"locked"}`))
		return
	}
	http.Error(w, "locked", http.StatusServiceUnavailable)
}

// isLockedExempt reports whether path is served while the node is locked.
func isLockedExempt(path string) bool {
	switch path {
	case "/uchat.css", "/uchat.js", "/i18n.js", "/unlock.js",
		"/unlock.html", "/api/v1/unlock":
		return true
	}
	return false
}
