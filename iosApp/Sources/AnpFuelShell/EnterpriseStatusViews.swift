import AnpFuelCore
import SwiftUI

// MARK: - Company status

enum EnterpriseStatusLabels {
    static func title(_ status: EnterpriseOrganizationStatus?) -> String {
        switch status?.state {
        case .suspended?: return String(localized: "android.enterprise_context_suspended")
        case .archived?: return String(localized: "android.enterprise_context_archived")
        case .pendingSetup?: return String(localized: "android.enterprise_context_setup")
        case .active?, nil: return String(localized: "android.enterprise_context_confirmed")
        }
    }

    static func reason(_ reason: EnterpriseSuspensionReason) -> String {
        switch reason {
        case .billing: return String(localized: "android.enterprise_context_reason_billing")
        case .terms: return String(localized: "android.enterprise_context_reason_terms")
        case .security: return String(localized: "android.enterprise_context_reason_security")
        case .legal: return String(localized: "android.enterprise_context_reason_legal")
        case .ownerRequest: return String(localized: "android.enterprise_context_reason_owner")
        }
    }
}

/// Why the company takes no new work, what still works and when this device last asked (B-BR-EMP-171).
struct EnterpriseStatusNotice: View {
    let status: EnterpriseOrganizationStatus
    let observedAtMillis: Int64?

    var body: some View {
        if let reason = status.reason {
            Text(EnterpriseStatusLabels.reason(reason))
        }
        if status.state == .suspended {
            Text(String(localized: "android.enterprise_context_finish"))
        }
        Text(String(localized: "android.enterprise_context_pending_help"))
        if let observedAtMillis {
            let time = EnterpriseLabels.dateTime(millis: observedAtMillis)
            Text(String(localized: "android.enterprise_context_checked", defaultValue: "Last checked on this device: \(time)"))
                .font(.bodySmall)
        }
    }
}

/// B-BR-EMP-644: the company that suspended this access is named, and nothing here can open it.
struct EnterpriseSuspendedAccessCard: View {
    let name: String

    var body: some View {
        FormCard(spacing: 4) {
            Text(name).font(.titleMedium)
            Text(String(localized: "android.enterprise_context_access_suspended"))
        }
        .accessibilityElement(children: .combine)
    }
}

/// The company and its restriction at the top of each company page.
struct EnterpriseCompanyHeader: View {
    let summary: EnterpriseContextSummary

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(summary.name)
                .font(.titleMedium)
                .lineLimit(2)
                .accessibilityAddTraits(.isHeader)
            if !summary.offersNewWork {
                Text(EnterpriseStatusLabels.title(summary.status))
                    .font(.labelLarge)
                    .enterpriseError()
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }
}

// MARK: - Record delivery

/// Delivery state of one record and, when the company holds or refuses it, why.
struct EnterpriseSyncLines: View {
    let item: EnterpriseQueueItem

    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            let state = EnterpriseLabels.delivery(item)
            Text(String(localized: "android.enterprise_trips_record_status", defaultValue: "Sync: \(state)")).font(.labelLarge)
            if let code = item.lastCode, item.status == .inReview || item.status == .rejected {
                let reason = EnterpriseCoordinator.codeLabel(code)
                Text(String(localized: "android.enterprise_trips_reason", defaultValue: "Reason: \(reason)"))
            }
        }
        .accessibilityElement(children: .combine)
    }
}

private struct EnterpriseErrorColour: ViewModifier {
    @Environment(\.colorScheme) private var scheme

    func body(content: Content) -> some View {
        content.foregroundStyle(AbastevoTheme.error(scheme))
    }
}

extension View {
    /// The error colour of the theme, which is lighter on dark cards.
    func enterpriseError() -> some View { modifier(EnterpriseErrorColour()) }
}

/// The records on this device cannot be shown now. A new check of the account and company, and of the records kept here,
/// is the only way on.
struct EnterpriseRetryCard: View {
    let message: String
    let retryTitle: String
    let retry: () -> Void

    var body: some View {
        FormCard(spacing: 8) {
            Text(message)
            Button(retryTitle, action: retry).buttonStyle(.abastevoWideFilled)
        }
    }
}

/// The photos of one record, each with its own state (Android `AttachmentRows`).
struct EnterprisePhotoRows: View {
    let photos: [EnterpriseAttachmentItem]
    var orphan = false

