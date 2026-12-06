package envelope

import (
	"encoding/binary"
	"errors"
	"time"
)

const pongPayloadSize = 10

// EncodePong builds a PONG payload with the ping timestamp and peer count.
func EncodePong(timestamp time.Time, peerCount int) ([]byte, error) {
	count, err := peerCountToU16(peerCount)
	if err != nil {
		return nil, err
	}
	out := make([]byte, pongPayloadSize)
	binary.BigEndian.PutUint64(out[0:8], uint64(timestamp.UnixNano()))
	binary.BigEndian.PutUint16(out[8:10], count)
	return out, nil
}

// DecodePong parses a PONG payload.
func DecodePong(payload []byte) (time.Time, int, error) {
	if len(payload) != pongPayloadSize {
		return time.Time{}, 0, errors.New("invalid PONG payload size")
	}
	timestamp := int64(binary.BigEndian.Uint64(payload[0:8]))
	count := int(binary.BigEndian.Uint16(payload[8:10]))
	return time.Unix(0, timestamp).UTC(), count, nil
}
