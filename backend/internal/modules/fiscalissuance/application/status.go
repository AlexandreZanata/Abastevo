package application

import "time"

// Operation states of B-BR-FIS-193.
const (
	OperationRecorded  = "RECORDED"
	OperationElsewhere = "USED_ELSEWHERE"
	OperationAbsent    = "NOT_RECORDED"
)

// OperationStatus answers whether the company already recorded one operation.
type OperationStatus struct {
	ID         string     `json:"operation_id"`
	State      string     `json:"state"`
	Action     string     `json:"action,omitempty"`
	RecordedAt *time.Time `json:"recorded_at,omitempty"`
	// SameClient says whether this client recorded it and can replay it.
	SameClient *bool     `json:"same_client,omitempty"`
	CheckedAt  time.Time `json:"checked_at"`
}
