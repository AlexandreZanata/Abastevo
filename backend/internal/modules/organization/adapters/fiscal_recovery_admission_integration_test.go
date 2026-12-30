//go:build integration && fiscalrestore

package adapters_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"maps"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// BUC-FIS-RECOVERY-02. All review fields come from the isolated fixture
// and the frozen source. No command-line substitutions or script output.
type fiscalReview map[string]string

func fiscalRecoveryScript(t *testing.T, ctx context.Context, admin *pgxpool.Pool, container, login, family string) func(fiscalReview, int) {
	t.Helper()
	c := admin.Config().ConnConfig
	nfe := family == "NFE" && c.Database == "nfj_restored" && regexp.MustCompile(`^nfe_restore_[0-9a-f]{16}$`).MatchString(login)
	dps := family == "DPS" && regexp.MustCompile(`^emp_isolation_[0-9a-f]{16}$`).MatchString(c.Database) &&
		regexp.MustCompile(`^dps_observer_[0-9a-f]{16}$`).MatchString(login)
	event := family == "EVENT" && c.Database == "nfj_restored" && regexp.MustCompile(`^event_restore_[0-9a-f]{16}$`).MatchString(login)
	if !nfe && !dps && !event || c.Host != "127.0.0.1" || c.Port == 0 || c.User != "postgres" ||
		len(c.Fallbacks) != 0 || !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(container) {
		t.Fatal("isolated recovery lab required")
	}
	script, err := os.ReadFile("../../../../../infra/db/fiscal-recovery.sql")
	if err != nil || len(script) == 0 {
		t.Fatal("missing recovery admission script")
	}
	config := t.TempDir()
	psql := func() *exec.Cmd {
		cmd := exec.CommandContext(ctx, "docker", "exec", "-i", container,
			"psql", "-X", "-U", "postgres", "-w", "-d", c.Database, "-At", "--set", "ON_ERROR_STOP=on", "-f", "-")
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "DOCKER_HOST=unix:///var/run/docker.sock", "DOCKER_CONFIG=" + config}
		cmd.Stderr = io.Discard
		cmd.WaitDelay = 5 * time.Second
		return cmd
	}
	const identity = `SELECT system_identifier::text FROM pg_catalog.pg_control_system();`
	var system string
	if err := admin.QueryRow(ctx, identity).Scan(&system); err != nil || system == "" {
		t.Fatal("missing recovery lab identity")
	}
	probe := psql()
	probe.Stdin = strings.NewReader(identity + "\n")
	if out, err := probe.Output(); err != nil || strings.TrimSpace(string(out)) != system {
		t.Fatal("recovery database and container do not match")
	}
	atom := regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	attempt := 0
	return func(fields fiscalReview, want int) {
		t.Helper()
		attempt++
		var input bytes.Buffer
		defer func() { clear(input.Bytes()) }()
		for _, name := range []string{"operator_login", "family", "target_database", "org_id", "operation_id",
			"member_id", "request_hash", "signed_sha256", "last_stage", "last_revision", "lookup_count", "expires_epoch"} {
			if !atom.MatchString(fields[name]) {
				t.Fatal("invalid synthetic review field")
			}
			input.WriteString("\\set " + name + " '" + fields[name] + "'\n")
		}
		input.Write(script)
		cmd := psql()
		cmd.Stdin, cmd.Stdout = bytes.NewReader(input.Bytes()), io.Discard
		err := cmd.Run()
		var exit *exec.ExitError
		if err == nil && want != 0 || err != nil && (!errors.As(err, &exit) || exit.ExitCode() != want) {
			t.Fatalf("unexpected recovery admission status at attempt %d", attempt)
		}
	}
}

func fiscalSourceReview(t *testing.T, ctx context.Context, source, target *pgxpool.Pool, login, family, org, operation, member string) fiscalReview {
	t.Helper()
	c := source.Config().ConnConfig
	if c.Host != "127.0.0.1" || c.User != "postgres" || len(c.Fallbacks) != 0 ||
		!regexp.MustCompile(`^emp_isolation_[0-9a-f]{16}$`).MatchString(c.Database) {
		t.Fatal("isolated source required")
	}
	steps := map[string]string{"NFE": "public.org_fiscal_nfe_steps", "DPS": "public.org_fiscal_dps_steps", "EVENT": "public.org_fiscal_event_steps"}[family]
	if steps == "" {
		t.Fatal("unknown journal")
	}
	var request, digest, stage, revision, checks, expires string
	err := source.QueryRow(ctx, `SELECT a.request_hash,encode(sha256(s.evidence_box),'hex'),
 e.stage,e.revision::text,e.checks::text FROM public.org_audit_events a
 JOIN `+steps+` s USING(org_id,operation_id)
 JOIN `+steps+` e USING(org_id,operation_id)
 WHERE a.org_id=$1 AND a.operation_id=$2 AND s.stage='SIGNED'
 ORDER BY e.revision DESC LIMIT 1`, org, operation).Scan(&request, &digest, &stage, &revision, &checks)
	hash := regexp.MustCompile(`^[0-9a-f]{64}$`)
	if err != nil || !hash.MatchString(request) || !hash.MatchString(digest) || stage != "SENDING" || revision != "4" || checks != "0" {
		t.Fatal("source must show one committed send and no inquiry")
	}
	if err := target.QueryRow(ctx, `SELECT (floor(extract(epoch FROM clock_timestamp()))::bigint+300)::text`).Scan(&expires); err != nil {
		t.Fatal("missing recovery database time")
	}
	return fiscalReview{"operator_login": login, "family": family, "target_database": target.Config().ConnConfig.Database,
		"org_id": org, "operation_id": operation, "member_id": member, "request_hash": request, "signed_sha256": digest,
		"last_stage": stage, "last_revision": revision, "lookup_count": checks, "expires_epoch": expires}
}

