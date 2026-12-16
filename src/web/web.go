// Package web serves the embedded UI and the HTTP API.
package web

import (
	"crypto/ed25519"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"time"

	"github.com/Yarg-mirror/muh/src/log"
	"github.com/Yarg-mirror/muh/src/mesh"
	"github.com/Yarg-mirror/muh/src/store"
)

const (
	defaultMessagesLimit  = 50
	maxMessagesLimit      = 200
	bytesPerMiB           = 1024 * 1024
	maxBodySize           = bytesPerMiB // 1 MiB
	httpReadHeaderTimeout = 10 * time.Second
	httpReadTimeout       = 30 * time.Second
	httpWriteTimeout      = 45 * time.Second
)

// Sender is the messaging service able to send a message to a peer address.
type Sender interface {
	SendMsg(address, msg string) error
}

// Unlocker is the messaging service unlock surface used by the web.
// A nil Unlocker disables the unlock route and the locked gate.
type Unlocker interface {
	IsLocked() bool
	HasIdentity() bool
	Unlock(passphrase []byte, noPassphrase bool) error
	UserPublicKey() ed25519.PublicKey
}

// MessageLister lists stored messages with optional pagination.
type MessageLister interface {
	Messages(limit, offset int) ([]store.Message, error)
	MessagesDesc(limit, offset int) ([]store.Message, error)
	MessagesLimboBySender(senderID string) ([]store.Message, error)
}

// ContactStore stores manually added contacts.
type ContactStore interface {
	UpsertContact(store.Contact) (store.Contact, error)
	Contacts() ([]store.Contact, error)
}

// ContactManager drives the mutual-acceptation actions from HTTP.
type ContactManager interface {
	OfferContact(contactID string) error
	AcceptContact(contactID string) error
	RefuseContact(contactID string) error
	UnblockContact(contactID string) error
	SetContactNickname(contactID, nickname string) error
}

// NodeRenamer changes this node's advertised name at runtime.
type NodeRenamer interface {
	RenameNode(name string) error
}

// PeerManager is the mesh surface used by the web: list connected peers
// and add one manually.
type PeerManager interface {
	PeerInfos() []mesh.PeerInfo
	Connect(address string) error
}

// LogSource returns the most recent JSON log records, oldest first.
type LogSource interface {
	Recent(limit int) []json.RawMessage
}

type messageRequest struct {
	Address string `json:"address"`
	Message string `json:"message"`
}

type renameRequest struct {
	Name string `json:"name"`
}

type nicknameRequest struct {
	Nickname string `json:"nickname"`
}

type contactRequest struct {
	Pubkey string `json:"pubkey"`
}

func buildHandler(sender Sender, contactManager ContactManager, renamer NodeRenamer, messages MessageLister, contacts ContactStore, peers PeerManager, logs LogSource, broker *Broker, name string, apiOnly bool, unlocker Unlocker) http.Handler {
	mux := http.NewServeMux()
	registerStaticRoutes(mux, name)
	registerAPIRoutes(mux, newAPIHandler(sender, contactManager, renamer,
		messages, contacts, peers, logs, broker, unlocker))
	handler := wrapAPIMux(mux, apiOnly)
	if unlocker != nil {
		handler = lockedHandler(handler, unlocker)
	}
	return withSecurityHeaders(handler)
}

// newAPIHandler assemble l'apiHandler depuis les dépendances web.
func newAPIHandler(sender Sender, contactManager ContactManager,
	renamer NodeRenamer, messages MessageLister, contacts ContactStore,
	peers PeerManager, logs LogSource, broker *Broker, unlocker Unlocker,
) apiHandler {
	return apiHandler{
		sender: sender, messages: messages, contacts: contacts, peers: peers,
		logs: logs, broker: broker, contactManager: contactManager,
		renamer: renamer, unlocker: unlocker,
	}
}

func wrapAPIMux(mux *http.ServeMux, apiOnly bool) http.Handler {
	handler := http.Handler(mux)
	if apiOnly {
		handler = apiOnlyHandler(mux)
	}
	return handler
}

// New builds the HTTP server with static and /api/v1 routes.
// apiOnly=true makes every path outside /api/ return 404.
// A nil contactManager disables contact actions (503, offer no-op).
func New(addr string, sender Sender, contactManager ContactManager, renamer NodeRenamer, messages MessageLister, contacts ContactStore, peers PeerManager,
	logs LogSource, broker *Broker, name string, apiOnly bool, unlocker Unlocker,
) *http.Server {
	handler := buildHandler(sender, contactManager, renamer, messages, contacts, peers, logs, broker, name, apiOnly, unlocker)

	return &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: httpReadHeaderTimeout,
		ReadTimeout:       httpReadTimeout,
		WriteTimeout:      httpWriteTimeout,
	}
}

// Start binds the web server, registers broker.Close on shutdown, and serves
// in a goroutine. It returns the bind error so startup can fail cleanly.
func Start(addr string, sender Sender, contactManager ContactManager, renamer NodeRenamer, messages MessageLister, contacts ContactStore, peers PeerManager,
	logs LogSource, broker *Broker, name string, apiOnly bool, unlocker Unlocker,
) (*http.Server, error) {
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("listen %s: %w", addr, err)
	}
	webServer := New(addr, sender, contactManager, renamer, messages, contacts, peers, logs, broker, name, apiOnly, unlocker)
	webServer.RegisterOnShutdown(broker.Close)
	log.Info("web server listening", "address", listener.Addr().String())
	go func() {
		if err := webServer.Serve(listener); err != nil && err != http.ErrServerClosed {
			log.Error("web server error", "error", err)
		}
	}()
	return webServer, nil
}
