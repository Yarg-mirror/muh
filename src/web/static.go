package web

import (
	"bytes"
	"crypto/ed25519"
	_ "embed"
	"html"
	"net/http"
	"strconv"
	"time"

	"github.com/Yarg-mirror/muh/src/envelope"
	"github.com/Yarg-mirror/muh/src/mesh"

	"github.com/Yarg-mirror/muh/src/log"
)

//go:embed static/index.html
var indexHTMLRaw []byte

//go:embed static/uchat.css
var uchatCSS []byte

//go:embed static/uchat.js
var uchatJSRaw []byte

//go:embed static/chat.js
var chatJSRaw []byte

//go:embed static/logs.js
var logsJS []byte

//go:embed static/peers.js
var peersJS []byte

//go:embed static/i18n.js
var i18nJS []byte

//go:embed static/logs.html
var logsHTML []byte

//go:embed static/docs.html
var docsHTMLRaw []byte

//go:embed static/peers.html
var peersHTMLRaw []byte

//go:embed static/contacts.html
var contactsHTMLRaw []byte

//go:embed static/contacts.js
var contactsJS []byte

//go:embed static/unlock.html
var unlockHTMLRaw []byte

//go:embed static/unlock.js
var unlockJS []byte

// placeholderReplacements maps inject placeholders to the shared Go
// constants (single source for numbers also shown in docs.html).
func placeholderReplacements() [][2]string {
	return [][2]string{
		{"{{MAX_MESSAGE_SIZE}}", strconv.Itoa(mesh.MaxMessageSize)},
		{"{{BINARY_HEADER_SIZE}}", strconv.Itoa(envelope.BinaryHeaderSize)},
		{"{{BINARY_MAX_PAYLOAD}}", strconv.Itoa(envelope.BinaryMaxPayload)},
		{"{{BINARY_MAX_SIGNED_PAYLOAD}}", strconv.Itoa(envelope.BinaryMaxSize - envelope.BinaryHeaderSize - ed25519.SignatureSize)},
		{"{{MAX_NAME_SIZE}}", strconv.Itoa(envelope.MaxNameSize)},
		{"{{MAX_PEERS}}", strconv.Itoa(mesh.MaxPeers)},
		{"{{MAX_MESSAGES_LIMIT}}", strconv.Itoa(maxMessagesLimit)},
		{"{{DEFAULT_MESSAGES_LIMIT}}", strconv.Itoa(defaultMessagesLimit)},
		{"{{LOG_HISTORY_SIZE}}", strconv.Itoa(log.HistorySize)},
		{"{{MAX_EVENT_CLIENTS}}", strconv.Itoa(maxEventClients)},
		{"{{EVENT_HEARTBEAT_S}}", strconv.Itoa(int(eventHeartbeat / time.Second))},
		{"{{MAX_BODY_MIB}}", strconv.Itoa(maxBodySize / bytesPerMiB)},
		{"{{REPLAY_BUFFER_SIZE}}", strconv.Itoa(replayBufferSize)},
	}
}

// inject fills {{...}} placeholders from the shared Go constants (single
// source for numbers also shown in docs.html), and {{NODE_NAME}} last.
func inject(raw []byte, name string) []byte {
	out := raw
	for _, replacement := range placeholderReplacements() {
		out = bytes.ReplaceAll(out, []byte(replacement[0]), []byte(replacement[1]))
	}
	if name == "" {
		return out
	}
	return bytes.ReplaceAll(out, []byte("{{NODE_NAME}}"), []byte(html.EscapeString(name)))
}

// staticFiles holds assets precomputed at registration: the node name and
// the JS constants are baked in once, not on every request.
type staticFiles struct {
	indexHTML []byte
	docsHTML  []byte
	js        []byte
	chatJS    []byte
}

func registerStaticRoutes(mux *http.ServeMux, name string) {
	files := staticFiles{
		indexHTML: inject(indexHTMLRaw, name),
		docsHTML:  inject(docsHTMLRaw, ""),
		js:        inject(uchatJSRaw, ""),
		chatJS:    inject(chatJSRaw, ""),
	}
	for path, handler := range files.routeTable() {
		mux.HandleFunc(path, handler)
	}
}

// routeTable maps each static path to its handler.
func (f staticFiles) routeTable() map[string]http.HandlerFunc {
	return map[string]http.HandlerFunc{
		"/":              f.serveIndex,
		"/uchat.css":     serveCSS,
		"/uchat.js":      f.serveJS,
		"/chat.js":       f.serveChatJS,
		"/logs.js":       serveLogsJS,
		"/peers.js":      servePeersJS,
		"/i18n.js":       serveI18n,
		"/logs.html":     serveLogs,
		"/docs.html":     f.serveDocs,
		"/peers.html":    servePeers,
		"/contacts.html": serveContacts,
		"/contacts.js":   serveContactsJS,
		"/unlock.html":   serveUnlock,
		"/unlock.js":     serveUnlockJS,
	}
}

// serveBytes serves embedded assets uncached (no-cache): tests always see
// current assets. See the CACHE_ASSETS_PRODUCTION proposition
// (notes/propositions/) on restoring real caching.
func serveBytes(w http.ResponseWriter, contentType string, body []byte) {
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(body)
}

func (files staticFiles) serveIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	serveBytes(w, "text/html; charset=utf-8", files.indexHTML)
}

func serveCSS(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/css; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(uchatCSS)
}

func (files staticFiles) serveJS(w http.ResponseWriter, _ *http.Request) {
	serveBytes(w, "application/javascript; charset=utf-8", files.js)
}

func (files staticFiles) serveChatJS(w http.ResponseWriter, _ *http.Request) {
	serveBytes(w, "application/javascript; charset=utf-8", files.chatJS)
}

// logs.js and peers.js have no inject placeholders, raw bytes are final.
func serveLogsJS(w http.ResponseWriter, _ *http.Request) {
	serveBytes(w, "application/javascript; charset=utf-8", logsJS)
}

func servePeersJS(w http.ResponseWriter, _ *http.Request) {
	serveBytes(w, "application/javascript; charset=utf-8", peersJS)
}

func serveI18n(w http.ResponseWriter, _ *http.Request) {
	serveBytes(w, "application/javascript; charset=utf-8", i18nJS)
}

func serveLogs(w http.ResponseWriter, _ *http.Request) {
	serveBytes(w, "text/html; charset=utf-8", logsHTML)
}

func (files staticFiles) serveDocs(w http.ResponseWriter, _ *http.Request) {
	serveBytes(w, "text/html; charset=utf-8", files.docsHTML)
}

func servePeers(w http.ResponseWriter, _ *http.Request) {
	// peers.html has no inject placeholders, so the raw bytes are final.
	serveBytes(w, "text/html; charset=utf-8", peersHTMLRaw)
}

func serveContactsJS(w http.ResponseWriter, _ *http.Request) {
	serveBytes(w, "application/javascript; charset=utf-8", contactsJS)
}

func serveContacts(w http.ResponseWriter, _ *http.Request) {
	// contacts.html has no inject placeholders, so the raw bytes are final.
	serveBytes(w, "text/html; charset=utf-8", contactsHTMLRaw)
}

func serveUnlock(w http.ResponseWriter, _ *http.Request) {
	serveBytes(w, "text/html; charset=utf-8", unlockHTMLRaw)
}

func serveUnlockJS(w http.ResponseWriter, _ *http.Request) {
	serveBytes(w, "application/javascript; charset=utf-8", unlockJS)
}
