package envelope

import (
	"encoding/binary"
	"fmt"
	"time"
)

// goodbyePayloadSize is the fixed size of a GOODBYE payload: a signed
// big-endian UnixNano timestamp (like the PONG payload prefix).
const goodbyePayloadSize = 8

// EncodeGoodbye builds a GOODBYE payload from a shutdown timestamp.
func EncodeGoodbye(ts time.Time) []byte {
	var payload [goodbyePayloadSize]byte
	binary.BigEndian.PutUint64(payload[:], uint64(ts.UnixNano()))
	return payload[:]
}

// DecodeGoodbye parses a GOODBYE payload and returns its timestamp.
func DecodeGoodbye(payload []byte) (time.Time, error) {
	if len(payload) != goodbyePayloadSize {
		return time.Time{}, fmt.Errorf("goodbye payload must be %d bytes, got %d", goodbyePayloadSize, len(payload))
	}
	unixNano := int64(binary.BigEndian.Uint64(payload))
	return time.Unix(0, unixNano).UTC(), nil
}
