//go:build integration

package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"testing"
	"time"

	feedback "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/feedback/adapters"
	"github.com/jackc/pgx/v5/pgxpool"
)

// An actual API process, a script-provisioned PostgreSQL role and concurrent
// HTTP deliveries. A lost acknowledgement must never require another effect.
func TestQueuedFeedbackThroughRuntimeRole(t *testing.T) {
	dsn, db := migratedDatabase(t, "api_queued_feedback")
	login := newRuntimeLogin(t, db)
	applyRuntimeScript(t, db, login)
	h, _ := startAPIProcess(t, login.dsn(t, dsn), "ANPFUEL_FEEDBACK_OFFLINE_ENABLED=true")
	ctx := t.Context()
	pool, err := pgxpool.New(ctx, login.dsn(t, dsn))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	count := func(query string, args ...any) (n int) {
		t.Helper()
		if err := db.QueryRow(ctx, query, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	const station = "a0000000-0000-4000-8000-000000000001"
	const endpoint = "/v1/feedback/comments"
	exec("INSERT INTO directory_stations (id,display_name) VALUES ($1,'Synthetic station')", station)
	created := h.call(h.req("POST", "/v1/accounts/keys", []byte(`{"username":"pendingauthor"}`)), 201)
	credentials, err := json.Marshal(map[string]any{"account_key": created["account_key"]})
	if err != nil {
		t.Fatal(err)
	}
	loginAuthor := func() map[string]any { return h.call(h.req("POST", "/v1/accounts/keys/login", credentials), 200) }
	firstLogin := loginAuthor()
	authorID := firstLogin["account"].(map[string]any)["account_id"].(string)
	author := firstLogin["session"].(map[string]any)
	secondSession := loginAuthor()["session"].(map[string]any)
	voterID, voter := h.accountLogin("pendingvoter")
	doc := contractDocument(t)
	capability := "/v1/feedback/capabilities"
	response, raw := probe(t, h, "GET", capability, nil)
	if response.StatusCode != 200 || response.Header.Get("Cache-Control") != "no-store" ||
		!bytes.Contains(raw, []byte(`"idempotent_writes":true`)) || documentedAnswer(doc.Paths.Value(capability).Get, response, raw) != nil {
		t.Fatal("offline capability not advertised")
	}
	type body = map[string]any
	send := func(n int, who body, id, suffix, key string, fields body, want int, code string) body {
		t.Helper()
		payload := body{"family_id": who["family_id"], "access_token": who["access_token"], "offline": true}
		for k, v := range fields {
			payload[k] = v
		}
		path, template := endpoint, endpoint
		if id != "" {
			path += "/" + id + suffix
			template += "/{id}" + suffix
		}
		op := doc.Paths.Value(template).Post
		if err := op.RequestBody.Value.Content.Get("application/json").Schema.Value.VisitJSON(payload); err != nil {
			t.Fatal("invalid test request schema", template, err)
		}
		raw, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		type answer struct {
			res  *http.Response
			data []byte
			err  error
		}
		replies := make(chan answer, n)
		start := make(chan struct{})
		for i := range n {
			// Independent login families compete for the same comment receipt.
			requestBody := raw
			if i%2 == 1 && who["family_id"] == author["family_id"] {
				payload["family_id"] = secondSession["family_id"]
				payload["access_token"] = secondSession["access_token"]
				requestBody, err = json.Marshal(payload)
				if err != nil {
					t.Fatal(err)
				}
			}
			req := h.req("POST", path, requestBody)
			req.Header.Set("Idempotency-Key", key)
			go func() {
				<-start
				result, err := h.client.Do(req)
				if err != nil {
					replies <- answer{err: err}
					return
				}
				defer result.Body.Close()
				data, err := io.ReadAll(result.Body)
				replies <- answer{result, data, err}
			}()
		}
		close(start)
		var first []byte
		var out body
		for range n {
			v := <-replies
			if v.err != nil {
				t.Fatal(v.err)
			}
			if err := json.Unmarshal(v.data, &out); err != nil {
				t.Fatal(err)
			}
			if v.res.StatusCode != want || v.res.Header.Get("Cache-Control") != "no-store" ||
				code != "" && errorCode(out) != code {
				t.Fatalf("POST %s: got %d %q, want %d %q", template, v.res.StatusCode, errorCode(out), want, code)
			}
			if err := documentedAnswer(op, v.res, v.data); err != nil {
				t.Fatal("response schema drift", err)
			}
			if first != nil && !bytes.Equal(first, v.data) {
				t.Fatal("concurrent delivery diverged", template)
			}
			first = v.data
		}
		return out
	}
	key := operationID(t)
	comment := body{"station_id": station, "product": "GASOLINE_REGULAR", "text": "Synthetic delivery"}
	posted := send(5, author, "", "", key, comment, 201, "")
	id := posted["comment"].(body)["id"].(string)
	if count("SELECT count(*) FROM feedback_comments") != 1 {
		t.Fatal("duplicate comment")
	}
	send(1, voter, "", "", key, comment, 409, "feedback.idempotency-conflict")
	comment["text"] = "Different synthetic command"
	send(1, author, "", "", key, comment, 409, "feedback.idempotency-conflict")
	comment["text"] = "Synthetic delivery"
	bad := body{"family_id": author["family_id"], "access_token": "bad"}
	send(1, bad, "", "", key, comment, 401, "feedback.session-invalid")
	voteKey := operationID(t)
	vote := body{"expected_revision": float64(1), "choice": "VALID"}
	send(1, author, id, "/votes", operationID(t), vote, 403, "feedback.self-vote")
	send(1, voter, id, "/votes", operationID(t), body{"expected_revision": float64(2), "choice": "VALID"}, 409, "feedback.stale-revision")
	tally := send(5, voter, id, "/votes", voteKey, vote, 200, "")["tally"].(body)
	if tally["valid"] != float64(1) || tally["total"] != float64(1) {
		t.Fatal("duplicated vote")
	}
	vote["choice"] = "INVALID"
	send(1, voter, id, "/votes", voteKey, vote, 409, "feedback.idempotency-conflict")
	send(1, voter, id, "/votes", operationID(t), vote, 200, "")
	vote["choice"] = "VALID"
	if send(1, voter, id, "/votes", voteKey, vote, 200, "")["tally"].(body)["invalid"] != float64(1) {
		t.Fatal("old delivery reverted a later vote")
	}
	reportKey := operationID(t)
	report := body{"expected_revision": float64(1), "reason": "synthetic"}
	send(1, voter, id, "/report", voteKey, report, 409, "feedback.idempotency-conflict")
	send(1, voter, id, "/report", operationID(t), body{"expected_revision": float64(2), "reason": "synthetic"}, 409, "feedback.stale-revision")
	// Failure after both quota and case creation must roll back all three
	// effects and release the receipt so the identical retry can proceed.
	exec("ALTER TABLE feedback_comments ADD CONSTRAINT test_refuse_flag CHECK(visibility <> 'flagged') NOT VALID")
	send(1, voter, id, "/report", reportKey, report, 503, "feedback.unavailable")
	digest := sha256.Sum256([]byte("feedback-report:" + voterID))
	budget := func() int {
		return count("SELECT coalesce(sum(count),0) FROM identity_rate_windows WHERE subject_digest=$1", hex.EncodeToString(digest[:]))
	}
	if budget() != 0 || count("SELECT count(*) FROM moderation_cases") != 0 || count("SELECT count(*) FROM feedback_offline_receipts") != 3 {
		t.Fatal("failed delivery kept effects")
	}
	exec("ALTER TABLE feedback_comments DROP CONSTRAINT test_refuse_flag")
	send(5, voter, id, "/report", reportKey, report, 202, "")
	if budget() != 1 || count("SELECT count(*) FROM moderation_cases") != 1 || count("SELECT count(*) FROM feedback_offline_receipts WHERE created_comment_id IS NOT NULL") != 1 {
		t.Fatal("duplicate case or budget charge")
	}
	exec("UPDATE feedback_comments SET visibility='hidden' WHERE id=$1", id)
	send(1, author, "", "", key, comment, 404, "feedback.comment-not-found")
	send(1, voter, id, "/votes", voteKey, vote, 404, "feedback.comment-not-found")
	send(1, voter, id, "/report", reportKey, report, 404, "feedback.comment-not-found")
	exec("UPDATE feedback_comments SET visibility='visible', revision=revision+1, text='Edited' WHERE id=$1", id)
	send(1, voter, id, "/votes", voteKey, vote, 409, "feedback.stale-revision")
	send(1, voter, id, "/report", reportKey, report, 409, "feedback.stale-revision")
	if send(1, author, "", "", key, comment, 201, "")["comment"].(body)["text"] != "Edited" {
		t.Fatal("replayed a stale comment snapshot")
	}
	if err := feedback.NewPGStore(pool).DeleteComment(ctx, id, authorID, time.Now().Unix()); err != nil {
		t.Fatal(err)
	}
	send(1, author, "", "", key, comment, 404, "feedback.comment-not-found")
	send(1, voter, id, "/report", reportKey, report, 404, "feedback.comment-not-found")
	if count("SELECT count(*) FROM feedback_comments") != 1 || count("SELECT count(*) FROM feedback_offline_receipts WHERE row_to_json(feedback_offline_receipts)::text LIKE '%Synthetic delivery%'") != 0 {
		t.Fatal("duplicate or retained comment text")
	}
	exec("UPDATE account_session_families SET issued_at=issued_at-interval '2 days',access_expires=clock_timestamp()-interval '1 minute' WHERE id=$1", author["family_id"])
	send(1, author, "", "", key, comment, 401, "feedback.session-invalid")
	exec("UPDATE account_session_families SET revoked_at=clock_timestamp() WHERE id=$1", voter["family_id"])
	send(1, voter, id, "/report", reportKey, report, 401, "feedback.session-invalid")
	exec("UPDATE accounts SET status='suspended' WHERE id=$1", authorID)
	send(1, secondSession, "", "", operationID(t), comment, 403, "feedback.author-forbidden")
	if _, err := feedback.NewPGStore(pool).EraseAccountBatch(ctx, authorID, time.Now().Unix()); err != nil {
		t.Fatal(err)
	}
	if count("SELECT count(*) FROM feedback_offline_receipts WHERE account_id=$1", authorID) != 0 || count("SELECT count(*) FROM feedback_offline_receipts WHERE account_id=$1", voterID) != 3 {
		t.Fatal("receipt erasure was not scoped")
	}
}
