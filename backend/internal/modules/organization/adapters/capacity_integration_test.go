//go:build integration

package adapters_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	communityhttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/community/adapters/http"
	communityread "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/community/adapters/read"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/protocol"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type capacityClient struct {
	x       trackingState
	d       syncFixtureState
	session string
	seq     int
}

type capacityFleet struct {
	x         trackingState
	tripSetup missionState
	manager   *devicePerson
	panel     matrixPerson
	clients   []*capacityClient
}

func newCapacityFleet(t *testing.T, previous *capacityFleet) *capacityFleet {
	t.Helper()
	var x trackingState
	if previous == nil {
		x = trackingFixture(t)
	} else {
		// Same database and runtime grants. Each fleet has independent membership,
		// authorization, equipment, trip, consent, policy and enrollment histories.
		base := previous.x.legalFixtureState
		d := devicesFixtureOn(t, legalFixtureFor(t, base.f, base.onboarding, base.actor, base.flags))
		matrixAssign(t, d, matrixPerson{member: d.person.member}, "ADMIN", "ORG", "ACTIVE")
		s := previous.x.syncFixtureState
		s.deviceFixtureState = d
		s.source = meterHistoricalSource(t, d, d.person)
		x = trackingFixtureOn(t, tripFixtureOn(t, selfIntakeFixtureOn(t, s)))
	}
	// A large fixture may take longer to provision than one access token.
	// Issue real sessions on the current clock and rotate them at the normal
	// endpoint boundary without touching token or identity tables.
	x.accounts.Clock = syncHTTPClock{}
	x.inForce(t)
	// Initialize the mission fixture once, before any companies grow in
	// parallel. Its setup grants are database-wide, not per vehicle.
	return &capacityFleet{x: x, tripSetup: missionFixtureOn(t, x.tripState)}
}

func (f *capacityFleet) grow(t *testing.T, n int) {
	t.Helper()
	for len(f.clients) < n {
		client := &capacityClient{x: f.x, d: f.x.syncFixtureState, session: onboardingID(t)}
		if len(f.clients) != 0 {
			f.renewSetup(t, time.Now().Add(time.Minute))
			client.d = f.x.driver(t)
			vehicle := f.tripSetup.otherVehicle(t, client.d.person.employee)
			op := f.tripSetup.startOn(t, client.d, vehicle, "1000")
			ack, err := f.x.tripState.process(t, client.d, op)
			if err != nil || ack.Result() != protocol.Accepted {
				t.Fatal("synthetic trip", err, ack.Result(), ack.Code())
			}
			client.x.trip = tripOf(op)
		}
		client.x.tripAt = client.x.declaredNow(t)
		client.x.startTracking(t, client.d, client.session, 0, "PRECISE", 2)
		f.clients = append(f.clients, client)
		if len(f.clients)%100 == 0 {
			t.Logf("prepared %d clients", len(f.clients))
		}
	}
}

func capacityRouter(t *testing.T, fleets []*capacityFleet, pool *pgxpool.Pool) (chi.Router, chi.Router) {
	t.Helper()
	x := fleets[0].x
	public := capacityPublic(t, x, pool)
	x.f.Runtime = pool
	router := trackRouter(t, x)
	for _, f := range fleets {
		f.panel = matrixNewPerson(t, f.x.deviceFixtureState, router)
		matrixAssign(t, f.x.deviceFixtureState, f.panel, "ADMIN", "ORG", "ACTIVE")
	}
	return router, public
}

func capacityPublic(t *testing.T, x trackingState, pool *pgxpool.Pool) chi.Router {
	t.Helper()
	role := pgx.Identifier{x.f.RuntimeRole}.Sanitize()
	if _, err := x.f.Admin.Exec(t.Context(), "GRANT SELECT,INSERT,UPDATE ON identity_rate_windows TO "+role+"; GRANT SELECT ON community_current_prices,directory_stations,feedback_rating_stats,community_observations,community_observation_decisions TO "+role); err != nil {
		t.Fatal(err)
	}
	public := chi.NewRouter()
	communityhttp.FeedHandler{Read: communityread.NewReader(pool).Feed}.RegisterRoutes(public)
	return public
}

