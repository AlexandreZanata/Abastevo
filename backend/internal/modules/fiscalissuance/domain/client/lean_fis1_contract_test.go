package client

import (
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

func TestLeanContractFis1Access(t *testing.T) {
	type in struct {
		Granted []string
		Action  string
	}
	type out struct{ Allowed, Covers bool }
	leancontract.Replay(t, "fis1/client-access", func(c in) out {
		return out{Allowed(c.Granted, c.Action), Covers(c.Granted, c.Action)}
	})
}

func TestLeanContractFis1Grant(t *testing.T) {
	type in struct {
		Scopes []string
		Days   int
	}
	leancontract.Replay(t, "fis1/client-grant", func(c in) bool { return ValidGrant(c.Scopes, c.Days) })
}

func TestLeanContractFis1SignatureAge(t *testing.T) {
	type in struct{ Signed, Now int64 }
	leancontract.Replay(t, "fis1/client-signature-age", func(c in) bool { return Proof{Unix: c.Signed}.Current(c.Now) })
}

func TestLeanContractFis1Activity(t *testing.T) {
	type in struct {
		N          []int64
		Start, End int64
	}
	leancontract.Replay(t, "fis1/client-activity", func(c in) bool {
		a := Activity{Since: c.N[0], Replays: c.N[1], Refusals: c.N[2], QuotaExceeded: c.N[3], RateLimited: c.N[4]}
		return a.Valid(c.Start, c.End)
	})
}
