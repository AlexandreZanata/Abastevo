//go:build integration

package adapters

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/stationprofile/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/stationprofile/authority"
	base "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/stationprofile/domain"
	rep "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/stationprofile/domain/representation"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

//go:embed testdata/organization_claims.sql
var representationFixture string

// The fixture locks the entire small test set, a stricter boundary than the
// station and quota locks required of a future production store. Its schema
// and all source documents are absent from the application binary.
type isolatedClaims struct {
	pool      *pgxpool.Pool
	failAudit atomic.Bool
}

func (s *isolatedClaims) WithClaimSet(ctx context.Context, session string, _ rep.Command, apply func(*rep.Records, rep.Principal, rep.Facts) error) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var r rep.Records
		if err := tx.QueryRow(ctx, `SELECT working_set FROM claim_lab.registry WHERE singleton FOR UPDATE`).Scan(&r); err != nil {
			return err
		}
		var by rep.Principal
		if err := tx.QueryRow(ctx, `SELECT subject FROM claim_lab.sessions WHERE ticket=$1 FOR SHARE`, session).Scan(&by); err != nil {
			return rep.ErrDenied
		}
		var facts rep.Facts
		if err := tx.QueryRow(ctx, `SELECT jsonb_object_agg(kind,facts) FROM claim_lab.sources`).Scan(&facts); err != nil {
			return err
		}
		before := len(r.Audit)
		if err := apply(&r, by, facts); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE claim_lab.registry SET working_set=$1 WHERE singleton`, r); err != nil {
			return err
		}
		for _, ended := range []bool{true, false} {
			for _, a := range r.Authorities {
				if (a.State == "REVOKED" || a.State == "EXPIRED") != ended {
					continue
				}
				if _, err := tx.Exec(ctx, `INSERT INTO claim_lab.authorities VALUES($1,$2,$3) ON CONFLICT (id) DO UPDATE SET station=excluded.station,state=excluded.state`, a.ID, a.Station, a.State); err != nil {
					return err
				}
			}
		}
		if s.failAudit.Load() {
			return errors.New("synthetic audit outage")
		}
		for i := before; i < len(r.Audit); i++ {
			if _, err := tx.Exec(ctx, `INSERT INTO claim_lab.audit VALUES ($1,$2)`, i+1, r.Audit[i]); err != nil {
				return err
			}
		}
		return nil
	})
}

func TestOrganizationRepresentationCommitsOneReviewedSetAndItsAudit(t *testing.T) {
	exerciseClaimRace(t, false)
}

func TestOrganizationRepresentation_VAL_17_TwoReviewersDecideOneStation(t *testing.T) {
	exerciseClaimRace(t, true)
}

func exerciseClaimRace(t *testing.T, sameClaim bool) {
	ctx := t.Context()
	pool, _, _ := freshClaimDB(t)
	insert := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	var absent bool
	if err := pool.QueryRow(ctx, "SELECT to_regnamespace('claim_lab') IS NULL").Scan(&absent); err != nil || !absent {
		t.Fatal("test schema must be absent after normal migrations", err)
	}
	insert(representationFixture)
	insert(`INSERT INTO claim_lab.registry VALUES(true,$1)`, rep.NewRecords())
	now := time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC)
	id := func() string {
		v, err := jobs.NewUUIDv4()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	station, operator := id(), "99123456000190"
	facts := rep.Facts{
		Stations:      map[string]rep.Station{station: {Open: true, Operator: operator, Revision: "v1"}},
		Organizations: map[string]rep.Organization{}, Members: map[string]rep.Member{}, Entities: map[string]rep.Entity{},
		Accounts: map[string]bool{"one": true, "two": true, "staff": true, "second": true}, Reviewers: map[string]bool{"staff": true, "second": true}, Evidence: map[string]rep.Evidence{},
	}
	for _, account := range []string{"one", "two"} {
		facts.Organizations[account] = rep.Organization{Status: "ACTIVE"}
		facts.Members[account] = rep.Member{Account: account, Organization: account, Revision: "v1", IdentityRef: "identity-" + account, Active: true, CanSubmit: true}
		facts.Entities[account] = rep.Entity{Organization: account, Verified: true, Establishment: "99123456000271", Revision: "v1"}
		insert(`INSERT INTO claim_lab.sessions VALUES ($1,$2)`, account, rep.Principal{Account: account, Membership: account, Fresh: true})
	}
	insert(`INSERT INTO claim_lab.sessions VALUES ('staff',$1),('scheduler',$2)`, rep.Principal{Account: "staff", Fresh: true}, rep.Principal{Scheduler: true})
	insert("INSERT INTO claim_lab.sessions VALUES ('second',$1)", rep.Principal{Account: "second", Fresh: true})
	insert(`INSERT INTO claim_lab.sources SELECT key,value FROM jsonb_each($1::jsonb)`, facts)
	store := &isolatedClaims{pool: pool}
	service := app.OrganizationClaims{Store: store, Now: func() time.Time { return now }, NewID: jobs.NewUUIDv4}
	call := func(ticket string, c rep.Command) rep.Result {
		t.Helper()
		if c.Operation == "" {
			c.Operation = id()
		}
		v, err := service.Execute(ctx, ticket, c)
		if err != nil {
			t.Fatal(c.Action, err)
		}
		return v
	}
	var claims []string
	for _, account := range []string{"one", "two"} {
		x := call(account, rep.Command{Action: "open", Station: station, Entity: account, Kind: rep.Initial, Relation: rep.Branch})
		d := call(account, rep.Command{Action: "declare", Claim: x.ID})
		raw := []byte("%PDF-1.4\n% synthetic signed declaration " + d.Declaration + "\n%%EOF")
		if err := base.ValidateProofBytes("declaration.pdf", "application/pdf", raw); err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(raw)
		proof := id()
		facts.Evidence[proof] = rep.Evidence{Station: station, Declaration: d.Declaration, Member: account, Type: "authorization", Bytes: len(raw), Received: now, Digest: hex.EncodeToString(sum[:]), Revision: "1", PowersID: id(), SignatureValid: true, IndependentRegistry: true,
			Powers: authority.CompanyFacts{Branches: map[string]bool{operator: true}, People: []authority.PersonAuthority{{Document: "identity-" + account, Role: "administrator", Powers: []string{"manage"}, Branches: []string{operator}}}}}
		insert(`UPDATE claim_lab.sources SET facts=$1 WHERE kind='Evidence'`, facts.Evidence)
		call(account, rep.Command{Action: "upload", Claim: x.ID, Proof: proof})
		call("scheduler", rep.Command{Action: "check", Claim: x.ID})
		claims = append(claims, x.ID)
	}
	state := func() rep.Records {
		t.Helper()
		var r rep.Records
		var n, live int
		if err := pool.QueryRow(ctx, `SELECT working_set,(SELECT count(*) FROM claim_lab.audit),(SELECT count(*) FROM claim_lab.authorities WHERE state IN ('ACTIVE','SUSPENDED')) FROM claim_lab.registry`).Scan(&r, &n, &live); err != nil || len(r.Audit) != n || len(r.Authorities) != live {
			t.Fatal("incomplete transaction", err)
		}
		return r
	}
	initial := state()
	if len(initial.Claims) != 2 || len(initial.Authorities) != 0 || len(initial.Team) != 0 {
		t.Fatal("root or proof granted authority")
	}
	use := rep.Command{Action: "use", Scope: "stn.price.publish"}
	for _, subject := range []string{"one", "two"} {
		if call(subject, use).Allowed || initial.Claims[claims[0]].State != "in_review" || initial.Claims[claims[1]].State != "in_review" {
			t.Fatal("permission before review")
		}
	}
	var approvals []rep.Command
	staff := []string{"staff", "second"}
	for i, claim := range claims {
		if sameClaim {
			claim = claims[0]
		}
		seen := call(staff[i], rep.Command{Action: "inspect", Claim: claim})
		approvals = append(approvals, rep.Command{Operation: id(), Action: "approve", Claim: claim, Seen: seen.Snapshot, Reason: "EVIDENCE", Message: "Independent review"})
	}
	before, _ := json.Marshal(state())
	store.failAudit.Store(true)
	if out, err := service.Execute(ctx, "staff", approvals[0]); err == nil || out.ID != "" {
		t.Fatal("audit failure returned a grant")
	}
	store.failAudit.Store(false)
	after, _ := json.Marshal(state())
	if string(before) != string(after) {
		t.Fatal("audit failure left a partial decision")
	}
	ready := make(chan struct{})
	outcomes := make(chan error, 2)
	for i, command := range approvals {
		go func() { <-ready; _, err := service.Execute(ctx, staff[i], command); outcomes <- err }()
	}
	close(ready)
	wins, conflicts := 0, 0
	for range 2 {
		err := <-outcomes
		switch {
		case err == nil:
			wins++
		case errors.Is(err, rep.ErrConflict):
			conflicts++
		default:
			t.Fatal(err)
		}
	}
	r := state()
	if wins != 1 || conflicts != 1 || len(r.Authorities) != 1 || len(r.Decisions) != 2 || len(r.Team) != 1 {
		t.Fatal("more than one holder or incomplete losing decision", wins, conflicts)
	}
	for _, a := range r.Authorities {
		if sameClaim && a.Claim != claims[0] {
			t.Fatal("the reviewed claimant did not win")
		}
		if a.State != "ACTIVE" || a.Organization != r.Claims[a.Claim].Organization || r.Claims[a.Claim].State != "approved" {
			t.Fatal("wrong holder")
		}
		for _, g := range r.Team {
			if g.Authority != a.ID || g.Member != a.Organization || g.Role != rep.Admin {
				t.Fatal("incorrect administrator")
			}
			use.Authority, use.Assignment = a.ID, g.ID
		}
		if !call(a.Organization, use).Allowed {
			t.Fatal("reviewed station administrator has no permission")
		}
		reviewer := a.Decider
		for i, ticket := range staff {
			if ticket != reviewer {
				continue
			}
			n := len(state().Audit)
			if receipt := call(ticket, approvals[i]); !receipt.Replayed || receipt.ID != a.ID || len(state().Audit) != n {
				t.Fatal("lost replay or duplicate audit")
			}
		}
		for _, d := range r.Decisions {
			audited := false
			for _, e := range r.Audit {
				if e.Actor == reviewer && e.Target == d.Target && e.Reason == d.Reason && e.Action == "claim.claim."+r.Claims[d.Target].State {
					audited = true
				}
			}
			if !audited || d.Actor != reviewer {
				t.Fatal("reviewer identity not recorded")
			}
		}
		for _, x := range r.Claims {
			if x.ID == a.Claim {
				continue
			}
			if x.State != "denied" || x.Reason != "COMPETING" || call(x.Account, use).Allowed {
				t.Fatal("other party gained access or lost its decision")
			}
			if _, err := service.Execute(ctx, x.Account, rep.Command{Action: "status", Claim: a.Claim}); !errors.Is(err, rep.ErrDenied) {
				t.Fatal("other party can read winner", err)
			}
			appeal := call(x.Account, rep.Command{Action: "contest", Claim: x.ID, Reason: "APPEAL"})
			after := state()
			if after.Cases[appeal.ID].State != "OPEN" || after.Authorities[a.ID] != a || call(x.Account, use).Allowed {
				t.Fatal("contest failed or transferred authority")
			}
		}
	}
}
