package application

import (
	"context"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
)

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

// Enrolment carries the secret and the recovery codes once, to the person who
// started it (B-BR-BO-42 and 44). Neither is stored in this form or audited.
type Enrolment struct {
	Secret        string   `json:"secret"`
	URI           string   `json:"otpauth_uri"`
	RecoveryCodes []string `json:"recovery_codes"`
}

// SecondFactorProof is one code presented by one person. An empty MemberID is
// the owner.
type SecondFactorProof struct {
	MemberID  string
	Code      string
	SessionID string
	RequestID string
	IPHash    string
	// Disabling counts a refused code apart from those of login.
	Disabling bool
}

// KeyProof is the key typed again to start an enrolment (B-BR-BO-43). Only
// its digest crosses the store port.
type KeyProof struct {
	PresentedHash string
	// Verify reports the owner key; MemberKey says that the value has the
	// shape of a personal one.
	Verify    func() bool
	MemberKey bool
}

// KeyProof builds the proof of one typed key, as a login does.
func (s *Service) KeyProof(rawKey string) KeyProof {
	presented := domain.HashKey(rawKey)
	return KeyProof{
		PresentedHash: presented,
		MemberKey:     s.Team != nil && domain.ValidSecret(domain.MemberKeyPrefix, rawKey),
		Verify: func() bool {
			_, ok := domain.MatchKey(presented, s.Keys)
			return ok
		},
	}
}

// SecondFactorStore persists the second factor of the person of a session.
type SecondFactorStore interface {
	SecondFactorStatus(ctx context.Context, member string) (SecondFactor, error)
	BeginSecondFactor(ctx context.Context, m Mutation, proof KeyProof, account string) (Enrolment, error)
	ConfirmSecondFactor(ctx context.Context, m Mutation, code string) error
	DisableSecondFactor(ctx context.Context, m Mutation, code string) error
}

// The three changes take their time from the service clock, like every other
// administrative command.
func (s *Service) BeginSecondFactor(ctx context.Context, m Mutation, rawKey, account string) (Enrolment, error) {
	m.Now = s.now()
	return s.Factors.BeginSecondFactor(ctx, m, s.KeyProof(rawKey), account)
}

func (s *Service) ConfirmSecondFactor(ctx context.Context, m Mutation, code string) error {
	m.Now = s.now()
	return s.Factors.ConfirmSecondFactor(ctx, m, code)
}

func (s *Service) DisableSecondFactor(ctx context.Context, m Mutation, code string) error {
	m.Now = s.now()
	return s.Factors.DisableSecondFactor(ctx, m, code)
}
