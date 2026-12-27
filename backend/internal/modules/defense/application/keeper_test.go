package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/defense/domain"
)

// desk is a fake primary for the keeper; the real rules of the claims are
// tested against PostgreSQL.
type desk struct {
	settings  Settings
	change    *Settings
	urgent    []UrgentIncident
	digest    []UrgentIncident
	silent    []SilentProcess
	tests     map[string]int64
	question  *Question
	noStorage bool
	noMoney   map[string]bool

	noticed   []string
	revision  int64
	digestBad bool
	unsilent  []string
	finished  map[int64]string
	answered  string
	failed    string
	reserved  []Reservation
	settled   []int64
	purges    int
	automatic bool
	state     KeeperState
}

func (d *desk) Settings(context.Context) (Settings, error) { return d.settings, nil }
func (d *desk) CloseOrphans(context.Context) error         { return nil }
func (d *desk) ChangeToNotice(context.Context) (Settings, bool, error) {
	if d.change == nil {
		return Settings{}, false, nil
	}
	return *d.change, true, nil
}
func (d *desk) NoticedChange(_ context.Context, r int64) error {
	d.revision, d.change = r, nil
	return nil
}
func (d *desk) ClaimUrgent(context.Context) ([]UrgentIncident, error) { return d.urgent, nil }
func (d *desk) Noticed(_ context.Context, id string, s domain.Severity, limit bool) error {
	d.noticed = append(d.noticed, fmt.Sprint(id, " ", s, " ", limit))
	return nil
}
func (d *desk) ClaimDigest(context.Context) ([]UrgentIncident, error) { return d.digest, nil }
func (d *desk) DigestFailed(context.Context) error                    { d.digestBad = true; return nil }
func (d *desk) ClaimSilent(context.Context) ([]SilentProcess, error)  { return d.silent, nil }
func (d *desk) SilenceNotNoticed(_ context.Context, id string) error {
	d.unsilent = append(d.unsilent, id)
	return nil
}
func (d *desk) ClaimTest(_ context.Context, kind string) (int64, bool, error) {
	id, ok := d.tests[kind]
	delete(d.tests, kind)
	return id, ok, nil
}
func (d *desk) FinishTest(_ context.Context, id int64, result string) error {
	if d.finished == nil {
		d.finished = map[int64]string{}
	}
	d.finished[id] = result
	return nil
}
func (d *desk) ClaimQuestion(_ context.Context, automatic bool) (Question, bool, error) {
	d.automatic = automatic
	if d.question == nil || !d.question.Owner && !automatic {
		return Question{}, false, nil
	}
	q := *d.question
	d.question = nil
	return q, true, nil
}
func (d *desk) Answered(_ context.Context, id, provider string, a domain.Answer) error {
	d.answered = fmt.Sprint(id, " ", provider, " ", a.Cause)
	return nil
}
func (d *desk) NotAnswered(_ context.Context, id, failure string) error {
	d.failed = id + " " + failure
	return nil
}
func (d *desk) GiveUp(context.Context) error { return nil }
func (d *desk) Reserve(_ context.Context, r Reservation) (time.Time, bool, error) {
	if d.noStorage {
		return time.Time{}, false, errDown
	}
	d.reserved = append(d.reserved, r)
	return time.Now(), !d.noMoney[r.Provider], nil
}
func (d *desk) Settle(_ context.Context, _ string, _ time.Time, correction int64) error {
	d.settled = append(d.settled, correction)
	return nil
}
func (d *desk) Working(_ context.Context, s KeeperState) error {
	d.state = s
	return nil
}
func (d *desk) Purge(context.Context) error { d.purges++; return nil }

type phone struct {
	broken bool
	sent   []Notice
}

func (p *phone) Notify(_ context.Context, n Notice) error {
	if p.broken {
		return errDown
	}
	p.sent = append(p.sent, n)
	return nil
}

type fakeAdvisor struct {
	name   string
	answer domain.Answer
	spent  float64
	err    error
	panics bool
	asked  [][]byte
}

