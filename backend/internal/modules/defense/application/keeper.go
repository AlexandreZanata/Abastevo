package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/defense/domain"
)

const (
	// KeepEvery is the pause between two rounds of notices.
	KeepEvery = 30 * time.Second
	// AskEvery is the pause between two looks for a question.
	AskEvery = 20 * time.Second
	// purgeEvery spaces the retention.
	purgeEvery = time.Hour
	// brokenFor leaves a provider alone after repeated failures.
	brokenFor   = 15 * time.Minute
	brokenAfter = 3
	// ownersShare of the calls of a day only the owner may use.
	ownersShare = 4 // one in four
)

// Notice is one message for the phone of the owner. Its words are ours
// (B-BR-DEF-11).
type Notice struct {
	Code   string
	Text   string
	Urgent bool
}

// Notifier sends one notice through the alert route that exists.
type Notifier interface {
	Notify(ctx context.Context, notice Notice) error
}

// UrgentIncident is an incident to tell at once.
type UrgentIncident struct {
	ID       string
	Rule     domain.Rule
	Severity domain.Severity
	Server   string
	LimitHit bool
}

// SilentProcess stopped reporting.
type SilentProcess struct{ ID, Server string }

// Question is an incident that waits for an explanation.
type Question struct {
	ID    string
	Owner bool
	Facts Case
}

// Case is everything that a provider receives (B-BR-DEF-12). It has numbers,
// times and entries of closed lists, and no field for a text.
type Case struct {
	Rule         string         `json:"rule"`
	Meaning      string         `json:"rule_meaning"`
	Severity     string         `json:"severity"`
	TimesOver    int            `json:"times_over_the_limit"`
	Clients      int            `json:"different_clients"`
	States       map[string]int `json:"clients_by_state_of_brazil"`
	OpenMinutes  int            `json:"minutes_since_start"`
	Reopened     int            `json:"times_it_came_back"`
	LimitReached bool           `json:"defence_limit_reached"`
	OtherRules   []string       `json:"other_rules_firing_now"`
	LocalHour    int            `json:"hour_in_brazil"`
	Weekday      string         `json:"weekday"`
	LastHour     []TenMinutes   `json:"whole_service_by_ten_minutes_oldest_first"`
}

// TimesOver says how far a count went over the limit of its rule. The limit is
// private, and the count next to this number would give it away.
func TimesOver(highest, limit int) int {
	if limit < 1 {
		return 1
	}
	return max(1, (highest+limit/2)/limit)
}

// TenMinutes sums the traffic of one server.
type TenMinutes struct {
	Requests int `json:"requests"`
	Reads    int `json:"reads_not_cached"`
	Slowed   int `json:"slowed_by_defence"`
	Refused  int `json:"refused_proofs_writes_or_unknown_addresses"`
	Busy     int `json:"refused_for_lack_of_room"`
	Failed   int `json:"server_errors"`
}

// meanings explains a rule to a model.
var meanings = map[domain.Rule]string{
	domain.Flood:          "one client sends far more public reads than a crowd would",
	domain.Harvest:        "one client reads very many different public records",
	domain.Guessing:       "one client keeps failing to prove an identity",
	domain.WriteAbuse:     "one client keeps sending contributions that are refused",
	domain.Probing:        "one client asks for many addresses that do not exist",
	domain.FloodSpread:    "all clients together send far more public reads than usual",
	domain.Overload:       "public reads are refused because the server has no free room",
	domain.GuessingSpread: "many clients together keep failing to prove an identity",
	domain.SignupBurst:    "many accounts or e-mail codes are asked for in a short time",
	domain.WebhookForgery: "payment or store notifications fail their signature",
	domain.AdminAttempt:   "somebody fails to enter the administration panel",
	domain.Failures:       "the server answers many requests with its own errors",
}

// Meaning explains a rule in English, for a provider.
func Meaning(rule domain.Rule) string { return meanings[rule] }

