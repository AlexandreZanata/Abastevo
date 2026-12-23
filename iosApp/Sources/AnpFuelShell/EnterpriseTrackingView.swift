import AnpFuelCore
import SwiftUI

/// An explicit, read-only company action. Opening the page never asks for location or starts a trip session.
@MainActor
struct EnterpriseTrackingView: View {
    @ObservedObject var enterprise: EnterpriseCoordinator
    let company: EnterpriseActiveCompany
    @Environment(\.scenePhase) private var scene
    @State private var request: UUID?
    @State private var failure: EnterpriseAccessError?

    var body: some View {
        CardPage {
            if scene == .active, enterprise.canShowTrackingPolicy(for: company) {
                EnterpriseCompanyHeader(summary: company.summary)
                Text(String(localized: "android.enterprise_tracking_mine_now_inactive")).font(.titleSmall)
                Text(String(localized: "enterprise.tracking_off")).font(.bodySmall)
                EnterpriseTrackingNotice(policy: enterprise.trackingPolicy(for: company))
                FormCard(spacing: 8) {
                    Text(String(localized: "enterprise.tracking.policy")).font(.titleSmall).accessibilityAddTraits(.isHeader)
                    if let policy = enterprise.trackingPolicy(for: company) {
                        facts(policy)
                    }
                    if let failure {
                        EnterpriseLiveText(EnterpriseCoordinator.accessMessage(failure)).foregroundStyle(AbastevoTheme.errorRed)
                    }
                    if request != nil { ProgressView() }
                    Button(String(localized: "android.enterprise_tracking_policy_refresh")) {
                        failure = nil
                        request = UUID()
                    }
                    .buttonStyle(.abastevoWideFilled)
                    .disabled(request != nil || !enterprise.canReadTrackingPolicy)
                }
                NavigationLink(String(localized: "enterprise.tracking.privacy")) {
                    EnterpriseTrackingPrivacyView(enterprise: enterprise, company: company)
                }
                history
            } else {
                Text(String(localized: "android.enterprise_trips_unavailable"))
            }
        }
        .pageTitle(String(localized: "android.enterprise_tracking_mine_title"))
        .task(id: request) {
            guard let token = request, scene == .active else { return }
            do {
                try await enterprise.readTrackingPolicy(for: company)
            } catch {
                if !Task.isCancelled, token == request {
                    failure = EnterpriseCoordinator.accessError(error)
                }
            }
            if token == request { request = nil }
        }
        .onChange(of: scene) { _, phase in
            if phase != .active { request = nil; failure = nil }
        }
        .onDisappear { request = nil; failure = nil }
    }

    private struct Row: Identifiable {
        let id: String
        let vehicle: String
        let session: EnterpriseTrackingSession
    }

    private var historyRows: [Row] {
        guard let snapshot = enterprise.snapshot, snapshot.partition == company.partition,
              snapshot.membershipId == company.summary.membershipId, snapshot.enrollment == company.enrollment else { return [] }
        let trips = snapshot.trips.sorted { $0.startedAtMillis > $1.startedAtMillis }
        return trips.compactMap { trip in
            guard let session = trip.trackingHistory(partition: company.partition, membershipId: snapshot.membershipId,
                                                     enrollmentId: company.enrollment.enrollmentId) else { return nil }
            return Row(id: trip.id, vehicle: trip.assetLabel, session: session)
        }
    }

    @ViewBuilder private var history: some View {
        let rows = historyRows
        Text(String(localized: "android.enterprise_tracking_mine_sessions_title")).font(.titleMedium).accessibilityAddTraits(.isHeader)
        if rows.isEmpty {
            Text(String(localized: "android.enterprise_tracking_mine_empty"))
        }
        ForEach(rows) { row in
            FormCard(spacing: 8) {
                let vehicle = row.vehicle
                Text(String(localized: "android.enterprise_tracking_mine_session_vehicle", defaultValue: "Trip with \(vehicle)"))
                    .font(.titleSmall)
                if row.session.periods.isEmpty {
                    Text(String(localized: "android.enterprise_tracking_mine_session_never"))
                    if let first = row.session.history.first(where: { $0.cause == .permissionDenied || $0.cause == .notificationBlocked }),
                       let reason = first.cause { Text(cause(reason)) }
                }
                ForEach(Array(row.session.periods.enumerated()), id: \.offset) { _, part in
                    Text(part.precision == .approximate
                         ? String(localized: "android.enterprise_tracking_indicator_approximate")
                         : String(localized: "android.enterprise_tracking_indicator_precise")).font(.titleSmall)
                    interval(part.start, part.end)
                }
                ForEach(Array(row.session.interruptions.enumerated()), id: \.offset) { _, stop in
                    Divider()
                    Text(cause(stop.cause))
                    interval(stop.at, stop.end)
                }
                if let stats = enterprise.snapshot?.trackingBufferStats(tripId: row.id) {
                    EnterpriseTrackingStatsView(stats: stats)
                }
                EnterpriseTrackingReceipts(records: enterprise.snapshot?.trackingRecords(tripId: row.id) ?? [])
            }
        }
    }

