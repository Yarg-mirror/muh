package web

import (
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/Yarg-mirror/muh/src/envelope"
	"github.com/Yarg-mirror/muh/src/identity"
	"github.com/Yarg-mirror/muh/src/log"
	"github.com/Yarg-mirror/muh/src/mesh"
	"github.com/Yarg-mirror/muh/src/messaging"
	"github.com/Yarg-mirror/muh/src/store"
)

// apiHandler groups the dependencies of the HTTP API handlers.
type apiHandler struct {
	sender         Sender
	messages       MessageLister
	contacts       ContactStore
	peers          PeerManager
	logs           LogSource
	broker         *Broker
	contactManager ContactManager
	renamer        NodeRenamer
	unlocker       Unlocker
}

func registerAPIRoutes(mux *http.ServeMux, handler apiHandler) {
	mux.HandleFunc("/api/v1/messages", handler.listMessages)
	mux.HandleFunc("/api/v1/peers", handler.listPeers)
	mux.HandleFunc("/api/v1/logs", handler.listLogs)
	mux.HandleFunc("/api/v1/events", handler.events)
	mux.HandleFunc("/api/v1/peer", handler.addPeer)
	mux.HandleFunc("/api/v1/contact", handler.addContact)
	mux.HandleFunc("/api/v1/contacts", handler.listContacts)
	mux.HandleFunc("/api/v1/message", handler.sendMessage)
	mux.HandleFunc("/api/v1/contact/{id}/accept", handler.acceptContact)
	mux.HandleFunc("/api/v1/contact/{id}/refuse", handler.refuseContact)
	mux.HandleFunc("/api/v1/contact/{id}/unblock", handler.unblockContact)
	mux.HandleFunc("/api/v1/contact/{id}/limbo-messages", handler.listLimboMessages)
	mux.HandleFunc("/api/v1/contact/{id}/nickname", handler.setContactNickname)
	mux.HandleFunc("/api/v1/name", handler.renameNode)
	mux.HandleFunc("/api/v1/unlock", handler.unlockNode)
	mux.HandleFunc("/api/v1/identity", handler.identityInfo)
}

// parseMessageQuery extracts limit, offset, and order from request
// query parameters.
// parsePositiveInt parses a non-empty, non-negative integer query value.
func parsePositiveInt(text string) (int, bool) {
	if text == "" {
		return 0, false
	}
	parsed, err := strconv.Atoi(text)
	if err != nil || parsed < 0 {
		return 0, false
	}
	return parsed, true
}

func parseMessageQuery(r *http.Request) (limit, offset int, descending bool) {
	query := r.URL.Query()
	limit = defaultMessagesLimit
	if parsedLimit, ok := parsePositiveInt(query.Get("limit")); ok {
		limit = parsedLimit
	}
	if limit > maxMessagesLimit {
		limit = maxMessagesLimit
	}
	if parsedOffset, ok := parsePositiveInt(query.Get("offset")); ok {
		offset = parsedOffset
	}
	descending = query.Get("order") == "desc"
	return
}

func fetchMessages(lister MessageLister, limit, offset int, descending bool) ([]store.Message, error) {
	if descending {
		return lister.MessagesDesc(limit, offset)
	}
	return lister.Messages(limit, offset)
}

func (handler apiHandler) listMessages(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	limit, offset, descending := parseMessageQuery(r)
	msgs, err := fetchMessages(handler.messages, limit, offset, descending)
	if err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	writeJSON(w, msgs)
}

// listLimboMessages returns the quarantined messages of one contact
// (Demandes view), in emission sequence order.
func (handler apiHandler) listLimboMessages(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	messages, err := handler.messages.MessagesLimboBySender(r.PathValue("id"))
	if err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	writeJSON(w, messages)
}

func (handler apiHandler) listPeers(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	writeJSON(w, handler.peers.PeerInfos())
}

func (handler apiHandler) listLogs(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	writeJSON(w, handler.logs.Recent(log.HistorySize))
}

func (handler apiHandler) events(w http.ResponseWriter, r *http.Request) {
	handler.broker.handleEvents(w, r, handler.peers)
}

