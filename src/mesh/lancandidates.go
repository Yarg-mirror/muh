package mesh

import (
	"cmp"
	"math/bits"
	"net"
	"net/netip"
	"slices"
	"time"

	"github.com/Yarg-mirror/muh/src/envelope"
	"github.com/Yarg-mirror/muh/src/log"
)

const (
	lanListHeaderSize = 3
	lanRecordFixed    = 3 // family byte + port
)

// dialPlan is the ordered endpoint try-list for one peer identity,
// keyed by its public address; the public address is always last
// and next indexes the remaining try order after a failure.
type dialPlan struct {
	addrs []netip.AddrPort
	next  int
}

var lanPrefixes = []netip.Prefix{
	netip.MustParsePrefix("10.0.0.0/8"),
	netip.MustParsePrefix("172.16.0.0/12"),
	netip.MustParsePrefix("192.168.0.0/16"),
}

func isRFC1918Addr(addr netip.Addr) bool {
	if !addr.Is4() {
		return false
	}
	for _, prefix := range lanPrefixes {
		if prefix.Contains(addr) {
			return true
		}
	}
	return false
}

func isLanCandidate(candidate netip.AddrPort, own []netip.AddrPort) bool {
	addr := candidate.Addr()
	if !addr.Is4() || candidate.Port() == 0 || !isRFC1918Addr(addr) {
		return false
	}
	return !slices.Contains(own, candidate)
}

func lanCandidatesFromAddrs(addrs []netip.Addr, port uint16) []netip.AddrPort {
	if port == 0 {
		return nil
	}
	candidates := make([]netip.AddrPort, 0, envelope.MaxLanCandidates)
	for _, addr := range addrs {
		candidate := netip.AddrPortFrom(addr, port)
		if isLanCandidate(candidate, nil) &&
			!slices.Contains(candidates, candidate) {
			candidates = append(candidates, candidate)
		}
		if len(candidates) == envelope.MaxLanCandidates {
			break
		}
	}
	return candidates
}

func collectLanCandidates(port uint16) []netip.AddrPort {
	interfaces, err := net.Interfaces()
	if err != nil {
		log.Warn("LAN candidate collection failed", "error", err)
		return nil
	}
	addrs := make([]netip.Addr, 0, envelope.MaxLanCandidates)
	for _, iface := range interfaces {
		addrs = append(addrs, interfaceAddrs(iface)...)
	}
	return lanCandidatesFromAddrs(addrs, port)
}

// listenPort returns the bound UDP port, falling back to the
// requested port for sockets without a bound local address.
func (s *Server) listenPort() uint16 {
	if s.Conn == nil {
		return s.fallbackPort()
	}
	udpAddr, ok := s.Conn.LocalAddr().(*net.UDPAddr)
	if !ok || udpAddr.Port == 0 {
		return s.fallbackPort()
	}
	return uint16(udpAddr.Port)
}

func (s *Server) fallbackPort() uint16 {
	if s.Port == 0 || s.Port > 65535 {
		return 0
	}
	return uint16(s.Port)
}

// ownLanCandidates returns the announced LAN candidates: the
// test override when set, otherwise a fresh interface scan so
// address changes apply without a restart.
func (s *Server) ownLanCandidates() []netip.AddrPort {
	if s.lanCandidates != nil {
		return s.lanCandidates
	}
	return collectLanCandidates(s.listenPort())
}

func interfaceAddrs(iface net.Interface) []netip.Addr {
	if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
		return nil
	}
	rawAddrs, err := iface.Addrs()
	if err != nil {
		return nil
	}
	addrs := make([]netip.Addr, 0, len(rawAddrs))
	for _, rawAddr := range rawAddrs {
		ipNet, ok := rawAddr.(*net.IPNet)
		if !ok {
			continue
		}
		if parsed, err := netip.ParseAddr(ipNet.IP.String()); err == nil {
			addrs = append(addrs, parsed)
		}
	}
	return addrs
}

func commonPrefixBits(first, second netip.Addr) int {
	if !first.Is4() || !second.Is4() {
		return 0
	}
	first4 := first.As4()
	second4 := second.As4()
	for index := range first4 {
		xor := first4[index] ^ second4[index]
		if xor != 0 {
			return index*8 + bits.LeadingZeros8(xor)
		}
	}
	return 32
}

