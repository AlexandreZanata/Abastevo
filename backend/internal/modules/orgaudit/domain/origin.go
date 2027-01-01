package domain

// Origin says who did what an event records (B-BR-EMP-868). The log has no
// system actor (EDR-193): an unattended outcome carries the account of a
// person it concerns and a platform command the one of its operator, so the
// actor alone never tells that a member of the company did it.
type Origin string

const (
	PersonOrigin    Origin = "PERSON"
	AutomaticOrigin Origin = "AUTOMATIC"
	PlatformOrigin  Origin = "PLATFORM"
)

// WatchRetiredReason tells a Data watch the worker ended from one its owner
// disabled: both record data.watch.disable.
const WatchRetiredReason = "watch.retired"

// RestoreRevokedReason tells an integration grant the platform ended after a
// restore (B-BR-FIS-196) from one a person of the company revoked.
const RestoreRevokedReason = "restore.revoked"

// origins lists the actions no member of the company writes. An action that a
// member's own command also writes needs a reason that tells them apart.
var origins = map[string]Origin{
	"data.watch.observe":          AutomaticOrigin,
	"document.upload.failed":      AutomaticOrigin,
	"document.upload.quarantined": AutomaticOrigin,
	"document.upload.stored":      AutomaticOrigin,
	"find.escalation.notified":    AutomaticOrigin,
	"find.run.scheduled":          AutomaticOrigin,
	"fleet.reservation.expired":   AutomaticOrigin,
	"fleet.reservation.missed":    AutomaticOrigin,
	"idn.invitation.locked":       AutomaticOrigin,
	"fleet.tenure.end_notified":   AutomaticOrigin,
	"rpt.export.scheduled":        AutomaticOrigin,
	"rpt.schedule.delivered":      AutomaticOrigin,
	"rpt.schedule.paused":         AutomaticOrigin,
	"rpt.schedule.skipped":        AutomaticOrigin,

	"billing.trial.started":          PlatformOrigin,
	"capability.disabled":            PlatformOrigin,
	"capability.enabled":             PlatformOrigin,
	"data.watch.replayed":            PlatformOrigin,
	"fiscal.checkout.resolved":       PlatformOrigin,
	"org.lifecycle.closure_replayed": PlatformOrigin,
	"org.organization.reactivated":   PlatformOrigin,
	"org.organization.suspended":     PlatformOrigin,
	"subs.adjustment.posted":         PlatformOrigin,
	"subs.billing.charge.bound":      PlatformOrigin,
	"subs.billing.suspended":         PlatformOrigin,
	"subs.station.admitted":          PlatformOrigin,
	"support.import.requested":       PlatformOrigin,
	"support.import.view":            PlatformOrigin,
}

// OriginOf classifies one event by its registered action and reason.
func OriginOf(action, reason string) Origin {
	if origin, listed := origins[action]; listed {
		return origin
	}
	if action == "data.watch.disable" && reason == WatchRetiredReason {
		return AutomaticOrigin
	}
	if action == "fiscal.client.revoked" && reason == RestoreRevokedReason {
		return PlatformOrigin
	}
	return PersonOrigin
}
