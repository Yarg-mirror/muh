package web_test

import (
	"net/http"
	"path/filepath"
	"testing"

	"github.com/Yarg-mirror/muh/src/log"
	"github.com/Yarg-mirror/muh/src/mesh"
	"github.com/Yarg-mirror/muh/src/messaging"
	"github.com/Yarg-mirror/muh/src/store"
	"github.com/Yarg-mirror/muh/src/web"
)

func newTestServer(t *testing.T) (*http.Server, *store.Store, *log.Store) {
	t.Helper()
	return newTestServerMode(t, false)
}

func newTestServerMode(t *testing.T, apiOnly bool) (*http.Server, *store.Store, *log.Store) {
	t.Helper()

	dbPath := filepath.Join(t.TempDir(), "test.db")
	messageStore, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("failed to open store: %v", err)
	}

	srv, err := mesh.New(0, "test", mesh.ModeNode)
	if err != nil {
		messageStore.Close()
		t.Fatalf("failed to create server: %v", err)
	}
	t.Cleanup(func() { srv.Close() })

	logs := log.NewStore(log.HistorySize)
	broker := web.NewBroker()
	t.Cleanup(broker.Close)
	service := messaging.New(srv, messageStore, messageStore)
	webServer := web.New("localhost:8080", service, service, service, messageStore, messageStore, srv, logs, broker, "test", apiOnly, nil)
	return webServer, messageStore, logs
}

type fullPeers struct{}

func (fullPeers) PeerInfos() []mesh.PeerInfo   { return nil }
func (fullPeers) Connect(string) error         { return mesh.ErrPeerLimitReached }
func (fullPeers) SendMsg(string, string) error { return mesh.ErrPeerLimitReached }
