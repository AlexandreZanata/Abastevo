//go:build integration

package backoffice

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"

	coinspg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/coins/adapters"
	coinsapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/coins/application"
	evidencepg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/adapters"
	subscriptionpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/subscription/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

const coinReviews = "/v1/admin/coins/reviews"

func visitID(n int) string   { return fmt.Sprintf("bbbbbbbb-0000-4000-8000-0000000000%02d", n) }
func captureID(n int) string { return fmt.Sprintf("cccccccc-0000-4000-8000-0000000000%02d", n) }

// newCoins runs the review on the real modules and the production login. The
// program itself is off: visits already made still need a decision.
func newCoins(t *testing.T) (*panel, *fakeDocuments) {
	photos := &fakeDocuments{stored: map[string][]byte{}}
	p := newPanel(t, func(s *Suite) {
		s.Coins = &coinsapp.Service{Store: coinspg.NewStore(s.Pool, subscriptionpg.NewStore(s.Pool)), NewID: jobs.NewUUIDv4}
		s.CoinPhotos = evidencepg.CapturePhotos{Pool: s.Pool, Objects: photos}
	})
	p.exec(`INSERT INTO directory_stations(id,display_name,municipality_code,state,status) VALUES ($1,'Posto 1','5103403','MT','active')`, station)
	return p, photos
}

// collector is an account in the program with some credited coins.
func (p *panel) collector(n, balance int) string {
	p.t.Helper()
	id := requester(n)
	p.exec(`INSERT INTO accounts(id,alias,status) VALUES ($1,$2,'active')`, id, fmt.Sprintf("login-alias-%02d", n))
	p.exec(`INSERT INTO coin_accounts(account_id,joined_at,terms_version,terms_accepted_at,updated_at) VALUES ($1,now()-interval '20 days','t1',now(),now())`, id)
	for i := 0; i < balance; i += 20 {
		p.exec(`WITH v AS (INSERT INTO coin_visits(id,account_id,received_at,coin_day,coin_week,presence,external_camera,state,coins,flags,review_state,review_deadline,decided_by,decided_at,settle_after,settled_at,release_at,closed_at)
				SELECT gen_random_uuid(),$1,t,t::date,t::date-(extract(isodow FROM t)::int-1),'NEAR',false,'CREDITED',20,'{new-member}','APPROVED',t,'owner',t,t,t,t+interval '48 hours',t
				FROM (SELECT now()-interval '10 days' t) x RETURNING id, received_at),
			m AS (UPDATE coin_accounts SET balance=balance+20 WHERE account_id=$1 RETURNING balance)
			INSERT INTO coin_ledger(account_id,sequence,kind,coins,balance_after,visit_id,created_at) SELECT $1,m.balance/20,'EARN',20,m.balance,v.id,v.received_at FROM v,m`, id)
	}
	return id
}

// waiting stores one photographed visit that waits for its review; the photo
// lives for the given minutes.
func (p *panel) waiting(photos *fakeDocuments, n int, account string, minutes int, flag string) {
	p.t.Helper()
	body := fmt.Appendf(nil, "synthetic jpeg %d", n)
	sum := sha256.Sum256(body)
	digest, key := hex.EncodeToString(sum[:]), fmt.Sprintf("f/photo-%d", n)
	photos.stored[key] = body
	p.exec(`INSERT INTO evidence_sessions(id,contributor_ref,client_session_id,mime,declared_bytes,claimed_sha256,quarantine_key,status,expires_at,policy_version)
		VALUES ($1::uuid,'token-private',$1::text,'image/jpeg',1,'x','q/'||$1::text,'READY',now()+interval '1 day','v1')`, captureID(n))
	p.exec(`INSERT INTO evidence_objects(id,session_id,final_key,source_sha256,sanitized_sha256,width,height,dhash,bound_capture_id,created_at) VALUES ($1,$1,$2,'x',$3,1,1,$4,$1,now())`, captureID(n), key, digest, n)
	p.exec(`INSERT INTO evidence_final_outputs(final_key,session_id,sanitized_sha256,state,deadline_at) VALUES ($1,$2,$3,'READY',now()+make_interval(mins=>$4))`, key, captureID(n), digest, minutes)
	p.exec(`INSERT INTO community_photo_captures(id,contributor_ref,key_id,client_capture_id,station_id,issued_at,camera_expires_at,expires_at,policy_version,presence_band)
		VALUES ($1::uuid,'token-private',$1::uuid,$1::text,$2,now(),now()+interval '2 minutes',now()+interval '1 day','photo-capture-community-v2','NEAR')`, captureID(n), station)
	p.exec(`WITH o AS (INSERT INTO community_observations(id,contributor_ref,client_submission_id,station_id,fuel_product,unit,amount_milli_brl,condition_kind,qualifier_key,evidence_id,received_at,claimed_captured_at,policy_version,photo_capture_id)
			SELECT gen_random_uuid(),'token-private',$1::uuid::text||fuel,$2,fuel,'L',5990,'STANDARD','',$1::uuid,now(),now(),'v1',$1::uuid FROM unnest(ARRAY['ETHANOL','GASOLINE_REGULAR']) fuel RETURNING id, fuel_product)
		INSERT INTO community_observation_decisions(id,observation_id,sequence,to_state,policy_version) SELECT gen_random_uuid(),id,1,CASE fuel_product WHEN 'ETHANOL' THEN 'REJECTED' ELSE 'VALIDATED' END,'v1' FROM o`, captureID(n), station)
	p.exec(`INSERT INTO coin_visits(id,account_id,capture_id,station_id,received_at,coin_day,coin_week,presence,external_camera,state,coins,flags,review_state,review_deadline,settle_after,settled_at,release_at)
		SELECT $1,$2,$3,$4,t,t::date,t::date-(extract(isodow FROM t)::int-1),'NEAR',false,'PENDING',20,ARRAY[$5::text],'WAITING',now()+make_interval(mins=>$6),t,t,t+interval '48 hours'
		FROM (SELECT now()-interval '1 hour' t) x`, visitID(n), account, captureID(n), station, flag, minutes)
}