// SumTenMinutes shortens the last hour to six sums.
func SumTenMinutes(minutes []domain.Minute) []TenMinutes {
	var out []TenMinutes
	for part := range slices.Chunk(minutes, 10) {
		var t TenMinutes
		for _, m := range part {
			t.Requests += m.Requests
			t.Reads += m.Reads
			t.Slowed += m.Slowed
			t.Refused += m.Refused
			t.Busy += m.Busy
			t.Failed += m.Failed
		}
		out = append(out, t)
	}
	return out
}

// KeeperStore is the primary database, seen by the worker.
type KeeperStore interface {
	Settings(ctx context.Context) (Settings, error)
	CloseOrphans(ctx context.Context) error
	ChangeToNotice(ctx context.Context) (Settings, bool, error)
	NoticedChange(ctx context.Context, revision int64) error
	ClaimUrgent(ctx context.Context) ([]UrgentIncident, error)
	// Noticed marks what the owner was told: the severity, and the limit when
	// the notice named it.
	Noticed(ctx context.Context, incident string, severity domain.Severity, limit bool) error
	// ClaimDigest gives the incidents of a summary when its time has come.
	ClaimDigest(ctx context.Context) ([]UrgentIncident, error)
	DigestFailed(ctx context.Context) error
	ClaimSilent(ctx context.Context) ([]SilentProcess, error)
	SilenceNotNoticed(ctx context.Context, process string) error
	ClaimTest(ctx context.Context, kind string) (int64, bool, error)
	FinishTest(ctx context.Context, order int64, result string) error
	ClaimQuestion(ctx context.Context, automatic bool) (Question, bool, error)
	Answered(ctx context.Context, incident, provider string, answer domain.Answer) error
	NotAnswered(ctx context.Context, incident, failure string) error
	// GiveUp ends questions and tests that nobody is answering any more.
	GiveUp(ctx context.Context) error
	Reserve(ctx context.Context, r Reservation) (day time.Time, ok bool, err error)
	Settle(ctx context.Context, provider string, day time.Time, correctionMicro int64) error
	Purge(ctx context.Context) error
	Working(ctx context.Context, state KeeperState) error
}

// KeeperState tells the backoffice what the worker has.
type KeeperState struct {
	Notices   bool            `json:"notices"`
	Providers []ProviderState `json:"providers"`
}

// ProviderState is one provider without its address and key.
type ProviderState struct {
	Name       string  `json:"name"`
	DailyUSD   float64 `json:"daily_usd"`
	MonthlyUSD float64 `json:"monthly_usd"`
	DailyCalls int     `json:"daily_calls"`
}

// Reservation asks for the worst cost of one call (B-BR-DEF-14).
type Reservation struct {
	Provider     string
	WorstMicro   int64
	DailyMicro   int64
	MonthlyMicro int64
	Calls        int
}

// Tests that the owner can ask for.
const (
	TestNotice = "test_notice"
	TestAI     = "test_ai"
)

// Advisor is one AI provider.
type Advisor interface {
	Name() string
	// Ceilings in dollars and in calls a day.
	Ceilings() (daily, monthly float64, calls int)
	// Prepare writes the question and says the most it can cost.
	Prepare(facts []byte) (question []byte, worstUSD float64, err error)
	// Ask sends it once. spentUSD is negative when the provider did not say.
	// The error has a Code of a closed list.
	Ask(ctx context.Context, question []byte) (answer domain.Answer, spentUSD float64, err error)
}

// Failure codes of a question, besides the ones of the providers.
const (
	NoProvider   = "no_provider"
	NoMoney      = "ceiling"
	NoStorage    = "storage"
	Resting      = "resting" // every provider failed lately
	badQuestion  = "bad_question"
	otherFailure = "failed"
)

// Keeper sends the notices, asks for the explanations and cleans up.
type Keeper struct {
	Store    KeeperStore
	Notifier Notifier // nil when the alert route is not configured
	Advisors []Advisor
	// Idle is for a server where the defence is off by configuration: only the
	// retention goes on.
	Idle bool
	Now  func() time.Time
	Log  func(ctx context.Context, level slog.Level, event, message string, attrs ...slog.Attr)

	purged  time.Time
	trouble map[string]trouble // only the asking loop uses it
}