    var body: some View {
        if !photos.isEmpty {
            Text(String(localized: "android.enterprise_receipts_photos")).font(.labelLarge)
            ForEach(photos) { photo in
                VStack(alignment: .leading, spacing: 0) {
                    Text(String(format: String(localized: "android.enterprise_receipts_photo_status"), locale: Locale.current,
                                Int64(number(photo)), EnterpriseCoordinator.attachmentLabel(photo, orphan: orphan)))
                    if let reason = EnterpriseCoordinator.attachmentReason(photo) {
                        Text(String(localized: "android.enterprise_receipts_reason", defaultValue: "Reason: \(reason)"))
                    }
                }
                .accessibilityElement(children: .combine)
            }
        }
    }

    private func number(_ photo: EnterpriseAttachmentItem) -> Int {
        (photos.firstIndex { $0.id == photo.id } ?? 0) + 1
    }
}

extension EnterpriseLabels {
    /// The delivery words Android uses. The company's decision on a held record names itself, and an attempt
    /// that failed also says how many there were.
    @MainActor
    static func delivery(_ item: EnterpriseQueueItem) -> String {
        let code = EnterpriseCoordinator.codeLabel(item.lastCode)
        switch (item.status, item.resolution?.outcome) {
        case (_, .accepted?): return String(localized: "android.enterprise_sync_review_accepted")
        case (_, .refused?): return String(localized: "android.enterprise_sync_review_refused")
        case (.pending, _) where item.attempts > 0:
            return String(localized: "enterprise.queue.waiting_retry", defaultValue: "Waiting to retry (attempts: \(item.attempts.formatted())) · \(code)")
        case (.exhausted, _):
            return String(localized: "enterprise.queue.paused", defaultValue: "Sending paused. Attempts: \(item.attempts.formatted()) · \(code)")
        default: return group(item.status)
        }
    }

    static func group(_ status: EnterpriseQueueStatus) -> String {
        switch status {
        case .pending, .exhausted: return String(localized: "android.enterprise_sync_saved")
        case .accepted: return String(localized: "android.enterprise_sync_accepted")
        case .inReview: return String(localized: "android.enterprise_sync_review")
        case .rejected: return String(localized: "android.enterprise_sync_rejected")
        }
    }

    /// Exact reais without a thousands separator, so the same text can be edited.
    static func reais(_ cents: Int64) -> String {
        let separator = Locale.current.decimalSeparator == "," ? "," : "."
        let fraction = cents % 100
        return String(cents / 100) + separator + (fraction < 10 ? "0" : "") + String(fraction)
    }

    static func reading(_ kind: EnterpriseMeterKind, value: Int64) -> String {
        switch kind {
        case .odometer:
            let text = LedgerUnits.formatScaled(value, fractionDigits: 3, locale: .current)
            return String(localized: "android.enterprise_trips_reading_km", defaultValue: "\(text) km")
        case .hourMeter:
            // Hundredths of an hour, rounded down as on Android.
            let text = LedgerUnits.formatScaled(value / 36, fractionDigits: 2, locale: .current)
            return String(localized: "android.enterprise_trips_reading_hours", defaultValue: "\(text) h")
        }
    }

    static func reading(_ evidence: EnterpriseMeterEvidence) -> String {
        switch evidence {
        case .reading(_, _, let kind, _, let value, _):
            return reading(kind, value: value)
        case .missing(let reason):
            return String(localized: "android.enterprise_trips_reading_absent_reason", defaultValue: "No reading: \(reason)")
        }
    }

    static func meter(_ kind: EnterpriseMeterKind) -> String {
        switch kind {
        case .odometer: return String(localized: "android.enterprise_trips_meter_odometer")
        case .hourMeter: return String(localized: "android.enterprise_trips_meter_hours")
        }
    }

    static func checklistTitle(_ context: String) -> String {
        if context == "DEPARTURE" { return String(localized: "android.enterprise_checklists_departure_title") }
        return String(localized: "android.enterprise_checklists_title") + " · " + checklistContext(context)
    }

    static func checklistOutcome(_ outcome: EnterpriseChecklistOutcome) -> String {
        switch outcome {
        case .completedOk: return String(localized: "android.enterprise_checklists_outcome_ok")
        case .completedWithIssues: return String(localized: "android.enterprise_checklists_outcome_issues")
        case .blocking: return String(localized: "android.enterprise_checklists_outcome_blocking")
        }
    }

    static func checklistContext(_ context: String) -> String {
        switch context {
        case "DEPARTURE": return String(localized: "android.enterprise_checklists_context_departure")
        case "RETURN": return String(localized: "android.enterprise_checklists_context_return")
        default: return String(localized: "android.enterprise_checklists_context_ad_hoc")
        }
    }
}
