package web_test

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kane/uchat/src/log"
	"github.com/kane/uchat/src/server"
	"github.com/kane/uchat/src/store"
	"github.com/kane/uchat/src/web"
)

func newTestServer(t *testing.T) (*http.Server, *store.Store, *log.Store) {
	t.Helper()

	dbPath := filepath.Join(t.TempDir(), "test.db")
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("failed to open store: %v", err)
	}

	srv, err := server.New(0, st, "test")
	if err != nil {
		st.Close()
		t.Fatalf("failed to create server: %v", err)
	}
	t.Cleanup(func() { srv.Close() })

	logs := log.NewStore(log.HistorySize)
	webServer := web.New("localhost:8080", srv, st, srv, logs, "test")
	return webServer, st, logs
}

func TestWebNew(t *testing.T) {
	webServer, st, _ := newTestServer(t)
	defer st.Close()

	if webServer == nil {
		t.Fatal("expected non-nil web server")
	}
	if webServer.Handler == nil {
		t.Fatal("expected non-nil handler")
	}
}

func TestWebHomepage(t *testing.T) {
	webServer, st, _ := newTestServer(t)
	defer st.Close()

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	webServer.Handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("homepage status: got %d, want 200", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "Decentralized peer-to-peer chat") {
		t.Fatalf("homepage body missing tagline")
	}
}

func TestWebUnknownPath(t *testing.T) {
	webServer, st, _ := newTestServer(t)
	defer st.Close()

	req := httptest.NewRequest(http.MethodGet, "/nonexistent", nil)
	rec := httptest.NewRecorder()
	webServer.Handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown path status: got %d, want 404", rec.Code)
	}
}

func TestWebAPIMessages(t *testing.T) {
	webServer, st, _ := newTestServer(t)
	defer st.Close()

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

func TestWebAPIPeers(t *testing.T) {
	webServer, st, _ := newTestServer(t)
	defer st.Close()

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
	webServer, st, logs := newTestServer(t)
	defer st.Close()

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
	webServer, st, _ := newTestServer(t)
	defer st.Close()

	req := httptest.NewRequest(http.MethodPost, "/api/v1/logs", nil)
	rec := httptest.NewRecorder()
	webServer.Handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("logs method status: got %d, want 405", rec.Code)
	}
}

func TestWebAPIMessageMethodRejected(t *testing.T) {
	webServer, st, _ := newTestServer(t)
	defer st.Close()

	// GET on POST-only endpoint must be rejected
	req := httptest.NewRequest(http.MethodGet, "/api/v1/message", nil)
	rec := httptest.NewRecorder()
	webServer.Handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("message method status: got %d, want 405", rec.Code)
	}
}
