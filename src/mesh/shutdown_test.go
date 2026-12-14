package mesh

import (
	"testing"
	"time"
)

func TestCloseWaitsForServe(t *testing.T) {
	srv, err := New(0, "test", ModeNode)
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	srv.StartPing(25 * time.Second)

	serveDone := make(chan struct{})
	go func() {
		srv.Serve()
		close(serveDone)
	}()
	waitServing(t, srv)

	if err := srv.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}
	select {
	case <-serveDone:
	default:
		t.Fatal("Close returned before Serve stopped")
	}
}

func waitServing(t *testing.T, srv *Server) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for {
		srv.serveMu.Lock()
		serving := srv.lifecycle == lifecycleServing
		srv.serveMu.Unlock()
		if serving {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("Serve did not start")
		}
		time.Sleep(time.Millisecond)
	}
}