func because(more map[string]any) map[string]any {
	body := map[string]any{"reason": "comparado com a foto"}
	for key, value := range more {
		body[key] = value
	}
	return body
}

func (p *panel) visit(n int) string {
	p.t.Helper()
	return p.scan(`SELECT concat_ws(' ',state,coins,COALESCE(reason,'-'),review_state) FROM coin_visits WHERE id=$1`, visitID(n))
}

func TestCoinReviews_COIN11_QueueDetailAndPhoto(t *testing.T) {
	p, photos := newCoins(t)
	driver := p.collector(1, 40)
	p.waiting(photos, 1, driver, 300, "new-member")
	p.waiting(photos, 2, driver, 60, "similar-photo")
	p.waiting(photos, 3, driver, 300, "sample")
	p.waiting(photos, 4, driver, -1, "sample") // the photo is gone
	reviewer := p.employee("Moedas", "", "coins.review")
	manager := p.employee("Gestão", "", "coins.review", "coins.manage")

	var ids []string
	for cursor := ""; ; {
		page := p.call(reviewer, "GET", query(coinReviews, "limit", "1", "cursor", cursor), nil, 200)
		for _, item := range page["items"].([]any) {
			ids = append(ids, item.(map[string]any)["id"].(string))
		}
		if cursor = page["next_cursor"].(string); cursor == "" {
			break
		}
	}
	if !slices.Equal(ids, []string{visitID(2), visitID(1), visitID(3)}) {
		t.Fatalf("queue %v", ids)
	}
	p.refused(reviewer, "GET", query(coinReviews, "cursor", "forged"), nil, 400, "admin.invalid")
	contract(t, "AdminCoinReviewList", p.call(reviewer, "GET", coinReviews, nil, 200))
	p.refused(reviewer, "GET", query(coinReviews, "limit", "101"), nil, 400, "admin.invalid")

	got := p.call(reviewer, "GET", "/v1/admin/coins/overview", nil, 200)
	contract(t, "AdminCoinsOverview", got)
	if len(got) != 8 || got["enabled"] != false || got["waiting_reviews"] != 3.0 || got["pending_coins"] != 80.0 || got["credited_coins"] != 40.0 || got["exchanged_coins"] != 0.0 {
		t.Fatalf("overview %v", got)
	}
	p.suite.Coins.Enabled = true
	if got := p.call(reviewer, "GET", "/v1/admin/coins/overview", nil, 200); got["enabled"] != true {
		t.Fatalf("overview with the program on %v", got)
	}
	pending := p.call(reviewer, "GET", "/v1/admin/overview", nil, 200)["items"].([]any)
	if len(pending) != 1 || pending[0].(map[string]any)["area"] != "coin-reviews" || pending[0].(map[string]any)["count"] != 3.0 {
		t.Fatalf("pending work %v", pending)
	}

	detail := p.call(reviewer, "GET", coinReviews+"/"+visitID(1), nil, 200)
	contract(t, "AdminCoinReview", detail)
	prices, facts := detail["prices"].([]any), detail["driver"].(map[string]any)
	if len(prices) != 2 || prices[0].(map[string]any)["counts"] != false || prices[1].(map[string]any)["counts"] != true || detail["photo_available"] != true ||
		facts["account_id"] != nil || facts["approved_visits"] != 2.0 || !slices.Equal(detail["allowed"].([]any), []any{"approve", "reject", "fraud"}) {
		t.Fatalf("detail %v", detail)
	}
	raw := p.send(reviewer, "GET", coinReviews+"/"+visitID(1), nil).Body.String()
	for _, secret := range []string{"f/photo", "sha256", "token-private", "login-alias", driver} {
		if strings.Contains(raw, secret) {
			t.Errorf("the detail shows %q", secret)
		}
	}
	if facts := p.call(manager, "GET", coinReviews+"/"+visitID(1), nil, 200)["driver"].(map[string]any); facts["account_id"] != driver {
		t.Fatalf("the manager cannot find the account: %v", facts)
	}
	late := p.call(reviewer, "GET", coinReviews+"/"+visitID(4), nil, 200)
	if late["photo_available"] != false || !slices.Equal(late["allowed"].([]any), []any{"reject", "fraud"}) {
		t.Fatalf("expired %v", late)
	}
	p.refused(reviewer, "GET", coinReviews+"/"+visitID(99), nil, 404, "admin.not-found")
	p.refused(reviewer, "GET", coinReviews+"/x", nil, 400, "admin.invalid")

	open, opened := coinReviews+"/"+visitID(1)+"/photo", `SELECT count(*)::text FROM admin_audit_events WHERE action='admin.coin-review.photo'`
	p.key = "77777777-0000-4000-8000-000000000001"
	w := p.send(reviewer, "POST", open, because(nil))
	if w.Code != 200 || w.Body.String() != "synthetic jpeg 1" || p.scan(opened) != "1" {
		t.Fatalf("photo %d %q, %s openings", w.Code, w.Body, p.scan(opened))
	}
	for name, want := range map[string]string{"Content-Type": "image/jpeg", "Cache-Control": "no-store", "Content-Security-Policy": "default-src 'none'; sandbox", "X-Content-Type-Options": "nosniff", "Cross-Origin-Resource-Policy": "same-origin"} {
		if w.Header().Get(name) != want {
			t.Errorf("%s = %q", name, w.Header().Get(name))
		}
	}
	// One key opens one photo once.
	for _, path := range []string{open, coinReviews + "/" + visitID(2) + "/photo"} {
		if w := p.send(reviewer, "POST", path, because(nil)); w.Code == 200 || strings.Contains(w.Body.String(), "jpeg") {
			t.Fatalf("a repeated key opened a photo: %d", w.Code)
		}
	}
	p.key = ""
	p.refused(reviewer, "POST", open, map[string]any{"reason": "curto"}, 400, "admin.invalid")
	p.refused(reviewer, "POST", coinReviews+"/"+visitID(4)+"/photo", because(nil), 404, "admin.not-found")
	p.refused(reviewer, "POST", coinReviews+"/"+visitID(99)+"/photo", because(nil), 404, "admin.not-found")
	photos.stored["f/photo-2"] = []byte("another jpeg")
	p.refused(reviewer, "POST", coinReviews+"/"+visitID(2)+"/photo", because(nil), 503, "coins.photo-unavailable")
	delete(photos.stored, "f/photo-2")
	p.refused(reviewer, "POST", coinReviews+"/"+visitID(2)+"/photo", because(nil), 503, "coins.photo-unavailable")
	p.exec(`UPDATE evidence_objects SET final_deleted_at=now() WHERE id=$1`, captureID(3))
	p.refused(reviewer, "POST", coinReviews+"/"+visitID(3)+"/photo", because(nil), 404, "admin.not-found")
	if p.scan(opened) != "1" {
		t.Fatal("a refused opening was recorded as opened")
	}
	// Without the photo nobody approves, although its time did not end, and the
	// record of the photo may leave without a difference (B-BR-C03).
	for _, step := range []string{"deleted early", "without its record"} {
		if step == "without its record" {
			p.exec(`DELETE FROM evidence_final_outputs WHERE session_id=$1`, captureID(3))
			p.refused(reviewer, "POST", coinReviews+"/"+visitID(3)+"/photo", because(nil), 404, "admin.not-found")
		}
		if gone := p.call(reviewer, "GET", coinReviews+"/"+visitID(3), nil, 200); gone["photo_available"] != false || !slices.Equal(gone["allowed"].([]any), []any{"reject", "fraud"}) {
			t.Fatalf("photo %s: %v", step, gone)
		}
		p.refused(reviewer, "POST", coinReviews+"/"+visitID(3)+"/decide", because(map[string]any{"decision": "approve"}), 409, "coins.review-not-ready")
	}

	// Without the permission nothing is read, counted or said.
	other, reads := p.employee("Outra área", "", "claims.read", "claims.documents", "accounts.read"), photos.reads
	for _, path := range []string{"/v1/admin/coins/overview", coinReviews, coinReviews + "/" + visitID(1), "/v1/admin/coins/accounts/" + driver} {
		p.refused(other, "GET", path, nil, 403, "admin.forbidden")
	}
	p.refused(other, "POST", open, because(nil), 403, "admin.forbidden")
	p.refused(other, "POST", coinReviews+"/"+visitID(1)+"/decide", because(map[string]any{"decision": "approve"}), 403, "admin.forbidden")
	p.refused(reviewer, "GET", "/v1/admin/coins/accounts/"+driver, nil, 403, "admin.forbidden")
	p.refused(reviewer, "POST", "/v1/admin/coins/accounts/"+driver+"/suspension", because(map[string]any{"action": "lift"}), 403, "admin.forbidden")
	forged := reviewer
	forged.csrf = "forged"
	if w := p.send(forged, "POST", coinReviews+"/"+visitID(1)+"/decide", because(map[string]any{"decision": "approve"})); w.Code != 403 {
		t.Fatalf("a request without the CSRF token answered %d", w.Code)
	}
	if photos.reads != reads || p.visit(1) != "PENDING 20 - WAITING" || p.scan(opened) != "1" {
		t.Fatal("a refused request had an effect")
	}
	for _, item := range p.call(other, "GET", "/v1/admin/overview", nil, 200)["items"].([]any) {
		if item.(map[string]any)["area"] == "coin-reviews" {
			t.Fatal("the count reaches someone without the permission")
		}
	}
}

