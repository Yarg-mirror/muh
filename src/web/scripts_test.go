package web_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWebLogsScript(t *testing.T) {
	webServer, messageStore, _ := newTestServer(t)
	defer messageStore.Close()

	req := httptest.NewRequest(http.MethodGet, "/logs.js", nil)
	rec := httptest.NewRecorder()
	webServer.Handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("logs.js status: got %d, want 200", rec.Code)
	}
	if contentType := rec.Header().Get("Content-Type"); !strings.HasPrefix(contentType, "application/javascript") {
		t.Fatalf("logs.js content-type: got %q", contentType)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `t('logs.count'`) ||
		!strings.Contains(body, `getElementById('refresh')`) {
		t.Fatalf("logs.js missing expected logs client code")
	}
}

func TestWebChatScriptHasNoProposeButton(t *testing.T) {
	webServer, messageStore, _ := newTestServer(t)
	defer messageStore.Close()

	req := httptest.NewRequest(http.MethodGet, "/chat.js", nil)
	rec := httptest.NewRecorder()
	webServer.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("chat.js status: got %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	if strings.Contains(body, `contactActionButton('propose'`) {
		t.Fatalf("chat.js still renders a propose button")
	}
	if !strings.Contains(body, "chat.contact_candidate_hint") {
		t.Fatalf("chat.js candidate hint missing")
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
	req = httptest.NewRequest(http.MethodGet, "/chat.js", nil)
	rec = httptest.NewRecorder()
	webServer.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("chat.js status: got %d, want 200", rec.Code)
	}
	body += rec.Body.String()
	if !strings.Contains(body, "new EventSource('/api/v1/events')") ||
		!strings.Contains(body, "message: function (message)") ||
		!strings.Contains(body, "message_ack: function (ack)") ||
		!strings.Contains(body, "peer: function (peer)") ||
		!strings.Contains(body, "peers: function (peers)") {
		t.Fatalf("uchat.js missing SSE client code")
	}
	if strings.Contains(body, "setInterval(refreshMessages") ||
		strings.Contains(body, "setInterval(refreshPeers") {
		t.Fatalf("uchat.js still polls messages or peers")
	}
}

func TestWebChatScriptFiltersHeadlessAndSelectedPeer(t *testing.T) {
	webServer, messageStore, _ := newTestServer(t)
	defer messageStore.Close()

	req := httptest.NewRequest(http.MethodGet, "/chat.js", nil)
	rec := httptest.NewRecorder()
	webServer.Handler.ServeHTTP(rec, req)

	body := rec.Body.String()
	for _, want := range []string{
		"peer.mode === 'headless'",
		"messageMatchesPeer",
		"selectedPeer(state)",
		"loadMessages(state",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("chat.js missing %q", want)
		}
	}
}

func TestWebChatScriptMarksOutgoingMessages(t *testing.T) {
	webServer, messageStore, _ := newTestServer(t)
	defer messageStore.Close()

	req := httptest.NewRequest(http.MethodGet, "/chat.js", nil)
	rec := httptest.NewRecorder()
	webServer.Handler.ServeHTTP(rec, req)

	body := rec.Body.String()
	for _, want := range []string{
		"node-name-value",
		"'msg outgoing'",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("chat.js missing %q", want)
		}
	}
}

func TestWebChatScriptShowsRecipientInAllView(t *testing.T) {
	webServer, messageStore, _ := newTestServer(t)
	defer messageStore.Close()

	req := httptest.NewRequest(http.MethodGet, "/chat.js", nil)
	rec := httptest.NewRecorder()
	webServer.Handler.ServeHTTP(rec, req)

	body := rec.Body.String()
	for _, want := range []string{
		"const allView = !selectedContact(state)",
		"message.sender + ' → ' + message.recipient",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("chat.js missing %q", want)
		}
	}
}

func TestWebChatScriptShowsRetryStates(t *testing.T) {
	webServer, messageStore, _ := newTestServer(t)
	defer messageStore.Close()

	req := httptest.NewRequest(http.MethodGet, "/uchat.js", nil)
	rec := httptest.NewRecorder()
	webServer.Handler.ServeHTTP(rec, req)

	body := rec.Body.String()
	req = httptest.NewRequest(http.MethodGet, "/chat.js", nil)
	rec = httptest.NewRecorder()
	webServer.Handler.ServeHTTP(rec, req)
	body += rec.Body.String()
	for _, want := range []string{
		"function deliveryState",
		"'retrying'",
		"'failed'",
		"message_failed: function (failed)",
		"markMessageFailed",
		"if (message.status === 'delivered') return",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("uchat.js missing %q", want)
		}
	}
}

func TestWebChatScriptFormatsSentAndReceivedTimes(t *testing.T) {
	webServer, messageStore, _ := newTestServer(t)
	defer messageStore.Close()

	req := httptest.NewRequest(http.MethodGet, "/chat.js", nil)
	rec := httptest.NewRecorder()
	webServer.Handler.ServeHTTP(rec, req)

	body := rec.Body.String()
	for _, want := range []string{
		"function formatTimestamp",
		"Intl.DateTimeFormat",
		"hourCycle: 'h23'",
		"message.received_at",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("chat.js missing %q", want)
		}
	}
}

func TestWebPeersScriptShowsStreamStatus(t *testing.T) {
	webServer, messageStore, _ := newTestServer(t)
	defer messageStore.Close()

	req := httptest.NewRequest(http.MethodGet, "/peers.js", nil)
	rec := httptest.NewRecorder()
	webServer.Handler.ServeHTTP(rec, req)

	body := rec.Body.String()
	for _, want := range []string{
		"peers.live", "peers.stream_lost", "peers.load_failed",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("peers.js missing %q", want)
		}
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
	req = httptest.NewRequest(http.MethodGet, "/logs.js", nil)
	rec = httptest.NewRecorder()
	webServer.Handler.ServeHTTP(rec, req)
	body += rec.Body.String()
	if !strings.Contains(body, "new EventSource('/api/v1/events')") ||
		!strings.Contains(body, "log: function (entry)") {
		t.Fatalf("uchat.js missing logs SSE client code")
	}
}
