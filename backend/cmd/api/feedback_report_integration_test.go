//go:build integration

package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strconv"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"

	identitydomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/identity/domain"
)

// TestReportOfAStationComment runs the composed API with the runtime role of
// production, because the quota of a report is wired only in run(). A report is
// filed once per comment, a repeated one converges on the open case, and the
// budget belongs to one reporter and to reports alone (F07).
func TestReportOfAStationComment(t *testing.T) {
	ownerDSN, owner := migratedDatabase(t, "api_feedback_report")
	login := newRuntimeLogin(t, owner)
	applyRuntimeScript(t, owner, login)
	h, _ := startAPIProcess(t, login.dsn(t, ownerDSN))
	const (
		station     = "a0000000-0000-4000-8000-000000000001"
		commentPath = "/v1/feedback/comments"
		reportPath  = "/v1/feedback/comments/{id}/report"
	)
	if _, err := owner.Exec(t.Context(), "INSERT INTO directory_stations (id, display_name) VALUES ($1, 'Synthetic station')", station); err != nil {
		t.Fatal(err)
	}
	count := func(query string, args ...any) (n int) {
		t.Helper()
		if err := owner.QueryRow(t.Context(), query, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	paths := contractDocument(t).Paths
	send := func(operation *openapi3.Operation, path string, session map[string]any, fields map[string]string, want int) (http.Header, map[string]any) {
		t.Helper()
		body := map[string]any{"family_id": session["family_id"], "access_token": session["access_token"]}
		for name, value := range fields {
			body[name] = value
		}
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		response, answer := probe(t, h, http.MethodPost, path, raw)
		if response.StatusCode != want {
			t.Fatalf("POST %s: got %d want %d: %s", path, response.StatusCode, want, answer)
		}
		if err := documentedAnswer(operation, response, answer); err != nil {
			t.Fatalf("POST %s: %v: %s", path, err, answer)
		}
		if response.Header.Get("Cache-Control") != "no-store" {
			t.Errorf("POST %s: the answer is cacheable", path)
		}
		var out map[string]any
		if err := json.Unmarshal(answer, &out); err != nil {
			t.Fatal(err)
		}
		return response.Header, out
	}
	comment := func(session map[string]any, text string) string {
		t.Helper()
		_, out := send(paths.Value(commentPath).Post, commentPath, session, map[string]string{"station_id": station, "product": "GASOLINE_REGULAR", "text": text}, http.StatusCreated)
		return out["comment"].(map[string]any)["id"].(string)
	}
	report := func(session map[string]any, id, reason string, want int) (http.Header, map[string]any) {
		t.Helper()
		return send(paths.Value(reportPath).Post, commentPath+"/"+id+"/report", session, map[string]string{"reason": reason}, want)
	}

	_, author := h.accountLogin("commentauthor")
	reporterID, reporter := h.accountLogin("commentreporter")
	_, neighbour := h.accountLogin("commentneighbour")
	first, second := comment(author, "First comment"), comment(author, "Second comment")

	// The first report opens one case and flags the comment. The same reporter
	// and another one get the same answer, and the queue keeps the first case.
	for _, sent := range []struct {
		session map[string]any
		reason  string
	}{{reporter, "spam"}, {reporter, "spam again"}, {neighbour, "offensive"}} {
		if _, out := report(sent.session, first, sent.reason, http.StatusAccepted); out["status"] != "reported" {
			t.Fatalf("report answered %v", out)
		}
		if n := count("SELECT count(*) FROM moderation_cases WHERE target_type = 'COMMENT' AND target_id = $1 AND status = 'OPEN' AND reason = 'spam'", first); n != 1 {
			t.Fatalf("%d open cases after %q, want the first one", n, sent.reason)
		}
	}
	if n := count("SELECT count(*) FROM moderation_cases"); n != 1 {
		t.Errorf("%d cases after three reports of one comment", n)
	}
	if n := count("SELECT count(*) FROM feedback_comments WHERE id = $1 AND visibility = 'flagged'", first); n != 1 {
		t.Error("the reported comment is not flagged")
	}

	// Refusals spend nothing and stay inside the contract.
	report(reporter, first, " ", http.StatusBadRequest)
	report(reporter, "00000000-0000-4000-8000-000000000000", "spam", http.StatusNotFound)
	report(map[string]any{"family_id": station, "access_token": "none"}, first, "spam", http.StatusUnauthorized)
	send(paths.Value(commentPath).Post, commentPath, reporter, map[string]string{"station_id": "not-a-station", "product": "GASOLINE_REGULAR", "text": "text"}, http.StatusBadRequest)

	// The budget is counted under a digest of its own, never under the account.
	digest := sha256.Sum256([]byte("feedback-report:" + reporterID))
	subject := hex.EncodeToString(digest[:])
	if n := count("SELECT coalesce(sum(count), 0) FROM identity_rate_windows WHERE subject_digest = $1", subject); n != 2 {
		t.Fatalf("the reporter spent %d reports, want 2", n)
	}
	if n := count("SELECT count(*) FROM identity_rate_windows WHERE subject_digest LIKE '%' || $1 || '%'", reporterID); n != 0 {
		t.Error("the quota table names the account")
	}

	// Spend the budget of this hour and of the next one, so that the turn of an
	// hour in the middle of the test cannot open a new window.
	budget := identitydomain.DefaultQuotaPolicy().Ops[identitydomain.OperationWrite]
	if _, err := owner.Exec(t.Context(), `INSERT INTO identity_rate_windows (subject_digest, operation, window_start, count, expires_at)
		SELECT $1, $2, start, $3, start + interval '1 hour'
		FROM generate_series(date_trunc('hour', now(), 'UTC'), now() + interval '1 hour', interval '1 hour') AS start
		ON CONFLICT (subject_digest, operation, window_start) DO UPDATE SET count = excluded.count`,
		subject, identitydomain.OperationWrite, budget.Limit); err != nil {
		t.Fatal(err)
	}
	header, out := report(reporter, second, "spam", http.StatusTooManyRequests)
	if code := errorCode(out); code != "feedback.quota-exceeded" {
		t.Errorf("refused as %q", code)
	}
	if wait, err := strconv.Atoi(header.Get("Retry-After")); err != nil || wait < 1 || wait > int(budget.Window.Seconds()) {
		t.Errorf("Retry-After %q, want the rest of the hour", header.Get("Retry-After"))
	}
	if n := count("SELECT count(*) FROM moderation_cases WHERE target_id = $1", second); n != 0 {
		t.Error("a refused report opened a case")
	}

	// Another reporter, and the other writes of this one, keep their budget.
	report(neighbour, second, "spam", http.StatusAccepted)
	comment(reporter, "Still allowed to write")
}
