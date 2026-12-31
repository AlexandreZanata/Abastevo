package application

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
)

// VerifyPorts isolates review automation: the official record of a
// CNPJ, the station of an official record, audited decision persistence
// and author liveness. A nil AccountLive skips the liveness check (unit
// tests); production always wires it so erased/suspended authors never
// publish through automation or review.
type VerifyPorts struct {
	Store VerifyStore
	// Official fails with ErrStationUnknown when no complete run lists the CNPJ.
	Official func(ctx context.Context, cnpj string) (OfficialStation, error)
	// Resolve returns the station of a CNPJ. A new one takes the official data.
	Resolve     func(ctx context.Context, cnpj string, official OfficialStation) (stationID string, err error)
	NewID       func() (string, error)
	Reviewer    string
	AccountLive func(ctx context.Context, accountID string) (bool, error)
}

// OfficialStation is what the registry says of a CNPJ.
type OfficialStation struct {
	DisplayName, MunicipalityCode, State string
}

// SuggestionDecision ends a pending suggestion. Pin is the suggested point of
// an approved station: it is kept for review and never projected.
type SuggestionDecision struct {
	ID, SuggestionID, Decision, Reason, Reviewer, StationID string
	Pin                                                     *Pin
}

// Pin is a point in degrees.
type Pin struct{ Latitude, Longitude float64 }

// VerifyStore persists review decisions and pending transitions.
type VerifyStore interface {
	GetSuggestion(ctx context.Context, id string) (SuggestionRow, error)
	// DecideSuggestion writes a decision whole, or nothing and zero when the
	// suggestion is no longer pending.
	DecideSuggestion(ctx context.Context, decision SuggestionDecision) (int64, error)
	// TakePending gives the pending suggestions that waited longest since the last
	// look and counts this one.
	TakePending(ctx context.Context, limit int) ([]SuggestionRow, error)
}

var (
	ErrVerifyKind     = errors.New("directory: suggestion requires charging review")
	ErrVerifyClosed   = errors.New("directory: suggestion is no longer pending")
	ErrVerifyReviewer = errors.New("directory: reviewer is required")
	ErrVerifyReason   = errors.New("directory: decision reason is required")
	ErrStationUnknown = errors.New("directory: station unknown")
	ErrAccountGone    = errors.New("directory: author account is not active")
)

// authorLive reports whether the suggestion author may still publish.
// Erased/suspended authors defer (automation) or fail closed (review);
// reactivation unblocks without any data rewrite.
func authorLive(ctx context.Context, ports VerifyPorts, accountID string) error {
	if ports.AccountLive == nil {
		return nil
	}
	live, err := ports.AccountLive(ctx, accountID)
	if err != nil {
		return err
	}
	if !live {
		return ErrAccountGone
	}
	return nil
}

// A decision is also the state that it gives to the suggestion.
const (
	DecisionApproved = "approved"
	DecisionRejected = "rejected"
	AutoReviewer     = "auto-verifier"
)

// VerifyResult reports one automation pass: approved links a station,
// deferred leaves the record for human review (never auto-rejection).
type VerifyResult struct {
	Approved  bool
	StationID string
}

// AutoVerify approves only exact official matches: the registry lists
// the proposal CNPJ in the same municipality and state. Conflicting or
// incomplete official addresses, unknown stations, missing CNPJs and
// any doubt stay pending for authorized review and create no station.
// Replays of decided records are harmless no-ops.
func AutoVerify(ctx context.Context, ports VerifyPorts, suggestionID string) (VerifyResult, error) {
	row, err := ports.Store.GetSuggestion(ctx, suggestionID)
	if err != nil {
		return VerifyResult{}, err
	}
	if row.State != SuggestionPending {
		return VerifyResult{}, nil
	}
	if err := authorLive(ctx, ports, row.AccountID); err != nil {
		if errors.Is(err, ErrAccountGone) {
			return VerifyResult{}, nil
		}
		return VerifyResult{}, err
	}
	proposal, err := decodeProposal(row.Proposal)
	if err != nil || proposal.Kind != "" || proposal.CNPJ == "" {
		return VerifyResult{}, nil
	}
	official, err := ports.Official(ctx, proposal.CNPJ)
	if err != nil {
		// Unknown stations defer to human review; transport failures
		// surface for retry.
		if errors.Is(err, ErrStationUnknown) {
			return VerifyResult{}, nil
		}
		return VerifyResult{}, err
	}
	if official.MunicipalityCode == "" || official.MunicipalityCode != proposal.MunicipalityCode ||
		official.State == "" || !strings.EqualFold(official.State, proposal.State) {
		return VerifyResult{}, nil
	}
	stationID, err := ports.Resolve(ctx, proposal.CNPJ, official)
	if err != nil || stationID == "" {
		return VerifyResult{}, err
	}
	decision := SuggestionDecision{SuggestionID: row.ID, Decision: DecisionApproved, Reason: "exact official match", Reviewer: AutoReviewer, StationID: stationID}
	if proposal.HasCoords {
		decision.Pin = &Pin{Latitude: proposal.Latitude, Longitude: proposal.Longitude}
	}
	if err := decide(ctx, ports, decision); err != nil {
		return VerifyResult{}, err
	}
	return VerifyResult{Approved: true, StationID: stationID}, nil
}

// Decide records one authorized human review: approval links a station
// (resolved beforehand by the reviewer), rejection needs a reason.
// Only pending records transition; concurrent reviewers converge on
// the SQL guard. Cancellation and appeal stay owner-side (a new
// suggestion); reviewers never edit proposals.
func Decide(ctx context.Context, ports VerifyPorts, suggestionID, reviewer string, approve bool, reason, stationID string) error {
	if strings.TrimSpace(reviewer) == "" {
		return ErrVerifyReviewer
	}
	if strings.TrimSpace(reason) == "" {
		return ErrVerifyReason
	}
	row, err := ports.Store.GetSuggestion(ctx, suggestionID)
	if err != nil {
		return err
	}
	if row.State != SuggestionPending {
		return ErrVerifyClosed
	}
	if err := authorLive(ctx, ports, row.AccountID); err != nil {
		return err
	}
	if approve || stationID != "" {
		proposal, err := decodeProposal(row.Proposal)
		if err != nil || proposal.Kind != "" {
			return ErrVerifyKind
		}
	}
	decision := DecisionRejected
	if approve {
		decision = DecisionApproved
	}
	return decide(ctx, ports, SuggestionDecision{SuggestionID: row.ID, Decision: decision, Reason: strings.TrimSpace(reason), Reviewer: reviewer, StationID: stationID})
}

func decide(ctx context.Context, ports VerifyPorts, decision SuggestionDecision) error {
	id, err := ports.NewID()
	if err != nil {
		return err
	}
	decision.ID = id
	affected, err := ports.Store.DecideSuggestion(ctx, decision)
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrVerifyClosed
	}
	return nil
}

func decodeProposal(raw []byte) (Proposal, error) {
	var proposal Proposal
	if err := json.Unmarshal(raw, &proposal); err != nil {
		return Proposal{}, err
	}
	return proposal, nil
}
