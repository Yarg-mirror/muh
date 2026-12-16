package web_test

import (
	"bytes"
	"crypto/ed25519"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Yarg-mirror/muh/src/identity"
	"github.com/Yarg-mirror/muh/src/messaging"
	"github.com/Yarg-mirror/muh/src/web"
)

// fakeUnlocker is a scripted Unlocker for web route tests.
type fakeUnlocker struct {
	locked      bool
	hasIdentity bool
	unlockErr   error
	lastPass    string
	lastNoPass  bool
	publicKey   ed25519.PublicKey
}

func (u *fakeUnlocker) IsLocked() bool    { return u.locked }
func (u *fakeUnlocker) HasIdentity() bool { return u.hasIdentity }
func (u *fakeUnlocker) UserPublicKey() ed25519.PublicKey {
	return u.publicKey
}

func (u *fakeUnlocker) Unlock(passphrase []byte, noPassphrase bool) error {
	u.lastPass = string(passphrase)
	u.lastNoPass = noPassphrase
	if u.unlockErr != nil {
		return u.unlockErr
	}
	u.locked = false
	u.hasIdentity = true
	return nil
}

func newUnlockTestServer(t *testing.T, unlocker web.Unlocker) *httptest.Server {
	t.Helper()
	broker := web.NewBroker()
	ts := httptest.NewServer(nil)
	webServer := web.New("", nil, nil, nil, nil, nil, nil, nil, broker, "test", false, unlocker)
	ts.Config.Handler = webServer.Handler
	t.Cleanup(func() {
		broker.Close()
		ts.Close()
	})
	return ts
}

// T5.4: GET /api/v1/unlock returns {"has_identity": bool}.
func TestUnlockStatusRoute(t *testing.T) {
	u := &fakeUnlocker{locked: true, hasIdentity: false}
	ts := newUnlockTestServer(t, u)
	resp, err := http.Get(ts.URL + "/api/v1/unlock")
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	var status map[string]bool
	if err := json.NewDecoder(resp.Body).Decode(&status); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if status["has_identity"] {
		t.Fatalf("has_identity = true, want false")
	}
	if _, extra := status["locked"]; extra {
		t.Fatalf("unexpected locked field: %v", status)
	}
}

// T5.4: POST /api/v1/unlock success returns {"status":"unlocked"}.
func TestUnlockPostRouteSuccess(t *testing.T) {
	u := &fakeUnlocker{locked: true}
	ts := newUnlockTestServer(t, u)
	body := bytes.NewBufferString(`{"passphrase":"secret"}`)
	resp, err := http.Post(ts.URL+"/api/v1/unlock", "application/json", body)
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if u.lastPass != "secret" || u.lastNoPass {
		t.Fatalf("unlock args = %q/%v, want secret/false", u.lastPass, u.lastNoPass)
	}
	var out map[string]string
	json.NewDecoder(resp.Body).Decode(&out)
	if out["status"] != "unlocked" {
		t.Fatalf("body = %v, want status unlocked", out)
	}
}

// T5.4: error mapping (generic 400, 409, 429, 500).
func TestUnlockPostRouteErrors(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want int
	}{
		{"wrong-passphrase", identity.ErrWrongPassphrase, http.StatusBadRequest},
		{"empty-passphrase", messaging.ErrEmptyPassphrase, http.StatusBadRequest},
		{"invalid-state", messaging.ErrInvalidContactState, http.StatusConflict},
		{"too-soon", messaging.ErrUnlockTooSoon, http.StatusTooManyRequests},
		{"other", messaging.ErrNoIdentity, http.StatusInternalServerError},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			u := &fakeUnlocker{locked: true, unlockErr: tc.err}
			ts := newUnlockTestServer(t, u)
			body := bytes.NewBufferString(`{"passphrase":"x"}`)
			resp, err := http.Post(ts.URL+"/api/v1/unlock", "application/json", body)
			if err != nil {
				t.Fatalf("POST: %v", err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != tc.want {
				t.Fatalf("status = %d, want %d", resp.StatusCode, tc.want)
			}
		})
	}
}

