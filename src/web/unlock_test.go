package web_test

import (
	"bytes"
	"crypto/ed25519"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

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

func TestIdentityRouteExposesPublicKeyWhenUnlocked(t *testing.T) {
	pub := ed25519.PublicKey(make([]byte, ed25519.PublicKeySize))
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
	var body map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body["has_identity"] != true || body["public_key"] == "" {
		t.Fatalf("unexpected body: %v", body)
	}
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

// T5.4: GET /api/v1/unlock returns status.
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
	if !status["locked"] || status["has_identity"] {
		t.Fatalf("unexpected status: %v", status)
	}
}

// T5.4: POST /api/v1/unlock forwards passphrase/no_passphrase.
func TestUnlockPostRoute(t *testing.T) {
	u := &fakeUnlocker{locked: true}
	ts := newUnlockTestServer(t, u)
	body := bytes.NewBufferString(`{"passphrase":"secret","no_passphrase":false}`)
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
}

// T5.5: when locked, a non-exempt page redirects to /unlock.html and
// an API call returns 401; the unlock route itself is allowed.
func TestLockedHandlerGate(t *testing.T) {
	u := &fakeUnlocker{locked: true}
	ts := newUnlockTestServer(t, u)
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	_ = u
	resp, err := client.Get(ts.URL + "/")
	if err != nil {
		t.Fatalf("GET /: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("GET / while locked = %d, want 302", resp.StatusCode)
	}
	apiResp, err := client.Get(ts.URL + "/api/v1/peers")
	if err != nil {
		t.Fatalf("GET peers: %v", err)
	}
	apiResp.Body.Close()
	if apiResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("GET /api/v1/peers while locked = %d, want 401", apiResp.StatusCode)
	}
}
