package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Outcomes of a backoffice review (B-BR-BO-33, B-BR-BO-34).
const (
	DecisionApproved        = "approved"
	DecisionDenied          = "denied"
	DecisionMoreInformation = "needs_information"
)

var (
	ErrReviewInput    = errors.New("stationprofile: unknown review decision")
	ErrReviewClosed   = errors.New("stationprofile: request already decided")
	ErrReviewOwn      = errors.New("stationprofile: nobody decides their own request")
	ErrReviewChecks   = errors.New("stationprofile: approval states identity, authority and registry checks")
	ErrReviewDocument = errors.New("stationprofile: approval needs a document that is still available")
	ErrReviewAccount  = errors.New("stationprofile: the account is not active")
	ErrReviewRegistry = errors.New("stationprofile: the registered company changed or is unknown")
	// ErrReviewChanged refuses a decision over facts that the reviewer did not
	// see (BR-CLAIM-015).
	ErrReviewChanged = errors.New("stationprofile: the request changed since it was read")
	// ErrReviewMessage refuses a suspension that the person is not told about
	// (BR-CLAIM-020).
	ErrReviewMessage = errors.New("stationprofile: the person is told why the representation stops")
	ErrGrantState    = errors.New("stationprofile: representation does not accept this change")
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

// Snapshot names what a reviewer reads before a decision: the request with its
// last change, both companies and the documents that can be opened. Another
// document, another company or another state gives another name.
func Snapshot(updated time.Time, requestedCNPJ, registeredCNPJ string, documents []string) string {
	documents = slices.Sorted(slices.Values(documents))
	sum := sha256.Sum256([]byte(strings.Join(append([]string{strconv.FormatInt(updated.UnixMicro(), 10), requestedCNPJ, registeredCNPJ}, documents...), "\n")))
	return hex.EncodeToString(sum[:])
}

// SameSnapshot compares what the reviewer read with what is true now. An
// approval always names what it read; the other decisions grant nothing, so
// they are compared only when they name it.
func SameSnapshot(decision, seen, now string) bool {
	return seen == now || seen == "" && decision != DecisionApproved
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
