package envelope

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net"
)

// MaxSharedPeers caps the peer addresses carried by PEERS and PEERS_ACK.
// At 19 bytes per IPv6 record the payload stays well below BinaryMaxPayload.
const MaxSharedPeers = 50

// IPv6AddrSize is the length of an IPv6 address in bytes.
const IPv6AddrSize = 16

// Peer list payload: [total u16][listed u8][records...].
// Each record: [family u8][port u16][ip 4 or IPv6AddrSize bytes].
const peerListHeaderSize = 3

// EncodePeerList builds a PEERS or PEERS_ACK payload.
func EncodePeerList(total int, addrs []*net.UDPAddr) ([]byte, error) {
	count, err := peerCountToU16(total)
	if err != nil {
		return nil, err
	}
	if len(addrs) > MaxSharedPeers {
		return nil, fmt.Errorf("peer list exceeds %d addresses", MaxSharedPeers)
	}

	size := peerListHeaderSize
	for _, addr := range addrs {
		_, ip, err := peerIP(addr)
		if err != nil {
			return nil, err
		}
		size += 3 + len(ip)
	}
	if size > BinaryMaxPayload {
		return nil, fmt.Errorf("peer list exceeds max payload %d",
			BinaryMaxPayload)
	}

	out := make([]byte, peerListHeaderSize, size)
	binary.BigEndian.PutUint16(out[0:2], count)
	out[2] = byte(len(addrs))
	for _, addr := range addrs {
		if err := validatePeerPort(addr); err != nil {
			return nil, err
		}
		family, ip, err := peerIP(addr)
		if err != nil {
			return nil, err
		}
		out = append(out, family)
		out = binary.BigEndian.AppendUint16(out, uint16(addr.Port))
		out = append(out, ip...)
	}
	return out, nil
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

	rest := payload[peerListHeaderSize:]
	addrs := make([]*net.UDPAddr, 0, listed)
	for range listed {
		if len(rest) < 3 {
			return 0, nil, errors.New("peer list record truncated")
		}
		family := rest[0]
		port := int(binary.BigEndian.Uint16(rest[1:3]))
		if port == 0 {
			return 0, nil, errors.New("peer list record has port zero")
		}
		size := 0
		switch family {
		case 4:
			size = 4
		case 6:
			size = IPv6AddrSize
		default:
			return 0, nil, fmt.Errorf("invalid peer address family %d", family)
		}
		if len(rest) < 3+size {
			return 0, nil, errors.New("peer list record truncated")
		}
		ip := net.IP(append([]byte(nil), rest[3:3+size]...))
		addrs = append(addrs, &net.UDPAddr{IP: ip, Port: port})
		rest = rest[3+size:]
	}
	if len(rest) != 0 {
		return 0, nil, fmt.Errorf("peer list has %d trailing bytes", len(rest))
	}
	return total, addrs, nil
}

func validatePeerPort(addr *net.UDPAddr) error {
	if addr == nil || addr.Port <= 0 || addr.Port > 65535 {
		return fmt.Errorf("invalid peer port %v", addr)
	}
	return nil
}

func peerIP(addr *net.UDPAddr) (byte, []byte, error) {
	if addr == nil || addr.IP == nil {
		return 0, nil, errors.New("peer address has no IP")
	}
	if ip4 := addr.IP.To4(); ip4 != nil {
		return 4, ip4, nil
	}
	if ip16 := addr.IP.To16(); ip16 != nil {
		return 6, ip16, nil
	}
	return 0, nil, fmt.Errorf("invalid peer IP %v", addr.IP)
}
