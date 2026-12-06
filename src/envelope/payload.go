package envelope

import "fmt"



// peerCountU16 converts a peer count to uint16, erroring on overflow.
func peerCountU16(peerCount int) (uint16, error) {
	if peerCount < 0 || peerCount > 65535 {
		return 0, fmt.Errorf("peer count %d out of uint16 range", peerCount)
	}
	return uint16(peerCount), nil
}