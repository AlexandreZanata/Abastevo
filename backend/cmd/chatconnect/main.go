// Command chatconnect runs one explicitly configured instance behind a local
// TLS terminator using a private listener.
package main

import (
	"context"
	"errors"
	"io"
	"log"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	accountpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/adapters"
	account "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/application"
	acc "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/domain"
	web "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/chat/adapters"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/chat/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/chat/domain"
	read "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters/read"
	official "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
	"github.com/jackc/pgx/v5/pgxpool"
)

type clock struct{}

func (clock) NowUnix() int64 { return time.Now().Unix() }

type accounts struct{ service *account.Service }

func newAccounts(pool *pgxpool.Pool) accounts {
	return accounts{&account.Service{Clock: clock{}, Store: accountpg.NewPGStore(pool), Hasher: acc.SHA256Hasher{}, IDGen: jobs.NewUUIDv4, TokenGen: acc.GenerateToken, KeyGen: acc.GenerateAccountKey}}
}

func (a accounts) Login(ctx context.Context, key string) (app.Proof, error) {
	result, err := a.service.LoginWithKeyPurpose(ctx, key, acc.SessionPurposeCompanyWeb)
	if err != nil {
		return app.Proof{}, err
	}
	session := result.Session
	owner, err := a.service.ValidateAccess(ctx, session.FamilyID, session.AccessToken)
	if err != nil || owner != result.Account.ID {
		return app.Proof{}, acc.ErrSessionInvalid
	}
	family, found, err := a.service.Store.Family(ctx, session.FamilyID)
	if err != nil || !found || !a.service.Hasher.Equal(family.AccessHash, family.AccessSalt, session.AccessToken) {
		return app.Proof{}, acc.ErrSessionInvalid
	}
	return app.Proof{Owner: owner, Family: session.FamilyID, Verifier: family.AccessHash, Expires: min(family.AccessExpires, family.IssuedAt+acc.FreshLoginSeconds)}, nil
}
func (a accounts) Live(ctx context.Context, p app.Proof) bool {
	owner, found, err := a.service.Store.GetAccount(ctx, p.Owner)
	if err != nil || !found || !owner.Active() {
		return false
	}
	family, found, err := a.service.Store.Family(ctx, p.Family)
	proof := acc.SessionProof{AccountID: p.Owner, FamilyID: p.Family, AccessHash: p.Verifier, Now: a.service.Clock.NowUnix()}
	return err == nil && found && family.Purpose == acc.SessionPurposeCompanyWeb && p.Expires > proof.Now && proof.Verify(family, true) == nil
}
func (a accounts) Logout(ctx context.Context, p app.Proof) error {
	return a.service.Store.RevokeFamily(ctx, p.Family, a.service.Clock.NowUnix())
}

func prices(reader official.RankingReader) func(context.Context, domain.Query) (domain.Quote, error) {
	return func(ctx context.Context, q domain.Query) (domain.Quote, error) {
		result, err := official.RankPrices(ctx, reader, official.RankingQuery{
			Version: 1, Kind: "PRICE_RANKING", PolicyVersion: "mex-exploration-v1", Limit: 1,
			Source:    official.RankingSourceQuery{Kind: "ANP_WEEKLY"},
			Product:   official.RankingProduct{Fuel: q.Fuel, Unit: "L"},
			Condition: official.RankingCondition{Kind: "STANDARD"},
			Geography: official.RankingGeography{Level: "STATE", Country: "BR", UF: q.State},
			Metric:    official.RankingMetric{Kind: "AREA_MEAN", GroupBy: "STATE", Sort: "ASC", Weighting: "ELIGIBLE_SOURCE_OBSERVATIONS"},
		})
		if err != nil || len(result.Areas) != 1 || !result.Coverage.Sampled {
			return domain.Quote{}, official.ErrRankingUnavailable
		}
		a := result.Areas[0]
		return domain.Quote{State: a.State, Fuel: q.Fuel, Start: result.Source.SurveyWeekStart, End: result.Source.SurveyWeekEnd, Count: a.Observations, Numerator: a.MeanNumerator, Denominator: a.MeanDenominator}, nil
	}
}

func registration(origin, metadata, private string) ([]domain.Client, []domain.ClientDigest, bool) {
	var registry struct {
		Clients []domain.Client `json:"clients"`
	}
	var secrets struct {
		Digests []domain.ClientDigest `json:"digests"`
	}
	if httpapi.DecodeJSON([]byte(metadata), &registry) != nil ||
		private != "" && (httpapi.DecodeJSON([]byte(private), &secrets) != nil || len(secrets.Digests) == 0) {
		return nil, nil, false
	}
	_, ok := domain.NewRegistry(origin, registry.Clients, secrets.Digests)
	return registry.Clients, secrets.Digests, ok
}

func run() error {
	origin := os.Getenv("ABASTEVO_CHAT_ORIGIN")
	clients, digests, validClients := registration(origin, os.Getenv("ABASTEVO_CHAT_REGISTRY"), os.Getenv("ABASTEVO_CHAT_SECRET_DIGESTS"))
	dsn := os.Getenv("ABASTEVO_CHAT_DATABASE_URL")
	path := os.Getenv("ABASTEVO_CHAT_PORTAL")
	addr, validAddr := listenAddress(os.Getenv("ABASTEVO_CHAT_LISTEN"))
	if !validAddr || os.Getenv("ABASTEVO_CHAT_ENABLED") != "true" || os.Getenv("ANPFUEL_PRICE_RANKING_ENABLED") != "true" || !filepath.IsAbs(path) || dsn == "" ||
		!validClients {
		return errors.New("chat disabled or invalid configuration")
	}
	portal, err := os.OpenRoot(path)
	if err != nil {
		return err
	}
	defer portal.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return err
	}
	cfg.MaxConns = 4
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return err
	}
	defer pool.Close()
	ready := readiness(portal.FS(), pool.Ping)
	if err = ready(ctx); err != nil {
		return err
	}
	handler := web.New(web.Config{Origin: origin, Clients: clients, Digests: digests, Accounts: newAccounts(pool), Price: prices(read.NewReader(pool)), Portal: portal.FS(), Ready: ready, Audit: slog.Default()})
	srv := http.Server{Addr: addr, Handler: handler, ReadHeaderTimeout: 4 * time.Second, ReadTimeout: 8 * time.Second, WriteTimeout: 12 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16 << 10, ErrorLog: log.New(io.Discard, "", 0)}
	stopping, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	done := make(chan error, 1)
	go func() { done <- srv.ListenAndServe() }()
	select {
	case err := <-done:
		return err
	case <-stopping.Done():
		drain, cancel := context.WithTimeout(context.Background(), 13*time.Second)
		defer cancel()
		return srv.Shutdown(drain)
	}
}
func main() {
	if run() != nil {
		slog.Error("chat unavailable or disabled")
		os.Exit(1)
	}
}
