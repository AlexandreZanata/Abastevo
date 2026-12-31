package application_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/maintenance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// B-BR-EMP-439: the completed checklist that a driver sends.
func TestLeanContractEmp4RunOperation(t *testing.T) {
	type sent struct {
		Answer string
		Note   *string
		Photo  bool
	}
	type in struct {
		Entity, Depends, Attachments, Soft bool
		Keys                               string
		IDs                                bool
		Context                            string
		Version, Policy                    int64
		Started, Completed                 int
		Answers                            []sent
		Outcome                            string
		Acknowledged                       bool
	}
	minute := func(n int) string {
		return time.Date(2026, 11, 15, 12, 0, 0, 0, time.UTC).Add(time.Duration(n) * time.Minute).Format(time.RFC3339)
	}
	leancontract.Replay(t, "emp4/run-operation", func(c in) string {
		op := reportOperation(t, func(envelope, body map[string]any) {
			clear(body)
			answers := []any{}
			for _, a := range c.Answers {
				answers = append(answers, map[string]any{"answer": a.Answer, "note": a.Note, "photo": a.Photo})
			}
			body["asset_id"], body["template_id"], body["context"] = uid(10), uid(11), c.Context
			body["template_version"], body["policy_revision"], body["started_at"] = c.Version, c.Policy, minute(c.Started)
			body["answers"], body["device_outcome"], body["acknowledged"] = answers, c.Outcome, c.Acknowledged
			envelope["type"], envelope["occurred_at"] = app.RunOperationType, minute(c.Completed)
			envelope["entity"] = map[string]any{"type": app.RunEntityType, "id": uid(40), "expected_revision": nil}
			if !c.Entity {
				envelope["entity"] = map[string]any{"type": app.RunEntityType, "id": uid(40), "expected_revision": 1}
			}
			if !c.IDs {
				body["asset_id"] = "FR-001"
			}
			if c.Depends {
				envelope["depends_on"] = []any{uid(19)}
			}
			if c.Soft {
				envelope["soft_references"] = []any{map[string]any{"type": "trip", "id": uid(31)}}
			}
			if c.Attachments {
				envelope["attachments"] = []any{map[string]any{"id": uid(55), "sha256": strings.Repeat("a", 64), "bytes": 10, "mime": "image/jpeg"}}
			}
			switch c.Keys {
			case "MISSING":
				delete(body, "acknowledged")
			case "EXTRA":
				body["comment"] = "x"
			}
		})
		command, err := app.ParseRun(op)
		switch {
		case errors.Is(err, app.ErrMalformed):
			return "MALFORMED"
		case errors.Is(err, app.ErrUnsupported):
			return "UNSUPPORTED"
		case err != nil:
			t.Fatal(err)
		}
		v, err := command.Snapshot()
		if err != nil || v.Version != c.Version || v.PolicyRevision != c.Policy || string(v.DeviceOutcome) != c.Outcome || v.Acknowledged != c.Acknowledged ||
			string(v.Context) != c.Context || len(v.Responses) != len(c.Answers) || v.AssetID != uid(10) || v.TemplateID != uid(11) || v.RunID != uid(40) {
			t.Errorf("%+v: a value changed: %v", c, err)
		}
		for i, r := range v.Responses {
			note := ""
			if c.Answers[i].Note != nil {
				note = *c.Answers[i].Note
			}
			if string(r.Answer) != c.Answers[i].Answer || r.Note != note || r.Photo {
				t.Errorf("%+v: answer %d changed", c, i+1)
			}
		}
		return "ACCEPTED"
	})
}