func lanPrefixScore(addr netip.Addr, ownIPs []netip.Addr) int {
	best := 0
	for _, ownIP := range ownIPs {
		if score := commonPrefixBits(addr, ownIP); score > best {
			best = score
		}
	}
	return best
}

func sortLanCandidates(candidates []netip.AddrPort,
	ownIPs []netip.Addr,
) []netip.AddrPort {
	sorted := append([]netip.AddrPort(nil), candidates...)
	slices.SortStableFunc(sorted, func(first, second netip.AddrPort) int {
		firstScore := lanPrefixScore(first.Addr(), ownIPs)
		secondScore := lanPrefixScore(second.Addr(), ownIPs)
		return cmp.Compare(secondScore, firstScore)
	})
	return sorted
}

func filterLanCandidates(candidates []netip.AddrPort,
	own []netip.AddrPort,
) []netip.AddrPort {
	filtered := make([]netip.AddrPort, 0, envelope.MaxLanCandidates)
	for _, candidate := range candidates {
		if isLanCandidate(candidate, own) &&
			!slices.Contains(filtered, candidate) {
			filtered = append(filtered, candidate)
		}
		if len(filtered) == envelope.MaxLanCandidates {
			break
		}
	}
	return filtered
}

func addrPortOf(addr *net.UDPAddr) (netip.AddrPort, bool) {
	if addr == nil || addr.IP == nil || addr.Port == 0 || addr.Port > 65535 {
		return netip.AddrPort{}, false
	}
	parsed, ok := netip.AddrFromSlice(addr.IP)
	if !ok {
		return netip.AddrPort{}, false
	}
	return netip.AddrPortFrom(parsed.Unmap(), uint16(addr.Port)), true
}

func udpAddrOf(addrPort netip.AddrPort) *net.UDPAddr {
	return &net.UDPAddr{
		IP:   net.IP(addrPort.Addr().AsSlice()),
		Port: int(addrPort.Port()),
	}
}

func udpAddrsToAddrPorts(addrs []*net.UDPAddr) []netip.AddrPort {
	ports := make([]netip.AddrPort, 0, len(addrs))
	for _, addr := range addrs {
		if port, ok := addrPortOf(addr); ok {
			ports = append(ports, port)
		}
	}
	return ports
}

func (s *Server) ownIPs() []netip.Addr {
	ips := make([]netip.Addr, 0, len(s.lanCandidates))
	for _, candidate := range s.ownLanCandidates() {
		ips = append(ips, candidate.Addr())
	}
	return ips
}

func clampDialNext(next int, addrs []netip.AddrPort) int {
	if next >= len(addrs) {
		return len(addrs) - 1
	}
	return next
}

func mergeDialCandidates(plan *dialPlan,
	filtered []netip.AddrPort,
) []netip.AddrPort {
	merged := append([]netip.AddrPort(nil), filtered...)
	if plan == nil {
		return merged
	}
	for _, existing := range plan.addrs {
		if !slices.Contains(merged, existing) {
			merged = append(merged, existing)
		}
	}
	return merged
}

func (s *Server) rememberDialPlan(publicAddr netip.AddrPort,
	candidates []netip.AddrPort,
) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rememberDialPlanLocked(publicAddr, candidates)
}

func (s *Server) rememberDialPlanLocked(publicAddr netip.AddrPort,
	candidates []netip.AddrPort,
) {
	if s.dialPlans == nil {
		s.dialPlans = make(map[netip.AddrPort]*dialPlan)
	}
	filtered := filterLanCandidates(candidates, s.ownLanCandidates())
	merged := mergeDialCandidates(s.dialPlans[publicAddr], filtered)
	merged = slices.DeleteFunc(merged, func(candidate netip.AddrPort) bool {
		return candidate == publicAddr
	})
	plan := &dialPlan{
		addrs: append(sortLanCandidates(merged, s.ownIPs()), publicAddr),
	}
	if existing := s.dialPlans[publicAddr]; existing != nil {
		plan.next = clampDialNext(existing.next, plan.addrs)
	}
	s.dialPlans[publicAddr] = plan
}

