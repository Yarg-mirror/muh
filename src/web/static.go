package web

import (
	_ "embed"
	"bytes"
	"strconv"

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

// inject fills the {{MAX_MESSAGE_SIZE}} placeholder from the shared constant
// so the client form's byte limit and the server-side limit never drift together,
// and the {{NODE_NAME}} placeholder with the node name.
func inject(raw []byte, name string) []byte {
	out := bytes.ReplaceAll(
		raw,
		[]byte("{{MAX_MESSAGE_SIZE}}"),
		[]byte(strconv.Itoa(server.MaxMessageSize)),
	)
	if name == "" {
		return out
	}
	return bytes.ReplaceAll(out, []byte("{{NODE_NAME}}"), []byte(name))
}