// T5.4: wrong method → 405.
func TestUnlockMethodNotAllowed(t *testing.T) {
	u := &fakeUnlocker{locked: true}
	ts := newUnlockTestServer(t, u)
	req, _ := http.NewRequest(http.MethodDelete, ts.URL+"/api/v1/unlock", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("DELETE: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want 405", resp.StatusCode)
	}
}

// T5.7: GET /api/v1/identity exposes {pubkey,fingerprint} when unlocked
// and 503 while locked.
func TestIdentityRoute(t *testing.T) {
	pub := ed25519.PublicKey(make([]byte, ed25519.PublicKeySize))
	pub[0] = 7
	u := &fakeUnlocker{locked: false, hasIdentity: true, publicKey: pub}
	ts := newUnlockTestServer(t, u)
	resp, err := http.Get(ts.URL + "/api/v1/identity")
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	var body map[string]string
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body["pubkey"] == "" || body["fingerprint"] != identity.FingerprintOf(pub).Hex() {
		t.Fatalf("unexpected body: %v", body)
	}
	if _, extra := body["has_identity"]; extra {
		t.Fatalf("unexpected has_identity field: %v", body)
	}
}

func TestIdentityRouteLocked503(t *testing.T) {
	u := &fakeUnlocker{locked: true}
	ts := newUnlockTestServer(t, u)
	// Root must not be blocked by the lock gate from the API route check:
	// request goes through lockedHandler which answers 503 for /api/*.
	resp, err := http.Get(ts.URL + "/api/v1/identity")
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", resp.StatusCode)
	}
}

// T5.5/T5.9: locked gate — data API 503 JSON, GET/HEAD / serves the unlock
// page, assets allowed.
func TestLockedHandlerGate(t *testing.T) {
	u := &fakeUnlocker{locked: true}
	ts := newUnlockTestServer(t, u)
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}

	resp, err := client.Get(ts.URL + "/api/v1/peers")
	if err != nil {
		t.Fatalf("GET peers: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("GET /api/v1/peers while locked = %d, want 503", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "application/json" {
		t.Fatalf("locked API content-type = %q, want application/json", ct)
	}

	for _, method := range []string{http.MethodGet, http.MethodHead} {
		req, _ := http.NewRequest(method, ts.URL+"/", nil)
		resp, err := client.Do(req)
		if err != nil {
			t.Fatalf("%s /: %v", method, err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s / while locked = %d, want 200", method, resp.StatusCode)
		}
	}

	asset, err := client.Get(ts.URL + "/uchat.css")
	if err != nil {
		t.Fatalf("GET css: %v", err)
	}
	asset.Body.Close()
	if asset.StatusCode != http.StatusOK {
		t.Fatalf("GET /uchat.css while locked = %d, want 200", asset.StatusCode)
	}
}

// T5.9: api-only locked still serves the unlock page and assets, while
// the API data routes answer 503 JSON.
func TestLockedHandlerAPIOnly(t *testing.T) {
	u := &fakeUnlocker{locked: true}
	broker := web.NewBroker()
	ts := httptest.NewServer(nil)
	webServer := web.New("", nil, nil, nil, nil, nil, nil, nil, broker, "test", true, u)
	ts.Config.Handler = webServer.Handler
	t.Cleanup(func() { broker.Close(); ts.Close() })

	resp, err := http.Get(ts.URL + "/")
	if err != nil {
		t.Fatalf("GET /: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("api-only locked GET / = %d, want 200", resp.StatusCode)
	}
	resp2, err := http.Get(ts.URL + "/api/v1/peers")
	if err != nil {
		t.Fatalf("GET peers: %v", err)
	}
	resp2.Body.Close()
	if resp2.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("api-only locked GET /api/v1/peers = %d, want 503", resp2.StatusCode)
	}
}
