package web_test

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Yarg-mirror/muh/src/envelope"
	"github.com/Yarg-mirror/muh/src/identity"
	"github.com/Yarg-mirror/muh/src/log"
	"github.com/Yarg-mirror/muh/src/mesh"
	"github.com/Yarg-mirror/muh/src/messaging"
	"github.com/Yarg-mirror/muh/src/store"
	"github.com/Yarg-mirror/muh/src/web"
)

// recordingSender records offer attempts triggered by contact adds.
type recordingSender struct {
	offeredIDs   []string
	unblockedIDs []string
	offerErr     error
}

func (sender *recordingSender) SendMsg(string, string) error { return nil }
func (sender *recordingSender) Connect(string) error         { return nil }
func (sender *recordingSender) AcceptContact(string) error   { return nil }
func (sender *recordingSender) RefuseContact(string) error   { return nil }
func (sender *recordingSender) UnblockContact(contactID string) error {
	sender.unblockedIDs = append(sender.unblockedIDs, contactID)
	return nil
}

func (sender *recordingSender) SetContactNickname(string, string) error { return nil }

func (sender *recordingSender) OfferContact(contactID string) error {
	sender.offeredIDs = append(sender.offeredIDs, contactID)
	return sender.offerErr
}

type failingBackend struct{}

func (failingBackend) SendMsg(string, string) error {
	return errors.New("secret sender detail")
}

func (failingBackend) Messages(int, int) ([]store.Message, error) {
	return nil, errors.New("secret messages detail")
}

func (failingBackend) MessagesDesc(int, int) ([]store.Message, error) {
	return nil, errors.New("secret messages detail")
}

func (failingBackend) MessagesLimboBySender(string) ([]store.Message, error) {
	return nil, errors.New("secret messages detail")
}

func (failingBackend) PeerInfos() []mesh.PeerInfo { return nil }
func (failingBackend) Connect(string) error {
	return errors.New("secret peer detail")
}
func (failingBackend) Recent(int) []json.RawMessage { return nil }

