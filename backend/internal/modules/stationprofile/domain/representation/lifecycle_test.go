package representation

import (
	"testing"
	"time"
)

func TestProportionalProofAndNetworkClaimsNeverBorrowAnotherBranch(t *testing.T) {
	m := fixture(t)
	c := open(site)
	c.Batch = "network"
	one := m.ok("a", c)
	m.prove(one.ID, operator, subsidiary)
	first := m.Claims[one.ID]
	c.Station, c.Relation = branch, Branch
	two := m.ok("a", c)
	m.proveWithPowers(two.ID, first.PowersID, operator, subsidiary)
	other := m.Claims[two.ID]
	f := m.Facts.Evidence[other.Proof]
	f.Powers.People[0].Branches = []string{operator}
	m.Facts.Evidence[other.Proof] = f
	m.fails("r1", m.review("r1", two.ID, "approve"), ErrEvidence)
	if first.Declaration == other.Declaration {
		t.Fatal("shared declaration")
	}
	f.Powers = m.Facts.Evidence[first.Proof].Powers
	f.Employee = true
	f.MandateSigned = false
	m.Facts.Evidence[other.Proof] = f
	m.fails("r1", m.review("r1", other.ID, "approve"), ErrEvidence)
	f.MandateSigned = true
	m.Facts.Evidence[other.Proof] = f
	m.ok("r1", m.review("r1", other.ID, "approve"))
	if len(m.Authorities) != 1 || m.Claims[one.ID].State != "in_review" {
		t.Fatal("network granted by implication")
	}
	m.ok("r1", m.review("r1", one.ID, "approve"))
	if len(m.Authorities) != 2 {
		t.Fatal("independent authorities missing")
	}
}

func TestInformationDeadlineDoesNotExtendEvidenceAndDenialAllowsOneAppeal(t *testing.T) {
	m := fixture(t)
	x := m.ok("a", open(site))
	m.prove(x.ID)
	req := m.review("r1", x.ID, "request_info")
	req.Days = 31
	m.fails("r1", req, ErrInvalid)
	req.Days = 0
	req.Message = ""
	m.fails("r1", req, ErrInvalid)
	req.Message = "Clarify branch coverage."
	asked := m.ok("r1", req)
	if !asked.Deadline.Equal(m.Now.AddDate(0, 0, 15)) {
		t.Fatal("wrong deadline")
	}
	m.Now = m.Now.Add(25 * time.Hour)
	m.ok("a", Command{Action: "answer", Claim: x.ID, Message: "See additional evidence."})
	m.ok("job", Command{Action: "check", Claim: x.ID})
	m.fails("r1", m.review("r1", x.ID, "approve"), ErrEvidence)
	deny := m.review("r1", x.ID, "deny")
	m.ok("r1", deny)
	m.fails("guest", Command{Action: "contest", Claim: x.ID}, ErrDenied)
	appeal := Command{Action: "contest", Claim: x.ID, Reason: "APPEAL"}
	v := m.ok("a", appeal)
	m.fails("a", appeal, ErrDuplicate)
	m.fails("r1", Command{Action: "take", Case: v.ID}, ErrSelf)
	m.ok("r2", Command{Action: "take", Case: v.ID})
	m.ok("r2", Command{Action: "uphold", Case: v.ID, Reason: "EVIDENCE"})
	if m.Claims[x.ID].State != "denied" || len(m.Authorities) != 0 {
		t.Fatal("appeal rewrote denial or granted representation")
	}
	next := m.Claims[m.Cases[v.ID].FollowUp]
	if next.ID == x.ID || next.Linked != x.ID || next.State != "draft" || next.Proof != "" || next.Declaration != "" || next.Member != "a" {
		t.Fatal("upheld appeal did not create a separate draft")
	}
	for _, e := range m.Audit {
		if e.Target == next.ID && e.Actor != "r2" {
			t.Fatal("appeal follow-up misattributed to claimant")
		}
	}
	m.fails("a", appeal, ErrDuplicate)
	m.Now = m.Now.AddDate(0, 0, 31)
	m.fails("a", appeal, ErrConflict)
}

