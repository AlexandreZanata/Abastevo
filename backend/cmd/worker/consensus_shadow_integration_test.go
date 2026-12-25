//go:build integration

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	communityadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/community/adapters"
	communityapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/community/application"
	communitydomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/community/domain"
	moderationadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/moderation/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/telemetry"
)

const shadowStation = "d6c74c23-63db-4c24-a2e5-408cb23bad26"

// Two validated supporters of one price, one of them under review.
func seedShadowKey(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	ctx := context.Background()
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO directory_stations(id,display_name) VALUES($1,'Fixture')`, shadowStation)
	for i := 1; i <= 2; i++ {
		id := fmt.Sprintf("aaaaaaaa-0000-0000-0000-00000000000%d", i)
		exec(`INSERT INTO community_observations(id,contributor_ref,client_submission_id,station_id,fuel_product,unit,
			amount_milli_brl,condition_kind,qualifier_key,policy_version)
			VALUES($1,$2,$2,$3,'GASOLINE_REGULAR','L',5999,'STANDARD','STANDARD','community-v1')`, id, fmt.Sprintf("ref-%d", i), shadowStation)
		exec(`INSERT INTO community_observation_decisions(id,observation_id,sequence,to_state,policy_version)
			VALUES(gen_random_uuid(),$1,1,'VALIDATED','community-v1')`, id)
	}
	exec(`INSERT INTO moderation_cases(id,target_type,target_id,status,priority,reason,policy_version)
		VALUES('cccccccc-0000-0000-0000-000000000001','OBSERVATION','aaaaaaaa-0000-0000-0000-000000000001','IN_REVIEW','P2','fixture','moderation-v1')`)
}

// The shadow run sees the case and counts a dispute, while the published
// row stays the v2 price. It works through a read-only connection, so it
// cannot have written anything.
func TestConsensusShadowNeverWritesThePublishedPrice(t *testing.T) {
	pool := freshNativeWorkerDB(t)
	ctx := context.Background()
	seedShadowKey(t, pool)

	readOnly := pool.Config()
	readOnly.ConnConfig.RuntimeParams["default_transaction_read_only"] = "on"
	reader, err := pgxpool.NewWithConfig(ctx, readOnly)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	var out bytes.Buffer
	logger, err := telemetry.New(&out, "info", telemetry.RoleWorker)
	if err != nil {
		t.Fatal(err)
	}

	store := communityadapters.NewStore(pool)
	ports := communityapp.RecomputePorts{
		Clock: time.Now, Store: store, Anchors: store.EligibleAnchors, Confirmations: store.ConfirmationsForAnchors,
		Tiers: func(context.Context, []string) (map[string]string, error) { return nil, nil },
		Photo: func(context.Context, communitydomain.Observation) (communityapp.PhotoInfo, error) {
			return communityapp.PhotoInfo{}, nil
		},
		Moderation: func(context.Context, communitydomain.PriceKey) (bool, error) { return false, nil },
	}
	observe, flush := consensusShadow(true, moderationadapters.NewStore(reader), logger)
	var seen communityapp.ShadowInput
	var published []string
	row := func() string {
		t.Helper()
		var text string
		if err := pool.QueryRow(ctx, `SELECT row_to_json(p)::text || p.xmin::text FROM community_current_prices p`).Scan(&text); err != nil {
			t.Fatal(err)
		}
		return text
	}
	ports.Shadow = func(ctx context.Context, in communityapp.ShadowInput) {
		seen = in
		published = append(published, row())
		observe(ctx, in)
		published = append(published, row())
	}
	key := communitydomain.PriceKey{StationID: shadowStation, Product: "GASOLINE_REGULAR", Unit: "L", ConditionKind: "STANDARD", Qualifier: "STANDARD"}
	result, err := communityapp.RecomputeKey(ctx, ports, key)
	if err != nil {
		t.Fatal(err)
	}
	flush()
	if len(seen.Anchors) != 2 || result.Verdict != communitydomain.VerdictPrice {
		t.Fatalf("anchors = %d, result = %+v", len(seen.Anchors), result)
	}
	if len(published) != 2 || published[0] != published[1] || published[1] != row() {
		t.Fatalf("published row moved: %v", published)
	}
	for _, want := range []string{`"availability":"AVAILABLE"`, `"algorithm_version":"consensus-community-v2"`, `"amount_milli_brl":5999`} {
		if !strings.Contains(published[0], want) {
			t.Errorf("published row lacks %s: %s", want, published[0])
		}
	}
	var line map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(out.Bytes()), &line); err != nil {
		t.Fatalf("log = %q: %v", out.String(), err)
	}
	for field, want := range map[string]float64{"evaluated": 1, "would_change": 1, "would_dispute": 1, "would_lower_confidence": 0, "failed": 0} {
		if line[field] != want {
			t.Errorf("%s = %v, want %v", field, line[field], want)
		}
	}
	for _, private := range []string{shadowStation, "aaaaaaaa", "ref-1", "5999"} {
		if strings.Contains(out.String(), private) {
			t.Errorf("log carries %q: %s", private, out.String())
		}
	}
}

func TestConsensusShadowSwitchOffAddsNothing(t *testing.T) {
	observe, flush := consensusShadow(false, nil, nil)
	if observe != nil {
		t.Fatal("switch off must add no observer")
	}
	flush()
}