func TestWebAPIRequiresJSON(t *testing.T) {
	webServer, messageStore, _ := newTestServer(t)
	defer messageStore.Close()

	for _, path := range []string{"/api/v1/peer", "/api/v1/message", "/api/v1/contact"} {
		for _, contentType := range []string{"", "text/plain", "application/x-www-form-urlencoded"} {
			req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{}`))
			if contentType != "" {
				req.Header.Set("Content-Type", contentType)
			}
			rec := httptest.NewRecorder()
			webServer.Handler.ServeHTTP(rec, req)
			if rec.Code != http.StatusUnsupportedMediaType {
				t.Fatalf("%s with %q: got %d, want 415", path, contentType, rec.Code)
			}
		}
	}
}

func TestWebAPIPeerJSON(t *testing.T) {
	webServer, messageStore, _ := newTestServer(t)
	defer messageStore.Close()

	req := httptest.NewRequest(http.MethodPost, "/api/v1/peer",
		strings.NewReader(`{"address":"127.0.0.1:59999"}`))
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	rec := httptest.NewRecorder()
	webServer.Handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("peer add status: got %d, want 200 (%s)", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"added"`) {
		t.Fatalf("peer add response: %q", rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/api/v1/peers", nil)
	rec = httptest.NewRecorder()
	webServer.Handler.ServeHTTP(rec, req)
	if strings.Contains(rec.Body.String(), "127.0.0.1:59999") {
		t.Fatalf("pending peer must not be listed: %q", rec.Body.String())
	}
}

func TestWebAPIContactAddsByBase64Pubkey(t *testing.T) {
	webServer, messageStore, _ := newTestServer(t)
	defer messageStore.Close()

	publicKey, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	encodedPubkey := base64.StdEncoding.EncodeToString(publicKey)
	fingerprint := identity.FingerprintOf(publicKey)
	wantID := hex.EncodeToString(fingerprint[:])
	for attempt := 0; attempt != 2; attempt++ {
		body := fmt.Sprintf("{\"pubkey\":%q}", encodedPubkey)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/contact",
			strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		webServer.Handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("contact add status: got %d, want 200 (%s)", rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), `"status":"added"`) {
			t.Fatalf("contact add response: %q", rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), `"id":"`+wantID+`"`) {
			t.Fatalf("contact add id: got %q, want id %q", rec.Body.String(), wantID)
		}
	}
}

// newOfferRecordingServer builds a web server whose contact manager is
// the recording sender, so offer attempts on contact add are observable.
func newOfferRecordingServer(t *testing.T, sender *recordingSender) (*http.Server, *store.Store) {
	t.Helper()
	messageStore, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("failed to open store: %v", err)
	}
	logs := log.NewStore(log.HistorySize)
	broker := web.NewBroker()
	t.Cleanup(broker.Close)
	webServer := web.New("localhost:8080", sender, sender, nil, messageStore, messageStore, fullPeers{}, logs, broker, "test", false, nil)
	return webServer, messageStore
}

func TestWebAPIContactAddOffersWhenPeerPresent(t *testing.T) {
	sender := &recordingSender{}
	webServer, messageStore := newOfferRecordingServer(t, sender)
	defer messageStore.Close()

	publicKey, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	fingerprint := identity.FingerprintOf(publicKey)
	wantID := hex.EncodeToString(fingerprint[:])
	body := fmt.Sprintf("{\"pubkey\":%q}", base64.StdEncoding.EncodeToString(publicKey))
	req := httptest.NewRequest(http.MethodPost, "/api/v1/contact", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	webServer.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("contact add status: got %d, want 200 (%s)", rec.Code, rec.Body.String())
	}
	if len(sender.offeredIDs) != 1 || sender.offeredIDs[0] != wantID {
		t.Fatalf("offered ids = %v, want [%s]", sender.offeredIDs, wantID)
	}
}

func TestWebAPIContactAddSucceedsWhenPeerAbsent(t *testing.T) {
	sender := &recordingSender{offerErr: mesh.ErrPeerNotFound}
	webServer, messageStore := newOfferRecordingServer(t, sender)
	defer messageStore.Close()

	publicKey, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	fingerprint := identity.FingerprintOf(publicKey)
	wantID := hex.EncodeToString(fingerprint[:])
	body := fmt.Sprintf("{\"pubkey\":%q}", base64.StdEncoding.EncodeToString(publicKey))
	req := httptest.NewRequest(http.MethodPost, "/api/v1/contact", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	webServer.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("contact add status: got %d, want 200 (%s)", rec.Code, rec.Body.String())
	}
	if len(sender.offeredIDs) != 1 || sender.offeredIDs[0] != wantID {
		t.Fatalf("offered ids = %v, want [%s]", sender.offeredIDs, wantID)
	}
	stored, found, err := messageStore.GetContact(wantID)
	if err != nil || !found || stored.State != store.ContactStateCandidate {
		t.Fatalf("stored contact = %+v found=%v err=%v, want candidate", stored, found, err)
	}
}

func TestWebAPIContactProposeEndpointRemoved(t *testing.T) {
	webServer, messageStore, _ := newTestServer(t)
	defer messageStore.Close()

	contact := store.Contact{
		ID:     "00112233445566778899aabbccddeeff",
		Pubkey: "cHViLWtleS1vbmU=",
		State:  store.ContactStateCandidate,
	}
	if _, err := messageStore.UpsertContact(contact); err != nil {
		t.Fatalf("upsert contact: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/contact/"+contact.ID+"/propose", nil)
	rec := httptest.NewRecorder()
	webServer.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("propose endpoint status: got %d, want 404 (%s)", rec.Code, rec.Body.String())
	}
}

func TestWebAPIContactRejectsInvalidPubkey(t *testing.T) {
	webServer, messageStore, _ := newTestServer(t)
	defer messageStore.Close()

	bodies := []string{
		`{"pubkey":"!!!not-base64"}`,
		`{"pubkey":"c2hvcnQ="}`,
		`{"pubkey":""}`,
	}
	for _, body := range bodies {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/contact",
			strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		webServer.Handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("contact %s: status = %d, want 400", body, rec.Code)
		}
	}
}

