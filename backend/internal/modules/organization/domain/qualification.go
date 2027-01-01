package domain

import (
	"errors"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
)

var ErrLegalEntityNotVerified = errors.New("LEGAL_ENTITY_NOT_VERIFIED")

// AgreementQualification evaluates only the legal condition. It cannot
// provide a session, grant, party identity, commercial right or access to
// a record. The EDR-386 composition does not consume it.
type AgreementQualification struct {
	Synthetic, Verified bool
}

func QualifyAgreement(scope kernel.OrgScope, entity LegalEntity, decision Verification, terms TermsAcceptance, now time.Time) AgreementQualification {
	if scope.Validate() != nil || now.IsZero() {
		return AgreementQualification{}
	}
	switch terms.Mode() {
	case "SYNTHETIC":
		return AgreementQualification{Synthetic: true}
	case "PILOT":
		return AgreementQualification{Verified: decision.Current(scope, entity, now)}
	default:
		return AgreementQualification{}
	}
}

type AgreementPartyLabel struct {
	Name     string
	Verified bool
}

func (p AgreementQualification) ExternalLabel(name string) AgreementPartyLabel {
	return AgreementPartyLabel{Name: name, Verified: p.Verified && !p.Synthetic}
}

func (p AgreementQualification) Usable(otherConditions bool) bool {
	return otherConditions && (p.Synthetic || p.Verified)
}

func (p AgreementQualification) Require(action string) error {
	switch action {
	case "PROPOSE", "ACCEPT", "ISSUE", "REDEEM":
		if !p.Usable(true) {
			return ErrLegalEntityNotVerified
		}
	case "READ", "RECEIPT", "SUSPEND", "DECLINE", "CANCEL", "END":
	// These read or reduce an existing commitment.
	default:
		return ErrInvalid
	}
	return nil
}
