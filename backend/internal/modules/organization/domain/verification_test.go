package domain_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	d "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/domain"
)

func TestVerificationNeedsCurrentEvidenceAndIndependentDecision(t *testing.T) {
	scope := legalScope(t, 1)
	entity, err := d.RehydrateLegalEntity(scope, d.LegalEntitySnapshot{OrgID: scope.OrgID(), ID: legalID(2), Kind: d.Company, LegalName: "Synthetic company", Identifier: "EXEMPL01", State: d.LegalDeclared, Revision: 1})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 4, 9, 0, 0, 0, time.UTC)
	var current d.Verification
	manager := d.VerificationActor{Account: legalID(3), Organization: scope.OrgID(), Manage: true, Fresh: true}
	reviewer := d.VerificationActor{Account: legalID(4), Reviewer: true, Fresh: true}
	proof := d.VerificationEvidence{Organization: scope.OrgID(), Entity: legalID(2), EntityRevision: 1, Kind: "REGISTRATION", Reference: legalID(5), Matches: true}
	run := func(actor d.VerificationActor, p d.VerificationEvidence, c d.VerificationCommand, want error) {
		t.Helper()
		c.Revision = current.Revision
		next, err := current.Apply(scope, entity, actor, p, c, now)
		if !errors.Is(err, want) {
			t.Fatalf("%s got %v want %v", c.Action, err, want)
		}
		if want == nil {
			current = next
		}
	}
	request := d.VerificationCommand{Action: "REQUEST"}
	if current.Current(scope, entity, now) {
		t.Fatal("declaration is a verification")
	}
	bad := manager
	bad.Fresh = false
	run(bad, proof, request, d.ErrVerificationDenied)
	bad = manager
	bad.Organization = legalScope(t, 7).OrgID()
	run(bad, proof, request, d.ErrVerificationDenied)
	run(manager, d.VerificationEvidence{}, request, d.ErrInvalid)
	run(manager, proof, request, nil)
	run(manager, proof, request, d.ErrTransition)
	accept := d.VerificationCommand{Action: "VERIFY", Source: "INDEPENDENT_REGISTRY", Checked: "Registration and company identity"}
	bad = reviewer
	bad.Account = manager.Account
	run(bad, proof, accept, d.ErrVerificationDenied)
	bad = reviewer
	bad.Organization = scope.OrgID()
	run(bad, proof, accept, d.ErrVerificationDenied)
	badProof := proof
	badProof.Matches = false
	run(reviewer, badProof, accept, d.ErrInvalid)
	badProof = proof
	badProof.Reference = legalID(9)
	run(reviewer, badProof, accept, d.ErrInvalid)
	badAccept := accept
	badAccept.Checked = ""
	run(reviewer, proof, badAccept, d.ErrInvalid)
	badAccept = accept
	badAccept.Until = now
	run(reviewer, proof, badAccept, d.ErrInvalid)
	run(reviewer, proof, accept, nil)
	if current.Reviewer != reviewer.Account || current.Kind != proof.Kind || current.Source != accept.Source || current.Checked != accept.Checked || current.Decided != now || current.Until != now.AddDate(1, 0, 0) || !current.Current(scope, entity, now) || current.Current(legalScope(t, 7), entity, now) {
		t.Fatal("incomplete or unscoped decision")
	}
	stale := accept
	if _, err := current.Apply(scope, entity, reviewer, proof, stale, now); !errors.Is(err, d.ErrConflict) {
		t.Fatal("stale decision", err)
	}
	raw, _ := json.Marshal(current)
	if strings.Contains(string(raw), proof.Reference) || strings.Contains(string(raw), reviewer.Account) {
		t.Fatal("private review escaped")
	}
	if v := current.Summary(now); v.State != "VERIFIED" || v.Checked != accept.Checked || v.Decided != now || v.Until != current.Until {
		t.Fatal("missing verification date or scope")
	}
	now = current.Until
	if current.Current(scope, entity, now) || current.Summary(now).State != "LAPSED" {
		t.Fatal("expired verification was trusted")
	}
	run(manager, proof, request, nil)
	run(reviewer, proof, d.VerificationCommand{Action: "REFUSE"}, d.ErrInvalid)
	run(reviewer, proof, d.VerificationCommand{Action: "REFUSE", Reason: "Insufficient evidence"}, nil)
	if current.Current(scope, entity, now) {
		t.Fatal("refusal granted access")
	}
	run(manager, proof, request, nil)
	run(manager, proof, d.VerificationCommand{Action: "CANCEL"}, nil)
	run(manager, proof, request, nil)
	run(reviewer, proof, accept, nil)
	run(reviewer, proof, d.VerificationCommand{Action: "REVOKE"}, d.ErrInvalid)
	run(reviewer, proof, d.VerificationCommand{Action: "REVOKE", Reason: "Source corrected"}, nil)
	if current.Current(scope, entity, now) || current.State != "REVOKED" || current.Reason == "" || !current.NotifyOwners {
		t.Fatal("revocation ineffective")
	}
	run(manager, proof, request, d.ErrTransition)
}
