package checklist_test

import (
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/maintenance/domain/checklist"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// B-BR-EMP-440 and 441: the recheck of a completed run. Instants are minutes.
func TestLeanContractEmp4RunRecheck(t *testing.T) {
	type revision struct {
		Number              int64
		Mode                string
		Validity, Effective int64
	}
	type sent struct {
		Context            string
		Asset, Category    int
		Version, Policy    int64
		Started, Completed int
		Answers            []string
		Outcome            string
		Acknowledged       bool
	}
	type in struct {
		Context   string
		Version   int64
		Kind      string
		IDs       []int
		Items     []emp3Item
		Published []int
		Archived  *int
		Policies  []revision
		Claim     sent
	}
	type out struct {
		Refusal, Outcome    string
		Issues, Critical    []int
		Policy              int64
		Device              string
		Superseded, Differs bool
	}
	// The zero identity is the one that is not canonical.
	identity := func(n int) string {
		if n == 0 {
			return "00000000-0000-0000-0000-000000000000"
		}
		return emp3ID(n)
	}
	names := map[error]string{checklist.ErrInvalid: "INVALID", checklist.ErrAnswerNotAllowed: "ANSWER_NOT_ALLOWED",
		checklist.ErrPhotoRequired: "PHOTO_REQUIRED", checklist.ErrIncomplete: "INCOMPLETE"}
	leancontract.Replay(t, "emp4/run-recheck", func(c in) out {
		facts := checklist.RunFacts{Context: checklist.Context(c.Context), Version: c.Version, Items: emp3Items(c.Items),
			Target: checklist.Target{Kind: checklist.TargetKind(c.Kind), IDs: emp3IDs(c.IDs)}}
		for i, minute := range c.Published {
			facts.Versions = append(facts.Versions, checklist.VersionStamp{Version: int64(i + 1), PublishedAt: at(minute)})
		}
		if c.Archived != nil {
			archived := at(*c.Archived)
			facts.ArchivedAt = &archived
		}
		for _, r := range c.Policies {
			facts.Policies = append(facts.Policies, checklist.PolicyRevision{Revision: r.Number, EffectiveAt: t0.Add(time.Duration(r.Effective) * time.Minute),
				Policy: checklist.Policy{Mode: checklist.Mode(r.Mode), ValiditySeconds: r.Validity}})
		}
		var responses []checklist.Response
		for _, answer := range c.Claim.Answers {
			responses = append(responses, checklist.Response{Answer: checklist.Answer(answer)})
		}
		got, err := checklist.RecheckRun(facts, checklist.RunClaim{Context: checklist.Context(c.Claim.Context), AssetID: identity(c.Claim.Asset), CategoryID: identity(c.Claim.Category),
			Version: c.Claim.Version, PolicyRevision: c.Claim.Policy, StartedAt: at(c.Claim.Started), CompletedAt: at(c.Claim.Completed), Responses: responses,
			DeviceOutcome: checklist.Outcome(c.Claim.Outcome), Acknowledged: c.Claim.Acknowledged})
		if err != nil {
			name, known := names[err]
			if !known {
				t.Fatalf("a refusal that the model does not know: %v", err)
			}
			return out{Refusal: name}
		}
		return out{Outcome: string(got.Evaluation.Outcome), Issues: append([]int{}, got.Evaluation.Issues...), Critical: append([]int{}, got.Evaluation.Critical...),
			Policy: got.PolicyRevision, Device: string(got.DeviceOutcome), Superseded: got.Superseded, Differs: got.Differs}
	})
}
