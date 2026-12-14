package envelope

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"net"
)

// MaxSharedPeers caps the peer addresses carried by PEERS and PEERS_ACK.
// At 19 bytes per IPv6 record the payload stays well below BinaryMaxPayload.
const MaxSharedPeers = 50

// MaxPeerLanPayloadSize bounds a PEERS_LAN payload, LAN entries included.
const MaxPeerLanPayloadSize = 1000

const ipv6AddrSize = 16

// Peer list payload: [total u16][listed u8][records...].
// Each record: [family u8][port u16][ip 4 or ipv6AddrSize bytes].
const (
	peerListHeaderSize   = 3
	peerRecordHeaderSize = 3
	familyIPv4           = 4
	familyIPv6           = 6
)

type peerRecord struct {
	family byte
	ip     []byte
	port   int
}

// EncodePeerList builds a PEERS or PEERS_ACK payload.
func EncodePeerList(total int, addrs []*net.UDPAddr) ([]byte, error) {
	count, err := peerCountToU16(total)
	if err != nil {
		return nil, err
	}
	if len(addrs) > MaxSharedPeers {
		return nil, fmt.Errorf("peer list exceeds %d addresses", MaxSharedPeers)
	}
	records, err := collectPeerRecords(addrs)
	if err != nil {
		return nil, err
	}
	return encodePeerRecords(count, records), nil
}

// collectPeerRecords validates IPs (first pass) then ports (second pass),
// matching original error precedence; max payload 953 stays under 1150.
func collectPeerRecords(addrs []*net.UDPAddr) ([]peerRecord, error) {
	records := make([]peerRecord, len(addrs))
	for i, addr := range addrs {
		family, ip, err := peerIP(addr)
		if err != nil {
			return nil, err
		}
		records[i] = peerRecord{family: family, ip: ip, port: addr.Port}
	}
	for _, addr := range addrs {
		if err := validatePeerPort(addr); err != nil {
			return nil, err
		}
	}
	return records, nil
}

func encodePeerRecords(count uint16, records []peerRecord) []byte {
	size := peerListHeaderSize
	for _, rec := range records {
		size += peerRecordHeaderSize + len(rec.ip)
	}
	out := make([]byte, peerListHeaderSize, size)
	binary.BigEndian.PutUint16(out[0:2], count)
	out[2] = byte(len(records))
	for _, rec := range records {
		out = append(out, encodePeerRecord(rec)...)
	}
	return out
}

func encodePeerRecord(rec peerRecord) []byte {
	encoded := []byte{rec.family}
	encoded = binary.BigEndian.AppendUint16(encoded, uint16(rec.port))
	return append(encoded, rec.ip...)
}

func encodePackedPeerRecord(addr *net.UDPAddr) ([]byte, error) {
	family, ip, err := peerIP(addr)
	if err != nil {
		return nil, err
	}
	if err := validatePeerPort(addr); err != nil {
		return nil, err
	}
	return encodePeerRecord(peerRecord{family: family, ip: ip, port: addr.Port}), nil
}

// PeerLanEntry is one PEERS_LAN record: a peer's public address
// plus its announced LAN candidates (possibly none).
type PeerLanEntry struct {
	Addr       *net.UDPAddr
	Candidates []*net.UDPAddr
}

// EncodePeerListLan builds a PEERS_LAN payload: peer list header,
// then per entry a public record, a candidate count and candidate
// records in the same record format.
func EncodePeerListLan(total int, entries []PeerLanEntry) ([]byte, error) {
	out, err := peerLanHeader(total, entries)
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		encoded, err := encodePeerLanEntry(entry)
		if err != nil {
			return nil, err
		}
		out = append(out, encoded...)
	}
	if len(out) > MaxPeerLanPayloadSize {
		return nil, fmt.Errorf("peer LAN list payload too large: %d bytes", len(out))
	}
	return out, nil
}

func peerLanHeader(total int, entries []PeerLanEntry) ([]byte, error) {
	count, err := peerCountToU16(total)
	if err != nil {
		return nil, err
	}
	if len(entries) > MaxSharedPeers {
		return nil, fmt.Errorf("peer LAN list exceeds %d entries", MaxSharedPeers)
	}
	out := make([]byte, peerListHeaderSize)
	binary.BigEndian.PutUint16(out[0:2], count)
	out[2] = byte(len(entries))
	return out, nil
}

func encodePeerLanEntry(entry PeerLanEntry) ([]byte, error) {
	if len(entry.Candidates) > MaxLanCandidates {
		return nil, fmt.Errorf("peer LAN entry exceeds %d candidates", MaxLanCandidates)
	}
	encoded, err := encodePackedPeerRecord(entry.Addr)
	if err != nil {
		return nil, err
	}
	encoded = append(encoded, byte(len(entry.Candidates)))
	for _, candidate := range entry.Candidates {
		record, err := encodePackedPeerRecord(candidate)
		if err != nil {
			return nil, err
		}
		encoded = append(encoded, record...)
	}
	return encoded, nil
}

// DecodePeerListLan parses a PEERS_LAN payload.
func DecodePeerListLan(payload []byte) (int, []PeerLanEntry, error) {
	total, listed, err := peerLanListHeader(payload)
	if err != nil {
		return 0, nil, err
	}
	entries, rest, err := decodePeerLanEntries(
		payload[peerListHeaderSize:], listed)
	if err != nil {
		return 0, nil, err
	}
	if len(rest) != 0 {
		return 0, nil, fmt.Errorf("peer LAN list has %d trailing bytes", len(rest))
	}
	return total, entries, nil
}

