package mesh

import (
	"bytes"
	"crypto/ed25519"
	"net"
	"net/netip"
	"strconv"
	"testing"
	"time"

	"github.com/Yarg-mirror/muh/src/identity"
)

func lanTestAddrPort(ip string, port uint16) netip.AddrPort {
	return netip.AddrPortFrom(netip.MustParseAddr(ip), port)
}

func lanTestUDP(ip string, port int) *net.UDPAddr {
	return &net.UDPAddr{IP: net.ParseIP(ip), Port: port}
}

func TestOwnLanCandidatesOverrideAndDynamic(t *testing.T) {
	override := []netip.AddrPort{lanTestAddrPort("192.168.1.20", 34568)}
	srv := &Server{lanCandidates: override}
	if got := srv.ownLanCandidates(); len(got) != 1 || got[0] != override[0] {
		t.Fatalf("override candidates = %v, want %v", got, override)
	}
	dynamic := &Server{Port: 34568}
	for _, candidate := range dynamic.ownLanCandidates() {
		if !isRFC1918Addr(candidate.Addr()) || candidate.Port() != 34568 {
			t.Fatalf("dynamic candidate %v violates filter or port", candidate)
		}
	}
}

func TestLanCandidatesFromAddrsFiltersAndCaps(t *testing.T) {
	addrs := []netip.Addr{
		netip.MustParseAddr("127.0.0.1"),
		netip.MustParseAddr("169.254.1.1"),
		netip.MustParseAddr("8.8.8.8"),
		netip.MustParseAddr("192.168.1.20"),
		netip.MustParseAddr("10.0.0.8"),
		netip.MustParseAddr("172.16.0.5"),
		netip.MustParseAddr("192.168.1.20"),
		netip.MustParseAddr("fd00::1"),
		netip.MustParseAddr("192.168.1.21"),
		netip.MustParseAddr("192.168.1.22"),
	}
	got := lanCandidatesFromAddrs(addrs, 34568)
	want := []netip.AddrPort{
		lanTestAddrPort("192.168.1.20", 34568),
		lanTestAddrPort("10.0.0.8", 34568),
		lanTestAddrPort("172.16.0.5", 34568),
		lanTestAddrPort("192.168.1.21", 34568),
	}
	if len(got) != len(want) {
		t.Fatalf("candidates = %v, want %v", got, want)
	}
	for index := range want {
		if got[index] != want[index] {
			t.Fatalf("candidates = %v, want %v", got, want)
		}
	}
}

func TestSortLanCandidatesByCommonPrefix(t *testing.T) {
	own := []netip.Addr{netip.MustParseAddr("192.168.1.50")}
	got := sortLanCandidates([]netip.AddrPort{
		lanTestAddrPort("10.0.0.8", 34568),
		lanTestAddrPort("192.168.2.20", 34568),
		lanTestAddrPort("192.168.1.20", 34568),
	}, own)
	want := []netip.AddrPort{
		lanTestAddrPort("192.168.1.20", 34568),
		lanTestAddrPort("192.168.2.20", 34568),
		lanTestAddrPort("10.0.0.8", 34568),
	}
	if len(got) != len(want) {
		t.Fatalf("sorted = %v, want %v", got, want)
	}
	for index := range want {
		if got[index] != want[index] {
			t.Fatalf("sorted = %v, want %v", got, want)
		}
	}
}

func TestFilterLanCandidatesDropsOwnNonPrivateAndDupes(t *testing.T) {
	own := []netip.AddrPort{lanTestAddrPort("192.168.1.50", 34568)}
	got := filterLanCandidates([]netip.AddrPort{
		lanTestAddrPort("192.168.1.50", 34568),
		lanTestAddrPort("203.0.113.7", 34568),
		lanTestAddrPort("127.0.0.1", 34568),
		lanTestAddrPort("192.168.1.20", 34568),
		lanTestAddrPort("192.168.1.20", 34568),
	}, own)
	if len(got) != 1 || got[0] != lanTestAddrPort("192.168.1.20", 34568) {
		t.Fatalf("filtered = %v, want only 192.168.1.20:34568", got)
	}
}