func TestWebAPIContactsListsStoredContacts(t *testing.T) {
	webServer, messageStore, _ := newTestServer(t)
	defer messageStore.Close()

	req := httptest.NewRequest(http.MethodGet, "/api/v1/contacts", nil)
	rec := httptest.NewRecorder()
	webServer.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("contacts status: got %d, want 200 (%s)", rec.Code, rec.Body.String())
	}
	if strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Fatalf("empty contacts = %q, want []", rec.Body.String())
	}

	want := store.Contact{
		ID:       "00112233445566778899aabbccddeeff",
		Nickname: "bobby",
		Pubkey:   "cHViLWtleS1vbmU=",
		State:    "candidate",
	}
	if _, err := messageStore.UpsertContact(want); err != nil {
		t.Fatalf("upsert contact: %v", err)
	}
	req = httptest.NewRequest(http.MethodGet, "/api/v1/contacts", nil)
	rec = httptest.NewRecorder()
	webServer.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("contacts status: got %d, want 200 (%s)", rec.Code, rec.Body.String())
	}
	var contacts []store.Contact
	if err := json.Unmarshal(rec.Body.Bytes(), &contacts); err != nil {
		t.Fatalf("decode contacts: %v", err)
	}
	if len(contacts) != 1 || contacts[0] != want {
		t.Fatalf("contacts = %+v, want [%+v]", contacts, want)
	}
}

func TestWebAPIMessages(t *testing.T) {
	webServer, messageStore, _ := newTestServer(t)
	defer messageStore.Close()

	req := httptest.NewRequest(http.MethodGet, "/api/v1/messages", nil)
	rec := httptest.NewRecorder()
	webServer.Handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("api messages status: got %d, want 200", rec.Code)
	}
	// Empty store returns empty JSON array
	if !strings.Contains(rec.Body.String(), "[]") {
		t.Fatalf("expected empty JSON array, got %q", rec.Body.String())
	}
}

func TestWebAPIMessagesExposeFailed(t *testing.T) {
	webServer, messageStore, _ := newTestServer(t)
	defer messageStore.Close()

	if _, _, err := messageStore.Record("alice", "bob", "hello", "sum", "", nil); err != nil {
		t.Fatalf("record message: %v", err)
	}
	if _, err := messageStore.Fail("sum"); err != nil {
		t.Fatalf("fail message: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/v1/messages", nil)
	rec := httptest.NewRecorder()
	webServer.Handler.ServeHTTP(rec, req)
	var msgs []store.Message
	if err := json.Unmarshal(rec.Body.Bytes(), &msgs); err != nil {
		t.Fatalf("decode messages: %v", err)
	}
	if len(msgs) != 1 || msgs[0].Status != store.StatusFailed {
		t.Fatalf("failed state not exposed: %+v", msgs)
	}
}

func TestWebAPIMessagesLimitAndOffset(t *testing.T) {
	webServer, messageStore, _ := newTestServer(t)
	defer messageStore.Close()

	for i := 0; i < 201; i++ {
		if _, _, err := messageStore.Record("alice", "bob", fmt.Sprintf("m%d", i),
			fmt.Sprintf("checksum-%d", i), "", nil); err != nil {
			t.Fatalf("record message: %v", err)
		}
	}

	req := httptest.NewRequest(http.MethodGet,
		"/api/v1/messages?limit=100000", nil)
	rec := httptest.NewRecorder()
	webServer.Handler.ServeHTTP(rec, req)
	var msgs []store.Message
	if err := json.Unmarshal(rec.Body.Bytes(), &msgs); err != nil {
		t.Fatalf("decode messages: %v", err)
	}
	if len(msgs) != 200 {
		t.Fatalf("limit = %d messages, want 200", len(msgs))
	}

	req = httptest.NewRequest(http.MethodGet,
		"/api/v1/messages?limit=200&offset=200", nil)
	rec = httptest.NewRecorder()
	webServer.Handler.ServeHTTP(rec, req)
	msgs = nil
	if err := json.Unmarshal(rec.Body.Bytes(), &msgs); err != nil {
		t.Fatalf("decode offset messages: %v", err)
	}
	if len(msgs) != 1 {
		t.Fatalf("offset page = %d messages, want 1", len(msgs))
	}

	req = httptest.NewRequest(http.MethodGet,
		"/api/v1/messages?order=desc&limit=2", nil)
	rec = httptest.NewRecorder()
	webServer.Handler.ServeHTTP(rec, req)
	msgs = nil
	if err := json.Unmarshal(rec.Body.Bytes(), &msgs); err != nil {
		t.Fatalf("decode desc messages: %v", err)
	}
	if len(msgs) != 2 || msgs[0].Message != "m200" || msgs[1].Message != "m199" {
		t.Fatalf("desc page = %+v, want m200, m199", msgs)
	}
}

func TestWebAPIRejectsTrailingJSON(t *testing.T) {
	webServer, messageStore, _ := newTestServer(t)
	defer messageStore.Close()

	bodies := []string{
		`{"address":"127.0.0.1:59999"}{"address":"127.0.0.1:59998"}`,
		`{"address":"127.0.0.1:59999"} garbage`,
	}
	for _, body := range bodies {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/peer",
			strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		webServer.Handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("body %q: status = %d, want 400", body, rec.Code)
		}
	}
}