    @ViewBuilder private func interval(_ start: String, _ end: String?) -> some View {
        if let from = EnterpriseValues.parseInstantMillis(start) {
            if let end, let to = EnterpriseValues.parseInstantMillis(end) {
                Text(localTime(from) + " – " + localTime(to)).font(.bodySmall)
            } else {
                Text(localTime(from)).font(.bodySmall)
            }
        }
    }

    private func cause(_ reason: EnterpriseTrackingSession.Cause) -> String {
        switch reason {
        case .permissionDenied: return String(localized: "android.enterprise_tracking_cause_permission_denied")
        case .notificationBlocked: return String(localized: "android.enterprise_tracking_cause_notification_blocked")
        case .permissionRevoked: return String(localized: "android.enterprise_tracking_cause_permission_revoked")
        case .deviceRestarted: return String(localized: "android.enterprise_tracking_cause_device_restarted")
        case .ownerChanged: return String(localized: "android.enterprise_tracking_cause_owner_changed")
        case .stoppedByDriver: return String(localized: "android.enterprise_tracking_cause_stopped_by_driver")
        case .processStopped: return String(localized: "android.enterprise_tracking_cause_process_stopped")
        case .tripPaused, .longStationary: return String(localized: "android.enterprise_tracking_state_suspended")
        default: return String(localized: "android.enterprise_tracking_cause_other")
        }
    }

    @ViewBuilder private func facts(_ policy: EnterpriseTrackingPolicy) -> some View {
        switch policy.mode {
        case .off: Text(String(localized: "android.enterprise_tracking_refusal_off"))
        case .optional: Text(String(localized: "android.enterprise_tracking_policy_optional"))
        case .expected: Text(String(localized: "android.enterprise_tracking_policy_expected"))
        }
        if let notice = policy.noticeVersion, let raw = policy.inForceAt, let instant = EnterpriseValues.parseInstantMillis(raw) {
            LabeledContent(String(localized: "enterprise.tracking.notice"), value: notice)
                .accessibilityIdentifier("company.tracking.notice")
            LabeledContent(String(localized: "enterprise.tracking.effective"), value: localTime(instant))
        }
        LabeledContent(String(localized: "enterprise.tracking.read"), value: localTime(policy.readAtMillis))
    }

    private func localTime(_ milliseconds: Int64) -> String {
        Date(timeIntervalSince1970: Double(milliseconds) / 1_000).formatted(date: .abbreviated, time: .shortened)
    }
}

/// What a tracked trip records, who sees it and for how long, with the policy last read (Android `MyTrackingPanel`).
private struct EnterpriseTrackingNotice: View {
    let policy: EnterpriseTrackingPolicy?

    var body: some View {
        FormCard(spacing: 8) {
            section(String(localized: "android.enterprise_tracking_mine_collected_title"),
                    String(localized: "android.enterprise_tracking_mine_collected"))
            section(String(localized: "android.enterprise_tracking_mine_not_collected_title"),
                    String(localized: "android.enterprise_tracking_mine_not_collected"))
            section(String(localized: "android.enterprise_tracking_mine_who_title"),
                    String(localized: "android.enterprise_tracking_mine_who"))
            section(String(localized: "android.enterprise_tracking_mine_retention_title"),
                    String(localized: "android.enterprise_tracking_mine_retention"))
            section(String(localized: "android.enterprise_tracking_mine_device_title"),
                    String(localized: "android.enterprise_tracking_mine_device"))
            Text(summary).font(.bodySmall)
        }
    }

    @ViewBuilder
    private func section(_ title: String, _ text: String) -> some View {
        Text(title).font(.titleSmall).accessibilityAddTraits(.isHeader)
        Text(text)
    }

    private var summary: String {
        guard let policy else { return String(localized: "android.enterprise_tracking_mine_policy_unknown") }
        let mode: String
        switch policy.mode {
        case .expected: mode = String(localized: "android.enterprise_tracking_mine_policy_expected")
        case .optional: mode = String(localized: "android.enterprise_tracking_mine_policy_optional")
        case .off: mode = String(localized: "android.enterprise_tracking_mine_policy_off")
        }
        return String(format: String(localized: "android.enterprise_tracking_mine_policy"), locale: Locale.current, mode, policy.noticeVersion ?? "-")
    }
}