// B-BR-BO-41: like a station document, a changed photo and a storage that gives
// none have one answer and two causes in the log.
func TestCoinReviews_BO41_TheLogTellsTheCause(t *testing.T) {
	p, photos := newCoins(t)
	driver := p.collector(1, 0)
	p.waiting(photos, 1, driver, 300, "sample")
	who := p.employee("Moedas", "", "coins.review", "coins.manage")
	review := coinReviews + "/" + visitID(1)
	causes := p.causes()
	photos.stored["f/photo-1"] = []byte("another jpeg")
	p.refused(who, "POST", review+"/photo", because(nil), 503, "coins.photo-unavailable")
	causes.only("mismatch")
	delete(photos.stored, "f/photo-1")
	p.refused(who, "POST", review+"/photo", because(nil), 503, "coins.photo-unavailable")
	causes.only("storage")
	p.exec(`UPDATE evidence_objects SET final_deleted_at=now() WHERE id=$1`, captureID(1))
	p.refused(who, "POST", review+"/photo", because(nil), 404, "admin.not-found")
	causes.only()
	p.exec(`ALTER TABLE coin_visits RENAME TO synthetic_visits`)
	for _, path := range []string{"/v1/admin/coins/overview", coinReviews, review, "/v1/admin/coins/accounts/" + driver} {
		p.refused(who, "GET", path, nil, 503, "admin.unavailable")
		causes.database("42P01")
	}
	p.refused(who, "POST", review+"/photo", because(nil), 503, "admin.unavailable")
	causes.database("42P01")
}