func (c *capacityClient) point(t *testing.T) protocol.Operation {
	return c.pointAt(t, time.Now().UTC(), false)
}
func (c *capacityClient) pointAt(t *testing.T, at time.Time, crossing bool) protocol.Operation {
	c.seq++
	c.x.tripAt = at.UTC()
	if crossing {
		return c.x.batchOp(t, c.d, c.session, c.seq, []int{0, 3}, func(_, payload map[string]any) {
			payload["fixes"] = []any{[]any{0, 0, 0, 8, 2500, 0, 0}, []any{3000, 7000, 0, 8, 2500, 0, 0}}
		})
	}
	return c.x.batchOp(t, c.d, c.session, c.seq, []int{0}, nil)
}

func (c *capacityClient) request(t *testing.T, op protocol.Operation) *http.Request {
	if s := c.d.person.auth.Session; s.AccessExpires < time.Now().Add(time.Minute).Unix() {
		rotated, err := c.d.accounts.Refresh(t.Context(), s.FamilyID, s.RefreshToken)
		if err != nil {
			t.Fatal("renewing synthetic device session", err)
		}
		c.d.person.auth.Session = rotated
	}
	d := c.d.deviceFixtureState
	path := "/v1/orgs/" + d.scope.OrgID().String() + "/sync/operations"
	return deviceSignedRequest(t, d.registrar, d.person.signer, path, syncHTTPBody(d, op.CanonicalBytes()), time.Time{})
}

type capacityRetry struct{ status, seconds int }

func (e capacityRetry) Error() string {
	return fmt.Sprintf("intake status=%d retry=%ds", e.status, e.seconds)
}

func sendPoint(router http.Handler, req *http.Request, op protocol.Operation) error {
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	seconds, _ := strconv.Atoi(w.Header().Get("Retry-After"))
	if w.Code == http.StatusTooManyRequests || w.Code >= 500 {
		return capacityRetry{status: w.Code, seconds: seconds}
	}
	var body struct {
		Acknowledgements []json.RawMessage `json:"acknowledgements"`
		Error            struct{ Code string }
	}
	if json.Unmarshal(w.Body.Bytes(), &body) != nil || w.Code != 200 || len(body.Acknowledgements) != 1 {
		return fmt.Errorf("intake status=%d code=%s", w.Code, body.Error.Code)
	}
	ack, err := protocol.ParseAcknowledgement(body.Acknowledgements[0], op)
	if err == nil && ack.Result() == protocol.Retry {
		return capacityRetry{status: w.Code, seconds: seconds}
	}
	if err != nil || ack.Result() != protocol.Accepted {
		return fmt.Errorf("ack result=%s code=%s", ack.Result(), ack.Code())
	}
	return nil
}

func (f *capacityFleet) reconnectFence(t *testing.T, router chi.Router) {
	t.Helper()
	fx := f.x.deviceFixtureState
	owner := matrixNewPerson(t, fx, router)
	matrixAssign(t, fx, owner, "OWNER", "ORG", "ACTIVE")
	matrixCall(t, fx, router, owner, "/v1/orgs/"+f.x.scope.OrgID().String()+"/tracking/geofences/create", map[string]any{
		"schema_version": 1, "operation_id": onboardingID(t), "name": "Synthetic depot", "kind": "CIRCLE",
		"center_lat_e7": -99993000, "center_lon_e7": -500000000, "radius_m": 50,
		"on_enter": true, "on_exit": false, "dwell_seconds": 0, "enabled": true,
	}, 200, "", "", nil)
}

