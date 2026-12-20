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
                PageSection(String(localized: "android.enterprise_tracking_title")) {
                    HStack(alignment: .firstTextBaseline) {
                        Image(systemName: "location.slash").accessibilityHidden(true)
                        Text(String(localized: "android.enterprise_tracking_mine_now_inactive")).font(.titleSmall)
                    }
                    Text(String(localized: "enterprise.tracking_off")).font(.bodySmall)
                }
                PageSection(String(localized: "enterprise.tracking.policy")) {
                    if let policy = enterprise.trackingPolicy(for: company) {
                        facts(policy)
                    } else {
                        Text(String(localized: "android.enterprise_tracking_mine_policy_unknown"))
                    }
                    if let failure {
                        Text(EnterpriseCoordinator.accessMessage(failure)).foregroundStyle(AbastevoTheme.errorRed)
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