// B-BR-BO-50: the team sees how long the photos still last, before a visit
// closes with zero coins because nobody looked.
func TestCoinReviews_BO50_TimeLeft(t *testing.T) {
	p, photos := newCoins(t)
	reviewer := p.employee("Moedas", "", "coins.review")
	overview := func() map[string]any {
		got := p.call(reviewer, "GET", "/v1/admin/coins/overview", nil, 200)
		contract(t, "AdminCoinsOverview", got)
		return got
	}
	pending := func() map[string]any {
		body := p.call(reviewer, "GET", "/v1/admin/overview", nil, 200)
		contract(t, "AdminOverview", body)
		return body["items"].([]any)[0].(map[string]any)
	}
	if got := overview(); got["waiting_reviews"] != 0.0 || got["due_reviews"] != 0.0 || got["first_photo_until"] != nil || got["oldest_received_at"] != nil {
		t.Fatalf("an empty queue says %v", got)
	}
	if got := pending(); got["count"] != 0.0 || got["due"] != 0.0 {
		t.Fatalf("an empty queue on the first screen says %v", got)
	}
	driver := p.collector(1, 0)
	p.waiting(photos, 1, driver, 900, "sample")
	p.waiting(photos, 2, driver, 1000, "similar-photo")
	p.waiting(photos, 3, driver, 365, "sample")     // sent with less than 12 hours left
	p.waiting(photos, 4, driver, 355, "new-member") // the same, and less than 6 hours from now
	p.waiting(photos, 5, driver, -1, "similar-photo")
	p.exec(`UPDATE coin_visits SET received_at=received_at-interval '3 hours' WHERE id=$1`, visitID(2))
	items := p.call(reviewer, "GET", coinReviews, nil, 200)
	contract(t, "AdminCoinReviewList", items)
	unpaid := map[string]bool{}
	for _, item := range items["items"].([]any) {
		unpaid[item.(map[string]any)["id"].(string)] = item.(map[string]any)["unpaid_without_decision"].(bool)
	}
	if want := map[string]bool{visitID(1): false, visitID(2): true, visitID(3): true, visitID(4): true}; !maps.Equal(unpaid, want) {
		t.Fatalf("closes without coins: %v, want %v", unpaid, want)
	}
	// The queue and the release agree: what the screen warns about is what
	// happens to the visit.
	first := items["items"].([]any)[0].(map[string]any)
	oldest := p.scan(`SELECT to_char(received_at AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI') FROM coin_visits WHERE id=$1`, visitID(2))
	if got := overview(); got["waiting_reviews"] != 4.0 || got["due_reviews"] != 1.0 || got["first_photo_until"] != first["photo_until"] || !strings.HasPrefix(got["oldest_received_at"].(string), oldest) {
		t.Fatalf("overview %v, first %v, oldest %s", got, first["photo_until"], oldest)
	}
	if got := pending(); got["area"] != "coin-reviews" || got["count"] != 4.0 || got["due"] != 1.0 {
		t.Fatalf("pending work %v", got)
	}
	p.exec(`UPDATE coin_visits SET received_at=received_at-interval '17 hours', review_deadline=review_deadline-interval '17 hours' WHERE review_state='WAITING'`)
	if _, err := p.suite.Coins.Release(t.Context(), 100); err != nil {
		t.Fatal(err)
	}
	if p.visit(1) != "PENDING 20 - EXPIRED" || p.visit(2) != "CLOSED 0 review-expired EXPIRED" {
		t.Fatalf("after the deadline: %q and %q", p.visit(1), p.visit(2))
	}
}

