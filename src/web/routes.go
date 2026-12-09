package web

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/kane/uchat/src/envelope"
	"github.com/kane/uchat/src/log"
	"github.com/kane/uchat/src/server"
	"github.com/kane/uchat/src/store"
)

// apiHandler groups the dependencies of the HTTP API handlers.
type apiHandler struct {
	sender   Sender
	messages MessageLister
	peers    PeerLister
	logs     LogSource
	broker   *Broker
}

// registerAPIRoutes registers all /api/v1/* routes on the given mux.
func registerAPIRoutes(mux *http.ServeMux, handler apiHandler) {
	mux.HandleFunc("/api/v1/messages", handler.listMessages)
	mux.HandleFunc("/api/v1/peers", handler.listPeers)
	mux.HandleFunc("/api/v1/logs", handler.listLogs)
	mux.HandleFunc("/api/v1/events", handler.events)
	mux.HandleFunc("/api/v1/peer", handler.addPeer)
	mux.HandleFunc("/api/v1/message", handler.sendMessage)
}

// parseMessageQuery extracts limit, offset, and order from request query parameters.
func parseMessageQuery(r *http.Request) (limit, offset int, descending bool) {
	q := r.URL.Query()
	limit = defaultMessagesLimit
	if l := q.Get("limit"); l != "" {
		if v, err := strconv.Atoi(l); err == nil && v > 0 {
			limit = v
		}
	}
	if limit > maxMessagesLimit {
		limit = maxMessagesLimit
	}
	if o := q.Get("offset"); o != "" {
		if v, err := strconv.Atoi(o); err == nil && v >= 0 {
			offset = v
		}
	}
	descending = q.Get("order") == "desc"
	return
}

// fetchMessages retrieves messages from the lister with given parameters.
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
		func(v any) error {
			req := v.(*messageRequest)
			if req.Address == "" {
				return fmt.Errorf("address is required")
			}
			return nil
		},
		func() error {
			return handler.sender.Connect(request.Address)
		},
		map[string]string{"status": "added"})
}

// validateMessageRequest validates the message request body (basic fields).
func validateMessageRequest(v any) error {
	req := v.(*messageRequest)
	if req.Address == "" || req.Message == "" {
		return fmt.Errorf("address and message are required")
	}
	return nil
}

// executeSendMessage sends the message and classifies/log errors.
func executeSendMessage(sender Sender, address, message string) error {
	if len(message) > envelope.BinaryMaxPayload {
		log.Warn("web api message too large", "bytes", len(message), "max", envelope.BinaryMaxPayload)
		return fmt.Errorf("message too large: %w", server.ErrMessageTooLarge)
	}
	err := sender.SendMsg(address, message)
	if err != nil {
		switch {
		case errors.Is(err, server.ErrInvalidPeerAddress):
			log.Warn("web api message invalid address", "address", address)
		case errors.Is(err, server.ErrPeerNotFound):
			log.Warn("web api message unknown peer", "address", address)
		default:
			log.Error("web api message send error", "address", address, "error", err)
		}
	}
	return err
}

func (handler apiHandler) sendMessage(w http.ResponseWriter, r *http.Request) {
	var request messageRequest
	handleMutation(w, r, []string{http.MethodPost}, &request,
		validateMessageRequest,
		func() error {
			return executeSendMessage(handler.sender, request.Address, request.Message)
		},
		map[string]string{"status": "sent"})
}

// staticFiles holds the assets that depend on the node name.
type staticFiles struct {
	indexHTML []byte
	peersHTML []byte
}

// registerStaticRoutes registers static file and UI routes on the given mux.
func registerStaticRoutes(mux *http.ServeMux, name string) {
	files := staticFiles{
		indexHTML: inject(indexHTMLRaw, name),
		peersHTML: inject(peersHTMLRaw, name),
	}
	mux.HandleFunc("/", files.serveIndex)
	mux.HandleFunc("/uchat.css", serveCSS)
	mux.HandleFunc("/uchat.js", files.serveJS)
	mux.HandleFunc("/i18n.js", serveI18n)
	mux.HandleFunc("/logs.html", serveLogs)
	mux.HandleFunc("/docs.html", serveDocs)
	mux.HandleFunc("/peers.html", files.servePeers)
}

func (files staticFiles) serveIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write(files.indexHTML)
}

func serveCSS(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/css; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(uchatCSS)
}

func (files staticFiles) serveJS(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	w.Write(inject(uchatJSRaw, ""))
}

func serveI18n(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	w.Write(i18nJS)
}

func serveLogs(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write(logsHTML)
}

func serveDocs(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write(docsHTML)
}

func (files staticFiles) servePeers(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write(files.peersHTML)
}
