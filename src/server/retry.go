package server

import (
	"net"
	"time"

	"github.com/kane/uchat/src/log"
)

const (
	// retryBase is the delay before the first retry. Subsequent retries
	// double it: 2s, 4s, then 8s.
	retryBase = 2 * time.Second
	// retryMaxAttempts is the number of retransmissions after the first send.
	retryMaxAttempts = 3
)

// retryEntry keeps the raw datagram of an unacknowledged outgoing message.
// The checksum is the map key and matches the MSG_ACK payload.
type retryEntry struct {
	checksum string
	addr     *net.UDPAddr
	data     []byte
	attempts int
	nextAt   time.Time
}

// trackRetry schedules bounded retransmissions for one outgoing message.
// Call it before WriteToUDP so an immediate ACK cannot race registration.
func (s *Server) trackRetry(checksum string, addr *net.UDPAddr, data []byte) {
	if checksum == "" || addr == nil || len(data) == 0 {
		return
	}
	s.retryMu.Lock()
	if s.retries == nil {
		s.retries = make(map[string]*retryEntry)
	}
	s.retries[checksum] = &retryEntry{
		checksum: checksum,
		addr:     addr,
		data:     data,
		nextAt:   time.Now().Add(retryBase),
	}
	s.retryMu.Unlock()
	log.Debug("message retry scheduled", "remote", addr.String(),
		"checksum", checksum)
}

// retryAck stops retransmissions once the checksum is acknowledged.
func (s *Server) retryAck(checksum string) {
	if checksum == "" {
		return
	}
	s.retryMu.Lock()
	delete(s.retries, checksum)
	s.retryMu.Unlock()
}

// retryDue retransmits messages whose backoff elapsed. It is called from the
// liveness ticker to avoid another goroutine and lifecycle.
func (s *Server) retryDue(now time.Time) {
	s.retryMu.Lock()
	dueChecksums := make([]string, 0, len(s.retries))
	for checksum, entry := range s.retries {
		if !now.Before(entry.nextAt) {
			dueChecksums = append(dueChecksums, checksum)
		}
	}
	s.retryMu.Unlock()

	for _, checksum := range dueChecksums {
		s.retryMu.Lock()
		entry, ok := s.retries[checksum]
		if !ok || now.Before(entry.nextAt) {
			s.retryMu.Unlock()
			continue
		}
		if entry.attempts >= retryMaxAttempts {
			delete(s.retries, checksum)
			s.retryMu.Unlock()
			s.markFailed(checksum)
			continue
		}
		entry.attempts++
		attempt := entry.attempts
		if attempt >= retryMaxAttempts {
			// Keep one grace tick for a late ACK before declaring failure.
			entry.nextAt = now.Add(retryBase)
		} else {
			entry.nextAt = now.Add(retryBackoff(attempt))
		}
		remote, data := entry.addr, entry.data
		s.retryMu.Unlock()

		if _, err := s.Conn.WriteToUDP(data, remote); err != nil {
			log.Error("message retry failed", "remote", remote.String(),
				"checksum", checksum, "attempt", attempt, "error", err)
			continue
		}
		log.Info("message retried", "remote", remote.String(),
			"checksum", checksum, "attempt", attempt)
	}
}

// retryBackoff returns the delay after the given retry attempt.
func retryBackoff(attempt int) time.Duration {
	return retryBase << attempt
}