// B-BR-COIN-13, BUC-COIN-05: approve, reject and fraud as the team sees them.
func TestCoinReviews_COIN13_Decisions(t *testing.T) {
	p, photos := newCoins(t)
	driver, colleague := p.collector(1, 40), p.collector(2, 0)
	for n := 1; n <= 4; n++ {
		p.waiting(photos, n, driver, 300, "new-member")
	}
	p.waiting(photos, 5, colleague, 300, "new-member")
	p.waiting(photos, 6, colleague, -1, "new-member")
	who := p.employee("Moedas", colleague, "coins.review", "coins.manage")
	decide := func(n int) string { return coinReviews + "/" + visitID(n) + "/decide" }

	for name, body := range map[string]map[string]any{
		"unknown decision":     {"decision": "maybe"},
		"upper case":           {"decision": "APPROVE"},
		"days with approve":    {"decision": "approve", "suspension_days": 1},
		"days with reject":     {"decision": "reject", "suspension_days": 0},
		"fraud without days":   {"decision": "fraud"},
		"negative days":        {"decision": "fraud", "suspension_days": -1},
		"too many days":        {"decision": "fraud", "suspension_days": 3651},
		"an account in a body": {"decision": "approve", "account_id": driver},
		"too large":            {"decision": strings.Repeat("a", 1<<20)},
	} {
		if w := p.send(who, "POST", decide(1), because(body)); w.Code != 400 && w.Code != 413 {
			t.Errorf("%s answered %d", name, w.Code)
		}
	}
	p.refused(who, "POST", decide(99), because(map[string]any{"decision": "approve"}), 404, "admin.not-found")
	// Nobody decides a visit of the app account linked to them.
	if own := p.call(who, "GET", coinReviews+"/"+visitID(5), nil, 200); len(own["allowed"].([]any)) != 0 {
		t.Fatalf("own visit allows %v", own["allowed"])
	}
	for _, kind := range []map[string]any{{"decision": "approve"}, {"decision": "reject"}, {"decision": "fraud", "suspension_days": 1}} {
		p.refused(who, "POST", decide(5), because(kind), 403, "coins.own-visit")
	}
	p.refused(who, "POST", "/v1/admin/coins/accounts/"+colleague+"/suspension", because(map[string]any{"action": "lift"}), 403, "coins.own-visit")
	if got := p.scan(`SELECT count(*)::text FROM admin_audit_events WHERE action LIKE 'admin.coin-%'`); got != "0" {
		t.Fatalf("refusals left %s audit records", got)
	}

	p.call(who, "POST", decide(1), because(map[string]any{"decision": "approve"}), 200)
	p.refused(who, "POST", decide(1), because(map[string]any{"decision": "approve"}), 409, "coins.review-not-ready")
	p.call(who, "POST", decide(2), because(map[string]any{"decision": "reject"}), 200)
	p.refused(who, "POST", decide(2), because(map[string]any{"decision": "approve"}), 409, "coins.closed")
	if p.visit(1) != "PENDING 20 - APPROVED" || p.visit(2) != "CLOSED 0 rejected REJECTED" {
		t.Fatalf("%q %q", p.visit(1), p.visit(2))
	}
	// An approval after the photo expired is refused; a mistake may still be
	// closed.
	p.refused(p.owner, "POST", decide(6), because(map[string]any{"decision": "approve"}), 409, "coins.review-not-ready")
	p.call(p.owner, "POST", decide(6), because(map[string]any{"decision": "reject"}), 200)

	p.key = "77777777-0000-4000-8000-000000000002"
	body := because(map[string]any{"decision": "fraud", "suspension_days": 30})
	done := p.call(who, "POST", decide(3), body, 200)
	contract(t, "AdminCoinDecided", done)
	if done["closed_visits"] != 3.0 || done["reversed_coins"] != 40.0 || done["suspended"] != true || done["suspended_until"] == nil {
		t.Fatalf("fraud %v", done)
	}
	if again := p.call(who, "POST", decide(3), body, 200); again["reversed_coins"] != 40.0 {
		t.Fatalf("retry %v", again)
	}
	p.key = ""
	if got := p.scan(`SELECT concat_ws(' ',balance,suspension_reason,(SELECT count(*) FROM coin_visits WHERE state='PENDING' AND account_id=$1),
		(SELECT sum(coins) FROM coin_ledger WHERE account_id=$1),(SELECT count(*) FROM coin_ledger WHERE kind='REVERSAL')) FROM coin_accounts WHERE account_id=$1`, driver); got != "0 fraud 0 0 1" {
		t.Fatalf("after fraud %q", got)
	}
	if p.visit(5) != "PENDING 20 - WAITING" {
		t.Fatal("fraud reached another account")
	}

	// The audit has every decision once, with who and why, and names neither
	// the station nor the account of the visit (B-BR-COIN-20).
	if got := p.scan(`SELECT concat_ws(' ',count(*),count(DISTINCT target_id),bool_and(reason='comparado com a foto')) FROM admin_audit_events WHERE action='admin.coin-review.decide'`); got != "4 4 t" {
		t.Fatalf("audit %q", got)
	}
	if got := p.scan(`SELECT count(*)::text FROM admin_audit_events e WHERE action LIKE 'admin.coin-review.%' AND (e::text LIKE '%'||$1::text||'%' OR e::text LIKE '%'||$2::text||'%')`, station, driver); got != "0" {
		t.Fatalf("%s audit records tie a person or a station to a visit", got)
	}
	// A visit that forgot its place still opens, without station and prices.
	p.exec(`UPDATE coin_visits SET station_id=NULL,capture_id=NULL WHERE id=$1`, visitID(2))
	forgotten := p.call(who, "GET", coinReviews+"/"+visitID(2), nil, 200)
	contract(t, "AdminCoinReview", forgotten)
	if got := forgotten; got["station"] != nil || len(got["prices"].([]any)) != 0 || got["reason"] != "rejected" {
		t.Fatalf("forgotten %v", got)
	}
}

