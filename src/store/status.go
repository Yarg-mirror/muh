package store

// MessageStatus is the closed lifecycle status of a stored message.
// It is computed from the delivered/failed/limbo flags by Status
// and mirrored in the status column by the write paths, ahead of
// the flags' retirement.
type MessageStatus string

const (
	StatusPending     MessageStatus = "pending"
	StatusDelivered   MessageStatus = "delivered"
	StatusFailed      MessageStatus = "failed"
	StatusQuarantined MessageStatus = "quarantined"
)

// Status computes the lifecycle status from the boolean flags.
// Precedence mirrors the migration backfill: failed dominates
// (terminal), then quarantined (limbo visibility), then delivered.
func (message Message) Status() MessageStatus {
	switch {
	case message.Failed:
		return StatusFailed
	case message.Limbo:
		return StatusQuarantined
	case message.Delivered:
		return StatusDelivered
	default:
		return StatusPending
	}
}

// insertStatus returns the status column value for a fresh row:
// quarantined for limbo rows, pending otherwise.
func insertStatus(limbo bool) MessageStatus {
	if limbo {
		return StatusQuarantined
	}
	return StatusPending
}
