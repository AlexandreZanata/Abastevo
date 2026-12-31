package main

import (
	"testing"

	defensehttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/defense/adapters/http"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// B-BR-DEF-05 and -06: contracts/lean/Abastevo/Rules/DefenseRoute.lean.
// TestDefenseKnowsEveryRoute compares the same function with the real router.
func TestLeanDefenseRoute(t *testing.T) {
	names := map[defensehttp.Kind]string{defensehttp.Ignored: "ignored", defensehttp.Watched: "watched", defensehttp.Read: "read", defensehttp.Record: "record",
		defensehttp.Proof: "proof", defensehttp.Code: "code", defensehttp.SignUp: "sign_up", defensehttp.CodeSignUp: "code_sign_up", defensehttp.Write: "write",
		defensehttp.Webhook: "webhook", defensehttp.Entry: "entry"}
	type in struct{ Method, Path string }
	leancontract.Replay(t, "defense/route", func(c in) string { return names[defenseKind(c.Method, c.Path)] })
}
