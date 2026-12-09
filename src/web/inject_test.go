package web

import (
	"strings"
	"testing"
)

func TestInjectEscapesNodeName(t *testing.T) {
	out := inject([]byte(`<h1>{{NODE_NAME}}</h1>`), `<b>x</b>`)
	if !strings.Contains(string(out), `&lt;b&gt;x&lt;/b&gt;`) {
		t.Fatalf("inject = %q, want escaped name", out)
	}
	if strings.Contains(string(out), `<b>x</b>`) {
		t.Fatalf("inject = %q, want no raw HTML", out)
	}
}