// B-BR-BO-40: whoever compares a photo sees that the team already found fraud,
// without learning whose account it is.
func TestCoinReviews_BO40_EarlierFraudOfTheDriver(t *testing.T) {
	p, photos := newCoins(t)
	driver, other := p.collector(1, 20), p.collector(2, 0)
	for n := 1; n <= 3; n++ {
		p.waiting(photos, n, driver, 300, "new-member")
	}
	p.waiting(photos, 4, other, 300, "new-member")
	reviewer := p.employee("Moedas", "", "coins.review")
	facts := func(n int) string {
		detail := p.call(reviewer, "GET", coinReviews+"/"+visitID(n), nil, 200)
		contract(t, "AdminCoinReview", detail)
		who := detail["driver"].(map[string]any)
		return fmt.Sprint(who["account_id"], " ", who["approved_visits"], " ", who["rejected_visits"], " ", who["fraud_visits"])
	}
	decide := func(n int, body map[string]any) {
		p.call(reviewer, "POST", coinReviews+"/"+visitID(n)+"/decide", because(body), 200)
	}
	decide(1, map[string]any{"decision": "reject"})
	if got := facts(3); got != "<nil> 1 1 0" {
		t.Fatalf("before the fraud %q", got)
	}
	// Fraud also closes the other visits, but only one was decided as such.
	decide(2, map[string]any{"decision": "fraud", "suspension_days": 1})
	if got := facts(3); got != "<nil> 1 1 1" {
		t.Fatalf("after the fraud %q", got)
	}
	p.waiting(photos, 5, driver, 300, "sample")
	if got := facts(5); got != "<nil> 1 1 1" {
		t.Fatalf("a later visit %q", got)
	}
	if got := facts(4); got != "<nil> 0 0 0" {
		t.Fatalf("another driver %q", got)
	}
}