func (handler apiHandler) addPeer(w http.ResponseWriter, r *http.Request) {
	var request messageRequest
	handleMutation(w, r, []string{http.MethodPost, http.MethodPut}, &request,
		validatePeerRequest,
		func() (any, error) {
			err := handler.peers.Connect(request.Address)
			return map[string]string{"status": "added"}, err
		})
}

func (handler apiHandler) listContacts(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if handler.contacts == nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	contacts, err := handler.contacts.Contacts()
	if err != nil {
		log.Error("web api contacts list failed", "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	writeJSON(w, contacts)
}

func (handler apiHandler) addContact(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodPost) {
		return
	}
	contact, ok := parseContactRequest(w, r)
	if !ok {
		return
	}
	stored, err := executeAddContact(handler.contacts, contact)
	if err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	handler.offerAddedContact(stored)
	writeJSON(w, map[string]string{"status": "added", "id": stored.ID})
}

func parseContactRequest(w http.ResponseWriter, r *http.Request) (store.Contact, bool) {
	var request contactRequest
	if !decodeJSON(w, r, &request) {
		return store.Contact{}, false
	}
	contact, err := contactFromPubkey(request.Pubkey)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return store.Contact{}, false
	}
	return contact, true
}

func executeAddContact(contacts ContactStore, contact store.Contact) (store.Contact, error) {
	if contacts == nil {
		return store.Contact{}, fmt.Errorf("contact store unavailable")
	}
	stored, err := contacts.UpsertContact(contact)
	if err != nil {
		log.Error("web api contact add failed", "error", err)
		return store.Contact{}, err
	}
	return stored, nil
}

// offerAddedContact sends the offer right away when the peer is
// connected; when it is absent (or the contact is already settled),
// the next handshake starts the offer instead.
func (handler apiHandler) offerAddedContact(contact store.Contact) {
	if handler.contactManager == nil {
		return
	}
	err := handler.contactManager.OfferContact(contact.ID)
	if err == nil || errors.Is(err, mesh.ErrPeerNotFound) || errors.Is(err, messaging.ErrInvalidContactState) {
		return
	}
	log.Warn("contact offer on add failed", "id", contact.ID, "error", err)
}

func contactFromPubkey(pubkeyText string) (store.Contact, error) {
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(pubkeyText))
	if err != nil {
		return store.Contact{}, fmt.Errorf("invalid base64 public key")
	}
	if len(decoded) != ed25519.PublicKeySize {
		return store.Contact{}, fmt.Errorf("public key must be %d bytes", ed25519.PublicKeySize)
	}
	publicKey := ed25519.PublicKey(decoded)
	fingerprint := identity.FingerprintOf(publicKey)
	return store.Contact{
		ID:     fingerprint.Hex(),
		Pubkey: base64.StdEncoding.EncodeToString(decoded),
		State:  store.ContactStateCandidate,
	}, nil
}

func (handler apiHandler) acceptContact(w http.ResponseWriter, r *http.Request) {
	contactAction(w, r, handler.contactManager, "accepted", func(manager ContactManager, contactID string) error {
		return manager.AcceptContact(contactID)
	})
}

func (handler apiHandler) unblockContact(w http.ResponseWriter, r *http.Request) {
	contactAction(w, r, handler.contactManager, "unblocked", func(manager ContactManager, contactID string) error {
		return manager.UnblockContact(contactID)
	})
}

func (handler apiHandler) refuseContact(w http.ResponseWriter, r *http.Request) {
	contactAction(w, r, handler.contactManager, "refused", func(manager ContactManager, contactID string) error {
		return manager.RefuseContact(contactID)
	})
}

func contactAction(w http.ResponseWriter, r *http.Request, manager ContactManager, status string, action func(ContactManager, string) error) {
	if !requireMethod(w, r, http.MethodPost) {
		return
	}
	if manager == nil {
		http.Error(w, "contact manager unavailable", http.StatusServiceUnavailable)
		return
	}
	contactID := r.PathValue("id")
	if err := action(manager, contactID); err != nil {
		writeContactActionError(w, contactID, err)
		return
	}
	writeJSON(w, map[string]string{"status": status, "id": contactID})
}

