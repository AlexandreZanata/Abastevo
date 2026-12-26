package application

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
)

type verifyStore struct {
	mu        sync.Mutex
	rows      map[string]SuggestionRow
	decisions int
}

func (f *verifyStore) GetSuggestion(_ context.Context, id string) (SuggestionRow, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	row, ok := f.rows[id]
	if !ok {
		return SuggestionRow{}, ErrSuggestionNotFound
	}
	return row, nil
}

func (f *verifyStore) DecideSuggestion(_ context.Context, decision SuggestionDecision) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	row, ok := f.rows[decision.SuggestionID]
	if !ok || row.State != SuggestionPending {
		return 0, nil
	}
	f.decisions++
	row.State = decision.Decision
	f.rows[row.ID] = row
	return 1, nil
}

func (f *verifyStore) ListPending(_ context.Context, _ int) ([]SuggestionRow, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []SuggestionRow
	for _, row := range f.rows {
		if row.State == SuggestionPending {
			out = append(out, row)
		}
	}
	return out, nil
}

func storedRow(id, cnpj, ibge string) SuggestionRow {
	body, _ := json.Marshal(Proposal{DisplayName: "Posto", MunicipalityCode: ibge, State: "SP", CNPJ: cnpj})
	return SuggestionRow{ID: id, AccountID: "acc-1", Proposal: body, State: SuggestionPending}
}

func verifyPorts(store *verifyStore) VerifyPorts {
	n := 0
	return VerifyPorts{
		Store: store,
		Official: func(_ context.Context, cnpj string) (OfficialStation, error) {
			if cnpj == "04218406000104" {
				return OfficialStation{DisplayName: "ALFA", MunicipalityCode: "3550308", State: "SP"}, nil
			}
			return OfficialStation{}, ErrStationUnknown
		},
		Resolve: func(context.Context, string, OfficialStation) (string, error) { return "station-alfa", nil },
		NewID: func() (string, error) {
			n++
			return "dec-" + string(rune('0'+n)), nil
		},
	}
}

func TestAutoVerifyApprovesExactMatchOnly(t *testing.T) {
	store := &verifyStore{rows: map[string]SuggestionRow{
		"s-1": storedRow("s-1", "04218406000104", "3550308"),
		"s-2": storedRow("s-2", "12ABC34501DE35", "3550308"),
		"s-3": storedRow("s-3", "04218406000104", "3106200"),
	}}
	ports := verifyPorts(store)

	approved, err := AutoVerify(context.Background(), ports, "s-1")
	if err != nil || !approved.Approved || approved.StationID != "station-alfa" {
		t.Fatalf("exact = %+v, err = %v", approved, err)
	}
	// Unknown station and conflicting municipality stay pending.
	deferred, err := AutoVerify(context.Background(), ports, "s-2")
	if err != nil || deferred.Approved {
		t.Fatalf("unknown = %+v, err = %v", deferred, err)
	}
	conflict, err := AutoVerify(context.Background(), ports, "s-3")
	if err != nil || conflict.Approved {
		t.Fatalf("conflict = %+v, err = %v", conflict, err)
	}
	if store.rows["s-1"].State != "approved" {
		t.Fatalf("state = %q", store.rows["s-1"].State)
	}
	// Replay of a decided record is a harmless no-op.
	replay, err := AutoVerify(context.Background(), ports, "s-1")
	if err != nil || replay.Approved {
		t.Fatalf("replay = %+v, err = %v", replay, err)
	}
}

func TestDecideEnforcesReviewerReasonAndPending(t *testing.T) {
	store := &verifyStore{rows: map[string]SuggestionRow{
		"s-1": storedRow("s-1", "04218406000104", "3550308"),
	}}
	ports := verifyPorts(store)

	if err := Decide(context.Background(), ports, "s-1", "", true, "ok", "station-alfa"); err != ErrVerifyReviewer {
		t.Fatalf("reviewer err = %v", err)
	}
	if err := Decide(context.Background(), ports, "s-1", "op-1", true, "  ", "station-alfa"); err != ErrVerifyReason {
		t.Fatalf("reason err = %v", err)
	}
	if err := Decide(context.Background(), ports, "s-1", "op-1", false, "not a station", ""); err != nil {
		t.Fatalf("reject: %v", err)
	}
	if store.rows["s-1"].State != "rejected" {
		t.Fatalf("state = %q", store.rows["s-1"].State)
	}
	if err := Decide(context.Background(), ports, "s-1", "op-2", true, "override", "station-alfa"); err != ErrVerifyClosed {
		t.Fatalf("second decision err = %v", err)
	}
	if err := Decide(context.Background(), ports, "missing", "op-1", true, "ok", "s"); err == nil {
		t.Fatal("missing record must fail")
	}
}

