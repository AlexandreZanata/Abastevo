package application

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is in contracts/lean/Abastevo/Rules/DefenseCorrection.lean.

// B-BR-COR-01. Every case has the members of the payload that the phone sent, also those of another field.
func TestLeanDefenseCorrectionValue(t *testing.T) {
	type in struct {
		Field    string
		Lat, Lon int
		Texts    map[string]string
		Unknown  bool
	}
	type out struct {
		Accepted bool
		Lat, Lon int
		Texts    map[string]string
	}
	leancontract.Replay(t, "defense/correction-value", func(c in) out {
		payload := map[string]any{}
		for name, text := range c.Texts {
			payload[name] = text
		}
		if c.Lat != 0 || c.Lon != 0 {
			payload["latitude"], payload["longitude"] = float64(c.Lat)/1000, float64(c.Lon)/1000
		}
		if c.Unknown {
			payload["price"] = "5.99"
		}
		raw, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		value, _, err := NormalizeCorrection(c.Field, raw, "")
		got := out{Accepted: err == nil, Texts: map[string]string{}}
		if err != nil {
			if !errors.Is(err, ErrCorrectionInvalid) {
				t.Errorf("%+v: %v", c, err)
			}
			return got
		}
		// What the database gets is the value as JSON.
		stored, members := []byte(nil), map[string]any{}
		if stored, err = json.Marshal(value); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(stored, &members); err != nil {
			t.Fatal(err)
		}
		for name, member := range members {
			switch member := member.(type) {
			case string:
				got.Texts[name] = member
			case float64:
				thousandths := int(math.Round(member * 1000))
				if name == "latitude" {
					got.Lat = thousandths
				} else {
					got.Lon = thousandths
				}
			}
		}
		return got
	})
}

// leanCorrections is a store with at most one correction.
type leanCorrections struct {
	CorrectionStore
	row          CorrectionRow
	exists       bool
	hidden       bool // another server writes the row between the reading and the writing
	day, open    int64
	lost         bool // somebody else closes the row first
	written      int
	located      []Correction
	decided      []string
	reviewer     string
	reviewReason string
}

func (s *leanCorrections) ForAccount(_ context.Context, _ string, work func(CorrectionStore) error) error {
	return work(s)
}
func (s *leanCorrections) CorrectionByKey(context.Context, string, string) (CorrectionRow, error) {
	if !s.exists || s.hidden {
		s.hidden = false
		return CorrectionRow{}, ErrCorrectionNotFound
	}
	return s.row, nil
}
func (s *leanCorrections) CountRecent(context.Context, string) (int64, error) { return s.day, nil }
func (s *leanCorrections) CountOpen(context.Context, string, string, string) (int64, error) {
	return s.open, nil
}
func (s *leanCorrections) CreateCorrection(_ context.Context, id, station, account, field string, value []byte, note, evidence, proximity, key string) (CorrectionRow, bool, error) {
	if s.exists {
		return CorrectionRow{}, false, nil
	}
	s.written++
	s.row, s.exists = CorrectionRow{ID: id, StationID: station, AccountID: account, Field: field, ProposedValue: value,
		Note: note, EvidenceRef: evidence, ProximityBucket: proximity, ClientSubmissionID: key, Status: CorrectionPending}, true
	return s.row, true, nil
}
func (s *leanCorrections) GetCorrection(context.Context, string) (CorrectionRow, error) {
	return s.row, nil
}
func (s *leanCorrections) CancelCorrection(context.Context, string, string) (int64, error) {
	if s.lost {
		return 0, nil
	}
	s.row.Status = CorrectionCancelled
	return 1, nil
}
func (s *leanCorrections) Decide(_ context.Context, _, status string, _ []string, decision, reason, kind, id string, _ []byte) (int64, error) {
	if s.lost {
		return 0, nil
	}
	s.row.Status, s.reviewer, s.reviewReason = status, kind+" "+id, reason
	s.decided = append(s.decided, decision)
	return 1, nil
}
func (s *leanCorrections) ApplyAcceptedLocation(_ context.Context, c Correction) error {
	s.located = append(s.located, c)
	return nil
}

func leanCorrectionInput() CorrectionInput {
	return CorrectionInput{StationID: "station-1", Field: CorrectionFieldBrand, ProposedValue: json.RawMessage(`{"value":"Marca A"}`),
		Note: "note", EvidenceRef: "evidence", ProximityBucket: "within_1km"}
}