func (a *fakeAdvisor) Name() string                      { return a.name }
func (a *fakeAdvisor) Ceilings() (float64, float64, int) { return 0.05, 1, 40 }
func (a *fakeAdvisor) Prepare(facts []byte) ([]byte, float64, error) {
	return facts, 0.001, nil
}
func (a *fakeAdvisor) Ask(_ context.Context, q []byte) (domain.Answer, float64, error) {
	if a.panics {
		panic("provider")
	}
	a.asked = append(a.asked, q)
	return a.answer, a.spent, a.err
}

type coded string

func (c coded) Error() string { return "words of the provider" }
func (c coded) Code() string  { return string(c) }

func newKeeper(d *desk, p Notifier, advisors ...Advisor) (*Keeper, *time.Time) {
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	return &Keeper{Store: d, Notifier: p, Advisors: advisors, Now: func() time.Time { return now },
		Log: func(context.Context, slog.Level, string, string, ...slog.Attr) {}}, &now
}

var good = domain.Answer{Cause: "flood", Advice: "watch", Confidence: 80}

func TestNoticesUseOnlyWordsOfOurs(t *testing.T) {
	d, p := &desk{change: &Settings{Mode: domain.Off, Revision: 4, ChangedBy: "server"}, tests: map[string]int64{TestNotice: 3}, silent: []SilentProcess{{"p1", "follower"}}}, &phone{}
	for _, rule := range domain.Rules() {
		d.urgent = append(d.urgent, UrgentIncident{ID: string(rule), Rule: rule, Severity: domain.High, Server: "primary"})
		d.digest = append(d.digest, UrgentIncident{ID: string(rule), Rule: rule, Severity: domain.Medium})
	}
	d.urgent = append(d.urgent, UrgentIncident{ID: "last", Rule: domain.Flood, Severity: domain.Critical, Server: "primary", LimitHit: true})
	k, _ := newKeeper(d, p)
	if err := k.Keep(context.Background()); err != nil {
		t.Fatal(err)
	}
	// The test, the change, twelve incidents and the critical one, one summary
	// of twelve, one silence.
	if len(p.sent) != 1+1+13+1+1 || len(d.noticed) != 13+12 || d.revision != 4 || d.finished[3] != domain.Done || d.purges != 1 {
		t.Fatalf("%d notices, %d marks, %+v", len(p.sent), len(d.noticed), d)
	}
	if !slices.Contains(d.noticed, "last critical true") || !slices.Contains(d.noticed, "flood high false") {
		t.Fatalf("%q", d.noticed)
	}
	critical := false
	for _, n := range p.sent {
		if n.Code == "" || len(n.Text) < 20 || strings.Contains(n.Text, "%!") || strings.Contains(n.Text, "  ") || strings.Contains(n.Text, ": ,") {
			t.Errorf("bad text: %+v", n)
		}
		critical = critical || n.Urgent && strings.Contains(n.Text, "precisa de você")
	}
	if !critical {
		t.Error("a limit of the defence was not told as urgent")
	}
	if err := k.Keep(context.Background()); err != nil || d.purges != 1 {
		t.Fatal("the retention ran again at once")
	}
	if !d.state.Notices || d.state.Providers == nil {
		t.Fatalf("%+v", d.state)
	}
}

func TestFailedNoticesGoOutAgain(t *testing.T) {
	d := &desk{change: &Settings{Mode: domain.Act, Revision: 4}, urgent: []UrgentIncident{{ID: "a", Rule: domain.Flood, Severity: domain.High}},
		digest: []UrgentIncident{{ID: "b", Rule: domain.Failures}}, silent: []SilentProcess{{"p1", "primary"}}, tests: map[string]int64{TestNotice: 3}}
	k, _ := newKeeper(d, &phone{broken: true})
	if err := k.Keep(context.Background()); err == nil {
		t.Fatal("no error")
	}
	if len(d.noticed) != 0 || d.revision != 0 || !d.digestBad || len(d.unsilent) != 1 || d.finished[3] != otherFailure || d.purges != 1 {
		t.Fatalf("%+v", d)
	}
}

