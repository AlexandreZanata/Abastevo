package migrate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
)

// RuntimeRole is the ordinary login of the API and worker (B-BR-EMP-556).
const RuntimeRole = "abastevo_runtime"

const grantTarget = ` TO :"runtime_role";`

var grantsSchema = regexp.MustCompile(`(?m)^-- Schema version: ([0-9]{6})\.`)

// GrantChange tells what one run did to the runtime login. Applied is false
// when the database has no such login.
type GrantChange struct {
	Applied        bool
	Added, Removed int
}

// ApplyRelease is Apply on a server whose runtime login serves meanwhile. Each
// file commits together with what script gives that login on the objects that
// exist by then: a new trigger on an old table may read a new table or call a new
// function, and the running version writes to the old table at once, also when a
// later file fails (B-BR-EMP-671). It also returns how many privileges it added.
func ApplyRelease(ctx context.Context, dsn string, files fs.FS, script, role string) ([]string, int, error) {
	_, wanted, err := parseGrants(script)
	if err != nil {
		return nil, 0, err
	}
	added := 0
	applied, err := apply(ctx, dsn, files, releasePatience, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT set_config('search_path', 'public', true)`); err != nil {
			return fmt.Errorf("migrate: early grants: %w", err)
		}
		rows, err := tx.Query(ctx, missingGrants, role, wanted)
		if err != nil {
			return fmt.Errorf("migrate: early grants: %w", err)
		}
		missing, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return fmt.Errorf("migrate: early grants: %w", err)
		}
		for _, privilege := range missing {
			if _, err := tx.Exec(ctx, "GRANT "+privilege+" TO "+pgx.Identifier{role}.Sanitize()); err != nil {
				return fmt.Errorf("migrate: early grants: %w", err)
			}
		}
		added += len(missing)
		return nil
	})
	if err != nil {
		return nil, 0, err
	}
	return applied, added, nil
}

// GrantRuntime leaves the runtime login with the privileges in script and with
// those that a release that may still serve asks for (B-BR-EMP-671). served is
// what stands for the releases before the first recorded list. It never creates
// or changes the role.
func GrantRuntime(ctx context.Context, dsn, script, served, role string) (GrantChange, error) {
	version, wanted, err := parseGrants(script)
	if err != nil {
		return GrantChange{}, err
	}
	servedVersion, before, err := parseGrants(served)
	if err != nil {
		return GrantChange{}, err
	}
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		return GrantChange{}, fmt.Errorf("migrate: grants connect: %w", err)
	}
	defer conn.Close(context.Background())
	var change GrantChange
	err = pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		// Behind another runner; names below are read as public.<name>.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('anpfuel_schema_migrations')), set_config('search_path', 'public', true)`); err != nil {
			return fmt.Errorf("migrate: grants lock: %w", err)
		}
		var exists, owner bool
		var head string
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_catalog.pg_roles WHERE rolname=$1), $1=current_user::text,
			(SELECT max(version) FROM schema_migrations)`, role).Scan(&exists, &owner, &head); err != nil {
			return fmt.Errorf("migrate: grants state: %w", err)
		}
		if !exists || owner {
			return nil
		}
		if head != version {
			return fmt.Errorf("migrate: runtime grants are for schema %s but the database is at %s", version, head)
		}
		kept, err := recordGrants(ctx, tx, version, wanted, servedVersion, before)
		if err != nil {
			return err
		}
		change, err = convergeGrants(ctx, tx, pgx.Identifier{role}.Sanitize(), role, wanted, kept)
		return err
	})
	if err != nil {
		return GrantChange{}, err
	}
	return change, nil
}

// parseGrants reads a generated list into its schema version and one entry for
// each privilege, such as "SELECT ON TABLE public.accounts".
func parseGrants(script string) (string, []string, error) {
	header := grantsSchema.FindStringSubmatch(script)
	if header == nil {
		return "", nil, errors.New("migrate: runtime grants name no schema version")
	}
	var privileges []string
	for line := range strings.Lines(script) {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "--") {
			continue
		}
		grant, ok := strings.CutSuffix(line, grantTarget)
		if !ok || !strings.HasPrefix(grant, "GRANT ") || strings.ContainsAny(grant, `;:'\`) {
			return "", nil, errors.New("migrate: runtime grants hold another statement")
		}
		names, object, ok := strings.Cut(strings.TrimPrefix(grant, "GRANT "), " ON ")
		if !ok {
			return "", nil, errors.New("migrate: runtime grants name no object")
		}
		for name := range strings.SplitSeq(names, ", ") {
			privileges = append(privileges, name+" ON "+object)
		}
	}
	if len(privileges) == 0 {
		return "", nil, errors.New("migrate: runtime grants are empty")
	}
	slices.Sort(privileges)
	return header[1], slices.Compact(privileges), nil
}

