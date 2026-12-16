package web_test

import (
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Yarg-mirror/muh/src/web"
)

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
	for _, want := range []string{
		`class="chat-app"`,
		`id="peer-list"`,
		`id="peer-form"`,
		`id="contact-form"`,
		`id="contact-pubkey"`,
		`id="contact-pubkey-file"`,
		`class="upload-button"`,
		`id="chat-title"`,
		`id="node-name-value"`,
		`data-i18n="chat.all_messages"`,
		`id="send-form"`,
		`id="message"`,
		`data-i18n="chat.send"`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("homepage missing %q", want)
		}
	}
	if strings.Index(body, `id="peer-form"`) > strings.Index(body, `id="peer-list"`) {
		t.Fatalf("add-peer form must precede the peer list")
	}
	contactIndex := strings.Index(body, `id="contact-form"`)
	if strings.Index(body, `id="peer-form"`) > contactIndex {
		t.Fatalf("contact form must follow the add-peer form")
	}
	if contactIndex > strings.Index(body, `id="peer-list"`) {
		t.Fatalf("contact form must precede the peer list")
	}
	if strings.Index(body, `src="/i18n.js"`) > strings.Index(body, `src="/uchat.js"`) {
		t.Fatalf("i18n script must load before uchat.js")
	}
}

func TestStartFailsOnBusyAddress(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer listener.Close()
	broker := web.NewBroker()
	defer broker.Close()

	webServer, err := web.Start(listener.Addr().String(), nil, nil, nil, nil, nil, nil, nil,
		broker, "test", false, nil)
	if err == nil {
		if webServer != nil {
			webServer.Close()
		}
		t.Fatal("Start accepted an already bound address")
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
		"/", "/uchat.js", "/chat.js", "/peers.js", "/i18n.js", "/logs.js",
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

func TestWebI18nTranslatesAllMessages(t *testing.T) {
	webServer, messageStore, _ := newTestServer(t)
	defer messageStore.Close()
	req := httptest.NewRequest(http.MethodGet, "/i18n.js", nil)
	rec := httptest.NewRecorder()
	webServer.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("i18n.js status: got %d, want 200", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `"chat.all_messages": "Tous les messages"`) {
		t.Fatal("i18n.js missing French all-messages translation")
	}
}

func TestWebI18nUnlockKeys(t *testing.T) {
	webServer, messageStore, _ := newTestServer(t)
	defer messageStore.Close()
	req := httptest.NewRequest(http.MethodGet, "/i18n.js", nil)
	rec := httptest.NewRecorder()
	webServer.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("i18n.js status: got %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, key := range []string{
		`"chat.unlock_title"`, `"chat.unlock_create_title"`,
		`"chat.unlock_passphrase"`, `"chat.unlock_button"`,
		`"chat.unlock_failed"`, `"chat.unlock_no_passphrase"`,
	} {
		if !strings.Contains(body, key) {
			t.Fatalf("i18n.js missing unlock key %s", key)
		}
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
	if cache := rec.Header().Get("Cache-Control"); cache != "no-cache" {
		t.Fatalf("uchat.css Cache-Control = %q, want no-cache", cache)
	}
	body := rec.Body.String()
	if !strings.Contains(body, ".chat-feed .msg.outgoing") {
		t.Fatal("uchat.css missing outgoing message alignment")
	}
	for _, want := range []string{
		"background: var(--ok)",
		"background: var(--warn)",
		"background: var(--error)",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("uchat.css missing delivery dot color %q", want)
		}
	}
	if !strings.Contains(body, ".peer-item.all") ||
		!strings.Contains(body, "text-align: center") {
		t.Fatal("uchat.css missing centered all-messages item")
	}
	if !strings.Contains(body, ".upload-button") {
		t.Fatal("uchat.css missing upload button style")
	}
	if !strings.Contains(body, "border-radius: 4px") {
		t.Fatal("uchat.css missing rectangular button radius")
	}
	if !strings.Contains(body, ".peer-dot.offline") {
		t.Fatal("uchat.css missing offline presence dot")
	}
	if !strings.Contains(body, ".peer-fingerprint") {
		t.Fatal("uchat.css missing fingerprint line style")
	}
	if !strings.Contains(body, ".docs td code") {
		t.Fatal("uchat.css missing wrapping code in docs tables")
	}
	if !strings.Contains(body, ".docs td { overflow-wrap: anywhere; }") {
		t.Fatal("uchat.css missing anywhere wrap in docs table cells")
	}
	if !strings.Contains(body, ".docs th { overflow-wrap: anywhere; }") {
		t.Fatal("uchat.css missing anywhere wrap in docs table headers")
	}
}

func TestWebPeersPageStatus(t *testing.T) {
	webServer, messageStore, _ := newTestServer(t)
	defer messageStore.Close()

	req := httptest.NewRequest(http.MethodGet, "/peers.html", nil)
	rec := httptest.NewRecorder()
	webServer.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("peers page status: got %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `id="status"`) ||
		!strings.Contains(body, `role="status"`) {
		t.Fatalf("peers page missing status element")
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

func TestWebPagesServeFaviconLink(t *testing.T) {
	webServer, messageStore, _ := newTestServer(t)
	defer messageStore.Close()
	for _, path := range []string{"/", "/logs.html", "/peers.html", "/docs.html"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		webServer.Handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s status=%d, want 200", path, rec.Code)
		}
		if !strings.Contains(rec.Body.String(), `rel="icon" href="data:image/svg+xml,`) {
			t.Fatalf("%s misses data-URI favicon link (browsers would 404 /favicon.ico)", path)
		}
	}
}

func TestWebStaticAssetsServedNoCache(t *testing.T) {
	webServer, messageStore, _ := newTestServer(t)
	defer messageStore.Close()
	for _, path := range []string{"/", "/uchat.css", "/uchat.js", "/chat.js", "/logs.js", "/peers.js", "/i18n.js", "/logs.html", "/docs.html", "/peers.html"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		webServer.Handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s status=%d, want 200", path, rec.Code)
		}
		if got := rec.Header().Get("Cache-Control"); got != "no-cache" {
			t.Fatalf("%s Cache-Control=%q, want no-cache (testing convenience, see CACHE_ASSETS_PRODUCTION proposition)", path, got)
		}
	}
}
