package migrate

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"
)

// RuntimeRole is the ordinary login of the API and worker (B-BR-EMP-556).
const RuntimeRole = "abastevo_runtime"

const grantTarget = ` TO :"runtime_role";`

var grantsSchema = regexp.MustCompile(`(?m)^-- Schema version: ([0-9]{6})\.`)

// GrantRuntime adds the privileges of this release to the runtime login
// (B-BR-EMP-671). It never creates or changes the role and never revokes, so
// the release that still serves keeps everything it had. It answers false when
// the database has no such login.
func GrantRuntime(ctx context.Context, dsn, script, role string) (bool, error) {
	header := grantsSchema.FindStringSubmatch(script)
	if header == nil {
		return false, errors.New("migrate: runtime grants name no schema version")
	}
	name := pgx.Identifier{role}.Sanitize()
	var statements []string
	for line := range strings.Lines(script) {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "--") {
			continue
		}
		grant, ok := strings.CutSuffix(line, grantTarget)
		if !ok || !strings.HasPrefix(grant, "GRANT ") || strings.ContainsAny(grant, `;:'\`) {
			return false, errors.New("migrate: runtime grants hold another statement")
		}
		statements = append(statements, grant+" TO "+name)
	}
	if len(statements) == 0 {
		return false, errors.New("migrate: runtime grants are empty")
	}
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		return false, fmt.Errorf("migrate: grants connect: %w", err)
	}
	defer conn.Close(context.Background())
	granted := false
	err = pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		var exists, owner bool
		var head string
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_catalog.pg_roles WHERE rolname=$1), $1=current_user::text,
			(SELECT max(version) FROM schema_migrations)`, role).Scan(&exists, &owner, &head); err != nil {
			return fmt.Errorf("migrate: grants state: %w", err)
		}
		if !exists || owner {
			return nil
		}
		if head != header[1] {
			return fmt.Errorf("migrate: runtime grants are for schema %s but the database is at %s", header[1], head)
		}
		for _, statement := range statements {
			if _, err := tx.Exec(ctx, statement); err != nil {
				return fmt.Errorf("migrate: runtime grants: %w", err)
			}
		}
		granted = true
		return nil
	})
	return granted, err
}