func TestCoinAccounts_COIN13_Suspension(t *testing.T) {
	p, photos := newCoins(t)
	driver := p.collector(1, 40)
	p.waiting(photos, 1, driver, 300, "new-member")
	who := p.employee("Gestão", "", "coins.manage")
	path := "/v1/admin/coins/accounts/" + driver
	got := p.call(who, "GET", path, nil, 200)
	contract(t, "AdminCoinAccount", got)
	if got["balance"] != 40.0 || got["pending_coins"] != 20.0 || got["suspension"] != nil || got["visits"].(map[string]any)["credited"] != 2.0 {
		t.Fatalf("account %v", got)
	}
	if raw := p.send(who, "GET", path, nil).Body.String(); strings.Contains(raw, station) || strings.Contains(raw, "login-alias") {
		t.Fatalf("the account shows a place or the login name: %s", raw)
	}
	p.exec(`INSERT INTO accounts(id,alias,status) VALUES ($1,'never-joined','active')`, requester(9))
	p.refused(who, "GET", "/v1/admin/coins/accounts/"+requester(9), nil, 404, "admin.not-found")
	p.refused(who, "POST", "/v1/admin/coins/accounts/"+requester(9)+"/suspension", because(map[string]any{"action": "lift"}), 404, "admin.not-found")
	for name, body := range map[string]map[string]any{
		"unknown action": {"action": "ban", "days": 1}, "no days": {"action": "suspend"}, "days to lift": {"action": "lift", "days": 1},
		"negative": {"action": "suspend", "days": -1}, "too long": {"action": "suspend", "days": 3651},
	} {
		if w := p.send(who, "POST", path+"/suspension", because(body)); w.Code != 400 {
			t.Errorf("%s answered %d", name, w.Code)
		}
	}
	changed := p.call(who, "POST", path+"/suspension", because(map[string]any{"action": "suspend", "days": 0}), 200)
	contract(t, "AdminCoinSuspensionChanged", changed)
	held := changed["suspension"].(map[string]any)
	if held["active"] != true || held["until"] != nil || held["reason"] != "team" {
		t.Fatalf("without an end %v", held)
	}
	held = p.call(who, "POST", path+"/suspension", because(map[string]any{"action": "suspend", "days": 7}), 200)["suspension"].(map[string]any)
	if held["until"] == nil {
		t.Fatalf("seven days %v", held)
	}
	// A lifted suspension keeps its interval: it still covers what was made
	// during it (B-BR-COIN-07).
	lifted := p.call(who, "POST", path+"/suspension", because(map[string]any{"action": "lift"}), 200)
	contract(t, "AdminCoinSuspensionChanged", lifted)
	if was := lifted["suspension"].(map[string]any); was["active"] != false || was["from"] != held["from"] || was["until"] == nil || was["until"] == held["until"] {
		t.Fatalf("lifted %v", lifted)
	}
	if got := p.scan(`SELECT string_agg(concat_ws(' ',COALESCE(before->'suspension'->>'active','none'),COALESCE(after->'suspension'->>'active','none')),', ' ORDER BY id) FROM admin_audit_events WHERE action='admin.coin-account.suspension'`); got != "none true, true true, true false" {
		t.Fatalf("audit %q", got)
	}
	if got := p.scan(`SELECT balance::text FROM coin_accounts WHERE account_id=$1`, driver); got != "40" || p.visit(1) != "PENDING 20 - WAITING" {
		t.Fatalf("the suspension changed the balance to %s or the visit to %q", got, p.visit(1))
	}
}

