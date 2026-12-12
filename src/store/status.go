package store

// MessageStatus is the closed lifecycle status of a stored message:
// pending retry, delivered (acked), failed (retry abandoned), or
// quarantined (limbo: held until the sender contact is accepted).
type MessageStatus string

const (
	StatusPending     MessageStatus = "pending"
	StatusDelivered   MessageStatus = "delivered"
	StatusFailed      MessageStatus = "failed"
	StatusQuarantined MessageStatus = "quarantined"
)

// insertStatus returns the status column value for a fresh row:
// quarantined for limbo rows, pending otherwise.
func insertStatus(limbo bool) MessageStatus {
	if limbo {
		return StatusQuarantined
	}
	return StatusPending
}
