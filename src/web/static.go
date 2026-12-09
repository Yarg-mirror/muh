package web

import (
	"bytes"
	_ "embed"
	"html"
	"net/http"
	"strconv"

	"github.com/kane/uchat/src/envelope"
	"github.com/kane/uchat/src/server"
)

//go:embed static/index.html
var indexHTMLRaw []byte

//go:embed static/uchat.css
var uchatCSS []byte

//go:embed static/uchat.js
var uchatJSRaw []byte

//go:embed static/i18n.js
var i18nJS []byte

//go:embed static/logs.html
var logsHTML []byte

//go:embed static/docs.html
var docsHTML []byte

//go:embed static/peers.html
var peersHTMLRaw []byte

// inject fills the {{MAX_MESSAGE_SIZE}} and {{BINARY_HEADER_SIZE}}
// placeholders from the shared constants, and {{NODE_NAME}} with the node name.
func inject(raw []byte, name string) []byte {
	out := bytes.ReplaceAll(
		raw,
		[]byte("{{MAX_MESSAGE_SIZE}}"),
		[]byte(strconv.Itoa(server.MaxMessageSize)),
	)
	out = bytes.ReplaceAll(
		out,
		[]byte("{{BINARY_HEADER_SIZE}}"),
		[]byte(strconv.Itoa(envelope.BinaryHeaderSize)),
	)
	if name == "" {
		return out
	}
	return bytes.ReplaceAll(out, []byte("{{NODE_NAME}}"), []byte(html.EscapeString(name)))
}

// staticFiles holds assets precomputed at registration: the node name and
// the JS constants are baked in once, not on every request.
type staticFiles struct {
	indexHTML []byte
	js        []byte
}

// registerStaticRoutes registers static file and UI routes on the given mux.
func registerStaticRoutes(mux *http.ServeMux, name string) {
	files := staticFiles{
		indexHTML: inject(indexHTMLRaw, name),
		js:        inject(uchatJSRaw, ""),
	}
	mux.HandleFunc("/", files.serveIndex)
	mux.HandleFunc("/uchat.css", serveCSS)
	mux.HandleFunc("/uchat.js", files.serveJS)
	mux.HandleFunc("/i18n.js", serveI18n)
	mux.HandleFunc("/logs.html", serveLogs)
	mux.HandleFunc("/docs.html", serveDocs)
	mux.HandleFunc("/peers.html", servePeers)
}

// serveBytes serves embedded assets uncached: no-cache on every static
// response makes testing/debugging always see current assets. See the
// note at the top of notes/UPDATE.md about restoring real caching.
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

func serveI18n(w http.ResponseWriter, _ *http.Request) {
	serveBytes(w, "application/javascript; charset=utf-8", i18nJS)
}

func serveLogs(w http.ResponseWriter, _ *http.Request) {
	serveBytes(w, "text/html; charset=utf-8", logsHTML)
}

func serveDocs(w http.ResponseWriter, _ *http.Request) {
	serveBytes(w, "text/html; charset=utf-8", docsHTML)
}

func servePeers(w http.ResponseWriter, _ *http.Request) {
	// peers.html has no inject placeholders, so the raw bytes are final.
	serveBytes(w, "text/html; charset=utf-8", peersHTMLRaw)
}
