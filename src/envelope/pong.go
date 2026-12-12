package envelope

import (
	"encoding/binary"
	"errors"
	"fmt"
	"time"
)

const pongPayloadSize = 10

// EncodePong builds a PONG payload with the ping timestamp and peer count.
func EncodePong(timestamp time.Time, peerCount int) ([]byte, error) {
	return EncodePongObserved(timestamp, peerCount, "")
}

// EncodePongObserved builds a PONG payload with an observed-endpoint
// suffix of at most MaxObservedSize bytes.
func EncodePongObserved(timestamp time.Time, peerCount int, observed string) ([]byte, error) {
	if len(observed) > MaxObservedSize {
		return nil, fmt.Errorf("observed endpoint exceeds %d bytes", MaxObservedSize)
	}
	count, err := peerCountToU16(peerCount)
	if err != nil {
		return nil, err
	}
	out := make([]byte, pongPayloadSize+len(observed))
	binary.BigEndian.PutUint64(out[0:8], uint64(timestamp.UnixNano()))
	binary.BigEndian.PutUint16(out[8:10], count)
	copy(out[pongPayloadSize:], observed)
	return out, nil
}

// DecodePong parses a PONG payload. A suffix longer than
// MaxObservedSize is ignored (empty observed), never an error.
func DecodePong(payload []byte) (time.Time, int, string, error) {
	if pongPayloadSize > len(payload) {
		return time.Time{}, 0, "", errors.New("invalid PONG payload size")
	}
	timestamp := int64(binary.BigEndian.Uint64(payload[0:8]))
	count := int(binary.BigEndian.Uint16(payload[8:10]))
	observed := ""
	suffix := payload[pongPayloadSize:]
	if len(suffix) > 0 && MaxObservedSize >= len(suffix) {
		observed = string(suffix)
	}
	return time.Unix(0, timestamp).UTC(), count, observed, nil
}
