package web

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/kane/uchat/src/envelope"
	"github.com/kane/uchat/src/log"
	"github.com/kane/uchat/src/server"
)

// registerAPIRoutes registers all /api/v1/* routes on the given mux.
func registerAPIRoutes(mux *http.ServeMux, sender Sender, messages MessageLister, peers PeerLister, logs LogSource, broker *Broker) {
	mux.HandleFunc("/api/v1/messages", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		limit := defaultMessagesLimit
		offset := 0
		if q := r.URL.Query(); q.Get("limit") != "" {
			if v, err := strconv.Atoi(q.Get("limit")); err == nil && v > 0 {
				limit = min(v, maxMessagesLimit)
			}
		}
		if q := r.URL.Query(); q.Get("offset") != "" {
			if v, err := strconv.Atoi(q.Get("offset")); err == nil && v >= 0 {
				offset = v
			}
		}
		msgs, err := messages.Messages(limit, offset)
		if err != nil {
			log.Error("web api messages error", "error", err)
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(w, msgs)
	})
	mux.HandleFunc("/api/v1/peers", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		writeJSON(w, peers.PeerInfos())
	})
	mux.HandleFunc("/api/v1/logs", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		writeJSON(w, logs.Recent(log.HistorySize))
	})
	mux.HandleFunc("/api/v1/events", func(w http.ResponseWriter, r *http.Request) {
		broker.handleEvents(w, r, peers)
	})
	mux.HandleFunc("/api/v1/peer", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost && r.Method != http.MethodPut {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if !requireJSON(w, r) {
			return
		}
		// Cap the request body to prevent DoS.
		r.Body = http.MaxBytesReader(w, r.Body, maxBodySize)
		var req messageRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			log.Error("web api peer decode error", "error", err)
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if req.Address == "" {
			http.Error(w, "address is required", http.StatusBadRequest)
			return
		}
		if err := peers.Connect(req.Address); err != nil {
			switch {
			case errors.Is(err, server.ErrInvalidPeerAddress):
				log.Warn("web api peer add rejected", "address", req.Address,
					"error", err)
				http.Error(w, "invalid peer address", http.StatusBadRequest)
			case errors.Is(err, server.ErrPeerLimitReached):
				log.Warn("web api peer limit reached", "address", req.Address)
				http.Error(w, "peer limit reached", http.StatusConflict)
			default:
				log.Error("web api peer add error", "address", req.Address, "error", err)
				http.Error(w, err.Error(), http.StatusInternalServerError)
			}
			return
		}
		writeJSON(w, map[string]string{"status": "added"})
	})
	mux.HandleFunc("/api/v1/message", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if !requireJSON(w, r) {
			return
		}
		// Cap the request body to prevent DoS.
		r.Body = http.MaxBytesReader(w, r.Body, maxBodySize)
		var req messageRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			log.Error("web api message decode error", "error", err)
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if req.Address == "" || req.Message == "" {
			http.Error(w, "address and message are required", http.StatusBadRequest)
			return
		}
		if len(req.Message) > envelope.BinaryMaxPayload {
			log.Warn("web api message too large", "bytes", len(req.Message),
				"max", envelope.BinaryMaxPayload)
			http.Error(w, "message too large", http.StatusRequestEntityTooLarge)
			return
		}
		if err := sender.SendMsg(req.Address, req.Message); err != nil {
			switch {
			case errors.Is(err, server.ErrInvalidPeerAddress):
				log.Warn("web api message invalid address", "address", req.Address)
				http.Error(w, "invalid peer address", http.StatusBadRequest)
			case errors.Is(err, server.ErrPeerNotFound):
				log.Warn("web api message unknown peer", "address", req.Address)
				http.Error(w, "peer not found", http.StatusNotFound)
			default:
				log.Error("web api message send error", "address", req.Address, "error", err)
				http.Error(w, err.Error(), http.StatusInternalServerError)
			}
			return
		}
		writeJSON(w, map[string]string{"status": "sent"})
	})
}

// registerStaticRoutes registers static file and UI routes on the given mux.
func registerStaticRoutes(mux *http.ServeMux, name string) {
	indexHTML := inject(indexHTMLRaw, name)
	uchatJS := inject(uchatJSRaw, name)

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			log.Debug("web unknown path", "path", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(indexHTML)
	})
	mux.HandleFunc("/uchat.css", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		w.Header().Set("Cache-Control", "public, max-age=3600")
		w.Write(uchatCSS)
	})
	mux.HandleFunc("/uchat.js", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		w.Write(uchatJS)
	})
	mux.HandleFunc("/i18n.js", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		w.Write(i18nJS)
	})
	mux.HandleFunc("/logs.html", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(logsHTML)
	})
	mux.HandleFunc("/docs.html", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(docsHTML)
	})
	mux.HandleFunc("/peers.html", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(peersHTMLRaw)
	})
}
