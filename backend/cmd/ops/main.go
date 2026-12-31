// Command ops is the restricted operator tool (P07-T02, BUC-006).
//
// It invokes audited moderation application commands over controlled
// operator access: there is no public admin HTTP path, every mutation
// appends actor/reason/policy audit history, and raw business facts are
// never edited. Operator identity arrives from the ANPFUEL_OPERATOR_ID
// environment or an explicit --operator flag; anonymous invocations are
// denied before any work. See docs/operations/operator-access.md (access runbook).
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/defense/adapters/local"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/config"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
)

func main() {
	if err := run(os.Args[1:], os.Getenv); err != nil {
		fmt.Fprintln(os.Stderr, "anpfuel ops:", err)
		os.Exit(1)
	}
}

func run(args []string, getenv func(string) string) error {
	if len(args) == 0 {
		return errors.New(usage)
	}
	switch args[0] {
	case "directory":
		return runDirectory(args[1:], getenv)
	case "quality":
		return runQuality(args[1:], getenv)
	case "pauta":
		return runPauta(args[1:], getenv, os.Stdin, os.Stdout)
	case "subscription":
		return runSubscription(args[1:], getenv)
	case "feedback":
		return runFeedback(args[1:], getenv)
	case "moderation":
		return runModeration(args[1:], getenv)
	case "privacy":
		return runPrivacy(args[1:], getenv)
	case "modules":
		return runModules(args[1:])
	case "monitoring":
		return runMonitoring(args[1:], getenv)
	case "prices":
		return runPrices(args[1:], getenv, os.Stdout)
	case "sources":
		return runSources(args[1:], getenv, os.Stdout)
	case "jobs":
		return runJobs(args[1:], getenv, os.Stdout)
	case "evidence-url":
		return runEvidenceURL(args[1:], getenv)
	case "overview":
		return runOverview(args[1:], getenv, os.Stdin, os.Stdout)
	case "admin":
		return runAdmin(args[1:], os.Stdout)
	case "second-factor":
		return runSecondFactor(args[1:], getenv, os.Stdout)
	case "meter":
		return runMeter(args[1:], getenv)
	case "revendas":
		return runRevendas(args[1:], getenv, os.Stdin, os.Stdout)
	case "api":
		return runAPI(args[1:], getenv, os.Stdout)
	case "enterprise":
		return runEnterprise(args[1:], getenv, os.Stdout)
	case "defense":
		return runDefense(context.Background(), args[1:], local.Path(), os.Stdout)
	case "storage":
		return runStorage(context.Background(), args[1:], getenv, os.Stdout)
	case "-h", "-help", "--help", "help":
		return errors.New(usage)
	default:
		return fmt.Errorf("unknown command %q\n%s", args[0], usage)
	}
}

