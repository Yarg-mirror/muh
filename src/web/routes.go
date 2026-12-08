package web

import (
	"errors"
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

func (handler apiHandler) listMessages(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodGet) {
		return
	}
	limit := defaultMessagesLimit
	offset := 0
	if query := r.URL.Query(); query.Get("limit") != "" {
		if value, err := strconv.Atoi(query.Get("limit")); err == nil && value > 0 {
			limit = min(value, maxMessagesLimit)
		}
	}
	if query := r.URL.Query(); query.Get("offset") != "" {
		if value, err := strconv.Atoi(query.Get("offset")); err == nil && value >= 0 {
			offset = value
		}
	}
	var (
		msgs []store.Message
		err  error
	)
	if r.URL.Query().Get("order") == "desc" {
		msgs, err = handler.messages.MessagesDesc(limit, offset)
	} else {
		msgs, err = handler.messages.Messages(limit, offset)
	}
	if err != nil {
		log.Error("web api messages error", "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	writeJSON(w, msgs)
}

func (handler apiHandler) listPeers(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodGet) {
		return
	}
	writeJSON(w, handler.peers.PeerInfos())
}

func (handler apiHandler) listLogs(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodGet) {
		return
	}
	writeJSON(w, handler.logs.Recent(log.HistorySize))
}

func (handler apiHandler) events(w http.ResponseWriter, r *http.Request) {
	handler.broker.handleEvents(w, r, handler.peers)
}

func (handler apiHandler) addPeer(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodPost, http.MethodPut) {
		return
	}
	var request messageRequest
	if !decodeJSON(w, r, &request) {
		return
	}
	if request.Address == "" {
		http.Error(w, "address is required", http.StatusBadRequest)
		return
	}
	if err := handler.peers.Connect(request.Address); err != nil {
		switch {
		case errors.Is(err, server.ErrInvalidPeerAddress):
			log.Warn("web api peer add rejected", "address", request.Address,
				"error", err)
			http.Error(w, "invalid peer address", http.StatusBadRequest)
		case errors.Is(err, server.ErrPeerLimitReached):
			log.Warn("web api peer limit reached", "address", request.Address)
			http.Error(w, "peer limit reached", http.StatusConflict)
		default:
			log.Error("web api peer add error", "address", request.Address, "error", err)
			http.Error(w, "internal server error", http.StatusInternalServerError)
		}
		return
	}
	writeJSON(w, map[string]string{"status": "added"})
}

func (handler apiHandler) sendMessage(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodPost) {
		return
	}
	var request messageRequest
	if !decodeJSON(w, r, &request) {
		return
	}
	if request.Address == "" || request.Message == "" {
		http.Error(w, "address and message are required", http.StatusBadRequest)
		return
	}
	if len(request.Message) > envelope.BinaryMaxPayload {
		log.Warn("web api message too large", "bytes", len(request.Message),
			"max", envelope.BinaryMaxPayload)
		http.Error(w, "message too large", http.StatusRequestEntityTooLarge)
		return
	}
	if err := handler.sender.SendMsg(request.Address, request.Message); err != nil {
		switch {
		case errors.Is(err, server.ErrInvalidPeerAddress):
			log.Warn("web api message invalid address", "address", request.Address)
			http.Error(w, "invalid peer address", http.StatusBadRequest)
		case errors.Is(err, server.ErrPeerNotFound):
			log.Warn("web api message unknown peer", "address", request.Address)
			http.Error(w, "peer not found", http.StatusNotFound)
		default:
			log.Error("web api message send error", "address", request.Address, "error", err)
			http.Error(w, "internal server error", http.StatusInternalServerError)
		}
		return
	}
	writeJSON(w, map[string]string{"status": "sent"})
}

// staticFiles holds the assets that depend on the node name.
type staticFiles struct {
	indexHTML []byte
	uchatJS   []byte
}

// registerStaticRoutes registers static file and UI routes on the given mux.
func registerStaticRoutes(mux *http.ServeMux, name string) {
	files := staticFiles{
		indexHTML: inject(indexHTMLRaw, name),
		uchatJS:   inject(uchatJSRaw, name),
	}
	mux.HandleFunc("/", files.serveIndex)
	mux.HandleFunc("/uchat.css", serveCSS)
	mux.HandleFunc("/uchat.js", files.serveJS)
	mux.HandleFunc("/i18n.js", serveI18n)
	mux.HandleFunc("/logs.html", serveLogs)
	mux.HandleFunc("/docs.html", serveDocs)
	mux.HandleFunc("/peers.html", servePeers)
}

func (files staticFiles) serveIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		log.Debug("web unknown path", "path", r.URL.Path)
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(files.indexHTML)
}

func serveCSS(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/css; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(uchatCSS)
}

func (files staticFiles) serveJS(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(files.uchatJS)
}

func serveI18n(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(i18nJS)
}

func serveLogs(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(logsHTML)
}

func serveDocs(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(docsHTML)
}

func servePeers(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(peersHTMLRaw)
}
