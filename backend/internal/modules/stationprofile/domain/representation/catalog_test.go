package representation

import (
	"testing"
	"time"
)

func TestCatalogMergeRequiresOneIndependentChoiceAndNeverWritesTheCatalog(t *testing.T) {
	for _, holder := range []string{"none", "same", "different"} {
		t.Run(holder, func(t *testing.T) {
			m := fixture(t)
			old := m.grant()
			m.ok("a", Command{Action: "assign", Authority: old, Member: "a2", Role: Manager, TeamVersion: 1})
			survivor := m.Facts.Stations[branch]
			survivor.Operator = operator
			m.Facts.Stations[branch] = survivor
			var keep string
			if holder != "none" {
				c := open(branch)
				if holder == "different" {
					c.Entity = "b"
					c.Relation = Mandate
				}
				x := m.ok(c.Entity, c)
				m.prove(x.ID)
				keep = m.ok("r1", m.review("r1", x.ID, "approve")).ID
			}
			source := m.Facts.Stations[site]
			source.Survivor = branch
			m.Facts.Stations[site] = source
			m.ok("job", Command{Action: "sweep"})
			m.ok("job", Command{Action: "sweep"})
			if m.ok("", Command{Action: "badge", Station: site}).Allowed {
				t.Fatal("absorbed badge active")
			}
			cmd := Command{Action: "merge", Station: site, Authority: keep}
			if holder == "different" {
				if len(m.Cases) != 1 {
					t.Fatal("merge did not open a single conflict")
				}
				for _, v := range m.Cases {
					cmd.Case = v.ID
				}
				m.fails("r2", cmd, ErrConflict)
				m.ok("r2", Command{Action: "take", Case: cmd.Case})
			}
			cmd.Seen = m.ok("r2", Command{Action: "inspect_merge", Station: site}).Snapshot
			result := m.ok("r2", cmd)
			if m.Facts.Stations[site] != source || m.Facts.Stations[branch] != survivor {
				t.Fatal("changed the catalog")
			}
			if result.ID == "" || m.Authorities[result.ID].Station != branch || !m.ok("", Command{Action: "badge", Station: branch}).Allowed {
				t.Fatal("no authority on survivor")
			}
			managers := 0
			for _, v := range m.Team {
				if v.Authority == result.ID && v.Member == "a2" && v.Ended.IsZero() {
					managers++
				}
			}
			if (managers == 1) != (holder != "different") {
				t.Fatal("team lost or transferred to a competing holder", managers)
			}
		})
	}
}

func TestLegacyAccountWithoutRecordedExpiryRemainsTheLiveHolder(t *testing.T) {
	m := fixture(t)
	m.Authorities["old"] = Authority{ID: "old", Account: "guest", Station: site, Version: 1, State: "ACTIVE"}
	m.fails("a", open(site), ErrConflict)
}

func TestReviewCannotAcceptSubstitutedEvidenceOrRequestSecrets(t *testing.T) {
	m := fixture(t)
	x := m.ok("a", open(site))
	m.prove(x.ID)
	c := m.review("r1", x.ID, "request_info")
	c.Message = "Send the certificate password"
	m.fails("r1", c, ErrInvalid)
	proof := m.Claims[x.ID].Proof
	e := m.Facts.Evidence[proof]
	e.Digest = "replaced"
	m.Facts.Evidence[proof] = e
	m.fails("r1", m.review("r1", x.ID, "approve"), ErrEvidence)
}

func TestMembershipAndLegalEntityChangesRequireNewReview(t *testing.T) {
	m := fixture(t)
	id := m.grant()
	e := m.Facts.Entities["a"]
	e.Verified = false
	e.UnverifiedAt = m.Now
	m.Facts.Entities["a"] = e
	m.Now = m.Now.Add(30 * 24 * time.Hour)
	m.ok("job", Command{Action: "sweep"})
	if m.Authorities[id].Reason != "REVIEW_DUE" {
		t.Fatal("missing escalation")
	}
	m.ok("r1", Command{Action: "revoke", Authority: id, Version: 1, Reason: "LEGAL_ENTITY", Message: "No longer verified."})
	if m.Authorities[id].State != "REVOKED" {
		t.Fatal("not revoked")
	}
}
