package representation

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	power "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/stationprofile/authority"
)

const site = "372c2d8e-00a8-42a0-a068-000000000001"
const branch = "372c2d8e-00a8-42a0-a068-000000000002"
const operator = "99123456000190"
const subsidiary = "99123456000271"

type model struct {
	*testing.T
	Records
	Run
	n int
}

func fixture(t *testing.T) *model {
	m := &model{T: t, Records: NewRecords()}
	m.Now = time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC)
	m.NewID = func() string { m.n++; return fmt.Sprintf("2e110000-cccc-4d07-ac66-%012d", m.n) }
	m.Facts = Facts{
		Rechecks:      map[string]Recheck{},
		Stations:      map[string]Station{site: {Open: true, Operator: operator, Revision: "v1"}, branch: {Open: true, Operator: subsidiary, Revision: "v2"}},
		Organizations: map[string]Organization{"a": {Status: "ACTIVE"}, "b": {Status: "ACTIVE"}},
		Entities:      map[string]Entity{"a": {Organization: "a", Verified: true, Establishment: operator, Revision: "1"}, "b": {Organization: "b", Verified: true, Establishment: "99222222000190", Revision: "1"}},
		Members:       map[string]Member{}, Evidence: map[string]Evidence{},
		Accounts: map[string]bool{"r1": true, "r2": true, "guest": true}, Reviewers: map[string]bool{"r1": true, "r2": true},
	}
	for _, id := range []string{"a", "a2", "a3", "b"} {
		m.Facts.Members[id] = Member{Account: id, Organization: id[:1], Active: true, CanSubmit: true, IdentityRef: "ref-" + id, Revision: "1"}
		m.Facts.Accounts[id] = true
	}
	return m
}

func (m *model) call(actor string, c Command) (Result, error) {
	m.Helper()
	m.By = Principal{Account: actor, Fresh: true}
	if _, ok := m.Facts.Members[actor]; ok {
		m.By.Membership = actor
	}
	if actor == "job" {
		m.By = Principal{Scheduler: true}
	}
	if c.Operation == "" {
		c.Operation = m.NewID()
	}
	return m.Records.Apply(m.Run, c)
}

func (m *model) ok(actor string, c Command) Result {
	m.Helper()
	v, err := m.call(actor, c)
	if err != nil {
		m.Fatalf("%s by %s: %v", c.Action, actor, err)
	}
	return v
}

func (m *model) fails(actor string, c Command, want error) {
	m.Helper()
	if _, err := m.call(actor, c); !errors.Is(err, want) {
		m.Fatalf("%s by %s: got %v want %v", c.Action, actor, err, want)
	}
}

func open(station string) Command {
	return Command{Action: "open", Station: station, Entity: "a", Relation: Same, Kind: Initial}
}

func (m *model) prove(claim string, branches ...string) {
	m.Helper()
	m.proveWithPowers(claim, m.NewID(), branches...)
}

func (m *model) proveWithPowers(claim, powers string, branches ...string) {
	m.Helper()
	c := m.Claims[claim]
	d := m.ok(c.Member, Command{Action: "declare", Claim: claim})
	if len(branches) == 0 {
		branches = []string{c.Operator}
	}
	known := map[string]bool{}
	for _, id := range branches {
		known[id] = true
	}
	p := m.NewID()
	m.Facts.Evidence[p] = Evidence{Declaration: d.Declaration, Member: c.Member, Station: c.Station, Received: m.Now, Digest: fmt.Sprintf("%064x", m.n), Revision: "one", SignatureValid: true, IndependentRegistry: true, Type: "authorization", Bytes: 2000, PowersID: powers, MandateSigned: true, ScopesVerified: true, OperatorPowers: true, MandateEnd: m.Now.AddDate(2, 0, 0),
		Powers: power.CompanyFacts{Branches: known, People: []power.PersonAuthority{{Document: "ref-" + c.Member, Role: "administrator", Powers: []string{"manage"}, Branches: branches}}}}
	m.ok(c.Member, Command{Action: "upload", Claim: claim, Proof: p})
	m.ok("job", Command{Action: "check", Claim: claim})
}

