package web_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kane/uchat/src/envelope"
	"github.com/kane/uchat/src/log"
	"github.com/kane/uchat/src/server"
	"github.com/kane/uchat/src/store"
	"github.com/kane/uchat/src/web"
)

func newTestServer(t *testing.T) (*http.Server, *store.Store, *log.Store) {
	t.Helper()
	return newTestServerMode(t, false)
}

func newTestServerMode(t *testing.T, apiOnly bool) (*http.Server, *store.Store, *log.Store) {
	t.Helper()

	dbPath := filepath.Join(t.TempDir(), "test.db")
	messageStore, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("failed to open store: %v", err)
	}

	srv, err := server.New(0, messageStore, "test", server.ModeNode)
	if err != nil {
		messageStore.Close()
		t.Fatalf("failed to create server: %v", err)
	}
	t.Cleanup(func() { srv.Close() })

	logs := log.NewStore(log.HistorySize)
	broker := web.NewBroker()
	t.Cleanup(broker.Close)
	webServer := web.New("localhost:8080", srv, messageStore, srv, logs, broker, "test", apiOnly)
	return webServer, messageStore, logs
}

func TestWebNew(t *testing.T) {
	webServer, messageStore, _ := newTestServer(t)
	defer messageStore.Close()

	if webServer == nil {
		t.Fatal("expected non-nil web server")
	}
	if webServer.Handler == nil {
		t.Fatal("expected non-nil handler")
	}
}

func TestWebHomepage(t *testing.T) {
	webServer, messageStore, _ := newTestServer(t)
	defer messageStore.Close()

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	webServer.Handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("homepage status: got %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "Decentralized peer-to-peer chat") {
		t.Fatalf("homepage body missing tagline")
	}
	if !strings.Contains(body, `data-i18n="chat.send"`) ||
		!strings.Contains(body, `data-i18n-placeholder="chat.placeholder"`) ||
		!strings.Contains(body, `id="peer-form"`) ||
		!strings.Contains(body, `data-i18n="chat.add_peer_title"`) {
		t.Fatalf("homepage missing i18n annotations or peer form")
	}
	if strings.Index(body, `src="/i18n.js"`) > strings.Index(body, `src="/uchat.js"`) {
		t.Fatalf("i18n script must load before uchat.js")
	}
}

func TestWebUnknownPath(t *testing.T) {
	webServer, messageStore, _ := newTestServer(t)
	defer messageStore.Close()

	req := httptest.NewRequest(http.MethodGet, "/nonexistent", nil)
	rec := httptest.NewRecorder()
	webServer.Handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown path status: got %d, want 404", rec.Code)
	}
}

func TestWebSecurityHeaders(t *testing.T) {
	webServer, messageStore, _ := newTestServer(t)
	defer messageStore.Close()

	for _, path := range []string{"/", "/logs.html", "/docs.html", "/api/v1/logs"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		webServer.Handler.ServeHTTP(rec, req)
		headers := rec.Header()

		csp := headers.Get("Content-Security-Policy")
		if !strings.Contains(csp, "script-src 'self'") ||
			strings.Contains(csp, "unsafe-inline") {
			t.Fatalf("%s: unsafe CSP %q", path, csp)
		}
		if got := headers.Get("X-Content-Type-Options"); got != "nosniff" {
			t.Fatalf("%s: X-Content-Type-Options = %q", path, got)
		}
		if got := headers.Get("X-Frame-Options"); got != "DENY" {
			t.Fatalf("%s: X-Frame-Options = %q", path, got)
		}
		if got := headers.Get("Referrer-Policy"); got != "no-referrer" {
			t.Fatalf("%s: Referrer-Policy = %q", path, got)
		}
	}
}

func TestWebAPIOnly(t *testing.T) {
	webServer, messageStore, _ := newTestServerMode(t, true)
	defer messageStore.Close()

	for _, path := range []string{
		"/", "/uchat.js", "/i18n.js", "/logs.js",
		"/logs.html", "/docs.html", "/uchat.css", "/peers.html",
		"/api", "/api/v1/unknown",
	} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		webServer.Handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("%s: got %d, want 404", path, rec.Code)
		}
	}

	for _, path := range []string{
		"/api/v1/messages", "/api/v1/peers", "/api/v1/logs",
	} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		webServer.Handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: got %d, want 200", path, rec.Code)
		}
	}
}

func TestWebDocsPage(t *testing.T) {
	webServer, messageStore, _ := newTestServer(t)
	defer messageStore.Close()

	req := httptest.NewRequest(http.MethodGet, "/docs.html", nil)
	rec := httptest.NewRecorder()
	webServer.Handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("docs status: got %d, want 200", rec.Code)
	}
	if contentType := rec.Header().Get("Content-Type"); !strings.HasPrefix(contentType, "text/html") {
		t.Fatalf("docs content-type: got %q", contentType)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`/api/v1/messages`, `/api/v1/peers`, `/api/v1/logs`,
		`/api/v1/events`, `text/event-stream`, `/uchat.css`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("docs page missing %q", want)
		}
	}
	if strings.Contains(body, "<script") || strings.Contains(body, " style=") {
		t.Fatalf("docs page must stay static and CSP-safe")
	}
}

func TestWebSharedCSS(t *testing.T) {
	webServer, messageStore, _ := newTestServer(t)
	defer messageStore.Close()

	req := httptest.NewRequest(http.MethodGet, "/uchat.css", nil)
	rec := httptest.NewRecorder()
	webServer.Handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("uchat.css status: got %d, want 200", rec.Code)
	}
	if contentType := rec.Header().Get("Content-Type"); !strings.HasPrefix(contentType, "text/css") {
		t.Fatalf("uchat.css content-type: got %q", contentType)
	}
}

