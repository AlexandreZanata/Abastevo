package representation

import (
	"testing"
)

func TestOneReviewedSetAndExplicitConsentForAnyHandover(t *testing.T) {
	m := fixture(t)
	x := m.ok("a", open(site))
	m.prove(x.ID)
	old := m.review("r1", x.ID, "approve")
	other := open(site)
	other.Entity = "b"
	other.Relation = Mandate
	y := m.ok("b", other)
	m.prove(y.ID)
	m.fails("r1", old, ErrConflict)
	a := m.ok("r2", m.review("r2", y.ID, "approve"))
	if m.Claims[x.ID].State != "denied" || len(m.Authorities) != 1 || len(m.Decisions) != 2 {
		t.Fatal("competing set unresolved")
	}
	m.fails("a", Command{Action: "status", Claim: y.ID}, ErrDenied)
	c := open(site)
	c.Kind = Transfer
	fresh := m.ok("a", c)
	m.prove(fresh.ID)
	m.fails("r1", m.review("r1", fresh.ID, "approve"), ErrDenied)
	m.fails("a", Command{Action: "consent", Authority: a.ID, Claim: fresh.ID}, ErrDenied)
	m.ok("b", Command{Action: "consent", Authority: a.ID, Claim: fresh.ID})
	next := m.ok("r1", m.review("r1", fresh.ID, "approve"))
	if m.Authorities[a.ID].State != "REVOKED" || m.Authorities[next.ID].State != "ACTIVE" || m.Authorities[next.ID].Organization != "a" {
		t.Fatal("handover not atomic")
	}
}

func TestAccountHolderTransferRequiresConsentOrIndependentlyUpheldContest(t *testing.T) {
	for _, consent := range []bool{false, true} {
		m := fixture(t)
		m.Authorities["account"] = Authority{ID: "account", Station: site, Account: "guest", State: "ACTIVE", Version: 1, Revision: "v1", Operator: operator, Until: m.Now.AddDate(1, 0, 0)}
		m.fails("a", open(site), ErrConflict)
		c := open(site)
		c.Kind = Transfer
		x := m.ok("a", c)
		m.prove(x.ID)
		m.fails("r1", m.review("r1", x.ID, "approve"), ErrDenied)
		if consent {
			m.ok("guest", Command{Action: "consent", Authority: "account", Claim: x.ID})
		} else {
			dispute := m.ok("a", Command{Action: "contest", Authority: "account", Linked: x.ID, Reason: "TRANSFER"})
			m.ok("r1", Command{Action: "take", Case: dispute.ID})
			m.ok("r1", Command{Action: "uphold", Case: dispute.ID, Reason: "EVIDENCE"})
		}
		if m.Authorities["account"].State != "ACTIVE" || len(m.Authorities) != 1 {
			t.Fatal("the case alone transferred representation")
		}
		next := m.ok("r2", m.review("r2", x.ID, "approve"))
		if m.Authorities["account"].State != "REVOKED" || m.Authorities[next.ID].State != "ACTIVE" {
			t.Fatal("account grant survived")
		}
	}
}

func TestAuthorityUseChecksCatalogHolderAndReasonedSuspensionEveryTime(t *testing.T) {
	m := fixture(t)
	id := m.grant()
	badge := func(want bool) {
		m.Helper()
		if m.ok("", Command{Action: "badge", Station: site}).Allowed != want {
			t.Fatal("incorrect badge", want)
		}
	}
	badge(true)
	report := m.ok("guest", Command{Action: "contest", Authority: id, Reason: "IMPERSONATION"})
	badge(true)
	m.fails("r1", Command{Action: "take", Case: report.ID}, ErrSelf)
	m.ok("r2", Command{Action: "take", Case: report.ID})
	m.ok("r2", Command{Action: "dismiss", Case: report.ID, Reason: "EVIDENCE"})
	suspend := Command{Action: "suspend", Authority: id, Reason: "IMPERSONATION", Version: 1}
	m.fails("r2", suspend, ErrInvalid)
	suspend.Message = "Independent review found substantiated risk."
	m.ok("r2", suspend)
	badge(false)
	restore := Command{Action: "restore", Authority: id, Version: 2, Reason: "EVIDENCE"}
	m.fails("r2", restore, ErrEvidence)
	m.Facts.Rechecks[id] = Recheck{Version: 2, Station: site, OperatorRevision: "v1", Entity: "a", EntityRevision: "1", Checked: m.Now, Independent: true}
	m.ok("r2", restore)
	badge(true)
	catalog := m.Facts.Stations[site]
	for _, reason := range []string{"change", "close", "suspend", "entity"} {
		e := m.Facts.Entities["a"]
		switch reason {
		case "change":
			s := catalog
			s.Revision = "v2"
			m.Facts.Stations[site] = s
		case "close":
			s := catalog
			s.Open = false
			s.ClosedAt = m.Now
			m.Facts.Stations[site] = s
		case "suspend":
			m.Facts.Organizations["a"] = Organization{Status: "SUSPENDED"}
		case "entity":
			other := e
			other.Verified = false
			m.Facts.Entities["a"] = other
		}
		badge(false)
		if !m.Authorities[id].ReviewNeeded {
			t.Fatal("review not opened", reason)
		}
		m.Facts.Stations[site] = catalog
		m.Facts.Entities["a"] = e
		m.Facts.Organizations["a"] = Organization{Status: "ACTIVE"}
		badge(true)
	}
	m.ok("a", Command{Action: "relinquish", Authority: id, Version: m.Authorities[id].Version, Reason: "RELINQUISHED"})
	badge(false)
}

