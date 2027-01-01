package representation

import (
	"encoding/hex"
	"slices"
	"strings"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/stationprofile/authority"
	base "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/stationprofile/domain"
)

// Only a permitted member of the holder gets an actionable denial.
type unverifiedHolder struct{}

func (unverifiedHolder) Error() string { return "LEGAL_ENTITY_NOT_VERIFIED" }
func (unverifiedHolder) Unwrap() error { return ErrDenied }

// EvidenceRequest is a closed list. The claimed capacity is used to
// minimize the initial request. Verified powers still control approval.
type EvidenceRequest struct {
	Declaration, Registry, SignedMandate, OperatorCheck, BranchPowers bool
}

func (x Claim) requirements() EvidenceRequest {
	mandate := x.Employee || x.Relation == Mandate
	return EvidenceRequest{Declaration: true, Registry: !mandate, SignedMandate: mandate, OperatorCheck: mandate, BranchPowers: x.Relation == Branch}
}

func (w workflow) open(c Command) (Result, error) {
	// Only a recorded appeal decision can link an initial or transfer claim.
	if c.Linked != "" && (c.Kind == Initial || c.Kind == Transfer) {
		return Result{}, ErrDenied
	}
	return w.openFor(c, w.By.Membership)
}

func (w workflow) openFor(c Command, memberID string) (Result, error) {
	member := w.Facts.Members[memberID]
	s, ok := w.Facts.Stations[c.Station]
	if !ok || !s.Open || s.Survivor != "" || s.Revision == "" || len(s.Operator) != 14 {
		return Result{}, ErrMissing
	}
	e := w.Facts.Entities[c.Entity]
	if e.Organization == "" || e.Organization != member.Organization || e.Revision == "" || len(e.Establishment) != 14 {
		return Result{}, ErrDenied
	}
	if !e.Verified {
		return Result{}, unverifiedHolder{}
	}
	if c.Relation != Same && c.Relation != Branch && c.Relation != Mandate {
		return Result{}, ErrInvalid
	}
	if c.Relation == Same && e.Establishment != s.Operator ||
		c.Relation == Branch && (e.Establishment == s.Operator || e.Establishment[:8] != s.Operator[:8]) ||
		c.Relation == Mandate && e.Establishment[:8] == s.Operator[:8] {
		return Result{}, ErrInvalid
	}
	live, err := w.holder(c.Station)
	if err != nil {
		return Result{}, err
	}
	if !member.CanSubmit && !(c.Kind == Renewal && w.isAdmin(live, memberID)) {
		return Result{}, ErrDenied
	}
	switch c.Kind {
	case Initial:
		if live.ID != "" {
			return Result{}, ErrConflict
		}
	case Renewal, Recovery:
		if live.ID == "" || live.State != "ACTIVE" || live.Organization != e.Organization || live.Entity != c.Entity || live.Claim != c.Linked || !w.applicable(live) {
			return Result{}, ErrConflict
		}
		if c.Kind == Recovery && w.hasAdmin(live, "") {
			return Result{}, ErrConflict
		}
	case Transfer:
		if live.ID == "" || live.Organization == e.Organization && live.Revision == s.Revision && live.Entity == c.Entity {
			return Result{}, ErrConflict
		}
	default:
		return Result{}, ErrInvalid
	}
	count := 0
	for _, x := range w.Claims {
		if x.Organization != e.Organization || !base.ClaimOpen(x.State) {
			continue
		}
		if x.Station == c.Station {
			return Result{}, ErrDuplicate
		}
		count++
	}
	limit := w.Facts.Organizations[e.Organization].OpenLimit
	if limit == 0 {
		limit = 10
	}
	if limit < 10 || limit > 200 || count >= limit {
		return Result{}, ErrLimit
	}
	x := Claim{Employee: c.Employee, ID: w.NewID(), Station: c.Station, Revision: s.Revision, Operator: s.Operator, Establishment: e.Establishment, Organization: e.Organization, Entity: c.Entity, Member: memberID, Account: member.Account, Kind: c.Kind, Relation: c.Relation, Batch: c.Batch, Linked: c.Linked, Authority: live.ID}
	w.change(x, "draft", "SUBMITTED")
	return Result{ID: x.ID, State: "draft", Required: x.requirements()}, nil
}

func (w workflow) canSubmit(x Claim, member string) bool {
	m := w.Facts.Members[member]
	return w.current(member) && m.Organization == x.Organization && (m.CanSubmit || x.Kind == Renewal && w.isAdmin(w.Authorities[x.Authority], member))
}

