package application_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/protocol"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is contracts/lean/Abastevo/Rules/Emp1Intake.lean: one body of
// operations against a store and a budget that answer as the case says.

type emp1Item struct {
	ID        int
	Damage    string
	Installed bool
	Store     string
}

var errEmp1Budget = errors.New("the budget is spent")

// emp1Raw writes the operation as a phone would send it, with its damage.
func emp1Raw(t *testing.T, i emp1Item) string {
	t.Helper()
	kind := "synthetic.record"
	if !i.Installed {
		kind = "future.record"
	}
	raw := string(operation(t, i.ID, kind).CanonicalBytes())
	reseal := func(old, changed int, company int) string {
		binding, err := protocol.NewBinding(id(1), "https://api.example.invalid", id(company))
		if err != nil {
			t.Fatal(err)
		}
		at := strings.Index(raw, `"payload_digest":`)
		open := raw[:at] + raw[at+len(`"payload_digest":"sha256:",`)+64:]
		value, err := protocol.Seal([]byte(strings.Replace(open, id(old), id(changed), 1)), binding)
		if err != nil {
			t.Fatal(err)
		}
		return string(value.CanonicalBytes())
	}
	switch i.Damage {
	case "":
		return raw
	case "BROKEN":
		return "{}"
	case "DIGEST":
		return strings.Replace(raw, "synthetic-sensitive-payload", "synthetic-changed-payload", 1)
	case "COMPANY":
		return reseal(65, 66, 66)
	case "MEMBER":
		return reseal(3, 903, 65)
	case "DEVICE":
		return reseal(4, 904, 65)
	}
	t.Fatalf("unknown damage %q", i.Damage)
	return ""
}

func emp1Refusal(err error) string {
	for code, known := range map[string]error{"BINDING": protocol.ErrBinding, "DIGEST": protocol.ErrDigest,
		"INVALID": protocol.ErrInvalid, "LIMIT": protocol.ErrLimit, "BUDGET": errEmp1Budget, "DENIED": app.ErrSourceDenied} {
		if errors.Is(err, known) {
			return code
		}
	}
	return err.Error()
}

func TestLeanEmp1IntakeBatch(t *testing.T) {
	type in struct {
		Proof, Budget bool
		Items         []emp1Item
	}
	type out struct {
		Error   string
		Replies []string
		Charged int
		Called  []int
	}
	producers := registry(t)
	leancontract.Replay(t, "emp1/intake-batch", func(c in) out {
		got := out{Replies: []string{}, Called: []int{}}
		items := make([]string, 0, len(c.Items))
		for _, i := range c.Items {
			items = append(items, emp1Raw(t, i))
		}
		body, err := protocol.ParseBatch([]byte(`{"schema_version":1,"family_id":"` + id(9) +
			`","access_token":"synthetic-sensitive-token","operations":[` + strings.Join(items, ",") + `]}`))
		if err != nil {
			got.Error = emp1Refusal(err)
			return got
		}
		from := source(t)
		if !c.Proof {
			from.Actor.AccessToken = "different-sensitive-token"
		}
		budget := &admission{}
		if !c.Budget {
			budget.err = errEmp1Budget
		}
		s := &store{process: func(_ context.Context, value protocol.Operation) (protocol.Acknowledgement, error) {
			at := slices.IndexFunc(c.Items, func(i emp1Item) bool { return id(i.ID) == value.ID() })
			switch c.Items[at].Store {
			case "FINAL":
				return protocol.NewAcknowledgement(value, protocol.AcknowledgementSnapshot{Result: protocol.Rejected,
					Code: "MALFORMED", ReceivedAt: "2026-11-13T12:10:00Z"})
			case "WAITS":
				return retry(t, value, "DEPENDENCY_PENDING"), nil
			case "FOREIGN":
				return retry(t, operation(t, 999, "synthetic.record"), "DEPENDENCY_PENDING"), nil
			case "FAULT":
				return protocol.Acknowledgement{}, errors.New("the storage is away")
			}
			return protocol.Acknowledgement{}, app.SourceDenied(errors.New("the access ended"))
		}}
		replies, err := (app.Service{Store: s, Admission: budget, Registry: producers}).Intake(t.Context(), from, body)
		if err != nil {
			got.Error = emp1Refusal(err)
			if replies != nil {
				t.Errorf("%+v: an error came with %d answers", c, len(replies))
			}
		}
		for i, reply := range replies {
			if reply.Snapshot().OperationID != id(c.Items[i].ID) {
				t.Errorf("%+v: answer %d is of another operation", c, i)
			}
			if reply.IsFinal() {
				got.Replies = append(got.Replies, reply.Result())
			} else {
				got.Replies = append(got.Replies, reply.Code())
			}
		}
		if len(budget.units) > 1 {
			t.Errorf("%+v: charged %v", c, budget.units)
		}
		for _, units := range budget.units {
			got.Charged += units
		}
		for _, called := range s.called {
			got.Called = append(got.Called, c.Items[slices.IndexFunc(c.Items,
				func(i emp1Item) bool { return id(i.ID) == called })].ID)
		}
		return got
	})
}
