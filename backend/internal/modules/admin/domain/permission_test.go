package domain

import (
	"encoding/base64"
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestAllowed_BO01_OnlyListedPowersOpen(t *testing.T) {
	held := []Permission{ModerationRead}
	for name, tc := range map[string]struct {
		owner bool
		held  []Permission
		need  Permission
		want  bool
	}{
		"owner opens a power":             {true, nil, ClaimsDecide, true},
		"owner opens the team":            {true, nil, OwnerOnly, true},
		"person opens a held power":       {false, held, ModerationRead, true},
		"person needs each power":         {false, held, ModerationDecide, false},
		"person never opens the team":     {false, Permissions, OwnerOnly, false},
		"an empty power is closed":        {false, Permissions, "", false},
		"own session needs no power":      {false, nil, OwnSession, true},
		"a stored owner word opens none":  {false, []Permission{OwnerOnly}, OwnerOnly, false},
		"no permission opens nothing":     {false, nil, AuditRead, false},
		"an unknown power stays closed":   {false, Permissions, "accounts.erase", false},
		"the catalog covers every person": {false, Permissions, AuditRead, true},
	} {
		if got := Allowed(tc.owner, tc.held, tc.need); got != tc.want {
			t.Errorf("%s: got %v", name, got)
		}
	}
}

func TestRoutePermission_BO01_UnlistedRouteNeedsTheOwner(t *testing.T) {
	if need, known := RoutePermission("POST", "/v1/admin/new-surface"); known || need != OwnerOnly {
		t.Fatalf("need=%s known=%v", need, known)
	}
	// The method is part of the route: reading grants never opens a change.
	if need, known := RoutePermission("DELETE", "/v1/admin/accounts"); known || need != OwnerOnly {
		t.Fatalf("need=%s known=%v", need, known)
	}
	used := map[Permission]bool{}
	for route, need := range routePermissions {
		used[need] = true
		if need != OwnSession && need != OwnerOnly && !slices.Contains(Permissions, need) {
			t.Errorf("%s names %s outside the catalog", route, need)
		}
		if strings.Contains(route, "/team") && need != OwnerOnly {
			t.Errorf("%s must stay with the owner", route)
		}
	}
	for _, p := range Permissions {
		if !used[p] {
			t.Errorf("%s opens no route", p)
		}
	}
}

func TestParsePermissions_BO09(t *testing.T) {
	got, err := ParsePermissions([]string{"audit.read", "claims.read", "audit.read"})
	if err != nil || !slices.Equal(got, []Permission{ClaimsRead, AuditRead}) {
		t.Fatalf("got=%v err=%v", got, err)
	}
	for _, raw := range [][]string{nil, {"owner"}, {"any"}, {"accounts.read", "root"}, {""}, slices.Repeat([]string{"audit.read"}, MaxRolePermissions+1)} {
		if _, err := ParsePermissions(raw); !errors.Is(err, ErrInvalid) {
			t.Errorf("%v accepted", raw)
		}
	}
}

func TestCleanName(t *testing.T) {
	if got, err := CleanName("  Ana   Lúcia  "); err != nil || got != "Ana Lúcia" {
		t.Fatalf("got=%q err=%v", got, err)
	}
	for _, raw := range []string{"", "A", "<b>x</b>", "a\x00b", "nome\u202e", strings.Repeat("a", 61), "\xff\xfe"} {
		if _, err := CleanName(raw); !errors.Is(err, ErrInvalid) {
			t.Errorf("%q accepted", raw)
		}
	}
}

func TestValidSecret_BO06(t *testing.T) {
	random := base64.RawURLEncoding.EncodeToString(make([]byte, KeyRandom))
	if !ValidSecret(MemberKeyPrefix, MemberKeyPrefix+random) {
		t.Fatal("valid key refused")
	}
	for _, raw := range []string{"", random, InviteKeyPrefix + random, KeyPrefix + random, MemberKeyPrefix + random + "A", MemberKeyPrefix + random[:42], MemberKeyPrefix + strings.Repeat("!", 43)} {
		if ValidSecret(MemberKeyPrefix, raw) {
			t.Errorf("%q accepted", raw)
		}
	}
}

func TestCrashReadIsSeparateFromUsage(t *testing.T) {
	need, known := RoutePermission("GET", "/v1/admin/crashes")
	if !known || need != CrashesRead || Allowed(false, []Permission{UsageRead}, need) || !Allowed(false, []Permission{CrashesRead}, need) {
		t.Fatal("diagnostics need a separate grant")
	}
}
