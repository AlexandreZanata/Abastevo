package domain

import "testing"

// B-BR-EMP-868: the log has no system actor, so an unattended outcome carries
// the account of a person who did not do it, and a platform command the one of
// an operator. Neither may be read as something that person did.
func TestOriginTellsPeopleFromUnattendedAndPlatformWork(t *testing.T) {
	for want, entries := range map[Origin][][2]string{
		AutomaticOrigin: {
			{"data.watch.observe", ""}, {"data.watch.disable", WatchRetiredReason},
			{"document.upload.stored", ""}, {"document.upload.quarantined", "content.unsafe"}, {"document.upload.failed", "upload.abandoned"},
			{"find.run.scheduled", ""}, {"find.escalation.notified", ""},
			{"fleet.reservation.expired", ""}, {"fleet.reservation.missed", ""}, {"fleet.tenure.end_notified", ""},
			{"rpt.export.scheduled", ""}, {"rpt.schedule.delivered", ""}, {"rpt.schedule.paused", ""}, {"rpt.schedule.skipped", ""}, {"idn.invitation.locked", ""},
		},
		PlatformOrigin: {
			{"billing.trial.started", ""}, {"capability.enabled", "operator.request"}, {"capability.disabled", "operator.request"},
			{"data.watch.replayed", "cause_fixed"}, {"org.lifecycle.closure_replayed", "cause_fixed"}, {"org.organization.suspended", "billing"}, {"org.organization.reactivated", "billing"},
			{"fiscal.checkout.resolved", "link.unused"}, {"fiscal.client.revoked", RestoreRevokedReason},
			{"subs.adjustment.posted", "credit"}, {"subs.billing.charge.bound", ""}, {"subs.billing.suspended", ""}, {"subs.station.admitted", ""},
			{"support.import.requested", ""}, {"support.import.view", ""},
		},
		// The person's own command beside each of them, and an action this
		// version does not know.
		PersonOrigin: {
			{"data.watch.create", ""}, {"data.watch.disable", ""}, {"document.upload.created", ""}, {"document.upload.received", ""},
			{"find.finding.decided", ""}, {"fleet.reservation.requested", ""}, {"fleet.reservation.cancelled", ""},
			{"rpt.export.requested", ""}, {"rpt.schedule.saved", ""}, {"org.lifecycle.closure_requested", ""}, {"org.organization.activated", ""}, {"idn.invitation.declined", ""},
			{"fiscal.checkout.started", ""}, {"fiscal.client.revoked", ""},
			{"subs.plan.vehicles_selected", ""}, {"support.import.approved", ""}, {"support.import.ended", ""}, {"unknown.action", ""},
		},
	} {
		for _, entry := range entries {
			if got := OriginOf(entry[0], entry[1]); got != want {
				t.Errorf("%s (%s) is %s, want %s", entry[0], entry[1], got, want)
			}
		}
	}
}