func (s *Server) plannedDialAddr(addr *net.UDPAddr) *net.UDPAddr {
	publicAddr, ok := addrPortOf(addr)
	if !ok {
		return addr
	}
	planned := s.dialAddrFor(publicAddr)
	if planned == publicAddr {
		return addr
	}
	return udpAddrOf(planned)
}

func (s *Server) dialAddrFor(publicAddr netip.AddrPort) netip.AddrPort {
	s.mu.RLock()
	defer s.mu.RUnlock()
	plan := s.dialPlans[publicAddr]
	if plan == nil || len(plan.addrs) == 0 {
		return publicAddr
	}
	return plan.addrs[clampDialNext(plan.next, plan.addrs)]
}

func (s *Server) findDialPlanLocked(addr netip.AddrPort) (
	netip.AddrPort, *dialPlan, int, bool,
) {
	for publicAddr, plan := range s.dialPlans {
		if index := slices.Index(plan.addrs, addr); index >= 0 {
			return publicAddr, plan, index, true
		}
	}
	return netip.AddrPort{}, nil, 0, false
}

func (s *Server) noteDialSuccess(addr netip.AddrPort) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, plan, index, ok := s.findDialPlanLocked(addr); ok {
		plan.next = index
	}
}

// advanceDialPlanLocked abandons the failed entry and inserts the
// next untried candidate from its plan: the remembered try index,
// or the one after the failing address when they coincide (an
// entry dialed by plain gossip sits on the public tail while the
// LAN head is still untried).
func nextDialIndex(plan *dialPlan, index int) (int, bool) {
	nextIndex := plan.next
	if nextIndex == index {
		nextIndex++
	}
	if nextIndex >= len(plan.addrs) {
		return 0, false
	}
	return nextIndex, true
}

func (s *Server) advanceDialPlanLocked(key netip.AddrPort, oldPeer *peer,
	now time.Time,
) *net.UDPAddr {
	publicAddr, plan, index, ok := s.findDialPlanLocked(key)
	if !ok {
		return nil
	}
	nextIndex, hasNext := nextDialIndex(plan, index)
	if !hasNext {
		delete(s.dialPlans, publicAddr)
		return nil
	}
	nextAddr := plan.addrs[nextIndex]
	plan.next = nextIndex
	s.unindexPeerLocked(key, oldPeer)
	delete(s.peers, key)
	return s.insertFallbackPeerLocked(nextAddr, oldPeer, now)
}

func (s *Server) insertFallbackPeerLocked(nextAddr netip.AddrPort,
	oldPeer *peer, now time.Time,
) *net.UDPAddr {
	if _, exists := s.peers[nextAddr]; exists {
		return nil
	}
	s.peers[nextAddr] = &peer{
		addr: udpAddrOf(nextAddr), name: oldPeer.name, mode: oldPeer.mode,
		pubKey: oldPeer.pubKey, helloRetries: 1, lastActivity: now,
	}
	return udpAddrOf(nextAddr)
}

func (s *Server) learnHelloCandidates(remote *net.UDPAddr,
	candidates []netip.AddrPort,
) {
	if len(candidates) == 0 {
		return
	}
	remoteAddr, ok := addrPortOf(remote)
	if !ok {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if publicAddr, _, _, found := s.findDialPlanLocked(remoteAddr); found {
		s.rememberDialPlanLocked(publicAddr, candidates)
		return
	}
	s.rememberDialPlanLocked(remoteAddr, candidates)
}

func (s *Server) hasAnyPlanPeer(publicAddr netip.AddrPort) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	plan := s.dialPlans[publicAddr]
	if plan == nil {
		return false
	}
	for _, addr := range plan.addrs {
		if _, exists := s.peers[addr]; exists {
			return true
		}
	}
	return false
}

func (s *Server) handlePeerListLan(remote *net.UDPAddr,
	env *envelope.Envelope,
) {
	_, entries, err := envelope.DecodePeerListLan(env.Payload)
	if err != nil {
		log.Warn("peer LAN list decode failed", "remote", remote.String(),
			"error", err)
		return
	}
	for _, entry := range entries {
		s.learnLanGossipEntry(remote, entry)
	}
}

