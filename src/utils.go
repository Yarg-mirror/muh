package main

import (
	"crypto/rand"
	"strings"

	"github.com/kane/uchat/src/log"
	"github.com/kane/uchat/src/server"
)

func generateRandomName(length int) string {
	const charset = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	b := make([]byte, length)
	raw := make([]byte, length)
	if _, err := rand.Read(raw); err != nil {
		for i := range b {
			b[i] = charset[i%len(charset)]
		}
		return string(b)
	}
	for i := range b {
		b[i] = charset[raw[i]%byte(len(charset))]
	}
	return string(b)
}

func connectBootstrap(srv *server.Server, bootstrap string) {
	for _, p := range strings.Fields(strings.ReplaceAll(bootstrap, ",", " ")) {
		if err := srv.Connect(p); err != nil {
			log.Error("failed to connect to peer", "peer", p, "error", err)
		}
	}
}