const usage = `usage:
  ops directory reproject-facts --campaign <uuid> --reason <text> [--operator <id>]
  ops directory facts-status --campaign <uuid> [--operator <id>]
  ops directory reactivate (--station <uuid> | --cnpj <cnpj>) --reason <text> [--against-registry suspended|revoked] [--apply] [--operator <id>]
  ops quality queue [--after <case-uuid>] [--operator <id>]
  ops quality inspect --target <review-target-uuid> [--operator <id>]
  ops quality group --station <uuid> --fuel <canonical> --day <YYYY-MM-DD> [--after <uuid>] [--operator <id>]
  ops pauta health [--operator <id>]
  ops pauta queue [--after <case-uuid>] [--operator <id>]
  ops pauta match --case <case-uuid> [--operator <id>]  (private session input on stdin)
  ops subscription stats|replay [--job <uuid> --reason provider-fixed|db-fixed|key-rotated] [--operator <id>]
  ops feedback hide|show --comment <id> --case <id> [--operator <id>]
  ops feedback export --account <id> [--operator <id>]
  ops feedback erase --account <id> --reason <text> [--operator <id>]
  ops moderation queue [--after <case-uuid>] [--limit <n>] [--operator <id>]
  ops moderation act --case <id> --action REVIEW|INVALIDATE|BLOCK|RESOLVE|DISMISS --reason <text> [--operator <id>]
  ops moderation invalidate --case <id> --reason <text> [--operator <id>]
  ops moderation block --case <id> --reason <text> [--operator <id>]
  ops privacy erase --contributor <id> --reason <text> [--client-key <k>] [--operator <id>]
  ops privacy replay --contributor <id> [--operator <id>]
  ops monitoring eval [--webhook <url>] [--backup-manifest <path>] [--state <path>] [--repeat <duration>]
  ops modules check [--module <name>]  (every contract once, reads only; error when one is broken)
  ops modules list [--module <name>]
  ops modules probe --base <https address> [--module <name>]  (public addresses, without an account or a database)
  ops prices history --weeks <n> [--operator <id>]
  ops prices compare [--operator <id>]
  ops sources [--weeks <n>]
  ops sources accept --source anp-survey --checksum <sha256:...> --reasons <code,...> --text <why> [--operator <id>]
  ops sources check <workbook.xlsx>...  (reads local files, no database)
  ops jobs dead [--limit <n>]
  ops jobs ack-dead --reason <text> [--operator <id>] <job-uuid>...
  ops jobs replay-dead --org <uuid> --reason cause_fixed|database_fixed|config_fixed [--operator <uuid>] <job-uuid>
  ops evidence-url --case <id> --evidence-id <id> [--operator <id>]
  ops admin help|keygen|accounts|account|grants|grant|revoke|audit|overview|usage|affiliates
  ops second-factor reset (--owner | --member <uuid>) --reason <text> [--operator <id>]
  ops overview show [--days 30] --operator <id>
  ops overview play-sync --month YYYYMM --bucket <play-bucket> --operator <id>
  ops overview play-import --month YYYYMM --operator <id> (overview CSV on stdin)
  ops meter rebuild-projection --org <uuid> [--operator <id>]
  ops revendas health [--operator <id>]
  ops revendas queue [--after <case-uuid>] [--operator <id>]
  ops revendas match --case <case-uuid> [--operator <id>] (private session input on stdin)
  ops api health [--operator <id>]
  ops api grant-pilot --workspace <uuid> --plan <plan> --until <RFC3339> [--operator <id>]
  ops api suspend|restore --workspace <uuid> [--operator <id>]
  ops defense stop|status|clients  (in the container of the API; needs no database)
  ops storage check  (the external storage of ANPFUEL_STORAGE_*; needs no database)
  ops storage copy [--reverse] [--dry-run] [--keys]  (from ANPFUEL_R2_* to ANPFUEL_STORAGE_*, deletes nothing)
  ops enterprise pending
  ops enterprise capability show --org <uuid> --capability organizations [--operator <uuid>]
  ops enterprise capability set --org <uuid> --capability organizations --enabled|--disabled
      --operation-id <uuid> --expected-revision <n> [--operator <uuid>]
  ops enterprise trial start --org <uuid> --grant-id <uuid> --operation-id <uuid> [--operator <uuid>]
  ops enterprise fiscal-checkout show --org <uuid> [--operator <uuid>]
  ops enterprise fiscal-checkout resolve --org <uuid> --checkout <uuid> --reason link.unused|session.expired --operation-id <uuid> [--operator <uuid>]
  ops enterprise billing suspend --org <uuid> --approval-id <uuid> --operation-id <uuid> [--operator <uuid>]
  ops enterprise billing bind --org <uuid> --approval-id <uuid> --operation-id <uuid> [--operator <uuid>]
  ops enterprise adjustment post --org <uuid> --approval-id <uuid> --operation-id <uuid> [--operator <uuid>]
  ops enterprise station admit --org <uuid> --approval-id <uuid> --operation-id <uuid> [--operator <uuid>]
  ops enterprise data rights record --source <code> --digest <sha256> --revision <n> --status <status> --decision-ref <ref> --operation-id <uuid> [approval options]
  ops enterprise data prepare --dataset <key> --revision <n> --snapshot-dir <path>

operator identity: --operator flag or ANPFUEL_OPERATOR_ID environment.
no public admin path exists; every command appends audit history
keygen is offline: it prints the key and its SHA-256 once to stdout`

// resolveOperatorID derives the accountable operator identity from
// restricted access context: explicit flag first, environment second.
// Empty and blank identities are denied (no anonymous admin path).
func resolveOperatorID(flagVal string, getenv func(string) string) (string, error) {
	if named := strings.TrimSpace(flagVal); named != "" {
		return named, nil
	}
	if env := strings.TrimSpace(getenv("ANPFUEL_OPERATOR_ID")); env != "" {
		return env, nil
	}
	return "", errors.New("operator identity required: pass --operator or set ANPFUEL_OPERATOR_ID (restricted access)")
}

// openPool loads startup config once and opens the bounded pool shared
// by the command's stores. Secrets never print, even on failure.
func openPool(ctx context.Context) (*database.Pool, config.Config, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, config.Config{}, err
	}
	pool, err := database.Open(ctx, cfg.DatabaseURL, database.DefaultOptions())
	if err != nil {
		return nil, config.Config{}, err
	}
	return pool, cfg, nil
}

// newUUID mints v4 identifiers for server-owned audit facts.
func newUUID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	hexed := hex.EncodeToString(b[:])
	return hexed[0:8] + "-" + hexed[8:12] + "-" + hexed[12:16] + "-" +
		hexed[16:20] + "-" + hexed[20:32], nil
}