func TestExpiredUnansweredClaimAndDepartingRequesterHaveNoDecision(t *testing.T) {
	for _, left := range []bool{false, true} {
		m := fixture(t)
		x := m.ok("a", open(site))
		m.prove(x.ID)
		want := "expired"
		if left {
			v := m.Facts.Members["a"]
			v.Active = false
			m.Facts.Members["a"] = v
			want = "cancelled"
		} else {
			reply := m.ok("r1", m.review("r1", x.ID, "request_info"))
			m.Now = reply.Deadline
		}
		m.ok("job", Command{Action: "sweep"})
		if m.Claims[x.ID].State != want || len(m.Authorities) != 0 {
			t.Fatal("invalid terminal outcome", m.Claims[x.ID].State)
		}
	}
}

func TestExpiryRemindersAndRenewalNeedFreshEvidenceAndKeepHistory(t *testing.T) {
	m := fixture(t)
	id := m.grant()
	a := m.Authorities[id]
	if a.Until != m.Now.AddDate(1, 0, 0) {
		t.Fatal("invalid default validity")
	}
	for _, days := range []int{60, 30, 7} {
		m.Now = a.Until.AddDate(0, 0, -days)
		n := len(m.Notices)
		for range 2 {
			m.ok("job", Command{Action: "sweep"})
		}
		if len(m.Notices) != n+1 {
			t.Fatal("missing or duplicate reminder", days)
		}
	}
	next := open(site)
	next.Kind, next.Linked = Renewal, a.Claim
	renewal := m.ok("a", next)
	m.prove(renewal.ID)
	decision := m.review("r1", renewal.ID, "approve")
	decision.Operation = m.NewID()
	decision.Months = 25
	m.fails("r1", decision, ErrInvalid)
	decision.Months = 12
	m.ok("r1", decision)
	m.ok("r1", decision)
	b := m.Authorities[id]
	if b.Version != 2 || !b.Until.After(a.Until) || b.Claim == a.Claim || len(m.Authorities) != 1 || len(m.Decisions) != 2 {
		t.Fatal("new authority, duplicate decision or no extension")
	}
	m.Now = b.Until
	if m.ok("", Command{Action: "badge", Station: site}).Allowed || m.Authorities[id].State != "EXPIRED" {
		t.Fatal("expired badge")
	}
	m.ok("r1", decision)
	if m.Authorities[id].State != "EXPIRED" {
		t.Fatal("stale command reactivated representation")
	}
}

func TestAnUpheldSuspensionAppealCannotBypassTheIndependentRecheck(t *testing.T) {
	m := fixture(t)
	id := m.grant()
	m.ok("r1", Command{Action: "suspend", Authority: id, Version: 1, Reason: "POWERS", Message: "Substantiated risk"})
	v := m.ok("a", Command{Action: "contest", Authority: id, Reason: "APPEAL"})
	m.ok("r2", Command{Action: "take", Case: v.ID})
	uphold := Command{Action: "uphold", Case: v.ID, Reason: "EVIDENCE"}
	m.fails("r2", uphold, ErrEvidence)
	m.Facts.Rechecks[id] = Recheck{Version: 2, Station: site, OperatorRevision: "v1", Entity: "a", EntityRevision: "1", Checked: m.Now, Independent: true}
	m.ok("r2", uphold)
	if m.Authorities[id].State != "ACTIVE" || m.Authorities[id].Decider != "r2" || m.Authorities[id].Version != 3 || len(m.Decisions) != 4 {
		t.Fatal("missing restoration or appeal decision")
	}
}

func TestRevocationAppealNeedsAnotherClaimAndCannotRestoreTheOldGrant(t *testing.T) {
	m := fixture(t)
	id := m.grant()
	old := m.Authorities[id]
	m.ok("r1", Command{Action: "revoke", Authority: id, Version: 1, Reason: "POWERS", Message: "Substantiated risk"})
	v := m.ok("a", Command{Action: "contest", Authority: id, Reason: "APPEAL"})
	m.ok("r2", Command{Action: "take", Case: v.ID})
	m.ok("r2", Command{Action: "uphold", Case: v.ID, Reason: "EVIDENCE"})
	draft := m.Claims[m.Cases[v.ID].FollowUp]
	if m.Authorities[id].State != "REVOKED" || draft.State != "draft" || draft.Linked != old.Claim || draft.ID == old.Claim {
		t.Fatal("revocation was undone or follow-up claim missing")
	}
}
