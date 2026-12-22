//go:build integration

package http

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/charging/adapters/prepared"
	moderationadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/moderation/adapters"
	moderationapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/moderation/application"
	moderationdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/moderation/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/moderationsuite"
)

const (
	notePlace = "bbbbbbbb-1111-4111-8111-000000000001"
	noteOwner = "aaaaaaaa-1111-4111-8111-000000000001"
	noteOther = "aaaaaaaa-1111-4111-8111-000000000002"
)

// noteEnv runs the public routes and the operator decision on one database.
type noteEnv struct {
	t      *testing.T
	pool   *pgxpool.Pool
	router chi.Router
}

func newNoteEnv(t *testing.T) noteEnv {
	t.Helper()
	pool := observationTestPool(t)
	if _, err := pool.Exec(context.Background(), `INSERT INTO accounts(id,alias,status) VALUES('aaaaaaaa-1111-4111-8111-000000000002','other','active');
 INSERT INTO charging_batches(id,format,profile_id,source_revision,manifest_sha256,input_count,accepted_count) VALUES('dddddddd-1111-4111-8111-000000000001','charging-prepared-v1','synthetic-note','test',repeat('a',64),1,1);
 INSERT INTO charging_places(id,batch_id,entity_key,external_id,name,country,latitude,longitude,public_access,reported_points) VALUES('bbbbbbbb-1111-4111-8111-000000000001','dddddddd-1111-4111-8111-000000000001',repeat('b',64),'synthetic-note-place','Synthetic note place','BR','0','0','UNKNOWN',0);`); err != nil {
		t.Fatal(err)
	}
	router := chi.NewRouter()
	CommandsHandler{
		Store: prepared.ObservationStore{Pool: pool, Cases: moderationsuite.ChargingCases(pool)},
		Sessions: func(_ context.Context, _, token string) (string, error) {
			if token == noteOwner || token == noteOther {
				return token, nil
			}
			return "", errors.New("forged")
		},
	}.RegisterRoutes(router)
	HistoryHandler{Pool: pool}.RegisterHistoryRoutes(router)
	return noteEnv{t, pool, router}
}

func (e noteEnv) send(want int, account, method, target string, body map[string]any) map[string]any {
	e.t.Helper()
	if body != nil {
		body["session"] = map[string]any{"family_id": noteOwner, "access_token": account}
	}
	raw, _ := json.Marshal(body)
	w := httptest.NewRecorder()
	r := httptest.NewRequest(method, target, bytes.NewReader(raw))
	r.Header.Set("Content-Type", "application/json")
	e.router.ServeHTTP(w, r)
	var answer map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &answer); err != nil || w.Code != want {
		e.t.Fatalf("%s %s: %d %s, want %d", method, target, w.Code, w.Body, want)
	}
	return answer
}

func noteBody(id, note string, price int) map[string]any {
	return map[string]any{"id": id, "place_id": notePlace, "connector_code": "TYPE2", "price_milli_brl_per_kwh": price,
		"condition": "STANDARD", "observed_day": "2026-12-20", "note": note}
}

func (e noteEnv) submit(id, note string) {
	e.t.Helper()
	e.send(201, noteOwner, "POST", "/v1/charging/observations", noteBody(id, note, 1890))
}

func (e noteEnv) correct(id, note string, price int, revision int64) {
	e.t.Helper()
	body := noteBody(id, note, price)
	body["expected_revision"] = revision
	e.send(200, noteOwner, "PUT", "/v1/charging/observations/"+id, body)
}

// public is the note that anonymous readers get; ok is false when the whole
// observation is out of public reads.
func (e noteEnv) public(id string) (note string, ok bool) {
	e.t.Helper()
	for _, item := range e.send(200, "", "GET", "/v1/charging/observations/history?place_id="+notePlace+"&limit=100", nil)["items"].([]any) {
		if row := item.(map[string]any); row["id"] == id {
			text, present := row["note"].(string)
			if !present || row["price_milli_brl_per_kwh"] == nil {
				e.t.Fatalf("the note took a field with it: %v", row)
			}
			return text, true
		}
	}
	return "", false
}

func (e noteEnv) mine(id string) string {
	e.t.Helper()
	for _, item := range e.send(200, noteOwner, "POST", "/v1/charging/observations/mine", map[string]any{"limit": 100})["items"].([]any) {
		if row := item.(map[string]any); row["id"] == id {
			return row["note"].(string)
		}
	}
	e.t.Fatal("the author lost the observation")
	return ""
}