func TestWebAPIPeerInvalidAddress(t *testing.T) {
	webServer, messageStore, _ := newTestServer(t)
	defer messageStore.Close()

	req := httptest.NewRequest(http.MethodPost, "/api/v1/peer",
		strings.NewReader(`{"address":"not-a-peer"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	webServer.Handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid peer status = %d, want 400", rec.Code)
	}
	body := rec.Body.String()
	if strings.Contains(body, "missing port") || strings.Contains(body, "resolve") {
		t.Fatalf("invalid peer leaks resolver detail: %q", body)
	}
}

func TestWebAPIPeerLimit(t *testing.T) {
	messageStore, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer messageStore.Close()
	logs := log.NewStore(log.HistorySize)
	broker := web.NewBroker()
	defer broker.Close()
	webServer := web.New("", fullPeers{}, nil, nil, messageStore, messageStore, fullPeers{}, logs, broker, "test", false, nil)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/peer",
		strings.NewReader(`{"address":"127.0.0.1:59999"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	webServer.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("peer limit status = %d, want 409", rec.Code)
	}
}

func TestWebAPIMessageErrors(t *testing.T) {
	webServer, messageStore, _ := newTestServer(t)
	defer messageStore.Close()

	cases := []struct {
		address string
		status  int
		body    string
	}{
		{"not-a-peer", http.StatusBadRequest, "invalid peer address"},
		{"127.0.0.1:59999", http.StatusNotFound, "peer not found"},
	}
	for _, tc := range cases {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/message",
			strings.NewReader(fmt.Sprintf(`{"address":%q,"message":"hello"}`,
				tc.address)))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		webServer.Handler.ServeHTTP(rec, req)
		if rec.Code != tc.status {
			t.Fatalf("%s: status = %d, want %d", tc.address, rec.Code, tc.status)
		}
		if strings.TrimSpace(rec.Body.String()) != tc.body {
			t.Fatalf("%s: body = %q, want %q", tc.address,
				rec.Body.String(), tc.body)
		}
	}
}

func TestWebAPIInternalErrorsAreGeneric(t *testing.T) {
	broker := web.NewBroker()
	defer broker.Close()
	webServer := web.New("", failingBackend{}, nil, nil, failingBackend{}, nil,
		failingBackend{}, failingBackend{}, broker, "test", false, nil)

	requests := []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodGet, "/api/v1/messages", ""},
		{http.MethodPost, "/api/v1/peer", `{"address":"127.0.0.1:59999"}`},
		{
			http.MethodPost, "/api/v1/message",
			`{"address":"127.0.0.1:59999","message":"hello"}`,
		},
	}
	for _, tc := range requests {
		req := httptest.NewRequest(tc.method, tc.path,
			strings.NewReader(tc.body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		webServer.Handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("%s %s: status = %d, want 500", tc.method, tc.path, rec.Code)
		}
		body := rec.Body.String()
		if strings.Contains(body, "secret") {
			t.Fatalf("%s %s leaked detail: %q", tc.method, tc.path, body)
		}
		if strings.TrimSpace(body) != "internal server error" {
			t.Fatalf("%s %s body = %q", tc.method, tc.path, body)
		}
	}
}

