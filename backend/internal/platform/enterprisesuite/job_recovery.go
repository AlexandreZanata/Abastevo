package enterprisesuite

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	fiscalbilling "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/billing"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	accesspg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/adapters"
	orgpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/adapters"
	auditpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/adapters"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	data "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgdata/adapters"
	notifypg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgnotify/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
	"github.com/jackc/pgx/v5"
)

// replayMark starts the text a requeued job keeps, which is how a repeated
// command is recognized.
const replayMark = "operator replay: "

var (
	ErrJobNotFound         = errors.New("no such job for this company")
	ErrJobKind             = errors.New("only company closure and Data watch jobs are replayed here")
	ErrJobNotDead          = errors.New("the job is not dead")
	ErrJobRecoveryDisabled = errors.New("the worker has this job kind turned off")
)

// JobReplay is one operator request for one dead job of one company.
type JobReplay struct {
	Scope                     kernel.OrgScope
	JobID, OperatorID, Reason string
}

type JobReplayResult struct {
	Kind string
	// Already is true when this death had been replayed before.
	Already bool
}

// ReplayDeadJob requeues a dead closure or Data watch job after the owning
// module rechecks it, and records the operator in the same transaction
// (B-BR-EMP-862..864).
func ReplayDeadJob(ctx context.Context, o Options, in JobReplay) (JobReplayResult, error) {
	var out JobReplayResult
	if o.Pool == nil || in.Scope.Validate() != nil || !audit.ValidID(in.JobID) || !audit.ValidID(in.OperatorID) ||
		!slices.Contains(jobs.ReplayReasons, in.Reason) {
		return out, audit.ErrInvalid
	}
	if !o.Enabled {
		return out, ErrJobRecoveryDisabled
	}
	definitions, err := audit.NewCatalog(append(orgpg.ClosureReplayAuditDefinitions(), data.WatchReplayAuditDefinitions()...))
	if err != nil {
		return out, err
	}
	audits := auditpg.NewStore(o.Pool, definitions)
	var watch data.WatchWorker
	watchHandlers, err := DataHandlers(o)
	if err != nil {
		return out, err
	}
	for _, handler := range watchHandlers {
		if found, ok := handler.(data.WatchWorker); ok {
			watch = found
		}
	}
	err = database.WithOrgTx(ctx, o.Pool, in.Scope, func(tx pgx.Tx) error {
		job, err := jobs.LockTx(ctx, tx, in.JobID)
		if errors.Is(err, jobs.ErrNoJob) {
			return ErrJobNotFound
		}
		if err != nil {
			return err
		}
		owner, known := jobCompany(job)
		if !known {
			return ErrJobKind
		}
		if owner != in.Scope.OrgID().String() {
			return ErrJobNotFound
		}
		out.Kind = job.Kind
		if job.Status != "dead" {
			if strings.HasPrefix(job.LastError, replayMark) {
				out.Already = true
				return nil
			}
			return ErrJobNotDead
		}
		var event audit.Event
		if job.Kind == data.WatchJobKind {
			if watch.Flags == nil {
				return ErrJobRecoveryDisabled
			}
			people := &notifypg.Store{Pool: o.Pool, Authority: accesspg.NewStore(o.Pool)}
			event, err = watch.RecheckReplayTx(ctx, tx, in.Scope, job, people)
		} else {
			event, err = orgpg.RecheckClosureReplayTx(ctx, tx, in.Scope, fiscalbilling.Renewals{}, job)
		}
		if err != nil {
			return err
		}
		// One death, one record: the lease token names the death.
		death := job.ID + "/" + strconv.FormatInt(job.LeaseToken, 10)
		event.OperationID = derivedID("ops.job.replay/" + death)
		event.ActorID, event.ReasonCode = in.OperatorID, in.Reason
		digest := sha256.Sum256([]byte(death + "/" + in.OperatorID + "/" + in.Reason))
		event.RequestHash = hex.EncodeToString(digest[:])
		recorded, err := audits.RecordChangeTx(ctx, tx, in.Scope, event, func(ctx context.Context, tx pgx.Tx) error {
			return jobs.ReplayDeadTx(ctx, tx, job.ID, replayMark+in.Reason)
		})
		if err == nil && recorded {
			return ErrJobNotDead // recorded earlier, yet still dead: say so
		}
		return err
	})
	if err != nil {
		return JobReplayResult{}, err
	}
	return out, nil
}

// jobCompany reads the company of a replayable job from its own payload.
func jobCompany(job jobs.Job) (string, bool) {
	var payload struct {
		OrgID        string `json:"org_id"`
		Organization string `json:"organization_id"`
	}
	closure := orgpg.OrganizationClosureWorker{}
	if job.Kind != closure.Kind() && job.Kind != data.WatchJobKind {
		return "", false
	}
	if json.Unmarshal(job.Payload, &payload) != nil {
		return "", true
	}
	if job.Kind == data.WatchJobKind {
		return payload.Organization, true
	}
	return payload.OrgID, true
}

// derivedID shapes a digest as a version 8 UUID.
func derivedID(seed string) string {
	sum := sha256.Sum256([]byte(seed))
	sum[6] = sum[6]&0x0f | 0x80
	sum[8] = sum[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", sum[0:4], sum[4:6], sum[6:8], sum[8:10], sum[10:16])
}
