package mesh

import (
	"encoding/hex"
	"net"
	"net/netip"
	"sort"

	"github.com/Yarg-mirror/muh/src/envelope"
	"github.com/Yarg-mirror/muh/src/log"
)

// Bounds of one fingerprint search: 3 peers per round, 3 rounds, so at
// most 9 distinct peers and 18 packets (request + answer each).
const (
	searchBatchSize = 3
	searchMaxRounds = 3
)

// peerSearch tracks the peers already asked for one fingerprint.
type peerSearch struct {
	asked map[netip.AddrPort]struct{}
}

// SearchFingerprint looks up a key fingerprint. A directory hit returns
// immediately; otherwise it asks the peers with the most peers, once per
// fingerprint (dedup in flight).
func (s *Server) SearchFingerprint(fingerprintText string) {
	fingerprint, err := decodeFingerprintText(fingerprintText)
	if err != nil {
		log.Warn("invalid fingerprint search", "fingerprint", fingerprintText, "error", err)
		return
	}
	s.mu.Lock()
	targets, started := s.beginSearchLocked(fingerprintText)
	s.mu.Unlock()
	if !started {
		return
	}
	s.sendSearchPeerRequests(targets, fingerprint)
}

func (s *Server) beginSearchLocked(fingerprintText string) ([]*net.UDPAddr, bool) {
	if _, known := s.directory[fingerprintText]; known {
		return nil, false
	}
	if s.searches == nil {
		s.searches = make(map[string]*peerSearch)
	}
	if _, running := s.searches[fingerprintText]; running {
		return nil, false
	}
	search := &peerSearch{asked: make(map[netip.AddrPort]struct{})}
	s.searches[fingerprintText] = search
	return s.pickSearchTargetsLocked(search), true
}

func decodeFingerprintText(text string) ([16]byte, error) {
	var fingerprint [16]byte
	raw, err := hex.DecodeString(text)
	if err != nil || len(raw) != len(fingerprint) {
		return fingerprint, errShortFingerprint{}
	}
	copy(fingerprint[:], raw)
	return fingerprint, nil
}

type errShortFingerprint struct{}

func (errShortFingerprint) Error() string { return "fingerprint must be 32 hex characters" }

// pickSearchTargetsLocked selects up to searchBatchSize connected peers,
// most peers first, skipping the ones already asked. Caller holds s.mu.
type searchCandidate struct {
	addr  *net.UDPAddr
	count int
}

func (s *Server) pickSearchTargetsLocked(search *peerSearch) []*net.UDPAddr {
	candidates := s.searchCandidatesLocked(search)
	sortSearchCandidates(candidates)
	if len(candidates) > searchBatchSize {
		candidates = candidates[:searchBatchSize]
	}
	targets := make([]*net.UDPAddr, 0, len(candidates))
	for _, entry := range candidates {
		search.asked[endpointKey(entry.addr)] = struct{}{}
		targets = append(targets, entry.addr)
	}
	return targets
}

func (s *Server) searchCandidatesLocked(search *peerSearch) []searchCandidate {
	candidates := make([]searchCandidate, 0, len(s.peers))
	for key, knownPeer := range s.peers {
		if !knownPeer.connected {
			continue
		}
		if _, asked := search.asked[key]; asked {
			continue
		}
		candidates = append(candidates, searchCandidate{addr: knownPeer.addr, count: knownPeer.peerCount})
	}
	return candidates
}

func sortSearchCandidates(candidates []searchCandidate) {
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].count != candidates[j].count {
			return candidates[i].count > candidates[j].count
		}
		return candidates[i].addr.String() < candidates[j].addr.String()
	})
}

func (s *Server) sendSearchPeerRequests(targets []*net.UDPAddr, fingerprint [16]byte) {
	payload := envelope.EncodeSearchPeer(fingerprint)
	for _, target := range targets {
		if err := s.sendPayload(target, envelope.SEARCH_PEER, payload); err != nil {
			log.Warn("failed to send SEARCH_PEER", "remote", target.String(), "error", err)
		}
	}
}

// handleSearchPeer answers a fingerprint lookup from the local directory.
func (s *Server) handleSearchPeer(remote *net.UDPAddr, env *envelope.Envelope) {
	fingerprint, err := envelope.DecodeSearchPeer(env.Payload)
	if err != nil {
		log.Warn("invalid SEARCH_PEER payload", "remote", remote.String(), "error", err)
		return
	}
	endpoint := s.directoryEndpoint(fingerprint)
	payload, err := envelope.EncodeSearchPeerAck(fingerprint, endpoint)
	if err != nil {
		log.Error("failed to encode SEARCH_PEER_ACK", "error", err)
		return
	}
	if err := s.sendPayload(remote, envelope.SEARCH_PEER_ACK, payload); err != nil {
		log.Warn("failed to send SEARCH_PEER_ACK", "remote", remote.String(), "error", err)
	}
}

func (s *Server) directoryEndpoint(fingerprint [16]byte) string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	key, mapped := s.directory[hex.EncodeToString(fingerprint[:])]
	if !mapped {
		return ""
	}
	if knownPeer, present := s.peers[key]; present {
		return knownPeer.addr.String()
	}
	return ""
}

// handleSearchPeerAck either continues the search with the next batch
// (unknown) or sends a HELLO to the hinted endpoint (found).
func (s *Server) handleSearchPeerAck(remote *net.UDPAddr, env *envelope.Envelope) {
	fingerprint, hint, err := envelope.DecodeSearchPeerAck(env.Payload)
	if err != nil {
		log.Warn("invalid SEARCH_PEER_ACK payload", "remote", remote.String(), "error", err)
		return
	}
	text := hex.EncodeToString(fingerprint[:])
	if hint == "" {
		s.continueSearch(text, fingerprint)
		return
	}
	s.probeSearchHint(text, hint)
}

// continueSearch asks the next batch while rounds remain, then forgets
// the search: a later explicit request starts a fresh one.
func (s *Server) continueSearch(text string, fingerprint [16]byte) {
	s.mu.Lock()
	search, running := s.searches[text]
	if !running {
		s.mu.Unlock()
		return
	}
	if len(search.asked) >= searchBatchSize*searchMaxRounds {
		delete(s.searches, text)
		s.mu.Unlock()
		return
	}
	targets := s.pickSearchTargetsLocked(search)
	if len(targets) == 0 {
		delete(s.searches, text)
	}
	s.mu.Unlock()
	s.sendSearchPeerRequests(targets, fingerprint)
}

// probeSearchHint verifies a hinted endpoint by sending HELLO; the pinned
// key check happens when the HELLO answer arrives.
func (s *Server) probeSearchHint(text, hint string) {
	addr, err := resolvePeerTarget(hint)
	if err != nil || !validPeerTarget(addr) || s.isSelf(addr) {
		log.Warn("invalid SEARCH_PEER hint", "hint", hint, "error", err)
		return
	}
	s.mu.Lock()
	delete(s.searches, text)
	s.mu.Unlock()
	if _, _, err := s.registerPeer(addr); err != nil {
		log.Warn("search hint refused", "hint", hint, "error", err)
		return
	}
	s.sendHello(addr, envelope.HELLO)
}

// forgetSearchLocked drops a finished search when its key is learned.
// Caller holds s.mu.
func (s *Server) forgetSearchLocked(fingerprintText string) {
	if s.searches == nil {
		return
	}
	delete(s.searches, fingerprintText)
}
