package main

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// Replays contracts/lean Fis4Operations.lean: the three switches and what the command answers. No company, key or
// address is set, so nothing can be opened, and a synthetic authority ends with its context.
func TestLeanFis4OperatorCommand(t *testing.T) {
	type in struct {
		Mode, Env, Fiscal string
		Args              []string
	}
	leancontract.Replay(t, "fis4/operator-command", func(c in) int {
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		var out, diag bytes.Buffer
		return run(ctx, c.Args, settings(keyMode, c.Mode, keyEnv, c.Env, keyFiscal, c.Fiscal), &out, &diag)
	})
}

func TestLeanFis4OperatorDatabase(t *testing.T) {
	type in struct{ Hosts []string }
	leancontract.Replay(t, "fis4/operator-database", func(c in) bool {
		return localDatabase("host=" + strings.Join(c.Hosts, ",") + " port=5432 user=u dbname=db sslmode=disable")
	})
}
