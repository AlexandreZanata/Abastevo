package checklist_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/maintenance/domain/checklist"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

type emp3Item struct {
	Label                     string
	Critical, Optional, Photo bool
}

func emp3Items(list []emp3Item) []checklist.Item {
	var out []checklist.Item
	for _, i := range list {
		out = append(out, checklist.Item{Label: i.Label, Critical: i.Critical, Optional: i.Optional, PhotoOnNotOK: i.Photo})
	}
	return out
}

// emp3ID is an identity of the models: 0 is not a real one.
func emp3ID(n int) string { return fmt.Sprintf("%08x-0000-0000-0000-000000000000", n) }

func emp3IDs(list []int) []string {
	var out []string
	for _, n := range list {
		out = append(out, emp3ID(n))
	}
	return out
}

func emp3Number(t *testing.T, id string) int {
	t.Helper()
	var n int
	if _, err := fmt.Sscanf(id, "%08x-0000-0000-0000-000000000000", &n); err != nil {
		t.Fatal(err)
	}
	return n
}

// B-BR-EMP-330: the shape of a version.
func TestLeanContractEmp3ChecklistDefinition(t *testing.T) {
	type in struct {
		Name, Context, Kind string
		IDs                 []int
		Items               []emp3Item
	}
	type out struct {
		OK  bool
		IDs []int
	}
	leancontract.Replay(t, "emp3/checklist-definition", func(c in) out {
		got, err := checklist.NewDefinition(checklist.Definition{Name: c.Name, Context: checklist.Context(c.Context),
			Target: checklist.Target{Kind: checklist.TargetKind(c.Kind), IDs: emp3IDs(c.IDs)}, Items: emp3Items(c.Items)})
		ids := []int{}
		for _, id := range got.Target.IDs {
			ids = append(ids, emp3Number(t, id))
		}
		if err == nil && (got.Name != c.Name || string(got.Context) != c.Context || string(got.Target.Kind) != c.Kind || len(got.Items) != len(c.Items)) {
			t.Errorf("%+v: the version is not what was asked for: %+v", c, got)
		}
		return out{OK: err == nil, IDs: ids}
	})
}

// B-BR-EMP-332: the template of an asset.
func TestLeanContractEmp3ChecklistTemplate(t *testing.T) {
	type candidate struct {
		Template      int
		Context, Kind string
		IDs           []int
	}
	type in struct {
		Candidates      []candidate
		Context         string
		Asset, Category int
	}
	type out struct {
		Template int
		Match    string
	}
	leancontract.Replay(t, "emp3/checklist-template", func(c in) out {
		var list []checklist.Candidate
		for _, x := range c.Candidates {
			list = append(list, checklist.Candidate{TemplateID: emp3ID(x.Template), Context: checklist.Context(x.Context),
				Target: checklist.Target{Kind: checklist.TargetKind(x.Kind), IDs: emp3IDs(x.IDs)}})
		}
		got, err := checklist.Resolve(list, checklist.Context(c.Context), emp3ID(c.Asset), emp3ID(c.Category))
		if err != nil || got.TemplateID == "" {
			return out{Match: string(got.Match)}
		}
		return out{Template: emp3Number(t, got.TemplateID), Match: string(got.Match)}
	})
}

// B-BR-EMP-333: the policy of the critical questions at an instant.
func TestLeanContractEmp3ChecklistPolicy(t *testing.T) {
	type revision struct {
		Number              int64
		Mode                string
		Validity, Effective int64
	}
	type in struct {
		History []revision
		At      int64
	}
	type out struct {
		OK     bool
		Number int64
	}
	at := func(minute int64) time.Time { return time.Unix(1_700_000_000+60*minute, 0) }
	leancontract.Replay(t, "emp3/checklist-policy", func(c in) out {
		var history []checklist.PolicyRevision
		for _, r := range c.History {
			history = append(history, checklist.PolicyRevision{Revision: r.Number, EffectiveAt: at(r.Effective),
				Policy: checklist.Policy{Mode: checklist.Mode(r.Mode), ValiditySeconds: r.Validity}})
		}
		got, found, err := checklist.PolicyAt(history, at(c.At))
		if found != (got.Revision != 0) {
			t.Errorf("%+v: found %t with revision %d", c, found, got.Revision)
		}
		return out{OK: err == nil, Number: got.Revision}
	})
}

// B-BR-EMP-334: the answers and the outcome.
func TestLeanContractEmp3ChecklistOutcome(t *testing.T) {
	type reply struct {
		Answer, Note string
		Photo        bool
	}
	type in struct {
		Items    []emp3Item
		Mode     string
		Validity int64
		Replies  []reply
	}
	type out struct {
		Refusal, Outcome string
		Issues, Critical []int
		Acknowledge      bool
	}
	names := map[error]string{nil: "", checklist.ErrInvalid: "INVALID", checklist.ErrAnswerNotAllowed: "ANSWER_NOT_ALLOWED",
		checklist.ErrPhotoRequired: "PHOTO_REQUIRED", checklist.ErrIncomplete: "INCOMPLETE"}
	leancontract.Replay(t, "emp3/checklist-outcome", func(c in) out {
		var replies []checklist.Response
		for _, r := range c.Replies {
			replies = append(replies, checklist.Response{Answer: checklist.Answer(r.Answer), Note: r.Note, Photo: r.Photo})
		}
		got, err := checklist.Evaluate(emp3Items(c.Items), checklist.Policy{Mode: checklist.Mode(c.Mode), ValiditySeconds: c.Validity}, replies)
		name, ok := names[err]
		if !ok {
			t.Fatalf("a refusal that the model does not know: %v", err)
		}
		return out{Refusal: name, Outcome: string(got.Outcome), Issues: append([]int{}, got.Issues...),
			Critical: append([]int{}, got.Critical...), Acknowledge: got.AcknowledgementRequired}
	})
}
