package application_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fueling/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/protocol"
)

// B-BR-EMP-635. The exact author commands the Android producer signs. The
// Kotlin builder and decoder consume the same rows.
func TestSharedFuelingAuthorVectors(t *testing.T) {
	raw, err := os.ReadFile("../../../../../contracts/testdata/enterprise/fueling/fueling-author-v1.psv")
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprintf("%x", sha256.Sum256(raw)) != "bd13ca72eeb0a13bf4098909776e231be3e646fe5a5f750a3218f94ac35a9d72" {
		t.Fatal("fueling author corpus hash changed")
	}
	binding, err := protocol.NewBinding(submitAccount, submitOrigin, submitOrg)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
	if lines[0] != "id|operation|args|expected|bytes_hex" || len(lines) != 43 {
		t.Fatal("fueling author corpus shape", len(lines))
	}
	accepted := 0
	for _, line := range lines[1:] {
		cols := strings.Split(line, "|")
		if len(cols) != 5 {
			t.Fatal("malformed row", line)
		}
		t.Run(cols[0], func(t *testing.T) {
			args := map[string]string{}
			for _, field := range strings.Split(cols[2], ";") {
				key, value, _ := strings.Cut(field, "=")
				args[key] = value
			}
			data, err := hex.DecodeString(cols[4])
			if err != nil {
				t.Fatal(err)
			}
			if cols[3] == "MALFORMED" {
				op, err := protocol.Seal(data, binding)
				if err != nil {
					t.Fatal("refusal rows must be well-formed envelopes", err)
				}
				if _, err := app.ParseAuthorChange(op); !errors.Is(err, app.ErrMalformed) {
					t.Fatal("expected MALFORMED", err)
				}
				return
			}
			accepted++
			op, err := protocol.ParseOperation(data, binding)
			if err != nil || !bytes.Equal(op.CanonicalBytes(), data) {
				t.Fatal("produced bytes are not canonical server operations", err)
			}
			change, err := app.ParseAuthorChange(op)
			if err != nil || op.ID() != args["op"] || op.Snapshot().Entity.ID != args["fueling"] || fmt.Sprint(change.Revision) != args["revision"] {
				t.Fatal("author command refused or bound to another fueling", err)
			}
			if cols[1] == "CANCEL" {
				if hex.EncodeToString([]byte(change.Reason)) != args["reason"] || change.Quantity != 0 || change.Paid != 0 || change.Fill != "" {
					t.Fatal("cancellation differs from the row")
				}
			} else if fmt.Sprint(change.Quantity) != args["quantity"] || fmt.Sprint(change.Paid) != args["paid"] || change.Fill != args["fill"] ||
				change.ReceiptID != args["receipt"] || change.Reason != "" {
				t.Fatal("correction differs from the row")
			}
		})
	}
	if accepted != 11 {
		t.Fatal("accepted rows", accepted)
	}
}