func fiscalPermitVersion(t *testing.T, ctx context.Context, admin *pgxpool.Pool, review fiscalReview, present bool) string {
	t.Helper()
	var version string
	var exact bool
	err := admin.QueryRow(ctx, `SELECT COALESCE(min(xmin::text),''),
 count(*)=1 AND bool_and(family=$2 AND access_mode='RECOVERY' AND org_id=$3 AND operation_id=$4 AND member_id=$5
 AND database_name=current_database() AND expires_at=to_timestamp($6::text::bigint) AND expires_at>clock_timestamp())
 FROM public.fiscal_journal_permits WHERE login_name=$1`, review["operator_login"], review["family"],
		review["org_id"], review["operation_id"], review["member_id"], review["expires_epoch"]).Scan(&version, &exact)
	if err != nil || present != exact || !present && version != "" {
		t.Fatal("unexpected recovery permit state")
	}
	return version
}

// Single-cluster DPS controls can exercise refusals before source fencing.
func fiscalRecoveryAttempt(t *testing.T, ctx context.Context, admin *pgxpool.Pool, container, login, family, org, operation, member string, success bool) {
	t.Helper()
	run := fiscalRecoveryScript(t, ctx, admin, container, login, family)
	review := fiscalSourceReview(t, ctx, admin, admin, login, family, org, operation, member)
	want := 3
	if success {
		want = 0
	}
	run(review, want)
	fiscalPermitVersion(t, ctx, admin, review, success)
}

func fiscalRecoveryAdmission(t *testing.T, ctx context.Context, source, target *pgxpool.Pool, container, login, family, org, operation, member, stale string) {
	t.Helper()
	run := fiscalRecoveryScript(t, ctx, target, container, login, family)
	for _, pool := range []*pgxpool.Pool{source, target} {
		var closed bool
		if err := pool.QueryRow(ctx, `SELECT NOT EXISTS(SELECT FROM public.fiscal_journal_permits WHERE family=$1)`, family).Scan(&closed); err != nil || !closed {
			t.Fatal("freeze source and destination before admission")
		}
	}
	review := fiscalSourceReview(t, ctx, source, target, login, family, org, operation, member)
	if stale != "" {
		run(fiscalSourceReview(t, ctx, source, target, login, family, org, stale, member), 3)
		fiscalPermitVersion(t, ctx, target, review, false)
	}
	// Keep all other fields valid for every rejected submission.
	change := func(s string) string {
		if s[0] == '0' {
			return "1" + s[1:]
		}
		return "0" + s[1:]
	}
	otherDB, otherFamily := "nfj_restored", "NFE"
	if family != "DPS" {
		otherDB, otherFamily = source.Config().ConnConfig.Database, "DPS"
	}
	for _, mutation := range []struct{ field, value string }{
		{"operator_login", login[:len(login)-1] + change(login[len(login)-1:])},
		{"target_database", otherDB}, {"family", otherFamily}, {"org_id", onboardingID(t)},
		{"operation_id", onboardingID(t)}, {"member_id", onboardingID(t)},
		{"request_hash", change(review["request_hash"])}, {"signed_sha256", change(review["signed_sha256"])},
		{"last_stage", "UNCERTAIN"}, {"last_revision", "5"}, {"lookup_count", "1"}, {"expires_epoch", "1000000000"},
	} {
		bad := maps.Clone(review)
		bad[mutation.field] = mutation.value
		run(bad, 3)
		fiscalPermitVersion(t, ctx, target, bad, false)
	}
	run(review, 0)
	version := fiscalPermitVersion(t, ctx, target, review, true)
	run(review, 3)
	if fiscalPermitVersion(t, ctx, target, review, true) != version {
		t.Fatal("a duplicate admission replaced its original permit")
	}
}
