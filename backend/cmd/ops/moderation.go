package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	accountadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/adapters"
	communityadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/community/adapters"
	driveradapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/driverprofile/adapters"
	forumadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/forum/adapters"
	identityadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/identity/adapters"
	moderationadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/moderation/adapters"
	moderationapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/moderation/application"
	moderationdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/moderation/domain"
	qualityadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/quality/adapters"
	trustadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/trust/adapters"
	trustdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/trust/domain"
	platformjobs "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

// actArgs carries one parsed operator action invocation. Parsing stays
// pure (no I/O) so arg validation is unit-testable.
type actArgs struct {
	operator string
	caseID   string
	action   string
	reason   string
}

func parseActArgs(args []string) (actArgs, error) {
	fs := flag.NewFlagSet("moderation act", flag.ContinueOnError)
	var a actArgs
	fs.StringVar(&a.operator, "operator", "", "accountable operator identity (or ANPFUEL_OPERATOR_ID)")
	fs.StringVar(&a.caseID, "case", "", "moderation case ID")
	fs.StringVar(&a.action, "action", "", "REVIEW|INVALIDATE|BLOCK|RESOLVE|DISMISS")
	fs.StringVar(&a.reason, "reason", "", "mandatory review reason")
	if err := fs.Parse(args); err != nil {
		return actArgs{}, err
	}
	if strings.TrimSpace(a.caseID) == "" || strings.TrimSpace(a.action) == "" {
		return actArgs{}, errors.New("moderation act requires --case and --action")
	}
	return a, nil
}

// caseArgs carries the parsed reviewed-override invocations
// (invalidate/block share case+reason+operator shape).
type caseArgs struct {
	operator string
	caseID   string
	reason   string
}

func parseCaseArgs(name string, args []string) (caseArgs, error) {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	var c caseArgs
	fs.StringVar(&c.operator, "operator", "", "accountable operator identity (or ANPFUEL_OPERATOR_ID)")
	fs.StringVar(&c.caseID, "case", "", "moderation case ID")
	fs.StringVar(&c.reason, "reason", "", "mandatory review reason")
	if err := fs.Parse(args); err != nil {
		return caseArgs{}, err
	}
	if strings.TrimSpace(c.caseID) == "" {
		return caseArgs{}, fmt.Errorf("%s requires --case", name)
	}
	return c, nil
}

// queueArgs carries one page request of the open-case queue.
type queueArgs struct {
	operator string
	after    string
	limit    int
}

func parseQueueArgs(args []string) (queueArgs, error) {
	fs := flag.NewFlagSet("moderation queue", flag.ContinueOnError)
	var q queueArgs
	fs.StringVar(&q.operator, "operator", "", "accountable operator identity (or ANPFUEL_OPERATOR_ID)")
	fs.StringVar(&q.after, "after", "", "last case UUID of the previous page")
	fs.IntVar(&q.limit, "limit", 20, "cases per page, 1 to 100")
	if err := fs.Parse(args); err != nil {
		return queueArgs{}, err
	}
	if q.limit < 1 || q.limit > 100 {
		return queueArgs{}, errors.New("moderation queue requires --limit between 1 and 100")
	}
	return q, nil
}

// queuedCase is one open case as the operator sees it. PublicAlias is set
// only while a reported driver photo is still published under that alias.
type queuedCase struct {
	ID          string    `json:"case_id"`
	TargetType  string    `json:"target_type"`
	TargetID    string    `json:"target_id"`
	Status      string    `json:"status"`
	Priority    string    `json:"priority"`
	Reason      string    `json:"reason"`
	Detail      string    `json:"detail,omitempty"`
	OpenedAt    time.Time `json:"opened_at"`
	PublicAlias string    `json:"public_alias,omitempty"`
}

// moderationQueue lists open cases, highest priority and oldest first. It
// reads only and prints one JSON page.
func moderationQueue(q queueArgs, getenv func(string) string, out io.Writer) error {
	if _, err := resolveOperatorID(q.operator, getenv); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, _, err := openPool(ctx)
	if err != nil {
		return err
	}
	defer pool.Close()
	return printModerationQueue(ctx, out, pool.Underlying(), q)
}

