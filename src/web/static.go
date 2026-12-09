package web

import (
	"bytes"
	_ "embed"
	"html"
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