func TestGoneAuthorDefersAutomationAndFailsReviewClosed(t *testing.T) {
	store := &verifyStore{rows: map[string]SuggestionRow{
		"s-1": storedRow("s-1", "04218406000104", "3550308"),
	}}
	ports := verifyPorts(store)
	ports.AccountLive = func(_ context.Context, _ string) (bool, error) { return false, nil }

	deferred, err := AutoVerify(context.Background(), ports, "s-1")
	if err != nil || deferred.Approved {
		t.Fatalf("gone author = %+v, err = %v (must defer)", deferred, err)
	}
	if err := Decide(context.Background(), ports, "s-1", "op-1", true, "ok", "station-alfa"); err != ErrAccountGone {
		t.Fatalf("review err = %v (must fail closed)", err)
	}
	if store.rows["s-1"].State != SuggestionPending {
		t.Fatalf("state = %q (must stay pending)", store.rows["s-1"].State)
	}
}

func TestChargingProposalCannotEnterFuelVerification(t *testing.T) {
	row := storedRow("charge-1", "04218406000104", "3550308")
	row.Proposal = []byte(`{"kind":"charging_site","DisplayName":"Synthetic","MunicipalityCode":"3550308","State":"SP","CNPJ":"04218406000104"}`)
	store := &verifyStore{rows: map[string]SuggestionRow{row.ID: row}}
	ports := verifyPorts(store)
	ports.Official = func(context.Context, string) (OfficialStation, error) {
		t.Fatal("fuel resolver received charging intake")
		return OfficialStation{}, nil
	}
	ctx := context.Background()
	if result, err := AutoVerify(ctx, ports, row.ID); err != nil || result.Approved {
		t.Fatalf("auto verify = %+v, %v", result, err)
	}
	if err := Decide(ctx, ports, row.ID, "synthetic-reviewer", true, "synthetic", "fuel-id"); err != ErrVerifyKind {
		t.Fatalf("fuel approval result = %v", err)
	}
	if store.rows[row.ID].State != SuggestionPending || store.decisions != 0 {
		t.Fatal("charging proposal changed during fuel verification")
	}
}

func TestAutoVerifyDefersBlankOfficialLocality(t *testing.T) {
	for _, official := range []OfficialStation{{}, {MunicipalityCode: "3550308"}, {State: "SP"}, {MunicipalityCode: "3550308", State: "MG"}} {
		store := &verifyStore{rows: map[string]SuggestionRow{"s-1": storedRow("s-1", "04218406000104", "3550308")}}
		ports := verifyPorts(store)
		ports.Official = func(context.Context, string) (OfficialStation, error) { return official, nil }
		ports.Resolve = func(context.Context, string, OfficialStation) (string, error) {
			t.Error("a deferred suggestion reached the stations")
			return "station-alfa", nil
		}
		if result, err := AutoVerify(context.Background(), ports, "s-1"); err != nil || result.Approved || store.rows["s-1"].State != SuggestionPending {
			t.Errorf("official %+v: %+v, %v", official, result, err)
		}
	}
}

// A registry that does not answer is not a registry without the station.
func TestAutoVerifyReportsAFailedOfficialRead(t *testing.T) {
	store := &verifyStore{rows: map[string]SuggestionRow{"s-1": storedRow("s-1", "04218406000104", "3550308")}}
	ports := verifyPorts(store)
	ports.Official = func(context.Context, string) (OfficialStation, error) {
		return OfficialStation{}, context.DeadlineExceeded
	}
	if _, err := AutoVerify(context.Background(), ports, "s-1"); err != context.DeadlineExceeded {
		t.Fatalf("err = %v", err)
	}
}