/// The read-only explanation is available offline even before the first policy read.
@MainActor
private struct EnterpriseTrackingPrivacyView: View {
    @ObservedObject var enterprise: EnterpriseCoordinator
    let company: EnterpriseActiveCompany
    @Environment(\.scenePhase) private var scene

    var body: some View {
        CardPage {
            if scene == .active, enterprise.canShowTrackingPolicy(for: company) {
                EnterpriseCompanyHeader(summary: company.summary)
                Text(String(localized: "enterprise.tracking_off")).font(.bodySmall)
                PageSection(String(localized: "enterprise.tracking.when")) {
                    Text(String(localized: "enterprise.tracking.when.body"))
                }
                PageSection(String(localized: "enterprise.tracking.access")) {
                    Text(String(localized: "enterprise.tracking.access.body"))
                }
                PageSection(String(localized: "enterprise.tracking.retention")) {
                    Text(String(localized: "enterprise.tracking.retention.body"))
                }
                PageSection(String(localized: "enterprise.tracking.local")) {
                    Text(String(localized: "enterprise.tracking.local.body"))
                }
            } else {
                Text(String(localized: "android.enterprise_trips_unavailable"))
            }
        }
        .pageTitle(String(localized: "enterprise.tracking.privacy"))
    }
}

/// State is per command. An accepted start says nothing about a later interruption or finish.
@MainActor
struct EnterpriseTrackingReceipts: View {
    let records: [EnterpriseQueueItem]

    var body: some View {
        if !records.isEmpty {
            ForEach(records) { item in
                Divider()
                Text(label(item.operation.type)).font(.titleSmall)
                Text(EnterpriseLabels.delivery(item)).font(.bodySmall)
                    .accessibilityIdentifier("company.tracking.status." + item.operation.type)
                if item.status == .rejected {
                    Text(EnterpriseCoordinator.codeLabel(item.lastCode)).foregroundStyle(AbastevoTheme.errorRed)
                }
            }
        }
    }

    private func label(_ type: String) -> String {
        switch type {
        case "gps.session.start": return String(localized: "enterprise.tracking.step.start")
        case "gps.session.resume": return String(localized: "enterprise.tracking.step.resume")
        case "gps.session.interrupt": return String(localized: "enterprise.tracking.step.interrupt")
        case "gps.session.suspend": return String(localized: "enterprise.tracking.step.suspend")
        case "gps.session.reduce": return String(localized: "enterprise.tracking.step.reduce")
        case "gps.session.end": return String(localized: "enterprise.tracking.step.end")
        default: return String(localized: "android.enterprise_tracking_title")
        }
    }
}

/// Only counts and the times of interruptions leave the protected buffer for presentation.
@MainActor
struct EnterpriseTrackingStatsView: View {
    let stats: EnterpriseTrackingBufferStats

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            if stats.coarse {
                Text(String(localized: "android.enterprise_tracking_coarse_parts"))
            }
            if stats.pending > 0 || stats.totalBatches > 0 {
                Text(String(format: String(localized: "android.enterprise_tracking_pending"),
                            locale: Locale.current, Int64(stats.pending)))
                    .accessibilityIdentifier("company.tracking.fixes.pending")
                Text(String(format: String(localized: "android.enterprise_tracking_batches"), locale: Locale.current,
                            Int64(stats.acceptedBatches), Int64(stats.totalBatches - stats.acceptedBatches)))
                    .accessibilityIdentifier("company.tracking.batches")
            }
            ForEach(Array(stats.gaps.enumerated()), id: \.offset) { _, gap in
                Text(summary(gap))
            }
        }
        .font(.bodySmall)
        .privacySensitive()
    }

    private func summary(_ gap: EnterpriseTrackingBufferStats.Gap) -> String {
        let start = EnterpriseLabels.dateTime(millis: gap.start)
        let pattern: String
        if let end = gap.end {
            switch gap.reason {
            case .signalLost: pattern = String(localized: "android.enterprise_tracking_mine_gap_signal")
            case .providerDisabled: pattern = String(localized: "android.enterprise_tracking_mine_gap_provider")
            case .mockLocation: pattern = String(localized: "android.enterprise_tracking_mine_gap_mock")
            }
            return String(format: pattern, locale: Locale.current, start, EnterpriseLabels.dateTime(millis: end))
        }
        switch gap.reason {
        case .signalLost: pattern = String(localized: "android.enterprise_tracking_gap_signal_lost")
        case .providerDisabled: pattern = String(localized: "android.enterprise_tracking_gap_provider_disabled")
        case .mockLocation: pattern = String(localized: "android.enterprise_tracking_gap_mock_location")
        }
        return String(format: pattern, locale: Locale.current, start)
    }
}
