package application

import (
	"context"
	"errors"
	"slices"

	"github.com/jackc/pgx/v5"

	intel "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	permissions "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
)

var (
	// ErrReportRights: a member does not hold what the report needs now.
	ErrReportRights = errors.New("intelligence: report rights missing")
	// ErrReportCompanyOff: the company may not ask for new files now.
	ErrReportCompanyOff = errors.New("intelligence: company may not produce reports")
	// ErrReportQueueFull: a member has no room for another export.
	ErrReportQueueFull = errors.New("intelligence: report queue full")
)

// ReportSchedulePolicy guards the schedule routes (B-BR-EMP-858).
func ReportSchedulePolicy(write bool) access.Policy {
	effect := access.Read
	if write {
		effect = access.ConfigurationWrite
	}
	return access.Policy{Permission: permissions.Permission("rpt.export.run"), Capability: "organizations", Effect: effect, Fresh: true}
}

// ReportScheduleStopPolicy guards pause and end. They only reduce work, so a
// company whose capability is off or whose plan ended can still use them
// (B-BR-EMP-858). It is also the gate of the save route, whose transaction
// applies the write policy to create and resume.
func ReportScheduleStopPolicy() access.Policy {
	p := ReportSchedulePolicy(true)
	p.Effect = access.ReduceAccess
	return p
}

// ReportMember is who a file is produced for.
type ReportMember struct{ AccountID, MembershipID string }

// ReportFile is where one requested file stands.
type ReportFile struct {
	Ready, Expired, RightsLost bool
	// Failure is set once the export failed.
	Failure string
}

// ReportExports is the export module as a report schedule needs it. Every call
// runs in the caller's scoped transaction and without a session.
type ReportExports interface {
	// CheckCompanyTx guards a new file as an interactive export request does.
	// It locks the entitlement, so it comes before the organization root.
	CheckCompanyTx(context.Context, pgx.Tx, kernel.OrgScope) error
	CheckRightsTx(context.Context, pgx.Tx, kernel.OrgScope, ReportMember, intel.Report) error
	QueueTx(context.Context, pgx.Tx, kernel.OrgScope, ReportMember, intel.Report, []byte) (string, error)
	StateTx(context.Context, pgx.Tx, kernel.OrgScope, string, string) (ReportFile, error)
}

// Actions of a schedule.
const (
	ScheduleCreate = "CREATE"
	SchedulePause  = "PAUSE"
	ScheduleResume = "RESUME"
	ScheduleEnd    = "END"
)

type ScheduleInput struct {
	OperationID  string   `json:"operation_id"`
	Action       string   `json:"action"`
	ScheduleID   string   `json:"schedule_id,omitempty"`
	Revision     *int64   `json:"revision,omitempty"`
	ReportKind   string   `json:"report_kind,omitempty"`
	Cadence      string   `json:"cadence,omitempty"`
	RecipientIDs []string `json:"recipient_membership_ids,omitempty"`
}

// Validate refuses anything outside the closed shape of the action and sorts
// the recipients.
func (in *ScheduleInput) Validate() error {
	if !canonicalID(in.OperationID) {
		return ErrInvalid
	}
	switch in.Action {
	case ScheduleCreate:
		if _, ok := intel.ReportKind(in.ReportKind); !ok || !intel.ReportCadence(in.Cadence) || in.ScheduleID != "" || in.Revision != nil ||
			len(in.RecipientIDs) == 0 || len(in.RecipientIDs) > intel.MaxReportRecipients {
			return ErrInvalid
		}
		slices.Sort(in.RecipientIDs)
		if len(slices.Compact(slices.Clone(in.RecipientIDs))) != len(in.RecipientIDs) || slices.ContainsFunc(in.RecipientIDs, func(id string) bool { return !canonicalID(id) }) {
			return ErrInvalid
		}
	case SchedulePause, ScheduleResume, ScheduleEnd:
		if !canonicalID(in.ScheduleID) || in.Revision == nil || *in.Revision < 1 || in.ReportKind != "" || in.Cadence != "" || in.RecipientIDs != nil {
			return ErrInvalid
		}
	default:
		return ErrInvalid
	}
	return nil
}

type ScheduleView struct {
	ID           string   `json:"id"`
	OwnerID      string   `json:"owner_membership_id"`
	ReportKind   string   `json:"report_kind"`
	Cadence      string   `json:"cadence"`
	RecipientIDs []string `json:"recipient_membership_ids"`
	State        string   `json:"state"`
	PauseReason  string   `json:"pause_reason"`
	Revision     int64    `json:"revision"`
	// NextDueAt is empty while nothing is scheduled to run.
	NextDueAt string `json:"next_due_at"`
	LastRunAt string `json:"last_run_at"`
}

// ScheduleCandidate is a member who may receive the listed kinds.
type ScheduleCandidate struct {
	MembershipID string   `json:"membership_id"`
	Name         string   `json:"name"`
	ReportKinds  []string `json:"report_kinds"`
}

type ScheduleList struct {
	// Enabled is false while the switch is off or storage is absent.
	Enabled    bool                `json:"enabled"`
	Schedules  []ScheduleView      `json:"schedules"`
	Candidates []ScheduleCandidate `json:"candidates"`
}

type ScheduleRepository interface {
	ListSchedules(context.Context, kernel.OrgScope, Actor, string) (ScheduleList, error)
	SaveSchedule(context.Context, kernel.OrgScope, Actor, string, ScheduleInput) (ScheduleView, bool, error)
}
