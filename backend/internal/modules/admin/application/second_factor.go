package application

import "context"

// Second factor states of one person.
const (
	SecondFactorOff     = "NONE"
	SecondFactorPending = "PENDING"
	SecondFactorActive  = "ACTIVE"
)

// SecondFactor is what a person may know about their own (B-BR-BO-43).
type SecondFactor struct {
	State        string `json:"state"`
	RecoveryLeft int    `json:"recovery_codes_left"`
}

// Enrolment carries the secret once, to the person who started it
// (B-BR-BO-42). It is never stored in this form or audited.
type Enrolment struct {
	Secret string `json:"secret"`
	URI    string `json:"otpauth_uri"`
}

// SecondFactorProof is one code presented by one person. An empty MemberID is
// the owner.
type SecondFactorProof struct {
	MemberID  string
	Code      string
	SessionID string
	RequestID string
	IPHash    string
}

// SecondFactorStore persists the second factor of the person of a session.
type SecondFactorStore interface {
	SecondFactorStatus(ctx context.Context, member string) (SecondFactor, error)
	BeginSecondFactor(ctx context.Context, m Mutation, account string) (Enrolment, error)
	ConfirmSecondFactor(ctx context.Context, m Mutation, code string) ([]string, error)
	DisableSecondFactor(ctx context.Context, m Mutation, code string) error
}