func (m *model) review(reviewer, claim, action string) Command {
	m.Helper()
	v := m.ok(reviewer, Command{Action: "inspect", Claim: claim})
	return Command{Action: action, Claim: claim, Seen: v.Snapshot, Reason: "EVIDENCE", Message: "Synthetic reviewed basis"}
}

func (m *model) grant() string {
	m.Helper()
	c := m.ok("a", open(site))
	m.prove(c.ID)
	return m.ok("r1", m.review("r1", c.ID, "approve")).ID
}

func TestClaimNeedsFiveIndependentRecordsAndOneFreshReviewerSnapshot(t *testing.T) {
	m := fixture(t)
	c := open(site)
	c.Operation = m.NewID()
	m.fails("a", open("unknown"), ErrMissing)
	m.fails("b", c, ErrDenied)
	person := m.Facts.Members["a"]
	entity := m.Facts.Entities["a"]
	entity.Verified = false
	m.Facts.Entities["a"] = entity
	m.fails("a", c, ErrDenied)
	entity.Verified = true
	m.Facts.Entities["a"] = entity
	m.By = Principal{Account: "a", Membership: "a"}
	if _, err := m.Apply(m.Run, c); !errors.Is(err, ErrFresh) {
		t.Fatal("stale session", err)
	}
	claim := m.ok("a", c)
	if reply := m.ok("a", c); !reply.Replayed || reply.ID != claim.ID {
		t.Fatal("not a replay")
	}
	c.Relation = Branch
	m.fails("a", c, ErrReused)
	m.fails("a", open(site), ErrDuplicate)
	m.fails("a2", Command{Action: "declare", Claim: claim.ID}, ErrDenied)
	m.prove(claim.ID)
	if len(m.Authorities) != 0 || len(m.Team) != 0 {
		t.Fatal("proof granted access")
	}
	m.Facts.Reviewers["a2"] = true
	m.fails("a2", Command{Action: "inspect", Claim: claim.ID}, ErrSelf)
	decision := m.review("r1", claim.ID, "approve")
	person.Revision = "changed"
	m.Facts.Members["a"] = person
	m.fails("r1", decision, ErrConflict)
	decision = m.review("r1", claim.ID, "approve")
	p := m.Claims[claim.ID].Proof
	e := m.Facts.Evidence[p]
	e.Revision = "changed"
	m.Facts.Evidence[p] = e
	m.fails("r1", decision, ErrConflict)
	decision = m.review("r1", claim.ID, "approve")
	entity.Revision = "changed"
	m.Facts.Entities["a"] = entity
	m.fails("r1", decision, ErrConflict)
	decision = m.review("r1", claim.ID, "approve")
	s := m.Facts.Stations[site]
	s.Revision = "changed"
	m.Facts.Stations[site] = s
	m.fails("r1", decision, ErrConflict)
	s.Revision = "v1"
	m.Facts.Stations[site] = s
	result := m.ok("r1", m.review("r1", claim.ID, "approve"))
	a := m.Authorities[result.ID]
	if a.Claim != claim.ID || a.Organization != "a" || a.Station != site || a.State != "ACTIVE" || len(m.Team) != 1 || m.Claims[claim.ID].State != "approved" || len(m.Decisions) != 1 {
		t.Fatal("incomplete approval")
	}
	for _, assignment := range m.Team {
		if assignment.Member != "a" || assignment.Role != Admin {
			t.Fatal("wrong administrator")
		}
	}
	raw, _ := json.Marshal([]any{m.Audit, m.Notices, result})
	for _, private := range []string{"ref-a", operator, e.Digest, "Synthetic reviewed basis"} {
		if strings.Contains(string(raw), private) {
			t.Fatal("private data in public response or events")
		}
	}
}

