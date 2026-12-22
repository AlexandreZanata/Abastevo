// Package migratetest gives integration tests a migrated database without
// replaying the whole chain each time. It is for tests only.
//
// The real runner migrates a template once per content of the chain; every
// test then receives a file copy of it. An edited migration changes the hash
// and so builds a new template. Templates stay in the disposable server.
package migratetest

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/url"
	"slices"
	"strings"
	"testing/fstest"

	"github.com/jackc/pgx/v5"

	dbmigrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate"
)

const (
	prefix = "anpfuel_tpl_"
	// stride spaces the templates that upgrade tests share: each test starts
	// from an older chain and applies at most stride-1 migrations itself.
	stride = 25
)

type link struct {
	file, version, template string
}

// Apply has the contract of migrate.Apply. A database that is not empty, has
// other sessions or is not on this machine goes to migrate.Apply unchanged.
func Apply(ctx context.Context, dsn string, files fs.FS) ([]string, error) {
	location, err := url.Parse(dsn)
	if err != nil || location.Host == "" || !loopback(location.Hostname()) {
		return migrate.Apply(ctx, dsn, files)
	}
	chain, err := load(files)
	if err != nil || len(chain) == 0 {
		return migrate.Apply(ctx, dsn, files) // It reports the malformed chain.
	}
	name := strings.TrimPrefix(location.Path, "/")
	control, err := connect(ctx, location, "postgres")
	if err != nil {
		return migrate.Apply(ctx, dsn, files)
	}
	defer control.Close(context.WithoutCancel(ctx))
	if replaceable, err := untouched(ctx, control, location, name); err != nil || !replaceable {
		return migrate.Apply(ctx, dsn, files)
	}

	// The current chain is a template itself; an older one starts from the
	// nearest shared template.
	n := len(chain)
	latest, err := load(dbmigrations.Files)
	if err != nil {
		return nil, err
	}
	if chain[n-1].template != latest[len(latest)-1].template {
		n -= n % stride
	}
	if n == 0 {
		return migrate.Apply(ctx, dsn, files)
	}
	template, err := ensure(ctx, control, location, files, chain, n)
	if err != nil {
		// A chain that fails must fail in the caller's database, where the test
		// inspects what is left.
		return migrate.Apply(ctx, dsn, files)
	}
	database := pgx.Identifier{name}.Sanitize()
	if _, err := control.Exec(ctx, "DROP DATABASE "+database); err != nil {
		return nil, fmt.Errorf("migratetest: replace the empty database: %w", err)
	}
	if _, err := control.Exec(ctx, "CREATE DATABASE "+database+" TEMPLATE "+pgx.Identifier{template}.Sanitize()); err != nil {
		return nil, fmt.Errorf("migratetest: copy the template: %w", err)
	}
	applied := make([]string, 0, len(chain))
	for _, item := range chain[:n] {
		applied = append(applied, item.version)
	}
	rest, err := migrate.Apply(ctx, dsn, files)
	if err != nil {
		return nil, err
	}
	return append(applied, rest...), nil
}

func loopback(host string) bool {
	ip := net.ParseIP(host)
	return host == "localhost" || ip != nil && ip.IsLoopback()
}

func connect(ctx context.Context, location *url.URL, database string) (*pgx.Conn, error) {
	return pgx.Connect(ctx, at(location, database))
}

func at(location *url.URL, database string) string {
	target := *location
	target.Path = "/" + database
	return target.String()
}

// load names each prefix of the chain after everything in it.
func load(files fs.FS) ([]link, error) {
	names, err := fs.Glob(files, "*.sql")
	if err != nil {
		return nil, err
	}
	slices.Sort(names)
	chain := make([]link, 0, len(names))
	sum := sha256.New()
	for _, name := range names {
		version, _, ok := strings.Cut(name, "_")
		if !ok || len(version) != 6 {
			return nil, errors.New("migratetest: malformed name")
		}
		raw, err := fs.ReadFile(files, name)
		if err != nil {
			return nil, err
		}
		fmt.Fprintf(sum, "%s %d\n", name, len(raw))
		sum.Write(raw)
		chain = append(chain, link{name, version, prefix + hex.EncodeToString(sum.Sum(nil))[:40]})
	}
	return chain, nil
}

