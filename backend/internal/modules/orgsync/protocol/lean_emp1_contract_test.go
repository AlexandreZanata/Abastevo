package protocol_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/protocol"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is contracts/lean/Abastevo/Rules/Emp1Intake.lean: the question of a
// phone about its reviewed operations, and an answer that may be of others.

type emp1Selector struct{ Operation, Digest int }

func (s emp1Selector) value() protocol.ReviewSelector {
	return protocol.ReviewSelector{OperationID: leanID(s.Operation), PayloadDigest: fmt.Sprintf("sha256:%064d", s.Digest)}
}

type emp1Exchange struct {
	Asked                  []emp1Selector
	Reviews                []int
	SameSource, SameHeader bool
	Reason                 [][2]any
	Slots                  []struct {
		Selector emp1Selector
		Decision *struct {
			About          emp1Selector
			Item           int
			Outcome        string
			Revision       *int64
			ReviewRevision int64
		}
	}
}

func (c emp1Exchange) reason(t *testing.T) string {
	t.Helper()
	marks := map[string]string{"LETTER": "a", "WIDE": "漢", "SPACE": " ", "CONTROL": "\n"}
	var out strings.Builder
	for _, run := range c.Reason {
		mark, known := marks[run[0].(string)]
		if !known {
			t.Fatalf("unknown mark %v", run)
		}
		out.WriteString(strings.Repeat(mark, int(run[1].(float64))))
	}
	return out.String()
}

// body writes the answer by hand: the constructor of the server would refuse most of these.
func (c emp1Exchange) body(t *testing.T, header map[string]any) []byte {
	t.Helper()
	results := []map[string]any{}
	for _, slot := range c.Slots {
		selector := slot.Selector.value()
		item := map[string]any{"operation_id": selector.OperationID, "payload_digest": selector.PayloadDigest,
			"resolution": nil}
		if d := slot.Decision; d != nil {
			about := d.About.value()
			item["resolution"] = map[string]any{"schema_version": 1, "operation_id": about.OperationID,
				"payload_digest": about.PayloadDigest, "review_item_id": leanID(500 + d.Item), "resolution_id": leanID(700),
				"review_revision": d.ReviewRevision, "outcome": d.Outcome, "reason": c.reason(t),
				"resolved_at": "2026-11-13T12:10:00Z", "entity_revision": d.Revision}
		}
		results = append(results, item)
	}
	root := map[string]any{"schema_version": 1, "results": results}
	for key, value := range header {
		root[key] = value
	}
	raw, err := json.Marshal(root)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestLeanEmp1ReviewResults(t *testing.T) {
	header := func() map[string]any {
		return map[string]any{"request_id": leanID(10), "owner_account_id": leanID(11),
			"api_origin": "https://api.example.invalid",
			"org_id":     leanID(12), "membership_id": leanID(13), "enrollment_id": leanID(14)}
	}
	source := func(member, device int) protocol.SourceBinding {
		s, err := protocol.NewSourceBinding(leanID(11), "https://api.example.invalid", leanID(12), leanID(member),
			leanID(device))
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	code := func(err error) string {
		for name, known := range map[string]error{"BINDING": protocol.ErrBinding, "DIGEST": protocol.ErrDigest,
			"INVALID": protocol.ErrInvalid, "LIMIT": protocol.ErrLimit} {
			if errors.Is(err, known) {
				return name
			}
		}
		return err.Error()
	}
	leancontract.Replay(t, "emp1/review-results", func(c emp1Exchange) string {
		ask := protocol.ReviewResultsRequestSnapshot{RequestID: leanID(10), MembershipID: leanID(13),
			EnrollmentID: leanID(14),
			Proof:        protocol.DeliveryProof{FamilyID: leanID(15), AccessToken: "synthetic"}}
		expected := []protocol.ReviewExpectation{}
		for i, s := range c.Asked {
			ask.Selectors = append(ask.Selectors, s.value())
			if i < len(c.Reviews) {
				expected = append(expected, protocol.ReviewExpectation{Selector: s.value(),
					ReviewItemID: leanID(500 + c.Reviews[i])})
			}
		}
		request, err := protocol.NewReviewResultsRequest(ask)
		if err != nil {
			return code(err)
		}
		read := func(from protocol.SourceBinding, header map[string]any) string {
			answer, err := protocol.ParseReviewResultsResponse(c.body(t, header), request, from, expected)
			if err != nil {
				if len(answer.Results()) != 0 {
					t.Errorf("%+v: a refused answer still gives results", c)
				}
				return code(err)
			}
			for i, r := range answer.Results() {
				if (r.Resolution == nil) != (c.Slots[i].Decision == nil) || r.Selector != c.Asked[i].value() ||
					r.Resolution != nil && r.Resolution.Snapshot().Reason != c.reason(t) {
					t.Errorf("%+v: result %d was changed", c, i)
				}
			}
			return fmt.Sprintf("OK %d", len(answer.Results()))
		}
		if !c.SameSource {
			// The answer is in order for the other source: only the question is not of it.
			of := func(key string) map[string]any {
				changed := header()
				changed[key] = leanID(99)
				return changed
			}
			member, device := read(source(99, 14), of("membership_id")), read(source(13, 99), of("enrollment_id"))
			if member != device {
				t.Errorf("another member is %s and another device is %s", member, device)
			}
			return member
		}
		if c.SameHeader {
			return read(source(13, 14), header())
		}
		answers := map[string]string{}
		for key, value := range map[string]any{"request_id": leanID(99), "owner_account_id": leanID(99),
			"api_origin": "https://other.example.invalid", "org_id": leanID(99), "membership_id": leanID(99),
			"enrollment_id": leanID(99)} {
			changed := header()
			changed[key] = value
			answers[read(source(13, 14), changed)] = key
		}
		if len(answers) != 1 {
			t.Errorf("a foreign answer is taken by one of its fields: %v", answers)
		}
		for answer := range answers {
			return answer
		}
		return ""
	})
}
