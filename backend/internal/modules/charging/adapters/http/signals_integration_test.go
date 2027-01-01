//go:build integration

package http

import (
	"context"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/charging/adapters/prepared"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/charging/adapters/read"
)

// B-BR-EV-14: a price, an experience and an access report are different
// evidence. Each one stays a dated report of its own, and neither votes, nor
// complaints, nor the same price said again make one of them the price of the
// place or give it a score.
func TestChargingReportsStaySeparateDatedClaims(t *testing.T) {
	e := newNoteEnv(t)
	Handler{Read: read.NewReader(e.pool)}.RegisterRoutes(e.router)
	id := func(n int) string { return fmt.Sprintf("cccccccc-1111-4111-8111-%012d", n) }
	today := time.Now().UTC()
	day := func(ago int) string { return today.AddDate(0, 0, -ago).Format(time.DateOnly) }
	send := func(account, id, day string, more map[string]any) {
		t.Helper()
		body := noteBody(id, "", 0)
		delete(body, "price_milli_brl_per_kwh")
		body["observed_day"] = day
		maps.Copy(body, more)
		e.send(201, account, "POST", "/v1/charging/observations", body)
	}
	// Newest first: a price, another price of another account, three reports
	// of what people found there, and the first price said again on three days.
	said := []any{1890, 2500, "DID_NOT_WORK", "WORKED", "ACCESS_RESTRICTED", 1890, 1890, 1890}
	for i, what := range said {
		account, more := noteOwner, map[string]any{"price_milli_brl_per_kwh": what}
		if name, experience := what.(string); experience {
			more = map[string]any{"condition": "UNKNOWN", "operational": map[string]any{"event": name, "target_scope": "SITE", "observed_at": today.Add(-time.Hour).Format(time.RFC3339)}}
		}
		if i == 1 {
			account = noteOther
		}
		send(account, id(i+1), day(i+1), more)
	}
	last := len(said)

	// reports is the public list without the votes, which are read apart.
	reports := func() (list []map[string]any, votes [][2]any) {
		t.Helper()
		answer := e.send(200, "", "GET", "/v1/charging/observations/history?place_id="+notePlace+"&limit=100", nil)
		if len(answer) != 1 {
			t.Fatal("the list says something about its reports as a whole", answer)
		}
		for _, item := range answer["items"].([]any) {
			row := item.(map[string]any)
			votes = append(votes, [2]any{row["helpful"], row["not_helpful"]})
			delete(row, "helpful")
			delete(row, "not_helpful")
			list = append(list, row)
		}
		return list, votes
	}
	place := func() map[string]any {
		t.Helper()
		got := e.send(200, "", "GET", "/v1/charging/places/"+notePlace, nil)
		delete(got, "generated_at")
		return got
	}
	before, votes := reports()
	if len(before) != last {
		t.Fatal("reports of the place", before)
	}
	for i, row := range before {
		keys := []string{"condition", "connector_code", "id", "note", "observed_day"}
		if name, experience := said[i].(string); experience {
			keys = append(keys, "operational")
			if got := row["operational"].(map[string]any)["event"]; got != name {
				t.Errorf("report %d says %v, want %s", i+1, got, name)
			}
		} else {
			keys = append(keys, "price_milli_brl_per_kwh")
			if row["price_milli_brl_per_kwh"] != float64(said[i].(int)) {
				t.Errorf("report %d has the price of another one: %v", i+1, row)
			}
		}
		if got := slices.Sorted(maps.Keys(row)); !slices.Equal(got, keys) || row["id"] != id(i+1) || row["observed_day"] != day(i+1) {
			t.Errorf("report %d: %v", i+1, row)
		}
		if votes[i] != [2]any{float64(0), float64(0)} {
			t.Errorf("report %d has votes that nobody gave: %v", i+1, votes[i])
		}
	}
	quiet := place()
	if got := slices.Sorted(maps.Keys(quiet)); !slices.Equal(got, []string{"country", "entity_key", "external_id", "groups", "id", "latitude", "longitude", "name", "public_access", "reported_points"}) || quiet["reported_points"] != float64(0) {
		t.Fatal("the place took something from its reports", quiet)
	}

	// Everybody votes for the last report and against the first one, and the
	// first one is also reported.
	for n := range 5 {
		voter := fmt.Sprintf("aaaaaaaa-1111-4111-8111-%012d", 100+n)
		if _, err := e.pool.Exec(context.Background(), `INSERT INTO accounts(id,alias,status) VALUES($1,$2,'active')`, voter, fmt.Sprintf("voter-%d", n)); err != nil {
			t.Fatal(err)
		}
		for target, choice := range map[string]string{id(last): "HELPFUL", id(1): "NOT_HELPFUL"} {
			if err := prepared.Vote(context.Background(), e.pool, voter, target, choice, target); err != nil {
				t.Fatal(err)
			}
		}
	}
	e.send(201, noteOther, "POST", "/v1/charging/observations/"+id(1)+"/report", map[string]any{"reason": "INACCURATE", "detail": "synthetic"})
	after, votes := reports()
	if !reflect.DeepEqual(after, before) {
		t.Errorf("votes changed the reports\n%v\n%v", after, before)
	}
	if votes[0] != [2]any{float64(0), float64(5)} || votes[last-1] != [2]any{float64(5), float64(0)} {
		t.Error("the votes of each report", votes)
	}
	if got := place(); !reflect.DeepEqual(got, quiet) {
		t.Errorf("votes changed the place\n%v\n%v", got, quiet)
	}
}