// untouched accepts only a database as CREATE DATABASE leaves it, so nothing
// that a test prepared is ever dropped.
func untouched(ctx context.Context, control *pgx.Conn, location *url.URL, name string) (bool, error) {
	var plain bool
	if err := control.QueryRow(ctx, `SELECT d.datacl IS NULL AND NOT d.datistemplate
 AND NOT EXISTS (SELECT 1 FROM pg_db_role_setting s WHERE s.setdatabase = d.oid)
 AND NOT EXISTS (SELECT 1 FROM pg_stat_activity a WHERE a.datid = d.oid)
FROM pg_database d WHERE d.datname = $1 AND d.datname <> current_database()`, name).Scan(&plain); err != nil || !plain {
		return false, err
	}
	target, err := connect(ctx, location, name)
	if err != nil {
		return false, err
	}
	defer target.Close(context.WithoutCancel(ctx))
	var empty bool
	err = target.QueryRow(ctx, `WITH own AS (SELECT oid FROM pg_namespace WHERE nspname NOT LIKE 'pg\_%' AND nspname <> 'information_schema')
SELECT (SELECT count(*) FROM own) = 1
 AND NOT EXISTS (SELECT 1 FROM pg_class WHERE relnamespace IN (SELECT oid FROM own))
 AND NOT EXISTS (SELECT 1 FROM pg_proc WHERE pronamespace IN (SELECT oid FROM own))
 AND NOT EXISTS (SELECT 1 FROM pg_type WHERE typnamespace IN (SELECT oid FROM own))
 AND NOT EXISTS (SELECT 1 FROM pg_default_acl)
 AND (SELECT count(*) FROM pg_extension) = 1`).Scan(&empty)
	return empty, err
}

// ensure returns the template of the first n migrations and builds it once,
// from the previous shared template.
func ensure(ctx context.Context, control *pgx.Conn, location *url.URL, files fs.FS, chain []link, n int) (string, error) {
	name := chain[n-1].template
	if _, err := control.Exec(ctx, "SELECT pg_advisory_lock(hashtextextended($1, 0))", name); err != nil {
		return "", err
	}
	defer control.Exec(context.WithoutCancel(ctx), "SELECT pg_advisory_unlock(hashtextextended($1, 0))", name)
	var exists bool
	if err := control.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = $1)", name).Scan(&exists); err != nil || exists {
		return name, err
	}
	building := name + "_new"
	quoted := pgx.Identifier{building}.Sanitize()
	if _, err := control.Exec(ctx, "DROP DATABASE IF EXISTS "+quoted+" WITH (FORCE)"); err != nil {
		return "", err
	}
	create := "CREATE DATABASE " + quoted
	if lower := (n - 1) / stride * stride; lower > 0 {
		base, err := ensure(ctx, control, location, files, chain, lower)
		if err != nil {
			return "", err
		}
		create += " TEMPLATE " + pgx.Identifier{base}.Sanitize()
	}
	if _, err := control.Exec(ctx, create); err != nil {
		return "", err
	}
	part := fstest.MapFS{}
	for _, item := range chain[:n] {
		raw, err := fs.ReadFile(files, item.file)
		if err != nil {
			return "", err
		}
		part[item.file] = &fstest.MapFile{Data: raw}
	}
	if _, err := migrate.Apply(ctx, at(location, building), part); err != nil {
		_, _ = control.Exec(context.WithoutCancel(ctx), "DROP DATABASE IF EXISTS "+quoted+" WITH (FORCE)")
		return "", err
	}
	_, err := control.Exec(ctx, "ALTER DATABASE "+quoted+" RENAME TO "+pgx.Identifier{name}.Sanitize())
	return name, err
}