// open names the only open case of an observation as "priority reason id".
func (e noteEnv) open(id string) (caseID, label string) {
	e.t.Helper()
	if err := e.pool.QueryRow(context.Background(), `SELECT COALESCE(max(id::text),''), COALESCE(max(priority||' '||reason),'') FROM moderation_cases
		WHERE target_type='CHARGING_OBSERVATION' AND target_id=$1 AND status IN ('OPEN','IN_REVIEW')`, id).Scan(&caseID, &label); err != nil {
		e.t.Fatal(err)
	}
	return caseID, label
}

func (e noteEnv) decide(caseID, action string) error {
	_, err := moderationapp.Act(context.Background(), moderationsuite.Ports(e.pool, moderationadapters.NewStore(e.pool)),
		moderationapp.Caller{OperatorID: "op-7"}, moderationapp.ActDTO{CaseID: caseID, Action: action, Reason: "reviewed text"})
	return err
}

func (e noteEnv) want(id, note, label string) string {
	e.t.Helper()
	got, visible := e.public(id)
	caseID, open := e.open(id)
	if !visible || got != note || open != label {
		e.t.Fatalf("public note %q (visible %v), open case %q; want %q and %q", got, visible, open, note, label)
	}
	return caseID
}

// B-BR-EV-13: a note reaches anonymous readers only after an operator
// published exactly that text. Its author reads it back at once.
func TestHistoryWithholdsTheNoteUntilItIsReviewed(t *testing.T) {
	e := newNoteEnv(t)
	const id = "cccccccc-1111-4111-8111-000000000021"
	e.submit(id, "call me on 0000")
	e.submit(id, "call me on 0000") // A repeated command opens nothing else.
	first := e.want(id, "", "P3 NOTE_REVIEW")
	if got := e.mine(id); got != "call me on 0000" {
		t.Fatalf("author reads %q", got)
	}
	if err := e.decide(first, moderationdomain.ActionReview); err != nil {
		t.Fatal(err)
	}
	e.want(id, "", "P3 NOTE_REVIEW")
	if err := e.decide(first, moderationdomain.ActionDismiss); err != nil {
		t.Fatal(err)
	}
	e.want(id, "call me on 0000", "")

	// The approval belongs to the text: another price keeps it, another text
	// waits again.
	e.correct(id, "call me on 0000", 1990, 1)
	e.want(id, "call me on 0000", "")
	e.correct(id, "second text", 1990, 2)
	second := e.want(id, "", "P3 NOTE_REVIEW")
	if err := e.decide(second, moderationdomain.ActionResolve); err != nil {
		t.Fatal(err)
	}
	e.want(id, "", "") // The report stays without its text.

	// An older binary raises the revision without this rule: unread again.
	if _, err := e.pool.Exec(context.Background(), `UPDATE charging_observations SET note_approved_revision=revision WHERE id=$1`, id); err != nil {
		t.Fatal(err)
	}
	e.want(id, "second text", "")
	if _, err := e.pool.Exec(context.Background(), `UPDATE charging_observations SET note='third text',revision=revision+1 WHERE id=$1`, id); err != nil {
		t.Fatal(err)
	}
	e.want(id, "", "")
}

func TestReportsOpenOneCaseAndHidingKeepsTheAuthorsCopy(t *testing.T) {
	e := newNoteEnv(t)
	const id = "cccccccc-1111-4111-8111-000000000022"
	e.submit(id, "")
	e.want(id, "", "") // Nothing to read, nothing to review.
	report := func(want int, account string) {
		e.send(want, account, "POST", "/v1/charging/observations/"+id+"/report", map[string]any{"reason": "INACCURATE", "detail": "private words"})
	}
	report(403, noteOwner)
	e.want(id, "", "")
	report(201, noteOther)
	report(201, noteOther)
	reported := e.want(id, "", "P2 INACCURATE")
	var leaked, reports int
	if err := e.pool.QueryRow(context.Background(), `SELECT (SELECT count(*) FROM moderation_cases WHERE detail LIKE '%private%'),(SELECT count(*) FROM charging_observation_reports)`).Scan(&leaked, &reports); err != nil || leaked != 0 || reports != 1 {
		t.Fatalf("reporter words in the case %d, reports %d, %v", leaked, reports, err)
	}
	if err := e.decide(reported, moderationdomain.ActionBlock); !errors.Is(err, moderationdomain.ErrActionForbidden) {
		t.Fatalf("block = %v", err)
	}
	if err := e.decide(reported, moderationdomain.ActionInvalidate); err != nil {
		t.Fatal(err)
	}
	if _, visible := e.public(id); visible {
		t.Fatal("a removed observation is still public")
	}
	// A correction does not bring it back and gives nobody work.
	e.correct(id, "new words", 1990, 1)
	if _, visible := e.public(id); visible || e.mine(id) != "new words" {
		t.Fatalf("visible %v, author reads %q", visible, e.mine(id))
	}
	if _, label := e.open(id); label != "" {
		t.Fatalf("hidden observation opened %q", label)
	}
}

