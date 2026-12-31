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

// The models are in contracts/lean/Abastevo/Rules/Emp0Sync.lean. Numbers stand for identifiers and texts.

func leanID(n int) string { return fmt.Sprintf("7b0e2a54-0000-4000-8000-%012d", n) }

type leanOperation struct {
	ID, Owner, Origin, Company, Membership, Enrolment, Kind, Schema, Entity, Occurred, Zone, Payload int
	Revision                                                                                         *int64
	Offset                                                                                           int64
	Depends, Soft, Files                                                                             []int
}

func (o leanOperation) seal(t *testing.T) protocol.Operation {
	t.Helper()
	origin := fmt.Sprintf("https://api%d.example.invalid", o.Origin)
	bound, err := protocol.NewBinding(leanID(100+o.Owner), origin, leanID(200+o.Company))
	if err != nil {
		t.Fatal(err)
	}
	depends, soft, files := []string{}, []map[string]any{}, []map[string]any{}
	for _, n := range o.Depends {
		depends = append(depends, leanID(n))
	}
	for _, n := range o.Soft {
		soft = append(soft, map[string]any{"type": "asset", "id": leanID(n)})
	}
	for _, n := range o.Files {
		files = append(files, map[string]any{"id": leanID(n), "sha256": strings.Repeat("a", 64), "bytes": 5,
			"mime": "image/jpeg"})
	}
	raw, err := json.Marshal(map[string]any{"schema_version": 1, "operation_id": leanID(o.ID),
		"owner_account_id": leanID(100 + o.Owner),
		"api_origin":       origin, "org_id": leanID(200 + o.Company), "membership_id": leanID(300 + o.Membership),
		"enrollment_id": leanID(400 + o.Enrolment),
		"type":          "trip." + []string{"start", "finish"}[o.Kind-1], "operation_schema": o.Schema,
		"entity": map[string]any{"type": "trip", "id": leanID(500 + o.Entity),
			"expected_revision": o.Revision}, "occurred_at": fmt.Sprintf("2026-11-13T12:00:0%dZ", o.Occurred),
		"entry_zone": []string{"America/Cuiaba",
			"America/Sao_Paulo"}[o.Zone-1], "device_offset_seconds": o.Offset, "depends_on": depends, "soft_references": soft,
		"attachments": files, "payload": map[string]any{"note": fmt.Sprint("synthetic ", o.Payload)}})
	if err != nil {
		t.Fatal(err)
	}
	operation, err := protocol.Seal(raw, bound)
	if err != nil {
		t.Fatalf("%+v: %v", o, err)
	}
	return operation
}

func TestLeanEmp0SameOperation(t *testing.T) {
	type in struct{ First, Second leanOperation }
	leancontract.Replay(t, "emp0/same-operation", func(c in) string {
		same, err := protocol.SameIntent(c.First.seal(t), c.Second.seal(t))
		switch {
		case errors.Is(err, protocol.ErrReused):
			return "reused"
		case err != nil:
			t.Fatal(err)
		case same:
			return "same"
		}
		return "another"
	})
}

func TestLeanEmp0ServerAnswer(t *testing.T) {
	type in struct {
		Result, Reason, Received, Review string
		Revision                         *int64
		Warnings                         int
		SameOperation, SameDigest        bool
	}
	type out struct {
		Refusal string
		Final   bool
	}
	operation := syntheticOperation(t)
	leancontract.Replay(t, "emp0/server-answer", func(c in) out {
		answer := protocol.AcknowledgementSnapshot{OperationID: operation.ID(),
			PayloadDigest: operation.PayloadDigest(), Result: c.Result, Code: c.Reason,
			EntityRevision: c.Revision, ReceivedAt: map[string]string{"GOOD": "2026-11-13T12:00:01Z",
				"BAD": "2026-11-13T12:00:01-03:00"}[c.Received],
			ReviewItemID: map[string]string{"GOOD": leanID(600), "BAD": "review"}[c.Review]}
		for range c.Warnings {
			answer.Warnings = append(answer.Warnings, "CLOCK_SKEW")
		}
		if !c.SameOperation {
			answer.OperationID = leanID(601)
		}
		if !c.SameDigest {
			answer.PayloadDigest = "sha256:" + strings.Repeat("0", 64)
		}
		ack, err := protocol.NewAcknowledgement(operation, answer)
		switch {
		case errors.Is(err, protocol.ErrBinding):
			return out{Refusal: "binding"}
		case errors.Is(err, protocol.ErrDigest):
			return out{Refusal: "digest"}
		case errors.Is(err, protocol.ErrInvalid):
			return out{Refusal: "invalid"}
		case err != nil:
			t.Fatal(err)
		}
		// The phone reads the same answer from the bytes.
		again, err := protocol.ParseAcknowledgement(ack.CanonicalBytes(), operation)
		if err != nil || again.IsFinal() != ack.IsFinal() || again.Result() != c.Result {
			t.Errorf("%+v: the bytes are read as %q: %v", c, again.Result(), err)
		}
		return out{Final: ack.IsFinal()}
	})
}