// B-BR-COR-03. A submission that differs in any part from the stored one is another submission.
func TestLeanDefenseCorrectionSubmit(t *testing.T) {
	type in struct {
		SameKey *bool `json:"same_key"`
		Day     int64
		Open    int64
	}
	stored := func() CorrectionRow {
		return CorrectionRow{ID: "first", StationID: "station-1", AccountID: "account-1", Field: CorrectionFieldBrand,
			ProposedValue: []byte(`{"value":"Marca A"}`), Note: "note", EvidenceRef: "evidence", ProximityBucket: "within_1km",
			ClientSubmissionID: "key-1", Status: CorrectionPending}
	}
	send := func(store *leanCorrections) string {
		s := CorrectionService{Store: store, NewID: func() (string, error) { return "second", nil }}
		c, created, err := s.Submit(t.Context(), "account-1", "key-1", leanCorrectionInput())
		if created != (store.written == 1) {
			t.Errorf("created %v with %d rows written", created, store.written)
		}
		switch {
		case errors.Is(err, ErrCorrectionConflict):
			return "conflict"
		case errors.Is(err, ErrCorrectionQuota):
			return "quota"
		case errors.Is(err, ErrCorrectionOpen):
			return "open"
		case err != nil:
			return err.Error()
		case created && c.ID == "second" && c.Status == CorrectionPending:
			return "created"
		case !created && c.ID == "first":
			return "replay"
		}
		return "another row"
	}
	leancontract.Replay(t, "defense/correction-submit", func(c in) string {
		switch {
		case c.SameKey == nil:
			// A server that came first with the same submission turns the new one into a replay.
			if got := send(&leanCorrections{row: stored(), exists: true, hidden: true}); got != "replay" {
				t.Errorf("a lost race answers %q", got)
			}
			return send(&leanCorrections{day: c.Day, open: c.Open})
		case *c.SameKey:
			return send(&leanCorrections{row: stored(), exists: true, day: c.Day, open: c.Open})
		}
		answer := ""
		for name, change := range map[string]func(*CorrectionRow){
			"value":     func(r *CorrectionRow) { r.ProposedValue = []byte(`{"value":"Marca B"}`) },
			"note":      func(r *CorrectionRow) { r.Note = "" },
			"evidence":  func(r *CorrectionRow) { r.EvidenceRef = "" },
			"proximity": func(r *CorrectionRow) { r.ProximityBucket = "" },
			"station":   func(r *CorrectionRow) { r.StationID = "station-2" },
			"field":     func(r *CorrectionRow) { r.Field = CorrectionFieldDisplayName },
		} {
			row := stored()
			change(&row)
			got := send(&leanCorrections{row: row, exists: true, day: c.Day, open: c.Open})
			if answer != "" && got != answer {
				t.Errorf("another %s answers %q and not %q", name, got, answer)
			}
			answer = got
		}
		return answer
	})
}

type leanCorrectionOutcome struct {
	Error    string
	Status   string
	OnTheMap bool `json:"on_the_map"`
}

func (s *leanCorrections) outcome(t *testing.T, err error) leanCorrectionOutcome {
	t.Helper()
	got := leanCorrectionOutcome{Status: s.row.Status, OnTheMap: len(s.located) == 1}
	switch {
	case errors.Is(err, ErrCorrectionInvalid):
		got.Error = "invalid"
	case errors.Is(err, ErrCorrectionClosed):
		got.Error = "closed"
	case errors.Is(err, ErrCorrectionNotFound):
		got.Error = "not-found"
	case err != nil:
		t.Fatal(err)
	}
	return got
}

// B-BR-COR-02 and 06.
func TestLeanDefenseCorrectionDecide(t *testing.T) {
	type in struct {
		Field, Status, Decision string
		Signed, First           bool
		Reason, Spaces          int
	}
	leancontract.Replay(t, "defense/correction-decide", func(c in) leanCorrectionOutcome {
		store := &leanCorrections{lost: !c.First, row: CorrectionRow{ID: "correction-1", StationID: "station-1", Field: c.Field,
			Status: c.Status, ProposedValue: []byte(`{"latitude":-23.55,"longitude":-46.63}`)}}
		s := CorrectionService{Store: store}
		reason := strings.Repeat("r", c.Reason) + strings.Repeat(" ", c.Spaces)
		kind, reviewer := "staff", "reviewer-1"
		if !c.Signed {
			// Each half of the name is needed.
			if err := s.Decide(t.Context(), "correction-1", c.Decision, reason, "", reviewer, nil); !errors.Is(err, ErrCorrectionInvalid) {
				t.Errorf("decided without the kind of reviewer: %v", err)
			}
			reviewer = ""
		}
		got := store.outcome(t, s.Decide(t.Context(), "correction-1", c.Decision, reason, kind, reviewer, nil))
		if (got.Error == "") != (len(store.decided) == 1) {
			t.Errorf("%+v: %q with %d decisions written", c, got.Error, len(store.decided))
		}
		if got.Error == "" && (store.decided[0] != c.Decision || store.reviewer != "staff reviewer-1" || store.reviewReason != reason) {
			t.Errorf("%+v: the record says %q by %q because %q", c, store.decided[0], store.reviewer, store.reviewReason)
		}
		if got.OnTheMap && (store.located[0].StationID != "station-1" || store.located[0].ProposedValue.Latitude != -23.55) {
			t.Errorf("another point: %+v", store.located[0])
		}
		return got
	})
}

// B-BR-COR-02 and 06.
func TestLeanDefenseCorrectionCancel(t *testing.T) {
	type in struct {
		Status       string
		Owner, First bool
	}
	leancontract.Replay(t, "defense/correction-cancel", func(c in) leanCorrectionOutcome {
		store := &leanCorrections{lost: !c.First, row: CorrectionRow{ID: "correction-1", AccountID: "account-1", Status: c.Status}}
		account := "account-1"
		if !c.Owner {
			account = "account-2"
		}
		return store.outcome(t, CorrectionService{Store: store}.Cancel(t.Context(), account, "correction-1"))
	})
}