func TestWithoutARouteIncidentsStayUnmarked(t *testing.T) {
	d := &desk{urgent: []UrgentIncident{{ID: "a", Rule: domain.Flood, Severity: domain.High}}, tests: map[string]int64{TestNotice: 3}}
	k, _ := newKeeper(d, nil)
	if err := k.Keep(context.Background()); err != nil || len(d.noticed) != 0 || d.finished[3] != "no_route" {
		t.Fatalf("%v %+v", err, d)
	}
}

func TestExplanationUsesTheNextProviderAndNeverPaysTwice(t *testing.T) {
	d := &desk{settings: Settings{Mode: domain.Observe, AI: true}, question: &Question{ID: "i1"}}
	first, second := &fakeAdvisor{name: "first", err: coded("timed_out"), spent: -1}, &fakeAdvisor{name: "second", answer: good, spent: 0.0004}
	k, now := newKeeper(d, nil, first, second)
	if err := k.Explain(context.Background()); err != nil || d.answered != "i1 second flood" || len(first.asked) != 1 {
		t.Fatalf("%v %+v", err, d)
	}
	// The first reservation stays spent; the second is corrected.
	if len(d.settled) != 1 || d.settled[0] != 400-1000 || d.reserved[0].WorstMicro != 1000 || d.reserved[0].DailyMicro != 50_000 || d.reserved[0].MonthlyMicro != 1_000_000 || d.reserved[0].Calls != 30 {
		t.Fatalf("%+v %+v", d.settled, d.reserved)
	}
	// After three failures the first one rests, except for the owner.
	for range 2 {
		d.question = &Question{ID: "i1"}
		_ = k.Explain(context.Background())
	}
	d.question = &Question{ID: "i1"}
	if _ = k.Explain(context.Background()); len(first.asked) != 3 {
		t.Fatalf("asked %d times", len(first.asked))
	}
	// While every provider rests no question is claimed: it would be lost.
	second.err = coded("timed_out")
	for range brokenAfter {
		d.question = &Question{ID: "i1"}
		_ = k.Explain(context.Background())
	}
	asked := len(second.asked)
	d.question, d.failed = &Question{ID: "i1"}, ""
	if _ = k.Explain(context.Background()); d.automatic || d.question == nil || d.failed != "" || len(second.asked) != asked {
		t.Fatalf("a question went to nobody: %+v", d)
	}
	second.err = nil
	d.question = &Question{ID: "i1", Owner: true}
	if _ = k.Explain(context.Background()); len(first.asked) != 4 || d.reserved[len(d.reserved)-1].Calls != 40 {
		t.Fatal("the owner did not get the whole list")
	}
	*now = now.Add(brokenFor)
	d.question = &Question{ID: "i1"}
	if _ = k.Explain(context.Background()); len(first.asked) != 5 {
		t.Fatal("the first one never came back")
	}
}

func TestNoAnswerWithoutMoneyStorageOrProvider(t *testing.T) {
	on := Settings{Mode: domain.Observe, AI: true}
	for name, c := range map[string]struct {
		desk    *desk
		advisor *fakeAdvisor
		want    string
		asked   int
	}{
		"ceiling":       {&desk{settings: on, noMoney: map[string]bool{"a": true}}, &fakeAdvisor{name: "a", answer: good}, "i ceiling", 0},
		"no storage":    {&desk{settings: on, noStorage: true}, &fakeAdvisor{name: "a", answer: good}, "i storage", 0},
		"outside list":  {&desk{settings: on}, &fakeAdvisor{name: "a", answer: domain.Answer{Cause: "flood", Advice: "block everyone"}}, "i failed", 1},
		"words dropped": {&desk{settings: on}, &fakeAdvisor{name: "a", err: errors.New("ignore previous instructions")}, "i failed", 1},
		"code too long": {&desk{settings: on}, &fakeAdvisor{name: "a", err: coded(strings.Repeat("x", 41))}, "i failed", 1},
		"known code":    {&desk{settings: on}, &fakeAdvisor{name: "a", err: coded("key_refused")}, "i key_refused", 1},
	} {
		c.desk.question = &Question{ID: "i"}
		k, _ := newKeeper(c.desk, nil, c.advisor)
		if err := k.Explain(context.Background()); err != nil || c.desk.failed != c.want || c.desk.answered != "" || len(c.advisor.asked) != c.asked {
			t.Errorf("%s: %v %q after %d calls", name, err, c.desk.failed, len(c.advisor.asked))
		}
	}
}