func printModerationQueue(ctx context.Context, out io.Writer, raw *pgxpool.Pool, q queueArgs) error {
	store := moderationadapters.NewStore(raw)
	page := moderationapp.ListDTO{Limit: int32(q.limit)}
	if q.after != "" {
		last, err := store.Get(ctx, q.after)
		if err != nil {
			return fmt.Errorf("moderation queue --after: %w", err)
		}
		page.HasCursor, page.Rank = true, int32(moderationdomain.PriorityRank(last.Priority))
		page.At, page.ID = last.OpenedAt, last.ID
	}
	found, err := moderationapp.List(ctx, moderationapp.Ports{Store: store}, page)
	if err != nil {
		return err
	}
	items := make([]queuedCase, 0, len(found.Cases))
	for _, c := range found.Cases {
		item := queuedCase{
			ID: c.ID, TargetType: c.TargetType, TargetID: c.TargetID, Status: c.Status,
			Priority: c.Priority, Reason: c.Reason, Detail: c.Detail, OpenedAt: c.OpenedAt.UTC(),
		}
		if c.TargetType == moderationdomain.TargetDriverPhoto {
			if item.PublicAlias, err = (driveradapters.Store{Pool: raw}).PublishedAlias(ctx, c.TargetID); err != nil {
				return err
			}
		}
		items = append(items, item)
	}
	next := ""
	if len(items) == q.limit {
		next = found.NextID
	}
	return json.NewEncoder(out).Encode(struct {
		Items []queuedCase `json:"items"`
		Next  string       `json:"next_after,omitempty"`
	}{items, next})
}

func runModeration(args []string, getenv func(string) string) error {
	if len(args) == 0 {
		return errors.New(usage)
	}
	switch args[0] {
	case "queue":
		parsed, err := parseQueueArgs(args[1:])
		if err != nil {
			return err
		}
		return moderationQueue(parsed, getenv, os.Stdout)
	case "act":
		parsed, err := parseActArgs(args[1:])
		if err != nil {
			return err
		}
		return moderationAct(parsed, getenv)
	case "invalidate":
		parsed, err := parseCaseArgs("moderation invalidate", args[1:])
		if err != nil {
			return err
		}
		return moderationInvalidate(parsed, getenv)
	case "block":
		parsed, err := parseCaseArgs("moderation block", args[1:])
		if err != nil {
			return err
		}
		return moderationBlock(parsed, getenv)
	default:
		return fmt.Errorf("unknown moderation command %q\n%s", args[0], usage)
	}
}

// moderationAct records one audited operator action with its case status
// move and any downstream recomputation (P07-T02): audit, eligibility
// change and job commit atomically; history is never edited. The receipt
// prints job=none when the decision has no downstream work.
func moderationAct(a actArgs, getenv func(string) string) error {
	operator, err := resolveOperatorID(a.operator, getenv)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	pool, _, err := openPool(ctx)
	if err != nil {
		return err
	}
	defer pool.Close()
	raw := pool.Underlying()
	store := moderationadapters.NewStore(raw)
	// An invalidation is a rejection the contributor's account hears
	// about in the same transaction (B-BR-NOTIF-02).
	observations := communityadapters.NewStore(raw)
	observations.Decided = contributionNotices(contributionProducers(raw, identityadapters.NewRegistrar(raw), accountadapters.NewPGStore(raw)))
	res, err := moderationapp.Act(ctx, moderationapp.ActPorts{
		ApplyQualityReport:    (&qualityadapters.ReportStore{Pool: raw}).ApplyReviewTx,
		Clock:                 time.Now,
		NewID:                 newUUID,
		Store:                 store,
		InvalidateObservation: observations.InvalidateTx,
		InvalidateForumTarget: forumadapters.NewStore(raw).InvalidateForumTargetTx,
		RemoveDriverPhoto:     driveradapters.Store{Pool: raw}.RemoveReportedTx,
		BlockContributor: func(ctx context.Context, tx pgx.Tx, contributorRef, caseID, reason string, at time.Time) error {
			id, err := newUUID()
			if err != nil {
				return err
			}
			verdict, _, err := trustdomain.NewDecision(trustdomain.DecisionParams{
				ID: id, ContributorRef: contributorRef, Tier: trustdomain.TierBlocked, Reason: reason,
				CaseRefs: []string{caseID}, OccurredAt: at,
			})
			if err != nil {
				return err
			}
			_, err = trustadapters.NewStore(raw).AppendDecisionTx(ctx, tx, verdict)
			return err
		},
		EnqueueJob: func(ctx context.Context, tx pgx.Tx, kind string, payload []byte, dedupe string) error {
			_, err := platformjobs.Enqueue(ctx, tx, kind, payload, dedupe, 5, time.Time{})
			return err
		},
	}, moderationapp.Caller{OperatorID: operator}, moderationapp.ActDTO{
		CaseID: a.caseID, Action: a.action, Reason: a.reason,
	})
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stdout, "action=%s case=%s status=%s job=%s\n",
		res.ActionID, res.CaseID, res.ToStatus, cmp.Or(res.JobKind, "none"))
	return nil
}

// moderationInvalidate uses the same atomic audit/decision/job path as act.
func moderationInvalidate(c caseArgs, getenv func(string) string) error {
	return moderationAct(actArgs{operator: c.operator, caseID: c.caseID, action: moderationdomain.ActionInvalidate, reason: c.reason}, getenv)
}

// moderationBlock uses the same atomic audit/trust/job path as act.
func moderationBlock(c caseArgs, getenv func(string) string) error {
	return moderationAct(actArgs{operator: c.operator, caseID: c.caseID, action: moderationdomain.ActionBlock, reason: c.reason}, getenv)
}