func (w workflow) progress(c Command) (Result, error) {
	x, ok := w.Claims[c.Claim]
	if !ok {
		return Result{}, ErrMissing
	}
	if c.Action == "check" {
		if !w.By.Scheduler {
			return Result{}, ErrDenied
		}
	} else {
		if x.Organization != w.member.Organization ||
			(!w.member.CanSubmit && x.Member != w.By.Membership) ||
			(c.Action != "answer" && c.Action != "cancel" && c.Action != "status" && x.Member != w.By.Membership) {
			return Result{}, ErrDenied
		}
	}
	switch c.Action {
	case "status":
		return Result{ID: x.ID, State: x.State, Required: x.requirements(), Reason: x.Reason, Message: x.Message, Deadline: x.Deadline}, nil
	case "declare":
		if x.State != "draft" && x.State != "awaiting_proof" && x.State != "needs_information" {
			return Result{}, ErrConflict
		}
		x.Declaration = w.NewID()
		x.DeclaresUntil = w.Now.Add(base.DeclarationTTLMinutes * time.Minute)
		w.change(x, "awaiting_proof", "DECLARATION")
		return Result{ID: x.ID, State: "awaiting_proof", Declaration: x.Declaration, Deadline: x.DeclaresUntil}, nil
	case "upload":
		f, found := w.Facts.Evidence[c.Proof]
		if !found || f.Member != x.Member || f.Declaration != x.Declaration || f.Station != x.Station {
			return Result{}, ErrEvidence
		}
		if c.Proof == x.Proof && x.State == "checking" {
			return Result{ID: x.ID, State: x.State, Replayed: true}, nil
		}
		if x.State != "awaiting_proof" || !w.Now.Before(x.DeclaresUntil) {
			return Result{}, ErrConflict
		}
		h, err := hex.DecodeString(f.Digest)
		if err != nil || len(h) != 32 || f.Bytes <= 0 || f.Bytes > base.MaxProofBytes || base.ExpiryForKind(f.Type) == 0 || f.Received.Before(x.DeclaresUntil.Add(-base.DeclarationTTLMinutes*time.Minute)) || f.Received.After(w.Now) {
			return Result{}, ErrEvidence
		}
		for _, v := range w.Claims {
			if v.ID == x.ID || v.Proof == "" {
				continue
			}
			if strings.EqualFold(f.Digest, v.ProofDigest) {
				return Result{}, ErrEvidence
			}
			if f.PowersID != "" && f.PowersID == v.PowersID && (v.Member != x.Member || x.Batch == "" || x.Batch != v.Batch || !f.Powers.Branches[v.Operator] || !f.Powers.Branches[x.Operator]) {
				return Result{}, ErrEvidence
			}
		}
		x.Proof, x.PowersID, x.ProofDigest, x.ProofType = c.Proof, f.PowersID, f.Digest, f.Type
		x.Attempts++
		w.change(x, "checking", "PROOF_RECEIVED")
	case "check":
		if x.State != "checking" {
			return Result{}, ErrConflict
		}
		if !w.Facts.Evidence[x.Proof].SignatureValid {
			if x.Attempts >= base.MaxProofAttempts {
				w.change(x, "expired", "ATTEMPTS")
			} else {
				w.change(x, "awaiting_proof", "PROOF_INVALID")
			}
		} else {
			x.Deadline = time.Time{}
			w.change(x, "in_review", "CHECKED")
		}
	case "answer":
		if x.State != "needs_information" || !bounded(c.Message) || !w.Now.Before(x.Deadline) {
			return Result{}, ErrConflict
		}
		x.Deadline = time.Time{}
		x.Message = c.Message
		w.change(x, "checking", "ANSWERED")
	case "cancel":
		if !base.ClaimOpen(x.State) {
			return Result{}, ErrConflict
		}
		w.change(x, "cancelled", "WITHDRAWN")
	}
	return Result{ID: x.ID, State: w.Claims[x.ID].State}, nil
}

// Verify the powers against the exact establishment. Organization membership,
// a shared root and an independently validated signature alone never suffice.
func (w workflow) sufficient(x Claim) bool {
	p := w.Facts.Evidence[x.Proof]
	m := w.Facts.Members[x.Member]
	if !w.canSubmit(x, x.Member) || m.Account != x.Account || !p.SignatureValid ||
		p.Declaration != x.Declaration || p.Station != x.Station || p.Member != x.Member ||
		p.PowersID == "" || p.PowersID != x.PowersID || p.Revision == "" || p.Digest != x.ProofDigest ||
		p.Type != x.ProofType || p.Type == "scan" || !w.Now.Before(p.Received.Add(base.ProofRetention)) {
		return false
	}
	if p.Employee || x.requirements().SignedMandate {
		if !p.MandateSigned || !p.ScopesVerified || !p.OperatorPowers || !w.Now.Before(p.MandateEnd) {
			return false
		}
	} else if !p.IndependentRegistry {
		return false
	}
	for _, v := range w.Claims {
		if v.ID != x.ID && v.PowersID == p.PowersID && (!slices.ContainsFunc(p.Powers.People, func(h authority.PersonAuthority) bool {
			return h.Document == m.IdentityRef && slices.Contains(h.Branches, v.Operator)
		}) || v.Batch == "" || v.Batch != x.Batch || v.Member != x.Member) {
			return false
		}
	}
	role := "administrator"
	if p.Employee || x.Employee {
		role = "manager"
	}
	answer := authority.Verify(authority.AuthorityQuery{Applicant: authority.Person{Document: m.IdentityRef}, Claim: authority.BranchClaim{CNPJ: x.Operator, Role: role}, Company: p.Powers, At: w.Now})
	return answer.Outcome == authority.OutcomeSufficient
}