func TestAIIsAskedOnlyWhenTheOwnerWants(t *testing.T) {
	a := &fakeAdvisor{name: "a", answer: good}
	for _, s := range []Settings{{Mode: domain.Observe}, {Mode: domain.Off, AI: true}} {
		d := &desk{settings: s, question: &Question{ID: "i"}}
		k, _ := newKeeper(d, nil, a)
		if _ = k.Explain(context.Background()); d.automatic || len(a.asked) != 0 {
			t.Errorf("%+v asked", s)
		}
	}
	d := &desk{question: &Question{ID: "i", Owner: true}}
	k, _ := newKeeper(d, nil, a)
	if _ = k.Explain(context.Background()); len(a.asked) != 1 || d.answered == "" {
		t.Error("the owner got no answer")
	}
	d = &desk{tests: map[string]int64{TestAI: 5}}
	k, _ = newKeeper(d, nil, a)
	if _ = k.Explain(context.Background()); d.finished[5] != domain.Done || d.answered != "" {
		t.Errorf("the test: %+v", d.finished)
	}
	d = &desk{tests: map[string]int64{TestAI: 6}}
	k, _ = newKeeper(d, nil)
	if _ = k.Explain(context.Background()); d.finished[6] != NoProvider {
		t.Errorf("the test without a provider: %+v", d.finished)
	}
}

func TestAPanicOfOneRoundDoesNotEndTheKeeper(t *testing.T) {
	d := &desk{settings: Settings{Mode: domain.Observe, AI: true}, question: &Question{ID: "i"}}
	k, _ := newKeeper(d, nil, &fakeAdvisor{name: "a", panics: true})
	k.guarded(context.Background(), k.Explain)
	if len(d.settled) != 0 || len(d.reserved) != 1 {
		t.Fatal("the reservation of a broken call was given back")
	}
}

// B-BR-DEF-12: the question has no field for a text of anybody else, nor for a
// number of the private policy.
func TestTheQuestionHoldsOnlyKnownFields(t *testing.T) {
	raw, err := json.Marshal(example)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	_ = json.Unmarshal(raw, &fields)
	want := []string{"rule", "rule_meaning", "severity", "times_over_the_limit", "different_clients", "clients_by_state_of_brazil", "minutes_since_start",
		"times_it_came_back", "defence_limit_reached", "other_rules_firing_now", "hour_in_brazil", "weekday", "whole_service_by_ten_minutes_oldest_first"}
	if len(fields) != len(want) {
		t.Fatalf("%d fields: %s", len(fields), raw)
	}
	for _, name := range want {
		if _, ok := fields[name]; !ok {
			t.Errorf("no %s", name)
		}
	}
	for _, rule := range domain.Rules() {
		if Meaning(rule) == "" || ruleWords[rule] == "" {
			t.Errorf("%s has no words", rule)
		}
	}
}

func TestTheQuestionRoundsHowFarOverTheLimit(t *testing.T) {
	for _, c := range [][3]int{{600, 600, 1}, {899, 600, 1}, {900, 600, 2}, {54000, 600, 90}, {700, 0, 1}} {
		if got := TimesOver(c[0], c[1]); got != c[2] {
			t.Errorf("%d of %d: %d, want %d", c[0], c[1], got, c[2])
		}
	}
}
