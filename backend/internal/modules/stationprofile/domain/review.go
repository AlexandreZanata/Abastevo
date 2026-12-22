package domain

import (
	"errors"
	"time"
)

// Outcomes of a backoffice review (B-BR-BO-33, B-BR-BO-34).
const (
	DecisionApproved        = "approved"
	DecisionDenied          = "denied"
	DecisionMoreInformation = "needs_information"
)

// ClosedProofRetention bounds the documents of a denied or cancelled request.
const ClosedProofRetention = 90 * 24 * time.Hour

var (
	ErrReviewInput    = errors.New("stationprofile: unknown review decision")
	ErrReviewClosed   = errors.New("stationprofile: request already decided")
	ErrReviewOwn      = errors.New("stationprofile: nobody decides their own request")
	ErrReviewChecks   = errors.New("stationprofile: approval states identity, authority and registry checks")
	ErrReviewDocument = errors.New("stationprofile: approval needs a document that is still available")
	ErrReviewAccount  = errors.New("stationprofile: the account is not active")
	ErrReviewRegistry = errors.New("stationprofile: the registered company changed or is unknown")
	ErrGrantState     = errors.New("stationprofile: representation does not accept this change")
)

// ReviewChecks is what the reviewer states they verified outside the system.
type ReviewChecks struct{ Identity, Authority, Registry bool }

// ReviewFacts is the live state read under the decision's locks.
type ReviewFacts struct {
	State           string
	UsableDocuments int
	AccountActive   bool
	OwnRequest      bool
	RequestedCNPJ   string
	RegisteredCNPJ  string
}

// CheckReview accepts or refuses one decision. A request opened before the
// company was known has no CNPJ, so the reviewed registry value decides.
func CheckReview(decision string, checks ReviewChecks, f ReviewFacts) error {
	if decision != DecisionApproved && decision != DecisionDenied && decision != DecisionMoreInformation {
		return ErrReviewInput
	}
	if !ClaimOpen(f.State) {
		return ErrReviewClosed
	}
	if f.OwnRequest {
		return ErrReviewOwn
	}
	if decision != DecisionApproved {
		return nil
	}
	switch {
	case !checks.Identity || !checks.Authority || !checks.Registry:
		return ErrReviewChecks
	case !f.AccountActive:
		return ErrReviewAccount
	case f.UsableDocuments == 0:
		return ErrReviewDocument
	case f.RegisteredCNPJ == "" || (f.RequestedCNPJ != "" && f.RequestedCNPJ != f.RegisteredCNPJ):
		return ErrReviewRegistry
	}
	return nil
}

// NextGrantStatus moves one representation (B-BR-BO-36). Ended is final.
func NextGrantStatus(current, action string) (string, error) {
	switch {
	case action == "suspend" && current == "active":
		return "suspended", nil
	case action == "reactivate" && current == "suspended":
		return "active", nil
	case action == "end" && (current == "active" || current == "suspended"):
		return "revoked", nil
	}
	return "", ErrGrantState
}
