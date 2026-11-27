package web

import (
	"encoding/json"
	"fmt"
	"net/http"
)

// Sender is anything able to send a message to a peer address.
type Sender interface {
	SendMsg(address, msg string) error
}

type messageRequest struct {
	Adresse string `json:"adresse"`
	Message string `json:"message"`
}

// New creates an HTTP server listening on addr that serves "hello world" on /
// and accepts POST /message with a JSON body { "adresse": "...", "message": "..." }.
func New(addr string, sender Sender) *http.Server {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintln(w, "hello world")
	})
	mux.HandleFunc("/message", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var req messageRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if err := sender.SendMsg(req.Adresse, req.Message); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
		fmt.Fprintln(w, "message sent")
	})
	return &http.Server{
		Addr:    addr,
		Handler: mux,
	}
}