// recordGrants stores the list of this release, forgets the lists of releases
// that can no longer serve and returns every privilege of those that can. A
// release that was refused also leaves its list, so the last ten stay at any
// age: the one that serves is among them.
func recordGrants(ctx context.Context, tx pgx.Tx, version string, wanted []string, servedVersion string, before []string) (map[string]bool, error) {
	fail := func(err error) (map[string]bool, error) {
		return nil, fmt.Errorf("migrate: record runtime grants: %w", err)
	}
	const store = `INSERT INTO runtime_grant_lists(digest, schema_version, privileges) VALUES ($1, $2, $3)
		ON CONFLICT (digest) DO UPDATE SET schema_version = EXCLUDED.schema_version, installed_at = EXCLUDED.installed_at`
	var recorded bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM runtime_grant_lists)`).Scan(&recorded); err != nil {
		return fail(err)
	}
	if !recorded {
		if _, err := tx.Exec(ctx, store, grantsDigest(before), servedVersion, before); err != nil {
			return fail(err)
		}
	}
	if _, err := tx.Exec(ctx, store, grantsDigest(wanted), version, wanted); err != nil {
		return fail(err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM runtime_grant_lists WHERE installed_at < now() - interval '30 days'
		AND digest NOT IN (SELECT digest FROM runtime_grant_lists ORDER BY installed_at DESC, digest LIMIT 10)`); err != nil {
		return fail(err)
	}
	rows, err := tx.Query(ctx, `SELECT DISTINCT unnest(privileges) FROM runtime_grant_lists`)
	if err != nil {
		return fail(err)
	}
	kept := map[string]bool{}
	var privilege string
	if _, err := pgx.ForEachRow(rows, []any{&privilege}, func() error { kept[privilege] = true; return nil }); err != nil {
		return fail(err)
	}
	return kept, nil
}

func grantsDigest(privileges []string) string {
	sum := sha256.Sum256([]byte(strings.Join(privileges, "\n")))
	return hex.EncodeToString(sum[:])
}

// heldGrants names what the role holds by its own name on the objects of
// schema public. A privilege on some columns only is not whole.
const heldGrants = `SELECT a.privilege_type || ' ON ' || o.object, bool_or(o.whole) FROM (
		SELECT CASE c.relkind WHEN 'S' THEN 'SEQUENCE' ELSE 'TABLE' END || ' public.' || quote_ident(c.relname), x.acl, x.whole
		FROM pg_catalog.pg_class c CROSS JOIN LATERAL (
			SELECT c.relacl, true UNION ALL
			SELECT att.attacl, false FROM pg_catalog.pg_attribute att WHERE att.attrelid = c.oid AND att.attacl IS NOT NULL) x(acl, whole)
		WHERE c.relnamespace = 'public'::regnamespace AND c.relkind IN ('r', 'p', 'v', 'm', 'f', 'S')
		UNION ALL
		SELECT CASE p.prokind WHEN 'p' THEN 'PROCEDURE' ELSE 'FUNCTION' END || ' public.' || p.oid::regprocedure::text, p.proacl, true
		FROM pg_catalog.pg_proc p WHERE p.pronamespace = 'public'::regnamespace
	) o(object, acl, whole) CROSS JOIN LATERAL pg_catalog.aclexplode(o.acl) a
	WHERE a.grantee = (SELECT oid FROM pg_catalog.pg_roles WHERE rolname = $1)
	GROUP BY 1`

// missingGrants names what of the list $2 the role $1 lacks on the objects that
// exist. It is empty without that role and for the owner.
const missingGrants = `SELECT w.privilege FROM unnest($2::text[]) w(privilege)
	CROSS JOIN LATERAL regexp_match(w.privilege, ' ON (TABLE|SEQUENCE|FUNCTION) (.+)$') o(part)
	WHERE EXISTS (SELECT 1 FROM pg_catalog.pg_roles WHERE rolname = $1 AND rolname <> current_user)
		AND CASE o.part[1] WHEN 'FUNCTION' THEN to_regprocedure(o.part[2])::oid ELSE to_regclass(o.part[2])::oid END IS NOT NULL
	EXCEPT SELECT h.privilege FROM (` + heldGrants + `) h(privilege, whole) WHERE h.whole
	ORDER BY 1`

// convergeGrants changes only what differs: every GRANT and REVOKE makes the
// open sessions plan the statements on that table again.
func convergeGrants(ctx context.Context, tx pgx.Tx, name, role string, wanted []string, kept map[string]bool) (GrantChange, error) {
	change := GrantChange{Applied: true}
	rows, err := tx.Query(ctx, heldGrants, role)
	if err != nil {
		return change, fmt.Errorf("migrate: read runtime grants: %w", err)
	}
	held := map[string]bool{}
	var statements []string
	var privilege string
	var whole bool
	if _, err := pgx.ForEachRow(rows, []any{&privilege, &whole}, func() error {
		held[privilege] = whole
		if !kept[privilege] {
			change.Removed++
			statements = append(statements, "REVOKE "+privilege+" FROM "+name)
		}
		return nil
	}); err != nil {
		return change, fmt.Errorf("migrate: read runtime grants: %w", err)
	}
	for _, privilege := range wanted {
		if held[privilege] {
			continue
		}
		// The schema is not among the objects read above.
		if !strings.Contains(privilege, " ON SCHEMA ") {
			change.Added++
		}
		statements = append(statements, "GRANT "+privilege+" TO "+name)
	}
	statements = append(statements,
		"ALTER DEFAULT PRIVILEGES IN SCHEMA public REVOKE ALL ON TABLES FROM "+name,
		"ALTER DEFAULT PRIVILEGES IN SCHEMA public REVOKE ALL ON SEQUENCES FROM "+name)
	for _, statement := range statements {
		if _, err := tx.Exec(ctx, statement); err != nil {
			return change, fmt.Errorf("migrate: runtime grants: %w", err)
		}
	}
	return change, nil
}
