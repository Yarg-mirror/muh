package web

import (
	"encoding/base64"
	"encoding/json"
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

// unlockStatus is the JSON payload of /api/v1/unlock.
type unlockStatus struct {
	HasIdentity bool `json:"has_identity"`
	Locked      bool `json:"locked"`
}

// unlock handles GET (status) and POST (attempt) on /api/v1/unlock.
func (handler apiHandler) unlock(w http.ResponseWriter, r *http.Request) {
	if handler.unlocker == nil {
		http.Error(w, "unlock unavailable", http.StatusServiceUnavailable)
		return
	}
	switch r.Method {
	case http.MethodGet:
		handler.unlockStatus(w)
	case http.MethodPost:
		handler.unlockAttempt(w, r)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (handler apiHandler) unlockStatus(w http.ResponseWriter) {
	writeJSON(w, unlockStatus{
		HasIdentity: handler.unlocker.HasIdentity(),
		Locked:      handler.unlocker.IsLocked(),
	})
}

func (handler apiHandler) unlockAttempt(w http.ResponseWriter, r *http.Request) {
	var req unlockRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid JSON", http.StatusBadRequest)
		return
	}
	if err := handler.unlocker.Unlock([]byte(req.Passphrase), req.NoPassphrase); err != nil {
		writeUnlockError(w, err)
		return
	}
	handler.unlockStatus(w)
}

// identityResponse is the JSON payload of GET /api/v1/identity.
type identityResponse struct {
	HasIdentity bool   `json:"has_identity"`
	PublicKey   string `json:"public_key,omitempty"`
	Fingerprint string `json:"fingerprint,omitempty"`
}

// identity exposes the user public key (base64) and fingerprint once
// unlocked, so it can be shared or used to add a contact.
func (handler apiHandler) identity(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if handler.unlocker == nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	pub := handler.unlocker.UserPublicKey()
	if pub == nil {
		writeJSON(w, identityResponse{HasIdentity: false})
		return
	}
	writeJSON(w, identityResponse{
		HasIdentity: true,
		PublicKey:   base64.StdEncoding.EncodeToString(pub),
		Fingerprint: identity.FingerprintOf(pub).Hex(),
	})
}

func writeUnlockError(w http.ResponseWriter, err error) {
	switch err {
	case messaging.ErrUnlockTooSoon:
		http.Error(w, "too many attempts, retry later", http.StatusTooManyRequests)
	case messaging.ErrEmptyPassphrase:
		http.Error(w, "passphrase required", http.StatusBadRequest)
	case messaging.ErrInvalidContactState:
		http.Error(w, "cannot unlock in this state", http.StatusConflict)
	default:
		http.Error(w, "wrong passphrase", http.StatusUnauthorized)
	}
}

// lockedHandler blocks everything except the unlock page, the unlock API
// and static assets while the service is locked.
func lockedHandler(next http.Handler, unlocker Unlocker) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !unlocker.IsLocked() || isLockedExempt(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") {
			http.Error(w, "locked", http.StatusUnauthorized)
			return
		}
		http.Redirect(w, r, "/unlock.html", http.StatusFound)
	})
}

// isLockedExempt reports whether path is served while the node is locked:
// the unlock page, its assets and the unlock API.
func isLockedExempt(path string) bool {
	switch path {
	case "/unlock.html", "/unlock.js", "/api/v1/unlock",
		"/i18n.js", "/uchat.css", "/uchat.js":
		return true
	}
	return false
}