func (f *capacityFleet) verifyReconnect(t *testing.T, ids []string) {
	t.Helper()
	var segments, effects, receipts, alerts, distinct int
	if err := f.x.f.Admin.QueryRow(t.Context(), `WITH accepted AS (
 SELECT org_id,operation_id,session_id FROM org_tracking_segments WHERE org_id=$1 AND operation_id=ANY($2::uuid[])
 )
 SELECT (SELECT count(*) FROM accepted),
 (SELECT count(*) FROM org_sync_effects JOIN accepted USING(org_id,operation_id)),
 (SELECT count(*) FROM org_sync_acknowledgements JOIN accepted USING(org_id,operation_id)),
 count(*),count(DISTINCT session_id) FROM org_tracking_alerts JOIN accepted USING(org_id,session_id)
 WHERE kind='GEOFENCE' AND event_kind='ENTER'`, f.x.scope.OrgID().String(), ids).Scan(&segments, &effects, &receipts, &alerts, &distinct); err != nil {
		t.Fatal(err)
	}
	t.Logf("queue=%d segments=%d effects=%d receipts=%d entries=%d repeatedAlerts=%d", len(ids), segments, effects, receipts, alerts, alerts-distinct)
	if segments != len(ids) || effects != len(ids) || receipts != len(ids) || alerts != len(ids) || distinct != alerts {
		t.Fatal("recovery did not retain exactly one effect and entry for each queued batch")
	}
}

func (f *capacityFleet) readPanel(ctx context.Context, router http.Handler) ([]time.Duration, int) {
	path := deviceTestOrigin + "/v1/orgs/" + f.x.scope.OrgID().String() + "/tracking/live/list"
	req := httptest.NewRequestWithContext(ctx, http.MethodPost, path, strings.NewReader(`{"since_revision":0,"limit":100}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", deviceTestOrigin)
	req.AddCookie(f.panel.cookie)
	req.Header.Set("X-CSRF", f.panel.csrf)
	out := httptest.NewRecorder()
	router.ServeHTTP(out, req)
	var data struct {
		Items []struct {
			At *time.Time `json:"collected_at"`
		}
	}
	if out.Code != 200 || json.Unmarshal(out.Body.Bytes(), &data) != nil {
		return nil, out.Code
	}
	var ages []time.Duration
	for _, item := range data.Items {
		if item.At != nil {
			ages = append(ages, time.Since(*item.At))
		}
	}
	return ages, 200
}

func readPublic(ctx context.Context, router http.Handler) int {
	out := httptest.NewRecorder()
	router.ServeHTTP(out, httptest.NewRequestWithContext(ctx, "GET", "/v1/community/feed?state=SP&municipality_code=3550308&fuel_product=GASOLINE_REGULAR", nil))
	return out.Code
}

func TestCapacityControls(t *testing.T) {
	if os.Getenv("ANPFUEL_MEASURE_FLEETS") == "" {
		t.Skip("opt-in signed fleet load")
	}
	one := newCapacityFleet(t, nil)
	two := newCapacityFleet(t, one)
	fleets := []*capacityFleet{one, two}
	for _, f := range fleets {
		f.grow(t, 3)
	}
	router, public := capacityRouter(t, fleets, one.x.f.RuntimePool(t, 18))
	for _, f := range fleets {
		for _, c := range f.clients {
			op := c.point(t)
			retry, err := protocol.NewAcknowledgement(op, protocol.AcknowledgementSnapshot{Result: protocol.Retry, Code: "UNAVAILABLE"})
			if err != nil {
				t.Fatal(err)
			}
			refuse := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Retry-After", "27")
				_, _ = fmt.Fprintf(w, "{\"acknowledgements\":[%s]}", retry.CanonicalBytes())
			})
			if err := sendPoint(refuse, c.request(t, op), op); err != (capacityRetry{status: 200, seconds: 27}) {
				t.Fatal("transient acknowledgement must retain Retry-After", err)
			}
			if err := sendPoint(router, c.request(t, op), op); err != nil {
				t.Fatal(err)
			}
		}
		ages, status := f.readPanel(t.Context(), router)
		if status != 200 || len(ages) != len(f.clients) {
			t.Fatal(status, len(ages))
		}
	}
	one.reconnectFence(t, router)
	var ids []string
	for _, c := range one.clients {
		op := c.pointAt(t, time.Now(), true)
		for range 2 {
			if err := sendPoint(router, c.request(t, op), op); err != nil {
				t.Fatal(err)
			}
		}
		ids = append(ids, op.ID())
	}
	one.verifyReconnect(t, ids)
	if code := readPublic(t.Context(), public); code != 200 {
		t.Fatal("public", code)
	}
}