func TestWebNoWildcardCORS(t *testing.T) {
	webServer, messageStore, _ := newTestServer(t)
	defer messageStore.Close()

	requests := []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/"},
		{http.MethodGet, "/api/v1/messages"},
		{http.MethodOptions, "/api/v1/message"},
	}
	for _, tc := range requests {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		rec := httptest.NewRecorder()
		webServer.Handler.ServeHTTP(rec, req)
		if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "" {
			t.Fatalf("%s %s: unexpected CORS header %q", tc.method, tc.path, got)
		}
	}
}

func TestWebAPIRequiresJSON(t *testing.T) {
	webServer, messageStore, _ := newTestServer(t)
	defer messageStore.Close()

	for _, path := range []string{"/api/v1/peer", "/api/v1/message"} {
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

func TestWebLogsScript(t *testing.T) {
	webServer, messageStore, _ := newTestServer(t)
	defer messageStore.Close()

	req := httptest.NewRequest(http.MethodGet, "/uchat.js", nil)
	rec := httptest.NewRecorder()
	webServer.Handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("uchat.js status: got %d, want 200", rec.Code)
	}
	if contentType := rec.Header().Get("Content-Type"); !strings.HasPrefix(contentType, "application/javascript") {
		t.Fatalf("uchat.js content-type: got %q", contentType)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `t('logs.count'`) ||
		!strings.Contains(body, `getElementById('refresh')`) {
		t.Fatalf("uchat.js missing expected logs client code")
	}
}

func TestWebI18nScript(t *testing.T) {
	webServer, messageStore, _ := newTestServer(t)
	defer messageStore.Close()

	req := httptest.NewRequest(http.MethodGet, "/i18n.js", nil)
	rec := httptest.NewRecorder()
	webServer.Handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("i18n status: got %d, want 200", rec.Code)
	}
	if contentType := rec.Header().Get("Content-Type"); !strings.HasPrefix(contentType, "application/javascript") {
		t.Fatalf("i18n content-type: got %q", contentType)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `"chat.send"`) ||
		!strings.Contains(body, `"logs.paused"`) {
		t.Fatalf("i18n script missing translations")
	}
}

func TestWebLogsPage(t *testing.T) {
	webServer, messageStore, _ := newTestServer(t)
	defer messageStore.Close()

	req := httptest.NewRequest(http.MethodGet, "/logs.html", nil)
	rec := httptest.NewRecorder()
	webServer.Handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("logs page status: got %d, want 200", rec.Code)
	}
	if contentType := rec.Header().Get("Content-Type"); !strings.HasPrefix(contentType, "text/html") {
		t.Fatalf("logs page content-type: got %q", contentType)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `id="refresh"`) {
		t.Fatalf("logs page missing refresh selector")
	}
	for _, option := range []string{
		`value="1"`, `value="5" selected`, `value="10"`,
		`value="25"`, `value="60"`, `value="0"`,
		`data-i18n="logs.paused"`, `>Paused</option>`,
	} {
		if !strings.Contains(body, option) {
			t.Fatalf("logs page missing refresh option %q", option)
		}
	}
	i18nIndex := strings.Index(body, `src="/i18n.js"`)
	logsIndex := strings.Index(body, `src="/uchat.js"`)
	if i18nIndex < 0 || logsIndex < 0 || i18nIndex > logsIndex {
		t.Fatalf("logs page scripts missing or out of order")
	}
	if strings.Contains(body, "<script>") {
		t.Fatalf("logs page contains an inline script blocked by CSP")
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

type fullPeers struct{}

func (fullPeers) PeerInfos() []server.PeerInfo { return nil }
func (fullPeers) Connect(string) error         { return server.ErrPeerLimitReached }

func TestWebAPIPeerLimit(t *testing.T) {
	messageStore, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer messageStore.Close()
	logs := log.NewStore(log.HistorySize)
	broker := web.NewBroker()
	defer broker.Close()
	webServer := web.New("", nil, messageStore, fullPeers{}, logs, broker, "test", false)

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

func TestWebChatScriptUsesEventStream(t *testing.T) {
	webServer, messageStore, _ := newTestServer(t)
	defer messageStore.Close()

	req := httptest.NewRequest(http.MethodGet, "/uchat.js", nil)
	rec := httptest.NewRecorder()
	webServer.Handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("uchat.js status: got %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "new EventSource('/api/v1/events')") ||
		!strings.Contains(body, "addEventListener('message'") ||
		!strings.Contains(body, "addEventListener('message_ack'") ||
		!strings.Contains(body, "addEventListener('peer'") ||
		!strings.Contains(body, "addEventListener('peers'") {
		t.Fatalf("uchat.js missing SSE client code")
	}
	if strings.Contains(body, "setInterval(refreshMessages") ||
		strings.Contains(body, "setInterval(refreshPeers") {
		t.Fatalf("uchat.js still polls messages or peers")
	}
}

func TestWebLogsScriptUsesEventStream(t *testing.T) {
	webServer, messageStore, _ := newTestServer(t)
	defer messageStore.Close()

	req := httptest.NewRequest(http.MethodGet, "/uchat.js", nil)
	rec := httptest.NewRecorder()
	webServer.Handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("uchat.js status: got %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "new EventSource('/api/v1/events')") ||
		!strings.Contains(body, "addEventListener('log'") {
		t.Fatalf("uchat.js missing logs SSE client code")
	}
}
