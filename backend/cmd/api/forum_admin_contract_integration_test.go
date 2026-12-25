//go:build integration

package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"slices"
	"strings"
	"testing"
	"time"
)

// Every forum operation of the panel is called in the real process, under the
// runtime role, and its answer must match the contract. Each schema of those
// answers refuses unknown fields, so a field that the server adds or renames
// fails here before the panel depends on it.
func TestForumAdminOperationsAnswerAsDocumented(t *testing.T) {
	const (
		ownerKey = "synthetic-owner-key-for-forum-contract"
		origin   = "https://admin.test.invalid"
		source   = "00000000-0000-0000-0000-000000000001" // seeded editorial source
		absent   = "00000000-0000-4000-8000-0000000000ff"
	)
	ctx := context.Background()
	ownerDSN, owner := migratedDatabase(t, "api_forum_admin")
	login := newRuntimeLogin(t, owner)
	applyRuntimeScript(t, owner, login)
	digest := sha256.Sum256([]byte(ownerKey))
	h, _ := startAPIProcess(t, login.dsn(t, ownerDSN), "ANPFUEL_FORUM_ENABLED=true",
		"ANPFUEL_ADMIN_KEY_SHA256="+hex.EncodeToString(digest[:]), "ANPFUEL_ADMIN_ALLOWED_CIDRS=127.0.0.1/32", "ANPFUEL_ADMIN_ORIGIN="+origin)
	contract := contractDocument(t)

	var cookie, csrf string
	succeeded := map[string]bool{}
	panel := func(method, route, path string, payload map[string]any, want int) map[string]any {
		t.Helper()
		item := contract.Paths.Value(route)
		if item == nil || item.GetOperation(method) == nil {
			t.Fatalf("%s %s is not in the contract", method, route)
		}
		operation := item.GetOperation(method)
		var raw []byte
		if payload != nil {
			raw, _ = json.Marshal(payload)
			if want < 300 {
				var sent any
				_ = json.Unmarshal(raw, &sent)
				if err := operation.RequestBody.Value.Content.Get("application/json").Schema.Value.VisitJSON(sent); err != nil {
					t.Fatalf("%s %s: the accepted request departs from its schema: %v", method, route, err)
				}
			}
		}
		req := h.req(method, path, raw)
		req.Header.Set("Origin", origin)
		req.Header.Set("Idempotency-Key", operationID(t))
		if cookie != "" {
			req.Header.Set("Cookie", "__Host-abv_admin="+cookie)
			req.Header.Set("X-Admin-CSRF", csrf)
		}
		response, err := h.client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		answer, err := io.ReadAll(response.Body)
		if err != nil || response.StatusCode != want {
			t.Fatalf("%s %s = %d, want %d: %.400s (%v)", method, path, response.StatusCode, want, answer, err)
		}
		if err := documentedAnswer(operation, response, answer); err != nil {
			t.Fatalf("%s %s: %v: %.400s", method, route, err, answer)
		}
		if set := response.Cookies(); len(set) > 0 && set[0].Value != "" {
			cookie = set[0].Value
		}
		if response.StatusCode < 300 && strings.HasPrefix(route, "/v1/admin/forum/") {
			succeeded[method+" "+route] = true
		}
		var out map[string]any
		_ = json.Unmarshal(answer, &out)
		return out
	}

	const (
		sources   = "/v1/admin/forum/sources"
		posts     = "/v1/admin/forum/posts"
		one       = posts + "/{id}"
		schedules = "/v1/admin/forum/schedules"
		comments  = "/v1/admin/forum/comments"
	)
	panel("GET", posts, posts, nil, 401)
	csrf = panel("POST", "/v1/admin/session", "/v1/admin/session", map[string]any{"key": ownerKey}, 200)["csrf_token"].(string)

	why := "revisão editorial sintética"
	panel("GET", sources, sources, nil, 200)
	panel("GET", posts, posts, nil, 200) // empty list
	panel("GET", schedules, schedules, nil, 200)
	panel("GET", comments, comments, nil, 200)

	draft := map[string]any{
		"kind": "EDITORIAL", "category": "FUELS", "title": "Publicação sintética do contrato", "excerpt": "Resumo sintético",
		"body_text": "Corpo sintético.", "source_id": source, "canonical_url": "", "fuel_product": "ETHANOL", "region_uf": "MT",
		"region_municipality_ibge": 5107925, "station_id": nil, "landing_route": "/guias/etanol-ou-gasolina/", "reason": why,
	}
	first := panel("POST", posts, posts, draft, 201)["ID"].(string)
	minimal := map[string]any{"kind": "EDITORIAL", "category": "ELECTRIC", "title": "Segundo rascunho", "source_id": source, "reason": why}
	second := panel("POST", posts, posts, minimal, 201)["ID"].(string)
	panel("POST", posts, posts, map[string]any{"kind": "EDITORIAL", "category": "FUELS", "title": "Sem fonte", "reason": why}, 400)

	page := panel("GET", posts, posts+"?publication_state=DRAFT&category=FUELS&kind=EDITORIAL&limit=1", nil, 200)
	next, _ := page["next_cursor"].(string)
	if next == "" {
		t.Fatalf("a full page has no cursor: %v", page)
	}
	panel("GET", posts, posts+"?limit=1&cursor="+next, nil, 200)
	panel("GET", posts, posts+"?cursor=not-a-cursor", nil, 400)
	panel("GET", one, posts+"/"+first, nil, 200)
	panel("GET", one, posts+"/"+absent, nil, 404)

	edit := map[string]any{"title": "Publicação sintética revista", "excerpt": "Resumo", "body_text": "Corpo revisto.", "category": "FUELS",
		"expected_revision": 1, "comments_enabled": true, "correction": nil, "fuel_product": nil, "region_uf": nil,
		"region_municipality_ibge": nil, "station_id": nil, "landing_route": nil, "reason": why}
	revision := panel("POST", one+"/edit", posts+"/"+first+"/edit", edit, 200)["Revision"].(float64)
	panel("POST", one+"/edit", posts+"/"+first+"/edit", edit, 409)

	at := time.Now().Add(48 * time.Hour).UTC().Format(time.RFC3339)
	schedule := map[string]any{"expected_revision": revision, "publish_at": at, "format": "ARTICLE", "reason": why}
	panel("POST", one+"/schedule", posts+"/"+first+"/schedule", schedule, 200)
	panel("GET", schedules, schedules, nil, 200)
	panel("POST", one+"/unschedule", posts+"/"+first+"/unschedule", map[string]any{"reason": why}, 200)
	panel("POST", one+"/unschedule", posts+"/"+first+"/unschedule", map[string]any{"reason": why}, 409)

	decide := map[string]any{"expected_revision": revision, "reason": why}
	published := panel("POST", one+"/publish", posts+"/"+first+"/publish", decide, 200)
	decide["expected_revision"] = published["Revision"]
	hidden := panel("POST", one+"/hide", posts+"/"+first+"/hide", decide, 200)
	decide["expected_revision"] = hidden["Revision"]
	panel("POST", one+"/unhide", posts+"/"+first+"/unhide", decide, 200)
	panel("POST", one+"/reject", posts+"/"+second+"/reject", map[string]any{"expected_revision": 1, "reason": why}, 200)
	panel("POST", one+"/reject", posts+"/"+absent+"/reject", map[string]any{"expected_revision": 1, "reason": why}, 404)

	const author = "a2000000-0000-4000-8000-000000000001"
	if _, err := owner.Exec(ctx, "INSERT INTO accounts(id,alias,status) VALUES($1,'synthetic-author','active')", author); err != nil {
		t.Fatal(err)
	}
	waiting := []string{"a3000000-0000-4000-8000-000000000001", "a3000000-0000-4000-8000-000000000002"}
	for i, id := range waiting {
		if _, err := owner.Exec(ctx, `INSERT INTO forum_comments(id, post_id, author_account_id, public_alias, depth, sequence, body_text,
			revision, publication_state, visibility, created_at, updated_at, create_operation_id, body_sha256)
			VALUES ($1, $2, $3, 'Motorista', 0, $4, 'Comentário sintético', 1, 'PENDING_REVIEW', 'VISIBLE', now(), now(), $1, 'sha')`,
			id, first, author, i+1); err != nil {
			t.Fatal(err)
		}
	}
	queue := panel("GET", comments, comments+"?limit=1", nil, 200)
	if after, _ := queue["next_cursor"].(string); after == "" {
		t.Fatalf("a full queue page has no cursor: %v", queue)
	} else {
		panel("GET", comments, comments+"?limit=1&cursor="+after, nil, 200)
	}
	panel("GET", comments, comments+"?limit=51", nil, 400)
	const comment = comments + "/{id}"
	review := map[string]any{"expected_revision": 1, "reason": why}
	panel("POST", comment+"/publish", comments+"/"+waiting[0]+"/publish", review, 200)
	panel("POST", comment+"/reject", comments+"/"+waiting[1]+"/reject", review, 200)
	panel("POST", comment+"/reject", comments+"/"+absent+"/reject", review, 404)

	var documented, missing []string
	for path, item := range contract.Paths.Map() {
		if !strings.HasPrefix(path, "/v1/admin/forum/") {
			continue
		}
		for method := range item.Operations() {
			documented = append(documented, method+" "+path)
			if !succeeded[method+" "+path] {
				missing = append(missing, method+" "+path)
			}
		}
	}
	slices.Sort(missing)
	if len(missing) > 0 || len(documented) != 15 {
		t.Errorf("%d documented forum operations, never accepted here: %v", len(documented), missing)
	}
}