func TestWebAPIPeers(t *testing.T) {
	webServer, messageStore, _ := newTestServer(t)
	defer messageStore.Close()

	req := httptest.NewRequest(http.MethodGet, "/api/v1/peers", nil)
	rec := httptest.NewRecorder()
	webServer.Handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("api peers status: got %d, want 200", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "[]") {
		t.Fatalf("expected empty JSON array, got %q", rec.Body.String())
	}
}

func TestWebAPILogs(t *testing.T) {
	webServer, messageStore, logs := newTestServer(t)
	defer messageStore.Close()

	if _, err := logs.Write([]byte(`{"level":"INFO","msg":"hello"}`)); err != nil {
		t.Fatalf("write log record: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/v1/logs", nil)
	rec := httptest.NewRecorder()
	webServer.Handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("api logs status: got %d, want 200", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `"msg":"hello"`) {
		t.Fatalf("api logs body missing record: %q", rec.Body.String())
	}
}

func TestWebAPILogsMethodRejected(t *testing.T) {
	webServer, messageStore, _ := newTestServer(t)
	defer messageStore.Close()

	req := httptest.NewRequest(http.MethodPost, "/api/v1/logs", nil)
	rec := httptest.NewRecorder()
	webServer.Handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("logs method status: got %d, want 405", rec.Code)
	}
}

