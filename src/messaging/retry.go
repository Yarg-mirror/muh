package messaging

import (
	"net"
	"time"

	"github.com/Yarg-mirror/muh/src/log"
)

// retryEntry keeps the raw datagram of an unacknowledged outgoing message.
// The checksum is the map key and matches the MSG_ACK payload.
type retryEntry struct {
	addr     *net.UDPAddr
	data     []byte
	attempts int
	nextAt   time.Time
}

// trackRetry schedules bounded retransmissions for one outgoing message.
// Call it before WriteToUDP so an immediate ACK cannot race registration.
func (s *Service) trackRetry(checksum string, addr *net.UDPAddr, data []byte) {
	if checksum == "" || addr == nil || len(data) == 0 {
		return
	}
	s.retryMu.Lock()
	if s.retries == nil {
		s.retries = make(map[string]*retryEntry)
	}
	s.retries[checksum] = &retryEntry{
		addr:   addr,
		data:   data,
		nextAt: time.Now().Add(retryBase),
	}
	s.retryMu.Unlock()
	log.Debug("message retry scheduled", "remote", addr.String(),
		"checksum", checksum)
}

// checksumsTo returns the checksums of retries addressed to remote.
func (s *Service) checksumsTo(remote *net.UDPAddr) []string {
	s.retryMu.Lock()
	defer s.retryMu.Unlock()
	checksums := make([]string, 0, len(s.retries))
	for checksum, entry := range s.retries {
		if entry.addr.String() == remote.String() {
			checksums = append(checksums, checksum)
		}
	}
	return checksums
}

// retryAck stops retransmissions once the checksum is acknowledged.
func (s *Service) retryAck(checksum string) {
	if checksum == "" {
		return
	}
	s.retryMu.Lock()
	delete(s.retries, checksum)
	s.retryMu.Unlock()
}

// retryDue retransmits messages whose backoff elapsed. It is called from the
// liveness ticker to avoid another goroutine and lifecycle.
func (s *Service) retryDue(now time.Time) {
	for _, checksum := range s.dueChecksums(now) {
		s.retryOne(checksum, now)
	}
}

// dueChecksums collects checksums whose backoff elapsed, under one lock.
func (s *Service) dueChecksums(now time.Time) []string {
	s.retryMu.Lock()
	defer s.retryMu.Unlock()
	due := make([]string, 0, len(s.retries))
	for checksum, entry := range s.retries {
		if !now.Before(entry.nextAt) {
			due = append(due, checksum)
		}
	}
	return due
}

type retryClaim struct {
	remote  *net.UDPAddr
	data    []byte
	attempt int
	failed  bool
}

// advanceRetryEntry bumps attempts and schedules the next retry (or
// the grace tick before declaring failure). Caller holds retryMu.
func advanceRetryEntry(entry *retryEntry, now time.Time) {
	entry.attempts++
	if entry.attempts >= retryMaxAttempts {
		// Keep one grace tick for a late ACK before declaring failure.
		entry.nextAt = now.Add(retryBase)
	} else {
		entry.nextAt = now.Add(retryBackoff(entry.attempts))
	}
}

// claimDueRetry advances one entry under retryMu and returns a snapshot to
// act on after unlocking. failed=true means retries are exhausted.
func (s *Service) claimDueRetry(checksum string, now time.Time) (retryClaim, bool) {
	s.retryMu.Lock()
	defer s.retryMu.Unlock()
	entry, ok := s.retries[checksum]
	if !ok || now.Before(entry.nextAt) {
		return retryClaim{}, false
	}
	if entry.attempts >= retryMaxAttempts {
		delete(s.retries, checksum)
		return retryClaim{failed: true}, true
	}
	advanceRetryEntry(entry, now)
	return retryClaim{
		remote:  entry.addr,
		data:    entry.data,
		attempt: entry.attempts,
	}, true
}

func (s *Service) retryOne(checksum string, now time.Time) {
	claim, ok := s.claimDueRetry(checksum, now)
	if !ok {
		return
	}
	if claim.failed {
		s.markFailed(checksum)
		return
	}
	if _, err := s.mesh.Conn.WriteToUDP(claim.data, claim.remote); err != nil {
		log.Error("message retry failed", "remote", claim.remote.String(),
			"checksum", checksum, "attempt", claim.attempt, "error", err)
		return
	}
	log.Info("message resent", "remote", claim.remote.String(),
		"checksum", checksum, "reason", "retry", "attempt", claim.attempt)
}

// retryBackoff returns the delay after the given retry attempt.
func retryBackoff(attempt int) time.Duration {
	return retryBase << attempt
}