func TestACaseEndsWithItsText(t *testing.T) {
	e := newNoteEnv(t)
	const blanked, withdrawn, disputed = "cccccccc-1111-4111-8111-000000000031", "cccccccc-1111-4111-8111-000000000032", "cccccccc-1111-4111-8111-000000000033"
	for _, id := range []string{blanked, withdrawn, disputed} {
		e.submit(id, "first text")
	}
	e.correct(blanked, "", 1890, 1)
	e.want(blanked, "", "")
	e.send(200, noteOwner, "DELETE", "/v1/charging/observations/"+withdrawn, map[string]any{"expected_revision": 1})
	if _, label := e.open(withdrawn); label != "" {
		t.Fatalf("withdrawn observation kept %q", label)
	}
	// Removing the note does not silence the person who reported the price.
	e.send(201, noteOther, "POST", "/v1/charging/observations/"+disputed+"/report", map[string]any{"reason": "INACCURATE"})
	e.correct(disputed, "", 1890, 1)
	e.want(disputed, "", "P3 NOTE_REVIEW")

	// An account that left takes the row; the case can close, not hide.
	left, _ := e.open(disputed)
	if _, err := e.pool.Exec(context.Background(), `DELETE FROM charging_observations WHERE id=$1`, disputed); err != nil {
		t.Fatal(err)
	}
	if err := e.decide(left, moderationdomain.ActionInvalidate); err == nil {
		t.Fatal("hid an observation that does not exist")
	}
	if err := e.decide(left, moderationdomain.ActionResolve); err != nil {
		t.Fatal(err)
	}
}

// The operator read the first text. Whatever the order, the second text never
// becomes public through that decision.
func TestADecisionNeverPublishesTextThatNobodyRead(t *testing.T) {
	e := newNoteEnv(t)
	for i := range 12 {
		id := fmt.Sprintf("cccccccc-1111-4111-8111-0000000001%02d", i)
		e.submit(id, "read by the operator")
		caseID, _ := e.open(id)
		var wait sync.WaitGroup
		wait.Go(func() {
			if err := e.decide(caseID, moderationdomain.ActionDismiss); err != nil && !errors.Is(err, moderationdomain.ErrTerminalCase) {
				t.Errorf("decision = %v", err)
			}
		})
		wait.Go(func() { e.correct(id, "written meanwhile", 1890, 1) })
		wait.Wait()
		e.want(id, "", "P3 NOTE_REVIEW")
	}
}

// One observation has one case, however a client spells its UUID. Otherwise a
// correction under another spelling leaves the case of the earlier text open,
// and deciding that case publishes the text that replaced it.
func TestOneObservationHasOneCaseForEverySpellingOfItsID(t *testing.T) {
	e := newNoteEnv(t)
	const id = "cccccccc-1111-4111-8111-0000000000ab"
	spelled := strings.ToUpper(id)
	cases := func() (last string, open int) {
		t.Helper()
		if err := e.pool.QueryRow(context.Background(), `SELECT COALESCE(max(id::text),''),count(*) FROM moderation_cases
			WHERE lower(target_id)=$1 AND status='OPEN'`, id).Scan(&last, &open); err != nil {
			t.Fatal(err)
		}
		return last, open
	}
	e.submit(spelled, "read by the operator")
	read, _ := cases()
	e.correct(id, "written meanwhile", 1890, 1)
	err := e.decide(read, moderationdomain.ActionDismiss)
	if note, _ := e.public(id); note != "" || err == nil {
		t.Errorf("the decision on the earlier text = %v, public note %q", err, note)
	}
	e.send(201, noteOther, "POST", "/v1/charging/observations/"+spelled+"/report", map[string]any{"reason": "SPAM"})
	if _, open := cases(); open != 1 {
		t.Errorf("%d open cases for one observation", open)
	}
}