func TestWebAPIMessageTooLarge(t *testing.T) {
	webServer, messageStore, _ := newTestServer(t)
	defer messageStore.Close()

	body := `{"address":"127.0.0.1:1","message":"` +
		strings.Repeat("a", envelope.BinaryMaxPayload+1) + `"}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/message",
		strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	webServer.Handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want %d", rec.Code,
			http.StatusRequestEntityTooLarge)
	}
}

func TestWebAPIMessageMethodRejected(t *testing.T) {
	webServer, messageStore, _ := newTestServer(t)
	defer messageStore.Close()

	// GET on POST-only endpoint must be rejected
	req := httptest.NewRequest(http.MethodGet, "/api/v1/message", nil)
	rec := httptest.NewRecorder()
	webServer.Handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("message method status: got %d, want 405", rec.Code)
	}
}

func recordLimboRow(t *testing.T, messageStore *store.Store, senderID, text string, seq uint64, limbo bool) {
	t.Helper()
	env := envelope.New(envelope.MSG)
	env.Seq = seq
	env.Payload = []byte(text)
	raw, err := env.MarshalBinary()
	if err != nil {
		t.Fatalf("marshal row envelope: %v", err)
	}
	_, _, err = messageStore.RecordIncoming(store.IncomingMessage{
		SenderID: senderID, Sender: "alice", Recipient: "bob", Message: text,
		Checksum: "sum-" + senderID + "-" + text, RawEnvelope: raw, Limbo: limbo,
	})
	if err != nil {
		t.Fatalf("record incoming %q: %v", text, err)
	}
}

func TestWebAPILimboMessagesByContact(t *testing.T) {
	webServer, messageStore, _ := newTestServer(t)
	defer messageStore.Close()

	const senderID = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	recordLimboRow(t, messageStore, senderID, "second", 2, true)
	recordLimboRow(t, messageStore, senderID, "first", 1, true)
	recordLimboRow(t, messageStore, senderID, "visible", 3, false)
	recordLimboRow(t, messageStore, "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", "stranger", 1, true)

	req := httptest.NewRequest(http.MethodGet,
		"/api/v1/contact/"+senderID+"/limbo-messages", nil)
	rec := httptest.NewRecorder()
	webServer.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("limbo-messages status: got %d, want 200 (%s)", rec.Code, rec.Body.String())
	}
	var messages []store.Message
	if err := json.Unmarshal(rec.Body.Bytes(), &messages); err != nil {
		t.Fatalf("limbo-messages body: %v", err)
	}
	if len(messages) != 2 || messages[0].Message != "first" || messages[1].Message != "second" {
		t.Fatalf("limbo messages = %+v, want first then second by seq", messages)
	}
	for _, message := range messages {
		if message.Status != store.StatusQuarantined {
			t.Fatalf("limbo messages = %+v, want quarantined rows only", messages)
		}
	}

	req = httptest.NewRequest(http.MethodGet,
		"/api/v1/contact/cccccccccccccccccccccccccccccccc/limbo-messages", nil)
	rec = httptest.NewRecorder()
	webServer.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("unknown limbo-messages status: got %d, want 200", rec.Code)
	}
	if strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Fatalf("unknown limbo-messages body = %q, want []", rec.Body.String())
	}
}

type queuedOfflineSender struct{ recordingSender }

func (queuedOfflineSender) SendMsg(string, string) error {
	return fmt.Errorf("offline: %w", messaging.ErrRecordedOffline)
}

type peerNotFoundSender struct{ recordingSender }

func (peerNotFoundSender) SendMsg(string, string) error {
	return mesh.ErrPeerNotFound
}

func newMessageServers(t *testing.T) (*http.Server, *http.Server, *store.Store) {
	t.Helper()
	messageStore, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("failed to open store: %v", err)
	}
	logs := log.NewStore(log.HistorySize)
	broker := web.NewBroker()
	t.Cleanup(broker.Close)
	queued := &queuedOfflineSender{}
	queuedServer := web.New("localhost:8080", queued, queued, nil, messageStore,
		messageStore, fullPeers{}, logs, broker, "test", false, nil)
	notFound := &peerNotFoundSender{}
	notFoundServer := web.New("localhost:8080", notFound, notFound, nil,
		messageStore, messageStore, fullPeers{}, logs, broker, "test", false, nil)
	return queuedServer, notFoundServer, messageStore
}

func TestWebAPISendMessageQueuedOffline(t *testing.T) {
	queuedServer, notFoundServer, messageStore := newMessageServers(t)
	defer messageStore.Close()
	body := `{"address":"00112233445566778899aabbccddeeff","message":"hi"}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/message",
		strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	queuedServer.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("queued send status: got %d, want 200 (%s)",
			rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"status":"queued"`) {
		t.Fatalf("queued send body = %q, want queued status", rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodPost, "/api/v1/message",
		strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	notFoundServer.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("not-found send status: got %d, want 404 (%s)",
			rec.Code, rec.Body.String())
	}
}

func TestWebAPIUnblockContact(t *testing.T) {
	sender := &recordingSender{}
	webServer, messageStore := newOfferRecordingServer(t, sender)
	defer messageStore.Close()
	req := httptest.NewRequest(http.MethodPost,
		"/api/v1/contact/fp-eve/unblock", nil)
	rec := httptest.NewRecorder()
	webServer.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("unblock status: got %d, want 200 (%s)", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"status":"unblocked"`) {
		t.Fatalf("unblock body = %q, want unblocked status", rec.Body.String())
	}
	if len(sender.unblockedIDs) != 1 || sender.unblockedIDs[0] != "fp-eve" {
		t.Fatalf("unblocked ids = %v, want [fp-eve]", sender.unblockedIDs)
	}
}