func peerLanListHeader(payload []byte) (int, int, error) {
	if !(len(payload) >= peerListHeaderSize) {
		return 0, 0, fmt.Errorf("peer LAN list payload too short: %d bytes",
			len(payload))
	}
	total := int(binary.BigEndian.Uint16(payload[0:2]))
	listed := int(payload[2])
	if listed > MaxSharedPeers {
		return 0, 0, fmt.Errorf("peer LAN list exceeds %d entries",
			MaxSharedPeers)
	}
	return total, listed, nil
}

func decodePeerLanEntries(rest []byte, listed int) ([]PeerLanEntry, []byte, error) {
	entries := make([]PeerLanEntry, 0, listed)
	for range listed {
		entry, consumed, err := decodePeerLanEntry(rest)
		if err != nil {
			return nil, nil, err
		}
		entries = append(entries, entry)
		rest = rest[consumed:]
	}
	return entries, rest, nil
}

func decodePeerLanEntry(rest []byte) (PeerLanEntry, int, error) {
	publicAddr, consumed, err := decodePeerRecord(rest)
	if err != nil {
		return PeerLanEntry{}, 0, err
	}
	rest = rest[consumed:]
	if len(rest) == 0 {
		return PeerLanEntry{}, 0, errors.New("peer LAN entry truncated")
	}
	entry := PeerLanEntry{Addr: publicAddr}
	candidates, used, err := decodeLanCandidates(rest)
	if err != nil {
		return PeerLanEntry{}, 0, err
	}
	entry.Candidates = candidates
	return entry, consumed + used, nil
}

func decodeLanCandidates(rest []byte) ([]*net.UDPAddr, int, error) {
	candCount := int(rest[0])
	if candCount > MaxLanCandidates {
		return nil, 0, fmt.Errorf("peer LAN entry exceeds %d candidates",
			MaxLanCandidates)
	}
	candidates := make([]*net.UDPAddr, 0, candCount)
	consumed := 1
	for range candCount {
		candidate, used, err := decodePeerRecord(rest[consumed:])
		if err != nil {
			return nil, 0, err
		}
		candidates = append(candidates, candidate)
		consumed += used
	}
	return candidates, consumed, nil
}

// DecodePeerList parses a PEERS or PEERS_ACK payload.
func DecodePeerList(payload []byte) (int, []*net.UDPAddr, error) {
	if len(payload) < peerListHeaderSize {
		return 0, nil, fmt.Errorf("peer list payload too short: %d bytes",
			len(payload))
	}
	total := int(binary.BigEndian.Uint16(payload[0:2]))
	listed := int(payload[2])
	if listed > MaxSharedPeers {
		return 0, nil, fmt.Errorf("peer list exceeds %d addresses",
			MaxSharedPeers)
	}
	addrs, rest, err := decodePeerRecords(payload[peerListHeaderSize:], listed)
	if err != nil {
		return 0, nil, err
	}
	if len(rest) != 0 {
		return 0, nil, fmt.Errorf("peer list has %d trailing bytes", len(rest))
	}
	return total, addrs, nil
}

func decodePeerRecords(rest []byte, listed int) ([]*net.UDPAddr, []byte, error) {
	addrs := make([]*net.UDPAddr, 0, listed)
	for range listed {
		addr, consumed, err := decodePeerRecord(rest)
		if err != nil {
			return nil, nil, err
		}
		addrs = append(addrs, addr)
		rest = rest[consumed:]
	}
	return addrs, rest, nil
}

func decodePeerRecord(rest []byte) (*net.UDPAddr, int, error) {
	if len(rest) < peerRecordHeaderSize {
		return nil, 0, errors.New("peer list record truncated")
	}
	port := int(binary.BigEndian.Uint16(rest[1:peerRecordHeaderSize]))
	if port == 0 {
		return nil, 0, errors.New("peer list record has port zero")
	}
	size, err := peerRecordIPSize(rest[0])
	if err != nil {
		return nil, 0, err
	}
	if len(rest) < peerRecordHeaderSize+size {
		return nil, 0, errors.New("peer list record truncated")
	}
	ipAddr := net.IP(append([]byte(nil), rest[peerRecordHeaderSize:peerRecordHeaderSize+size]...))
	return &net.UDPAddr{IP: ipAddr, Port: port}, peerRecordHeaderSize + size, nil
}

func peerRecordIPSize(family byte) (int, error) {
	switch family {
	case familyIPv4:
		return net.IPv4len, nil
	case familyIPv6:
		return ipv6AddrSize, nil
	default:
		return 0, fmt.Errorf("invalid peer address family %d", family)
	}
}

func validatePeerPort(addr *net.UDPAddr) error {
	if addr.Port <= 0 || addr.Port > math.MaxUint16 {
		return fmt.Errorf("invalid peer port %v", addr)
	}
	return nil
}

func peerIP(addr *net.UDPAddr) (byte, []byte, error) {
	if addr == nil || addr.IP == nil {
		return 0, nil, errors.New("peer address has no IP")
	}
	if ip4 := addr.IP.To4(); ip4 != nil {
		return familyIPv4, ip4, nil
	}
	if ip16 := addr.IP.To16(); ip16 != nil {
		return familyIPv6, ip16, nil
	}
	return 0, nil, fmt.Errorf("invalid peer IP %v", addr.IP)
}