func TestRememberDialPlanOrdersWithPublicLast(t *testing.T) {
	srv := &Server{
		lanCandidates: []netip.AddrPort{lanTestAddrPort("192.168.1.50", 34568)},
	}
	publicAddr := lanTestAddrPort("203.0.113.7", 34568)
	srv.rememberDialPlan(publicAddr, []netip.AddrPort{
		lanTestAddrPort("10.0.0.8", 34568),
		lanTestAddrPort("192.168.1.20", 34568),
		lanTestAddrPort("192.168.1.50", 34568),
		publicAddr,
	})
	plan := srv.dialPlans[publicAddr]
	if plan == nil {
		t.Fatalf("no dial plan remembered")
	}
	want := []netip.AddrPort{
		lanTestAddrPort("192.168.1.20", 34568),
		lanTestAddrPort("10.0.0.8", 34568),
		publicAddr,
	}
	if len(plan.addrs) != len(want) {
		t.Fatalf("plan = %v, want %v", plan.addrs, want)
	}
	for index := range want {
		if plan.addrs[index] != want[index] {
			t.Fatalf("plan = %v, want %v", plan.addrs, want)
		}
	}
	if got := srv.dialAddrFor(publicAddr); got != want[0] {
		t.Fatalf("dialAddrFor = %v, want %v", got, want[0])
	}
}

func TestPendingExhaustionAdvancesToNextCandidate(t *testing.T) {
	dead := lanTestAddrPort("192.168.1.20", 34568)
	good := lanTestAddrPort("203.0.113.7", 34568)
	now := time.Now()
	srv := &Server{
		peers: map[netip.AddrPort]*peer{
			dead: {
				addr:         lanTestUDP("192.168.1.20", 34568),
				helloRetries: maxHelloRetries,
				lastActivity: now.Add(-time.Hour),
			},
		},
		dialPlans: map[netip.AddrPort]*dialPlan{
			good: {addrs: []netip.AddrPort{dead, good}, next: 0},
		},
	}
	checks := srv.collectPeerChecks(now, 25*time.Second)
	if len(checks.hellos) != 1 || checks.hellos[0].String() != good.String() {
		t.Fatalf("hellos = %v, want next candidate %v", checks.hellos, good)
	}
	if _, exists := srv.peers[dead]; exists {
		t.Fatalf("dead candidate entry still present")
	}
	if _, exists := srv.peers[good]; !exists {
		t.Fatalf("next candidate entry missing")
	}
	if plan := srv.dialPlans[good]; plan == nil || plan.next != 1 {
		t.Fatalf("plan = %+v, want next=1", plan)
	}
}

// TestPendingExhaustionFallsBackToUntriedLanHead covers the entry
// created by plain gossip before any LAN plan existed: the public
// address (last in the plan) fails first, and failover must then
// try the untried LAN head instead of abandoning the peer.
func TestPendingExhaustionFallsBackToUntriedLanHead(t *testing.T) {
	lanAddr := lanTestAddrPort("192.168.1.20", 34568)
	publicAddr := lanTestAddrPort("203.0.113.7", 34568)
	now := time.Now()
	srv := &Server{
		peers: map[netip.AddrPort]*peer{
			publicAddr: {
				addr:         lanTestUDP("203.0.113.7", 34568),
				helloRetries: maxHelloRetries,
				lastActivity: now.Add(-time.Hour),
			},
		},
		dialPlans: map[netip.AddrPort]*dialPlan{
			publicAddr: {addrs: []netip.AddrPort{lanAddr, publicAddr}, next: 0},
		},
	}
	checks := srv.collectPeerChecks(now, 25*time.Second)
	if len(checks.hellos) != 1 || checks.hellos[0].String() != lanAddr.String() {
		t.Fatalf("hellos = %v, want LAN head %v", checks.hellos, lanAddr)
	}
	if _, exists := srv.peers[lanAddr]; !exists {
		t.Fatalf("LAN head entry missing")
	}
	if plan := srv.dialPlans[publicAddr]; plan == nil || plan.next != 0 {
		t.Fatalf("plan = %+v, want next=0 kept", plan)
	}
}