// Two people decide one visit at the same time: one decision counts and the
// other person is told (B-BR-COIN-13).
func TestCoinReviews_COIN13_ConcurrentReviewers(t *testing.T) {
	p, photos := newCoins(t)
	first, second := p.employee("Uma", "", "coins.review"), p.employee("Outra", "", "coins.review")
	for n := 1; n <= 8; n++ {
		p.waiting(photos, n, p.collector(n, 20), 300, "new-member")
		bodies := []map[string]any{because(map[string]any{"decision": "approve"}), because(map[string]any{"decision": []string{"approve", "reject"}[n%2]})}
		codes := make([]int, 2)
		var group sync.WaitGroup
		for i, who := range []person{first, second} {
			group.Go(func() { codes[i] = p.send(who, "POST", coinReviews+"/"+visitID(n)+"/decide", bodies[i]).Code })
		}
		group.Wait()
		slices.Sort(codes)
		// A rejection may follow an approval that committed first: the visit
		// is still pending then.
		both := slices.Equal(codes, []int{200, 200}) && n%2 == 1 && p.visit(n) == "CLOSED 0 rejected REJECTED"
		if !both && !slices.Equal(codes, []int{http.StatusOK, http.StatusConflict}) {
			t.Errorf("visit %d: %v, %s", n, codes, p.visit(n))
		}
	}
	if got := p.scan(`SELECT ((SELECT count(*) FROM admin_audit_events WHERE action='admin.coin-review.decide') -
		(SELECT count(*) FROM admin_idempotency WHERE action='admin.coin-review.decide' AND response_code=200))::text`); got != "0" {
		t.Errorf("audit and commands differ by %s", got)
	}
}

// Fraud while the release credits the same account: whichever commits first,
// no coin survives and the ledger agrees with the balance.
func TestCoinReviews_COIN13_FraudDuringRelease(t *testing.T) {
	p, photos := newCoins(t)
	for round := range 6 {
		driver := p.collector(round+1, 40)
		for i := range 5 {
			n := round*5 + i + 1
			p.waiting(photos, n, driver, 300, "sample")
			if i > 0 { // ready to be credited now
				p.exec(`UPDATE coin_visits SET review_state='APPROVED',decided_by='owner',decided_at=now(),release_at=received_at+interval '1 second' WHERE id=$1`, visitID(n))
			}
		}
		var group sync.WaitGroup
		var code int
		group.Go(func() {
			code = p.send(p.owner, "POST", coinReviews+"/"+visitID(round*5+1)+"/decide", because(map[string]any{"decision": "fraud", "suspension_days": 0})).Code
		})
		group.Go(func() {
			for range 3 {
				if _, err := p.suite.Coins.Release(t.Context(), 100); err != nil {
					t.Error(err)
				}
			}
		})
		group.Wait()
		if _, err := p.suite.Coins.Release(t.Context(), 100); err != nil || code != 200 {
			t.Fatalf("fraud %d, release %v", code, err)
		}
		if got := p.scan(`SELECT concat_ws(' ',balance,(SELECT sum(coins) FROM coin_ledger l WHERE l.account_id=m.account_id),
			(SELECT count(*) FROM coin_visits v WHERE v.account_id=m.account_id AND v.state='PENDING')) FROM coin_accounts m WHERE account_id=$1`, driver); got != "0 0 0" {
			t.Fatalf("round %d: %q", round, got)
		}
	}
}

// contract checks an answer against its closed shape in the OpenAPI document.
func contract(t *testing.T, schema string, body any) {
	t.Helper()
	doc, err := openapi3.NewLoader().LoadFromFile("../../../../contracts/openapi/v1.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if err := doc.Components.Schemas[schema].Value.VisitJSON(body); err != nil {
		t.Errorf("%s: %v", schema, err)
	}
}
