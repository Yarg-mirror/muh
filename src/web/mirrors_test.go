package web

import (
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Yarg-mirror/muh/src/envelope"
	"github.com/Yarg-mirror/muh/src/log"
	"github.com/Yarg-mirror/muh/src/server"
)

// jsNumericConst extracts `const NAME = <int>;` from the raw uchat.js.
// JS literals stay literal (not inject placeholders) so the raw file
// remains valid JS for Node tooling; these tests make the Go constants
// the single source of truth by failing on drift.
func jsNumericConst(t *testing.T, name string) int {
	t.Helper()
	re := regexp.MustCompile(`const ` + name + ` = (\d+);`)
	m := re.FindSubmatch(uchatJSRaw)
	if m == nil {
		t.Fatalf("uchat.js: const %s not found as numeric literal", name)
	}
	value, err := strconv.Atoi(string(m[1]))
	if err != nil {
		t.Fatal(err)
	}
	return value
}

func TestJSConstantsMirrorGoConstants(t *testing.T) {
	cases := map[string]int{
		"PAGE_SIZE":           maxMessagesLimit,
		"STALE_HEARTBEAT_MS":  int(3 * eventHeartbeat / time.Millisecond),
		"RECONNECT_MS":        sseRetryMillis,
		"COALESCE_MS":         int(eventCoalesceDelay / time.Millisecond),
		"MAX_EVENTS":          log.HistorySize,
		"FALLBACK_REFRESH_MS": 60000, // JS-only polling cadence, no Go counterpart
	}
	for name, want := range cases {
		if got := jsNumericConst(t, name); got != want {
			t.Errorf("JS %s = %d, want %d (Go constant is the source of truth)", name, got, want)
		}
	}
}

func TestInjectDocsLeavesNoPlaceholders(t *testing.T) {
	served := string(inject(docsHTMLRaw, ""))
	if strings.Contains(served, "{{") {
		t.Fatalf("docs.html still has placeholders after inject:\n%s", firstPlaceholderContext(served))
	}
	for _, want := range []string{
		strconv.Itoa(envelope.BinaryMaxPayload),
		strconv.Itoa(envelope.BinaryMaxSize),
		strconv.Itoa(envelope.MaxNameSize),
		strconv.Itoa(server.MaxPeers),
		strconv.Itoa(maxMessagesLimit),
		strconv.Itoa(defaultMessagesLimit),
		strconv.Itoa(log.HistorySize),
		strconv.Itoa(maxEventClients),
		strconv.Itoa(int(eventHeartbeat / time.Second)),
		strconv.Itoa(maxBodySize / (1024 * 1024)),
	} {
		if !strings.Contains(served, want) {
			t.Fatalf("served docs missing injected value %s", want)
		}
	}
}

func firstPlaceholderContext(s string) string {
	i := strings.Index(s, "{{")
	if i < 0 {
		return "(none)"
	}
	end := i + 40
	if end > len(s) {
		end = len(s)
	}
	return s[i:end]
}