// TestPendingAbandonUnindexesDirectory pins the directory
// cleanup on plan advance: a stale fingerprint mapping would
// block SEARCH_PEER and misroute fingerprint sends.
func TestPendingAbandonUnindexesDirectory(t *testing.T) {
	dead := lanTestAddrPort("192.168.1.20", 34568)
	good := lanTestAddrPort("203.0.113.7", 34568)
	pubKey := ed25519.PublicKey(bytes.Repeat([]byte{3}, ed25519.PublicKeySize))
	fingerprint := identity.FingerprintOf(pubKey)
	now := time.Now()
	srv := &Server{
		peers: map[netip.AddrPort]*peer{
			dead: {
				addr:         lanTestUDP("192.168.1.20", 34568),
				pubKey:       pubKey,
				helloRetries: maxHelloRetries,
				lastActivity: now.Add(-time.Hour),
			},
		},
		directory: map[identity.Fingerprint]netip.AddrPort{
			fingerprint: dead,
		},
		dialPlans: map[netip.AddrPort]*dialPlan{
			good: {addrs: []netip.AddrPort{dead, good}, next: 0},
		},
	}
	checks := srv.collectPeerChecks(now, 25*time.Second)
	if len(checks.hellos) != 1 || checks.hellos[0].String() != good.String() {
		t.Fatalf("hellos = %v, want advance to %v", checks.hellos, good)
	}
	if _, exists := srv.directory[fingerprint]; exists {
		t.Fatalf("directory still maps abandoned peer fingerprint")
	}
}

func TestConnectedDropAdvancesToNextCandidate(t *testing.T) {
	dead := lanTestAddrPort("192.168.1.20", 34568)
	good := lanTestAddrPort("203.0.113.7", 34568)
	pubKey := make([]byte, 32)
	for index := range pubKey {
		pubKey[index] = byte(index + 1)
	}
	now := time.Now()
	srv := &Server{
		peers: map[netip.AddrPort]*peer{
			dead: {
				addr:         lanTestUDP("192.168.1.20", 34568),
				pubKey:       pubKey,
				connected:    true,
				lastActivity: now.Add(-time.Hour),
			},
		},
		dialPlans: map[netip.AddrPort]*dialPlan{
			good: {addrs: []netip.AddrPort{dead, good}, next: 0},
		},
	}
	checks := srv.collectPeerChecks(now, 25*time.Second)
	if len(checks.hellos) != 1 || checks.hellos[0].String() != good.String() {
		t.Fatalf("hellos = %v, want next candidate %v", checks.hellos, good)
	}
	next := srv.peers[good]
	if next == nil || next.connected || len(next.pubKey) != len(pubKey) {
		t.Fatalf("next entry = %+v, want pending entry with copied key", next)
	}
}

func TestSharedLanEntriesOnlySamePublicIP(t *testing.T) {
	pubB := lanTestAddrPort("203.0.113.7", 34568)
	pubC := lanTestAddrPort("198.51.100.9", 34568)
	lanB := lanTestAddrPort("192.168.1.20", 34568)
	lanC := lanTestAddrPort("192.168.1.30", 34568)
	srv := &Server{
		peers: map[netip.AddrPort]*peer{
			pubB: {addr: lanTestUDP("203.0.113.7", 34568), connected: true},
			pubC: {addr: lanTestUDP("198.51.100.9", 34568), connected: true},
		},
		dialPlans: map[netip.AddrPort]*dialPlan{
			pubB: {addrs: []netip.AddrPort{lanB, pubB}},
			pubC: {addrs: []netip.AddrPort{lanC, pubC}},
		},
	}
	sameNet := srv.sharedLanEntries(lanTestUDP("203.0.113.7", 34569))
	if len(sameNet) != 1 || sameNet[0].Addr.String() != pubB.String() ||
		len(sameNet[0].Candidates) != 1 ||
		sameNet[0].Candidates[0].String() != lanB.String() {
		t.Fatalf("same public IP entries = %+v, want B with LAN candidate", sameNet)
	}
	otherNet := srv.sharedLanEntries(lanTestUDP("198.51.100.9", 34569))
	if len(otherNet) != 1 || otherNet[0].Addr.String() != pubC.String() {
		t.Fatalf("other public IP entries = %+v, want C only", otherNet)
	}
	lanRemote := srv.sharedLanEntries(lanTestUDP("192.168.1.99", 34568))
	if len(lanRemote) != 2 {
		t.Fatalf("private remote entries = %d, want 2", len(lanRemote))
	}
}