func TestStationTeamDoesNotElevateTheOrganizationAndSurvivesDeparture(t *testing.T) {
	m := fixture(t)
	id := m.grant()
	a := m.Authorities[id]
	var first string
	for _, g := range m.Team {
		first = g.ID
	}
	assign := Command{Action: "assign", Authority: id, Member: "b", Role: Manager, TeamVersion: a.TeamVersion}
	m.fails("a", assign, ErrDenied)
	assign.Member = "a2"
	m.fails("a2", assign, ErrDenied)
	m.fails("a", Command{Action: "end", Authority: id, Assignment: first, TeamVersion: a.TeamVersion}, ErrLast)
	assign.Temporary = true
	m.fails("a", assign, ErrInvalid)
	assign.Until = m.Now.AddDate(0, 0, 91)
	m.fails("a", assign, ErrInvalid)
	assign.Until = m.Now.AddDate(0, 0, 90)
	delegated := m.ok("a", assign)
	use := Command{Action: "use", Authority: id, Assignment: delegated.ID, Scope: "price.publish"}
	if !m.ok("a2", use).Allowed || m.Audit[len(m.Audit)-1].Delegation != delegated.ID {
		t.Fatal("delegated action unattributed")
	}
	m.fails("a", assign, ErrConflict)
	assign.TeamVersion = m.Authorities[id].TeamVersion
	assign.Member = "a3"
	assign.Role = Admin
	m.fails("a2", assign, ErrDenied)
	m.Now = assign.Until
	if m.ok("a2", use).Allowed {
		t.Fatal("temporary role outlived deadline")
	}
	assign.TeamVersion = m.Authorities[id].TeamVersion
	assign.Member = "a2"
	assign.Role = Admin
	assign.Until = m.Now.AddDate(0, 0, 3)
	delegated = m.ok("a", assign)
	owner := m.Facts.Members["a"]
	owner.Active = false
	m.Facts.Members["a"] = owner
	use.Assignment = delegated.ID
	if m.ok("a2", use).Allowed || m.Authorities[id].State != "ACTIVE" {
		t.Fatal("departing administrator changed title or left delegation")
	}
	claim := open(site)
	claim.Kind = Recovery
	claim.Linked = a.Claim
	x := m.ok("a3", claim)
	m.prove(x.ID)
	m.ok("r2", m.review("r2", x.ID, "approve"))
	if m.Authorities[id].Until != a.Until {
		t.Fatal("recovery extended validity")
	}
}

func TestAssignmentMustCoverTheSpecificStationPermission(t *testing.T) {
	m := fixture(t)
	id := m.grant()
	var assignment string
	for key := range m.Team {
		assignment = key
	}
	use := Command{Action: "use", Authority: id, Assignment: assignment, Scope: "stn.price.publish"}
	if !m.ok("a", use).Allowed || m.ok("b", use).Allowed {
		t.Fatal("price publishing leaked or rejected")
	}
	use.Scope = "stn.unlisted"
	if m.ok("a", use).Allowed {
		t.Fatal("invented permission")
	}
	status := Command{Action: "authority_status", Authority: id}
	m.fails("b", status, ErrDenied)
	m.ok("r2", Command{Action: "suspend", Authority: id, Version: 1, Reason: "IMPERSONATION", Message: "Independent investigation"})
	if v := m.ok("a", status); v.State != "SUSPENDED" || v.Reason != "IMPERSONATION" || v.Allowed || v.Version != 2 {
		t.Fatal("holder was not told why access was suspended")
	}
}
