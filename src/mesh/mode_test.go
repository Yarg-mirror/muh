package mesh

import "testing"

func TestNewRejectsUnknownMode(t *testing.T) {
	for _, mode := range []NodeMode{ModeUnknown, NodeMode(99)} {
		srv, err := New(0, "modetest", mode)
		if err == nil {
			srv.Close()
			t.Fatalf("New with mode %d must fail", mode)
		}
	}
}
