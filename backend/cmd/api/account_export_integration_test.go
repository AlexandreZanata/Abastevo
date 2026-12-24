//go:build integration

package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	ledgeradapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/ledger/adapters"
	privacyadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/privacy/adapters"
	privacyapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/privacy/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

// The account export works end to end in the real API process, with the API
// and the build both on the runtime role (B-BR-EXP-01…10).
func TestAccountExportRunsUnderTheRuntimeRole(t *testing.T) {
	ownerDSN, owner := migratedDatabase(t, "api_account_export")
	login := newRuntimeLogin(t, owner)
	applyRuntimeScript(t, owner, login)
	dsn := login.dsn(t, ownerDSN)
	h, _ := startAPIProcess(t, dsn, "ANPFUEL_ACCOUNT_EXPORT_ENABLED=true")
	document := contractDocument(t)

	type session struct {
		ID, FamilyID, Access string
	}
	create := func(username string) session {
		id, got := h.accountLogin(username)
		return session{ID: id, FamilyID: got["family_id"].(string), Access: got["access_token"].(string)}
	}
	mine, other := create("exportmine"), create("exportother")

	// send checks every answer against the contract and no-store.
	send := func(path string, s session, exportID string, want int) []byte {
		t.Helper()
		body := map[string]string{"family_id": s.FamilyID, "access_token": s.Access}
		if exportID != "" {
			body["export_id"] = exportID
		}
		raw, _ := json.Marshal(body)
		response, answer := probe(t, h, http.MethodPost, path, raw)
		if response.StatusCode != want {
			t.Fatalf("%s: status %d, want %d: %.200s", path, response.StatusCode, want, answer)
		}
		if response.Header.Get("Cache-Control") != "no-store" {
			t.Fatalf("%s: cache %q", path, response.Header.Get("Cache-Control"))
		}
		if err := documentedAnswer(document.Paths.Value(path).Post, response, answer); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		if path == "/v1/accounts/exports/download" && want == http.StatusOK {
			sum := sha256.Sum256(answer)
			if response.Header.Get("X-Content-SHA256") != hex.EncodeToString(sum[:]) || response.ContentLength != int64(len(answer)) {
				t.Fatal("download does not match its declared hash and length")
			}
		}
		return answer
	}
	var opened struct {
		Export struct {
			ID     string `json:"id"`
			Status string `json:"status"`
		} `json:"export"`
		Replayed bool `json:"replayed"`
	}
	read := func(raw []byte) {
		t.Helper()
		if err := json.Unmarshal(raw, &opened); err != nil {
			t.Fatal(err)
		}
	}

	send("/v1/accounts/exports/status", mine, "", http.StatusNotFound)
	read(send("/v1/accounts/exports", mine, "", http.StatusAccepted))
	id := opened.Export.ID
	read(send("/v1/accounts/exports", mine, "", http.StatusAccepted))
	if opened.Export.ID != id || !opened.Replayed {
		t.Fatal("a second request opened another export")
	}
	send("/v1/accounts/exports/download", mine, id, http.StatusConflict)
	send("/v1/accounts/exports/status", other, id, http.StatusNotFound)
	send("/v1/accounts/exports/download", other, id, http.StatusNotFound)
	send("/v1/accounts/exports", session{FamilyID: mine.FamilyID, Access: "forged"}, "", http.StatusUnauthorized)

	// Enough records that the download has many parts.
	if _, err := owner.Exec(context.Background(), `INSERT INTO ledger_records (account_id, dataset, id, vehicle_id, occurred_at, payload)
		SELECT $1, 'expense', gen_random_uuid(), gen_random_uuid(), now(), jsonb_build_object('note', repeat('y', 900)) FROM generate_series(1, 3000)`, mine.ID); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	ports := privacyapp.AccountExportPorts{NewID: jobs.NewUUIDv4, Store: privacyadapters.AccountExportStore{Pool: pool}, Source: privacyadapters.AccountSource{Pool: pool}}
	if err := privacyapp.BuildAccountExport(context.Background(), ports, id); err != nil {
		t.Fatal("build under the runtime role:", err)
	}
	read(send("/v1/accounts/exports/status", mine, "", http.StatusOK))
	if opened.Export.Status != "READY" || opened.Export.ID != id {
		t.Fatalf("status %+v", opened.Export)
	}
	exported := send("/v1/accounts/exports/download", mine, id, http.StatusOK)
	if len(exported) < 2<<20 || !strings.Contains(string(exported), mine.ID) || strings.Contains(string(exported), other.ID) || strings.Contains(string(exported), mine.Access) {
		t.Fatal("unexpected document of", len(exported), "bytes")
	}
	// The download allowance is per account.
	for range 4 {
		send("/v1/accounts/exports/download", mine, id, http.StatusOK)
	}
	send("/v1/accounts/exports/download", mine, id, http.StatusTooManyRequests)

	// Retention fails abandoned builds, drops expired bytes and old rows.
	store := privacyadapters.AccountExportStore{Pool: pool}
	for _, after := range []time.Duration{25 * time.Hour, 31 * 24 * time.Hour} {
		purged, _, err := store.PurgeAccountExports(context.Background(), time.Now().Add(after), 100)
		if err != nil || purged != 1 {
			t.Fatal("retention under the runtime role:", after, purged, err)
		}
	}
	read(send("/v1/accounts/exports", mine, "", http.StatusAccepted))
	if err := privacyapp.BuildAccountExport(context.Background(), ports, opened.Export.ID); err != nil {
		t.Fatal("build under the runtime role:", err)
	}

	// The owner's erasure removes the ready copy under the runtime role.
	ledger := ledgeradapters.NewStore(pool)
	ledger.DiscardExports = privacyadapters.DiscardAccountExports
	if err := ledger.EraseAll(context.Background(), mine.ID); err != nil {
		t.Fatal("erasure under the runtime role:", err)
	}
	send("/v1/accounts/exports/download", mine, opened.Export.ID, http.StatusGone)

	// Deleting the account removes the export under the runtime role.
	raw := fmt.Appendf(nil, `{"family_id":%q,"access_token":%q}`, mine.FamilyID, mine.Access)
	if response, answer := probe(t, h, http.MethodPost, "/v1/accounts/deletion", raw); response.StatusCode >= 300 {
		t.Fatalf("deletion %d: %s", response.StatusCode, answer)
	}
	var left int
	if err := owner.QueryRow(context.Background(), `SELECT (SELECT count(*) FROM account_export_requests) + (SELECT count(*) FROM account_export_chunks)`).Scan(&left); err != nil || left != 0 {
		t.Fatal("export survived the deletion", left, err)
	}
}
