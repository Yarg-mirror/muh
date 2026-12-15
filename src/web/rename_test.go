package web_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Yarg-mirror/muh/src/store"
)

func postJSONRequest(t *testing.T, server *http.Server, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	server.Handler.ServeHTTP(rec, req)
	return rec
}

func TestRenameNodeAPI(t *testing.T) {
	server, _, _ := newTestServer(t)
	rec := postJSONRequest(t, server, "/api/v1/name", `{"name":"nouveau"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("rename: status = %d, want 200 (body %s)", rec.Code, rec.Body)
	}
	if !strings.Contains(rec.Body.String(), `"name":"nouveau"`) {
		t.Fatalf("rename: body = %s, want new name echoed", rec.Body)
	}
	for label, body := range map[string]string{
		"empty":    `{"name":""}`,
		"overlong": `{"name":"0123456789abcdefg"}`,
	} {
		rec := postJSONRequest(t, server, "/api/v1/name", body)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("rename %s: status = %d, want 400", label, rec.Code)
		}
	}
}

func TestSetContactNicknameAPI(t *testing.T) {
	server, messageStore, _ := newTestServer(t)
	contactID := strings.Repeat("ab", 16)
	if _, err := messageStore.UpsertContact(store.Contact{
		ID: contactID, Name: "bob", State: store.ContactStateAccepted,
	}); err != nil {
		t.Fatalf("seed contact: %v", err)
	}
	path := "/api/v1/contact/" + contactID + "/nickname"
	rec := postJSONRequest(t, server, path, `{"nickname":"bobby"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("set nickname: status = %d, want 200 (body %s)", rec.Code, rec.Body)
	}
	contact, found, err := messageStore.GetContact(contactID)
	if err != nil || !found {
		t.Fatalf("reload contact: found=%v err=%v", found, err)
	}
	if contact.Nickname != "bobby" {
		t.Fatalf("nickname = %q, want bobby", contact.Nickname)
	}
	rec = postJSONRequest(t, server, path, `{"nickname":""}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("clear nickname: status = %d, want 200", rec.Code)
	}
	contact, _, _ = messageStore.GetContact(contactID)
	if contact.Nickname != "" {
		t.Fatalf("nickname after clear = %q, want empty", contact.Nickname)
	}
	unknownPath := "/api/v1/contact/" + strings.Repeat("cd", 16) + "/nickname"
	rec = postJSONRequest(t, server, unknownPath, `{"nickname":"x"}`)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown contact nickname: status = %d, want 404", rec.Code)
	}
	rec = postJSONRequest(t, server, path,
		`{"nickname":"`+strings.Repeat("a", 33)+`"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("overlong nickname: status = %d, want 400", rec.Code)
	}
}