// isOwnGossipAddr reports whether a gossip public address is one
// of this node's own addresses (advertised, LAN candidate, or
// loopback bound port), so relayed self-entries never dial home.
func (s *Server) isOwnGossipAddr(publicAddr netip.AddrPort) bool {
	if slices.Contains(s.ownLanCandidates(), publicAddr) {
		return true
	}
	own, ownOK := addrPortOf(s.advertisedAddr())
	if ownOK && own == publicAddr {
		return true
	}
	if !publicAddr.Addr().IsLoopback() || s.Conn == nil {
		return false
	}
	localAddr, isUDP := s.Conn.LocalAddr().(*net.UDPAddr)
	if !isUDP {
		return false
	}
	bound, boundOK := addrPortOf(localAddr)
	return boundOK && bound.Port() == publicAddr.Port()
}

func (s *Server) learnLanGossipEntry(remote *net.UDPAddr,
	entry envelope.PeerLanEntry,
) {
	publicAddr, ok := addrPortOf(entry.Addr)
	if !ok || s.isSelf(entry.Addr) || s.isOwnGossipAddr(publicAddr) {
		return
	}
	s.rememberDialPlan(publicAddr,
		udpAddrsToAddrPorts(entry.Candidates))
	if s.hasAnyPlanPeer(publicAddr) {
		return
	}
	if err := s.connect(publicAddr.String(), true); err != nil {
		log.Debug("LAN gossip connect failed", "remote", remote.String(),
			"error", err)
	}
}

func lanRecordSize(addr netip.AddrPort) int {
	return lanRecordFixed + len(addr.Addr().AsSlice())
}

func (s *Server) planPeerConnected(plan *dialPlan) bool {
	for _, addr := range plan.addrs {
		if peer := s.peers[addr]; peer != nil && peer.connected {
			return true
		}
	}
	return false
}

func sharesLanWith(publicAddr, recipientAddr netip.AddrPort) bool {
	recipientIP := recipientAddr.Addr().Unmap()
	if recipientIP.IsPrivate() || recipientIP.IsLoopback() {
		return true
	}
	return publicAddr.Addr().Unmap() == recipientIP
}

func (s *Server) lanEntryFor(publicAddr netip.AddrPort, plan *dialPlan,
	recipientAddr netip.AddrPort,
) (envelope.PeerLanEntry, int, bool) {
	if plan == nil || !s.planPeerConnected(plan) ||
		!sharesLanWith(publicAddr, recipientAddr) {
		return envelope.PeerLanEntry{}, 0, false
	}
	entry := envelope.PeerLanEntry{Addr: udpAddrOf(publicAddr)}
	size := lanListHeaderSize + lanRecordSize(publicAddr) + 1
	for _, candidate := range plan.addrs {
		if candidate == publicAddr {
			continue
		}
		entry.Candidates = append(entry.Candidates, udpAddrOf(candidate))
		size += lanRecordSize(candidate)
	}
	return entry, size, true
}

func sortLanEntries(entries []envelope.PeerLanEntry) {
	slices.SortFunc(entries, func(first, second envelope.PeerLanEntry) int {
		return cmp.Compare(first.Addr.String(), second.Addr.String())
	})
}

func (s *Server) sharedLanEntries(remote *net.UDPAddr) []envelope.PeerLanEntry {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.sharedLanEntriesLocked(remote)
}

func (s *Server) sharedLanEntriesLocked(
	remote *net.UDPAddr,
) []envelope.PeerLanEntry {
	recipientAddr, ok := addrPortOf(remote)
	if !ok {
		return nil
	}
	entries := s.collectLanEntriesLocked(recipientAddr)
	sortLanEntries(entries)
	return entries
}

func (s *Server) collectLanEntriesLocked(
	recipientAddr netip.AddrPort,
) []envelope.PeerLanEntry {
	entries := make([]envelope.PeerLanEntry, 0, len(s.dialPlans))
	size := lanListHeaderSize
	for publicAddr, plan := range s.dialPlans {
		entry, entrySize, shared := s.lanEntryFor(
			publicAddr, plan, recipientAddr)
		if !shared {
			continue
		}
		size += entrySize
		if size > envelope.MaxPeerLanPayloadSize {
			break
		}
		entries = append(entries, entry)
	}
	return entries
}
