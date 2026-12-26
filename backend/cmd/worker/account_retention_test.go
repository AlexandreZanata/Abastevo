package main

import (
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	accountadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/adapters"
	privacyadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/privacy/adapters"
)

// A finished deletion waits for the identities it erased, so they come first.
func TestAccountPurgesOfTheDailyRetention(t *testing.T) {
	var names []string
	for _, purge := range accountPurges(accountadapters.NewPGStore(nil), accountadapters.NewPGNonces(nil), privacyadapters.NewStore(nil)) {
		names = append(names, purge.Name)
	}
	if want := []string{"account-sessions", "account-oidc-nonces", "erased-identities", "account-erasure-requests"}; !slices.Equal(names, want) {
		t.Fatalf("purges %v, want %v", names, want)
	}
}

// No session is removed before the date: the store has no database here, so any
// query would fail.
func TestSessionsStayUntilTheRetentionStarts(t *testing.T) {
	since := accountRetentionSince
	t.Cleanup(func() { accountRetentionSince = since })
	accountRetentionSince = time.Now().Add(time.Hour)
	sessions := accountPurges(accountadapters.NewPGStore(nil), accountadapters.NewPGNonces(nil), privacyadapters.NewStore(nil))[0]
	if report, err := sessions.Purge(t.Context()); err != nil || report.Purged != 0 || !report.OldestOverdue.IsZero() {
		t.Fatal(report, err)
	}
}

// Once sessions are removed the release before this one must not come back, so
// the runbook tells the operator the date that the program uses.
func TestTheRunbookNamesTheDateThatClosesTheWayBack(t *testing.T) {
	text, err := os.ReadFile("../../../docs/operations/rollback.md")
	if err != nil {
		t.Fatal(err)
	}
	if date := accountRetentionSince.Format("2006-01-02 15:04 UTC"); !strings.Contains(string(text), date) {
		t.Fatalf("docs/operations/rollback.md does not name %s, the date in accountRetentionSince", date)
	}
}