func TestLearnPeerRejectsOwnFingerprint(t *testing.T) {
	srv, err := New(0, "selftest", ModeNode)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer srv.Close()
	remote := lanTestUDP("192.168.1.99", 34568)
	outcome := srv.learnPeer(remote, "self", ModeNode, 0, srv.OwnPublicKey())
	if outcome == peerOutcomeAdded || outcome == peerOutcomeUpdated {
		t.Fatalf("own fingerprint outcome = %v, want rejection", outcome)
	}
	srv.mu.RLock()
	_, exists := srv.peers[endpointKey(remote)]
	srv.mu.RUnlock()
	if exists {
		t.Fatalf("own fingerprint created a peer entry")
	}
}

func boundPortForTest(srv *Server) int {
	return srv.Conn.LocalAddr().(*net.UDPAddr).Port
}

func waitDialPlanForTest(t *testing.T, srv *Server, public, head netip.AddrPort) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		srv.mu.RLock()
		plan := srv.dialPlans[public]
		srv.mu.RUnlock()
		if plan != nil && len(plan.addrs) != 0 && plan.addrs[0] == head {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("dial plan for %v with head %v never appeared", public, head)
}

func waitDirectoryForTest(t *testing.T, srv *Server, fingerprint identity.Fingerprint, want netip.AddrPort) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		srv.mu.RLock()
		got, ok := srv.directory[fingerprint]
		srv.mu.RUnlock()
		if ok && got == want {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("directory[%v] never became %v", fingerprint, want)
}

// TestLanConnectViaEntryGossip proves the hairpin scenario on one
// host: B and A both reach the public entry E over loopback (same
// observed public IP), E relays B's LAN candidates in gossip, and
// A then dials B over the LAN candidate instead of the public addr.
func TestLanConnectViaEntryGossip(t *testing.T) {
	entry, err := New(0, "entry", ModeHeadless)
	if err != nil {
		t.Fatalf("New entry: %v", err)
	}
	defer entry.Close()
	nodeA, err := New(0, "node-a", ModeNode)
	if err != nil {
		t.Fatalf("New A: %v", err)
	}
	defer nodeA.Close()
	nodeB, err := New(0, "node-b", ModeNode)
	if err != nil {
		t.Fatalf("New B: %v", err)
	}
	defer nodeB.Close()
	go entry.Serve()
	go nodeA.Serve()
	go nodeB.Serve()

	bPort := boundPortForTest(nodeB)
	bPublic := lanTestAddrPort("127.0.0.1", uint16(bPort))
	nodeBCandidates := nodeB.ownLanCandidates()
	if len(nodeBCandidates) == 0 {
		t.Skip("no private LAN candidate on test host")
	}
	bLan := nodeBCandidates[0]
	entryAddr := net.JoinHostPort("127.0.0.1", strconv.Itoa(boundPortForTest(entry)))
	if err := nodeB.Connect(entryAddr); err != nil {
		t.Fatalf("B connect entry: %v", err)
	}
	bFingerprint := helloFingerprint(nodeB.OwnPublicKey())
	waitDirectoryForTest(t, entry, bFingerprint, bPublic)
	if err := nodeA.Connect(entryAddr); err != nil {
		t.Fatalf("A connect entry: %v", err)
	}
	waitDialPlanForTest(t, nodeA, bPublic, bLan)

	nodeA.mu.Lock()
	for key := range nodeA.peers {
		if key.Port() == bPublic.Port() {
			delete(nodeA.peers, key)
		}
	}
	delete(nodeA.directory, bFingerprint)
	// Simulate the hairpin case: the public dial never succeeded,
	// so the plan still points at its LAN head.
	if plan := nodeA.dialPlans[bPublic]; plan != nil {
		plan.next = 0
	}
	nodeA.mu.Unlock()
	if err := nodeA.connect(bPublic.String(), true); err != nil {
		t.Fatalf("A reconnect B: %v", err)
	}
	waitDirectoryForTest(t, nodeA, bFingerprint, bLan)
}