func (handler apiHandler) renameNode(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodPost) {
		return
	}
	if handler.renamer == nil {
		http.Error(w, "node renamer unavailable", http.StatusServiceUnavailable)
		return
	}
	name, decoded := decodeRenameName(w, r)
	if !decoded {
		return
	}
	if err := handler.renamer.RenameNode(name); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]string{"status": "renamed", "name": name})
}

func decodeRenameName(w http.ResponseWriter, r *http.Request) (string, bool) {
	var request renameRequest
	if !decodeJSON(w, r, &request) {
		return "", false
	}
	if err := mesh.ValidateName(request.Name); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return "", false
	}
	return request.Name, true
}

func (handler apiHandler) setContactNickname(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodPost) {
		return
	}
	if handler.contactManager == nil {
		http.Error(w, "contact manager unavailable", http.StatusServiceUnavailable)
		return
	}
	var request nicknameRequest
	if !decodeJSON(w, r, &request) {
		return
	}
	contactID := r.PathValue("id")
	err := handler.contactManager.SetContactNickname(contactID, request.Nickname)
	if err != nil {
		writeContactActionError(w, contactID, err)
		return
	}
	writeJSON(w, map[string]string{"status": "nickname-set", "id": contactID})
}

func writeContactActionError(w http.ResponseWriter, contactID string, err error) {
	switch {
	case errors.Is(err, messaging.ErrContactNotFound):
		http.Error(w, "contact not found", http.StatusNotFound)
	case errors.Is(err, mesh.ErrPeerNotFound):
		http.Error(w, "peer not connected", http.StatusBadRequest)
	case errors.Is(err, messaging.ErrInvalidNickname):
		http.Error(w, "invalid nickname", http.StatusBadRequest)
	case errors.Is(err, messaging.ErrInvalidContactState):
		http.Error(w, "invalid contact state", http.StatusConflict)
	case errors.Is(err, messaging.ErrUserLocked):
		http.Error(w, "user identity locked", http.StatusServiceUnavailable)
	case errors.Is(err, messaging.ErrContactStoreUnavailable), errors.Is(err, messaging.ErrIdentityUnavailable):
		http.Error(w, "contact exchange unavailable", http.StatusServiceUnavailable)
	default:
		log.Error("contact action failed", "id", contactID, "error", err)
		http.Error(w, "contact action failed", http.StatusInternalServerError)
	}
}

func validatePeerRequest(req *messageRequest) error {
	if req.Address == "" {
		return fmt.Errorf("address is required")
	}
	return nil
}

func validateMessageRequest(req *messageRequest) error {
	if req.Address == "" || req.Message == "" {
		return fmt.Errorf("address and message are required")
	}
	return nil
}

func executeSendMessage(sender Sender, address, message string) (string, error) {
	if len(message) > envelope.BinaryMaxPayload {
		log.Warn("web api message too large", "bytes", len(message), "max", envelope.BinaryMaxPayload)
		return "", fmt.Errorf("message too large: %w", mesh.ErrMessageTooLarge)
	}
	err := sender.SendMsg(address, message)
	if errors.Is(err, messaging.ErrRecordedOffline) {
		log.Info("web api message queued for offline peer", "address", address)
		return "queued", nil
	}
	if err != nil {
		warnSendMessageError(err, address)
		return "", err
	}
	return "sent", nil
}

func warnSendMessageError(err error, address string) {
	switch {
	case errors.Is(err, mesh.ErrInvalidPeerAddress):
		log.Warn("web api message invalid address", "address", address)
	case errors.Is(err, mesh.ErrPeerNotFound):
		log.Warn("web api message unknown peer", "address", address)
	default:
		log.Error("web api message send error", "address", address, "error", err)
	}
}

func (handler apiHandler) sendMessage(w http.ResponseWriter, r *http.Request) {
	var request messageRequest
	handleMutation(w, r, []string{http.MethodPost}, &request,
		validateMessageRequest,
		func() (any, error) {
			status, err := executeSendMessage(handler.sender,
				request.Address, request.Message)
			if err != nil {
				return nil, err
			}
			return map[string]string{"status": status}, nil
		})
}