func TestSubmitAndReviewRightsAreRecheckedBeforeEveryMutationAndReplay(t *testing.T) {
	m := fixture(t)
	x := m.ok("a", open(site))
	declare := Command{Action: "declare", Claim: x.ID, Operation: m.NewID()}
	m.ok("a", declare)
	member := m.Facts.Members["a"]
	member.CanSubmit = false
	m.Facts.Members["a"] = member
	m.fails("a", declare, ErrDenied)
	declare.Operation = m.NewID()
	m.fails("a", declare, ErrDenied)
	member.CanSubmit = true
	m.Facts.Members["a"] = member
	m.prove(x.ID)
	member.CanSubmit = false
	m.Facts.Members["a"] = member
	m.fails("r1", m.review("r1", x.ID, "approve"), ErrEvidence)
	member.CanSubmit = true
	m.Facts.Members["a"] = member
	decision := m.review("r1", x.ID, "approve")
	decision.Operation = m.NewID()
	m.ok("r1", decision)
	delete(m.Facts.Reviewers, "r1")
	m.fails("r1", decision, ErrDenied)
}

func TestEvidenceCannotChangePowersOrTypeAfterUpload(t *testing.T) {
	for _, kind := range []string{"powers", "type", "establishment"} {
		t.Run(kind, func(t *testing.T) {
			m := fixture(t)
			x := m.ok("a", open(site))
			m.prove(x.ID)
			key := m.Claims[x.ID].Proof
			f := m.Facts.Evidence[key]
			want := ErrEvidence
			switch kind {
			case "powers":
				f.PowersID = "another"
			case "type":
				f.Type = "unexpected"
			case "establishment":
				e := m.Facts.Entities["a"]
				e.Establishment = subsidiary
				m.Facts.Entities["a"] = e
				want = ErrConflict
			}
			m.Facts.Evidence[key] = f
			m.fails("r1", m.review("r1", x.ID, "approve"), want)
		})
	}
}

func TestMinimumEvidenceRequestFollowsRelationAndRequester(t *testing.T) {
	for _, tc := range []struct {
		entity, station, relation           string
		employee, registry, mandate, branch bool
	}{
		{"a", site, Same, false, true, false, false},
		{"a", site, Same, true, false, true, false},
		{"a", branch, Branch, false, true, false, true},
		{"a", branch, Branch, true, false, true, true},
		{"b", site, Mandate, false, false, true, false},
	} {
		m := fixture(t)
		opened := m.ok(tc.entity, Command{Action: "open", Entity: tc.entity, Station: tc.station, Relation: tc.relation, Employee: tc.employee, Kind: Initial})
		required := opened.Required
		if !required.Declaration || required.Registry != tc.registry || required.SignedMandate != tc.mandate || required.BranchPowers != tc.branch || required.OperatorCheck != tc.mandate {
			t.Fatalf("wrong request for %s: %+v", tc.relation, required)
		}
		if v := m.ok(tc.entity, Command{Action: "status", Claim: opened.ID}); v.Required != required {
			t.Fatal("missing evidence request on resume")
		}
	}
}

func TestVerificationRefusalDoesNotRevealAnotherOrganization(t *testing.T) {
	m := fixture(t)
	e := m.Facts.Entities["a"]
	e.Verified = false
	m.Facts.Entities["a"] = e
	if _, err := m.call("a", open(site)); err == nil || err.Error() != "LEGAL_ENTITY_NOT_VERIFIED" {
		t.Fatal("wrong refusal for a declared entity", err)
	}
	m.fails("b", open(site), ErrDenied)
	delete(m.Facts.Entities, "a")
	m.fails("a", open(site), ErrDenied)
	if len(m.Claims) > 0 || len(m.Audit) > 0 {
		t.Fatal("unverified claim changed state")
	}
}
