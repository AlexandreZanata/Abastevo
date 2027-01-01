// Command fiscal-operator moves synthetic fiscal documents through their
// private journal (B-BR-FIS-240). It is off by default, works only in
// development and reaches only loopback addresses, database included. No reply
// has fiscal value, and no setting reaches a real authority.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"slices"
	"syscall"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/dpsvault"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/process"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/rehearsal"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/jackc/pgx/v5"
)

const (
	mode     = "synthetic-loopback"
	usage    = "Uso: fiscal-operator run [-once] | fiscal-operator authority -outcome authorized|rejected|late|lost [-listen 127.0.0.1:PORTA]"
	disabled = "Processo fiscal desligado. Nada foi lido nem enviado."
	failure  = "Processo fiscal recusado. SEM VALOR FISCAL. Confira a configuração em operations.md."

	keyMode     = "FISCAL_OPERATOR_MODE"
	keyEnv      = "ANPFUEL_ENV"
	keyFiscal   = "ANPFUEL_FISCAL_ENABLED"
	keyDatabase = "FISCAL_OPERATOR_DATABASE_URL"
	keyOrg      = "FISCAL_OPERATOR_ORG_ID"
	keyFiles    = "FISCAL_OPERATOR_KEY_DIR"
	keyExchange = "FISCAL_OPERATOR_EXCHANGE"
	keyBilling  = "FISCAL_OPERATOR_BILLING"

	poll        = 5 * time.Second
	batch       = 20
	stepTimeout = 30 * time.Second
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx, os.Args[1:], os.Getenv, os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

// run never prints an argument, a setting or the text of an error.
func run(ctx context.Context, args []string, env func(string) string, out, diag io.Writer) int {
	if len(args) == 1 && (args[0] == "-h" || args[0] == "-help") {
		fmt.Fprintln(out, usage)
		return 0
	}
	if env(keyMode) != mode || env(keyEnv) != "development" || env(keyFiscal) != "true" {
		fmt.Fprintln(diag, disabled)
		return 3
	}
	log := slog.New(slog.NewJSONHandler(diag, nil))
	var err error
	switch {
	case len(args) == 1 && args[0] == "run":
		err = operate(ctx, env, log, false)
	case len(args) == 2 && args[0] == "run" && args[1] == "-once":
		err = operate(ctx, env, log, true)
	case len(args) > 0 && args[0] == "authority":
		listen, outcome, ok := authorityOptions(args[1:])
		if !ok {
			fmt.Fprintln(diag, usage)
			return 2
		}
		err = serve(ctx, listen, outcome, out)
	default:
		fmt.Fprintln(diag, usage)
		return 2
	}
	if err != nil {
		fmt.Fprintln(diag, failure)
		return 1
	}
	return 0
}

func authorityOptions(args []string) (netip.AddrPort, rehearsal.Outcome, bool) {
	listen, outcome := netip.MustParseAddrPort("127.0.0.1:0"), rehearsal.Outcome("")
	seen := map[string]bool{}
	for ; len(args) >= 2; args = args[2:] {
		if seen[args[0]] {
			return listen, "", false
		}
		seen[args[0]] = true
		switch args[0] {
		case "-listen":
			address, err := netip.ParseAddrPort(args[1])
			if err != nil || !address.Addr().IsLoopback() {
				return listen, "", false
			}
			listen = address
		case "-outcome":
			outcome = rehearsal.Outcome(args[1])
		default:
			return listen, "", false
		}
	}
	return listen, outcome, len(args) == 0 && seen["-outcome"]
}

func serve(ctx context.Context, listen netip.AddrPort, outcome rehearsal.Outcome, out io.Writer) error {
	authority, err := rehearsal.NewAuthority(outcome, time.Now)
	if err != nil {
		return err
	}
	l, err := net.Listen("tcp", listen.String())
	if err != nil {
		return err
	}
	fmt.Fprintln(out, "Autoridade sintética em http://"+l.Addr().String()+". SEM VALOR FISCAL.")
	server := &http.Server{Handler: authority, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 10 * time.Second}
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		<-ctx.Done()
		end, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = server.Shutdown(end)
	}()
	if err := server.Serve(l); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	<-stopped
	return nil
}

func operate(ctx context.Context, env func(string) string, log *slog.Logger, once bool) error {
	org, err := kernel.ParseOrgID(env(keyOrg))
	if err != nil {
		return err
	}
	scope, err := kernel.NewOrgScope(org)
	if err != nil {
		return err
	}
	exchange, err := rehearsal.NewExchange(env(keyExchange))
	if err != nil {
		return err
	}
	defer exchange.Close()
	// No default: a forgotten setting must not ignore a term that ended.
	charged := env(keyBilling)
	if charged != "test" && charged != "disabled" {
		return app.ErrInvalid
	}
	keys, err := readKeys(ctx, env(keyFiles))
	if err != nil {
		return err
	}
	if !localDatabase(env(keyDatabase)) {
		return app.ErrInvalid
	}
	options := database.DefaultOptions()
	options.MaxConns = 4
	pool, err := database.Open(ctx, env(keyDatabase), options)
	if err != nil {
		return err
	}
	defer pool.Close()
	runner, err := process.New(process.Options{Pool: pool.Underlying(), Scope: scope, Credential: keys.credential, Goods: keys.goods,
		Services: keys.services, Exchange: exchange, TestBilling: charged == "test", Log: log, Poll: poll, Batch: batch, StepTimeout: stepTimeout})
	if err != nil {
		return err
	}
	if !once {
		return runner.Run(ctx)
	}
	counts, err := runner.Once(ctx)
	for _, c := range counts {
		if c.Failed > 0 {
			return app.ErrUnavailable
		}
	}
	return err
}

// localDatabase requires a literal loopback address for the database and for
// each of its alternatives, so the process never opens a hosted one.
func localDatabase(dsn string) bool {
	c, err := pgx.ParseConfig(dsn)
	if dsn == "" || err != nil {
		return false
	}
	hosts := []string{c.Host}
	for _, f := range c.Fallbacks {
		hosts = append(hosts, f.Host)
	}
	return !slices.ContainsFunc(hosts, func(host string) bool {
		address, err := netip.ParseAddr(host)
		return err != nil || !address.IsLoopback()
	})
}

type keys struct {
	credential *rehearsal.Credential
	goods      *dpsvault.GoodsVault
	services   *dpsvault.Vault
}

func readKeys(ctx context.Context, dir string) (k keys, err error) {
	if dir == "" {
		return k, rehearsal.ErrRefused
	}
	files := map[string][]byte{"issuer": nil, "anchor.der": nil, "leaf.der": nil, "leaf.key": nil, "revocation.crl": nil, "goods-vault.key": nil, "service-vault.key": nil}
	for name := range files {
		if files[name], err = rehearsal.ReadPrivate(dir, name, 64<<10); err != nil {
			return k, err
		}
	}
	k.credential, err = rehearsal.NewCredential(ctx, rehearsal.Material{Issuer: string(files["issuer"]), Anchor: files["anchor.der"],
		Leaf: files["leaf.der"], Key: files["leaf.key"], Revocation: files["revocation.crl"]}, time.Now)
	if err != nil {
		return k, err
	}
	if k.goods, err = dpsvault.NewGoods(1, map[uint32][]byte{1: files["goods-vault.key"]}); err != nil {
		return k, err
	}
	k.services, err = dpsvault.New(1, map[uint32][]byte{1: files["service-vault.key"]})
	return k, err
}