type trouble struct {
	failures int
	until    time.Time
}

// Run does both loops until ctx ends. Notices never wait for a provider.
func (k *Keeper) Run(ctx context.Context) {
	if k.Idle {
		k.loop(ctx, purgeEvery, k.Keep)
		return
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		k.loop(ctx, AskEvery, k.Explain)
	}()
	k.loop(ctx, KeepEvery, k.Keep)
	<-done
}

func (k *Keeper) loop(ctx context.Context, pause time.Duration, step func(context.Context) error) {
	timer := time.NewTimer(pause)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		k.guarded(ctx, step)
		timer.Reset(pause)
	}
}

func (k *Keeper) guarded(ctx context.Context, step func(context.Context) error) {
	defer func() {
		if recover() != nil {
			k.Log(ctx, slog.LevelError, "defense.keeper_failed", "a round of the defence failed")
		}
	}()
	if err := step(ctx); err != nil && ctx.Err() == nil {
		k.Log(ctx, slog.LevelWarn, "defense.keeper_incomplete", "a round of the defence will be repeated")
	}
}

// Keep does one round of notices and retention. One failure does not stop the
// other steps.
func (k *Keeper) Keep(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	errs := []error{k.Store.Working(ctx, k.state()), k.Store.CloseOrphans(ctx), k.testNotice(ctx)}
	if k.Notifier != nil {
		errs = append(errs, k.noticeChange(ctx), k.noticeUrgent(ctx), k.noticeDigest(ctx), k.noticeSilence(ctx))
	}
	if now := k.Now(); now.Sub(k.purged) >= purgeEvery {
		err := k.Store.Purge(ctx)
		if err == nil {
			k.purged = now
		}
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

func (k *Keeper) state() KeeperState {
	out := KeeperState{Notices: k.Notifier != nil, Providers: []ProviderState{}}
	for _, a := range k.Advisors {
		daily, monthly, calls := a.Ceilings()
		out.Providers = append(out.Providers, ProviderState{a.Name(), daily, monthly, calls})
	}
	return out
}

var modeWords = map[domain.Mode]string{domain.Off: "Desligada", domain.Observe: "Observar", domain.Suggest: "Sugerir", domain.Act: "Agir"}

// noticeChange tells every change of mode: who takes the backoffice would turn
// the defence off first.
func (k *Keeper) noticeChange(ctx context.Context) error {
	s, changed, err := k.Store.ChangeToNotice(ctx)
	if err != nil || !changed {
		return err
	}
	where := "no backoffice"
	if s.ChangedBy == "server" {
		where = "pelo comando no servidor"
	}
	text := fmt.Sprintf("A defesa foi mudada para %s, %s. Se não foi você, siga o procedimento de chave roubada.", modeWords[s.Mode], where)
	if err := k.Notifier.Notify(ctx, Notice{Code: "defense_mode", Text: text, Urgent: s.Mode == domain.Off}); err != nil {
		return err
	}
	return k.Store.NoticedChange(ctx, s.Revision)
}

var ruleWords = map[domain.Rule]string{
	domain.Flood:          "enxurrada de consultas de um endereço",
	domain.Harvest:        "um endereço copiando muitos registros",
	domain.Guessing:       "um endereço tentando adivinhar chaves ou códigos",
	domain.WriteAbuse:     "muitos envios recusados de um endereço",
	domain.Probing:        "procura de falhas",
	domain.FloodSpread:    "enxurrada de consultas de muitos endereços",
	domain.Overload:       "leitores recusados por falta de vaga",
	domain.GuessingSpread: "muitos endereços tentando adivinhar chaves ou códigos",
	domain.SignupBurst:    "cadastros ou códigos em massa",
	domain.WebhookForgery: "avisos de pagamento falsos",
	domain.AdminAttempt:   "tentativas de entrar no backoffice",
	domain.Failures:       "muitos erros do servidor",
}

var serverWords = map[string]string{"primary": "servidor principal", "follower": "segundo servidor"}

func (k *Keeper) noticeUrgent(ctx context.Context) error {
	list, err := k.Store.ClaimUrgent(ctx)
	for _, i := range list {
		text := fmt.Sprintf("Defesa: %s, no %s.", ruleWords[i.Rule], serverWords[i.Server])
		if i.LimitHit {
			text += " A defesa chegou ao limite dela: precisa de você."
		}
		text += " Abra o backoffice, área Defesa, na sua rede."
		if sent := k.Notifier.Notify(ctx, Notice{Code: "defense_" + i.Severity.String(), Text: text, Urgent: i.Severity == domain.Critical}); sent != nil {
			err = errors.Join(err, sent)
			continue
		}
		err = errors.Join(err, k.Store.Noticed(ctx, i.ID, i.Severity, i.LimitHit))
	}
	return err
}

// noticeDigest puts the medium incidents of some hours in one notice, so that
// cheap noise cannot tire the owner.
func (k *Keeper) noticeDigest(ctx context.Context) error {
	list, err := k.Store.ClaimDigest(ctx)
	if err != nil || len(list) == 0 {
		return err
	}
	count := map[domain.Rule]int{}
	for _, i := range list {
		count[i.Rule]++
	}
	var parts []string
	for _, rule := range domain.Rules() {
		if n := count[rule]; n > 0 {
			parts = append(parts, fmt.Sprintf("%s (%d)", ruleWords[rule], n))
		}
	}
	if err := k.Notifier.Notify(ctx, Notice{Code: "defense_summary", Text: "Defesa, resumo das últimas horas: " + strings.Join(parts, "; ") + "."}); err != nil {
		return errors.Join(err, k.Store.DigestFailed(ctx))
	}
	for _, i := range list {
		err = errors.Join(err, k.Store.Noticed(ctx, i.ID, domain.Medium, false))
	}
	return err
}

func (k *Keeper) noticeSilence(ctx context.Context) error {
	list, err := k.Store.ClaimSilent(ctx)
	for _, p := range list {
		text := fmt.Sprintf("A defesa do %s parou de dar notícias há mais de 5 minutos.", serverWords[p.Server])
		if sent := k.Notifier.Notify(ctx, Notice{Code: "defense_silent", Text: text}); sent != nil {
			err = errors.Join(err, sent, k.Store.SilenceNotNoticed(ctx, p.ID))
		}
	}
	return err
}

func (k *Keeper) testNotice(ctx context.Context) error {
	order, ok, err := k.Store.ClaimTest(ctx, TestNotice)
	if err != nil || !ok {
		return err
	}
	result := domain.Done
	if k.Notifier == nil {
		result = "no_route"
	} else if k.Notifier.Notify(ctx, Notice{Code: "defense_test", Text: "Teste da defesa: este aviso chegou."}) != nil {
		result = otherFailure
	}
	return k.Store.FinishTest(ctx, order, result)
}

// Explain answers at most one question.
func (k *Keeper) Explain(ctx context.Context) error {
	if err := k.Store.GiveUp(ctx); err != nil {
		return err
	}
	order, ok, err := k.Store.ClaimTest(ctx, TestAI)
	if err != nil {
		return err
	}
	if ok {
		_, _, failure := k.ask(ctx, example, true)
		if failure == "" {
			failure = domain.Done
		}
		return k.Store.FinishTest(ctx, order, failure)
	}
	settings, err := k.Store.Settings(ctx)
	if err != nil {
		return err
	}
	q, ok, err := k.Store.ClaimQuestion(ctx, settings.AI && settings.Mode != domain.Off && k.ready())
	if err != nil || !ok {
		return err
	}
	answer, provider, failure := k.ask(ctx, q.Facts, q.Owner)
	if failure != "" {
		k.Log(ctx, slog.LevelWarn, "defense.not_explained", "no explanation for an incident", slog.String("failure", failure))
		return k.Store.NotAnswered(ctx, q.ID, failure)
	}
	return k.Store.Answered(ctx, q.ID, provider, answer)
}

// ready reports whether an automatic question has somebody to go to. A claimed
// question is not asked again, so it waits while every provider rests.
func (k *Keeper) ready() bool {
	return slices.ContainsFunc(k.Advisors, func(a Advisor) bool { return !k.Now().Before(k.trouble[a.Name()].until) })
}

// example is the question of the test button.
var example = Case{Rule: string(domain.Flood), Meaning: meanings[domain.Flood], Severity: domain.High.String(), TimesOver: 9,
	Clients: 1, States: map[string]int{"SP": 1}, OpenMinutes: 3, OtherRules: []string{}, LocalHour: 3, Weekday: time.Sunday.String(),
	LastHour: []TenMinutes{{Requests: 900, Reads: 300}, {Requests: 880, Reads: 310}, {Requests: 910, Reads: 290}, {Requests: 900, Reads: 305}, {Requests: 60000, Reads: 59400}, {Requests: 88000, Reads: 87400}}}

// ask tries the providers in order, each one once.
func (k *Keeper) ask(ctx context.Context, facts Case, owner bool) (domain.Answer, string, string) {
	if len(k.Advisors) == 0 {
		return domain.Answer{}, "", NoProvider
	}
	raw, err := json.Marshal(facts)
	if err != nil {
		return domain.Answer{}, "", badQuestion
	}
	if k.trouble == nil {
		k.trouble = map[string]trouble{}
	}
	failure := Resting
	for _, a := range k.Advisors {
		if t := k.trouble[a.Name()]; !owner && k.Now().Before(t.until) {
			continue
		}
		answer, code := k.askOne(ctx, a, raw, owner)
		if code == "" {
			delete(k.trouble, a.Name())
			return answer, a.Name(), ""
		}
		failure = code
		if code == NoStorage {
			break
		}
		if code != NoMoney {
			t := k.trouble[a.Name()]
			if t.failures++; t.failures >= brokenAfter {
				t = trouble{until: k.Now().Add(brokenFor)}
			}
			k.trouble[a.Name()] = t
		}
	}
	return domain.Answer{}, "", failure
}

func (k *Keeper) askOne(ctx context.Context, a Advisor, facts []byte, owner bool) (domain.Answer, string) {
	question, worst, err := a.Prepare(facts)
	if err != nil {
		return domain.Answer{}, badQuestion
	}
	daily, monthly, calls := a.Ceilings()
	if !owner {
		calls -= calls / ownersShare
	}
	reserved := micro(worst)
	day, ok, err := k.Store.Reserve(ctx, Reservation{Provider: a.Name(), WorstMicro: reserved, DailyMicro: micro(daily), MonthlyMicro: micro(monthly), Calls: calls})
	if err != nil {
		return domain.Answer{}, NoStorage // without a reservation there is no call
	}
	if !ok {
		return domain.Answer{}, NoMoney
	}
	answer, spent, err := a.Ask(ctx, question)
	if spent >= 0 { // otherwise the whole reservation stays spent
		settle, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if k.Store.Settle(settle, a.Name(), day, micro(spent)-reserved) != nil {
			k.Log(ctx, slog.LevelWarn, "defense.not_settled", "the reserved cost of a call stays as spent")
		}
	}
	if err != nil {
		return domain.Answer{}, code(err)
	}
	if answer.Valid() != nil {
		return domain.Answer{}, otherFailure
	}
	return answer, ""
}

// code keeps only short fixed codes: no text of a provider goes further.
func code(err error) string {
	var known interface{ Code() string }
	if errors.As(err, &known) && len(known.Code()) <= 40 {
		return known.Code()
	}
	return otherFailure
}

func micro(usd float64) int64 { return int64(math.Ceil(usd * 1e6)) }
