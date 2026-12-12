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
// matching the original error precedence. Max payload is unreachable:
// 3 + 50*(3+16) = 953 < BinaryMaxPayload (1150).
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
		out = append(out, rec.family)
		out = binary.BigEndian.AppendUint16(out, uint16(rec.port))
		out = append(out, rec.ip...)
	}
	return out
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
