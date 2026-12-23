import AnpFuelCore
import SwiftUI

private enum PrivacyLook {
    static func green(_ scheme: ColorScheme) -> Color { scheme == .dark ? Color(hex: 0x4ADE80) : Color(hex: 0x0E7A43) }
    static func dot(_ scheme: ColorScheme) -> Color { scheme == .dark ? Color(hex: 0x4ADE80) : Color(hex: 0x157A3A) }
}

/// Community guarantees, documents and their acceptance, rights and deletion, and the optional photo consent.
public struct PrivacyDocumentSheet: View {
    @Environment(\.dismiss) private var dismiss
    @ObservedObject var viewModel: AppStateViewModel
    @State private var showsRights = false

    public var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 14) {
                    section(String(localized: "android.privacy_section_community")) { PrivacyGuarantees() }
                    section(String(localized: "android.privacy_section_documents")) { PrivacyDocuments(viewModel: viewModel) }
                    section(String(localized: "android.privacy_section_account_data")) { PrivacyAccountData { showsRights = true } }
                    TrainingConsentCard(model: viewModel.trainingConsent) { viewModel.activeSheet = .auth }
                }
                .frame(maxWidth: 640, alignment: .leading)
                .frame(maxWidth: .infinity)
                .padding(.horizontal, 16)
                .padding(.vertical, 12)
            }
            .rootPageTitle(String(localized: "android.privacy_screen_title"))
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    PageBackButton { dismiss() }
                }
            }
            .sheet(isPresented: $showsRights) {
                PrivacyRightsSheet()
                    .presentationDetents([.medium, .large])
                    .presentationDragIndicator(.visible)
            }
        }
    }

    private func section<Content: View>(_ title: String, @ViewBuilder content: @escaping () -> Content) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            SectionTitle(text: title)
            MenuCard(content: content)
        }
    }
}

private struct PrivacyDivider: View {
    var body: some View { RowDivider().opacity(0.55) }
}

private struct PrivacyGuarantees: View {
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        bullet(String(localized: "android.privacy_bullet_location"))
        PrivacyDivider()
        bullet(String(localized: "android.privacy_bullet_photos"))
        PrivacyDivider()
        bullet(String(localized: "android.privacy_bullet_ranking"))
    }

    private func bullet(_ text: String) -> some View {
        HStack(spacing: 12) {
            Circle().fill(PrivacyLook.dot(scheme)).frame(width: 7, height: 7).accessibilityHidden(true)
            Text(text).font(.bodyMedium).frame(maxWidth: .infinity, alignment: .leading)
        }
        .padding(.horizontal, 16)
        .padding(.vertical, 10)
    }
}

/// Title, an optional edition and an icon; the whole line is the button.
private struct PrivacyRow: View {
    @Environment(\.colorScheme) private var scheme
    let title: String
    var edition: String?
    var icon = "open_in_new"
    var iconTint: Color?
    var titleTint: Color?
    var titleWeight = Font.Weight.semibold
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            HStack(spacing: 12) {
                Text(title)
                    .font(.bodyLarge.weight(titleWeight))
                    .foregroundStyle(titleTint ?? AbastevoTheme.primary(scheme))
                    .multilineTextAlignment(.leading)
                    .frame(maxWidth: .infinity, alignment: .leading)
                if let edition { Text(edition).font(.bodySmall).foregroundStyle(AbastevoTheme.muted(scheme)) }
                AbIcon(icon, size: 20).foregroundStyle(iconTint ?? PrivacyLook.green(scheme))
            }
            .padding(.horizontal, 16)
            .padding(.vertical, 11)
            .frame(minHeight: 48)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }
}

private struct PrivacyErrorText: View {
    @Environment(\.colorScheme) private var scheme
    let text: String
    @AccessibilityFocusState private var focused: Bool

    var body: some View {
        Text(text)
            .font(.bodySmall)
            .foregroundStyle(AbastevoTheme.error(scheme))
            .textSelection(.enabled)
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(.horizontal, 16)
            .padding(.vertical, 8)
            .accessibilityFocused($focused)
            .onAppear { focused = true }
    }
}

/// The published documents open inside the app from the bundled edition; without one the site opens.
private struct PrivacyDocuments: View {
    @Environment(\.openURL) private var openURL
    @ObservedObject var viewModel: AppStateViewModel
    @State private var article: PublishedDocuments.Article?
    @State private var failure: String?
    @State private var confirming = false
    @State private var removalFailed = false

    var body: some View {
        VStack(spacing: 0) {
            let record = viewModel.acceptedTerms
            PrivacyRow(title: String(localized: "android.privacy_doc_policy_title"), edition: edition(record?.privacyVersion)) {
                open(PublishedDocuments.current?.privacy, PublicWebLinks.privacy) {
                    String(format: String(localized: "android.privacy_document_open_failed"), $0)
                }
            }
            .accessibilityIdentifier("privacy.policy")
            PrivacyDivider()
            PrivacyRow(title: String(localized: "android.privacy_doc_terms_title"), edition: edition(record?.termsVersion)) {
                open(PublishedDocuments.current?.terms, PublicWebLinks.terms) {
                    String(format: String(localized: "android.terms_gate_open_failed"), $0)
                }
            }
            .accessibilityIdentifier("privacy.terms")
            if let record {
                PrivacyDivider()
                PrivacyAcceptance(record: record) {
                    removalFailed = false
                    confirming = true
                }
            }
            if let failure { PrivacyErrorText(text: failure) }
            if removalFailed { PrivacyErrorText(text: String(localized: "android.terms_revoke_failed")) }
        }
        .sheet(item: $article) { DocumentReader(article: $0) }
        .alert(String(localized: "android.terms_revoke_title"), isPresented: $confirming) {
            Button(String(localized: "android.terms_revoke_confirm"), role: .destructive) {
                removalFailed = !viewModel.revokeTerms()
            }
            Button(String(localized: "android.action_cancel"), role: .cancel) {}
        } message: {
            Text(String(localized: "android.terms_revoke_body"))
        }
    }

    private func edition(_ version: String?) -> String? {
        guard let version, !version.isEmpty else { return nil }
        return "v" + version
    }

    private func open(_ edition: PublishedDocuments.Article?, _ site: URL?, message: @escaping (String) -> String) {
        failure = nil
        if let edition {
            article = edition
        } else if let site {
            openURL(site) { accepted in
                if !accepted { failure = message(site.absoluteString) }
            }
        }
    }
}

private struct PrivacyAcceptance: View {
    @Environment(\.colorScheme) private var scheme
    let record: TermsAcceptance
    let revoke: () -> Void

    var body: some View {
        HStack(spacing: 8) {
            AbIcon("check", size: 18).foregroundStyle(PrivacyLook.green(scheme))
            VStack(alignment: .leading, spacing: 2) {
                Text(String(localized: "android.privacy_terms_accepted_title")).font(.text(13.5, bold: true))
                Text(acceptedAt).font(.bodySmall).foregroundStyle(AbastevoTheme.muted(scheme))
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            .accessibilityElement(children: .combine)
            Button(action: revoke) {
                Text(String(localized: "android.privacy_terms_revoke_short"))
                    .font(.text(13.5).weight(.semibold))
                    .foregroundStyle(PrivacyLook.green(scheme))
                    .padding(.horizontal, 8)
                    .frame(minHeight: 44)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityIdentifier("privacy.revoke")
        }
        .padding(.leading, 16)
        .padding(.trailing, 8)
        .padding(.vertical, 6)
    }

    private var acceptedAt: String {
        Date(timeIntervalSince1970: TimeInterval(record.acceptedAtMillis) / 1_000).formatted(date: .abbreviated, time: .shortened)
    }
}

private struct PrivacyAccountData: View {
    @Environment(\.openURL) private var openURL
    @Environment(\.colorScheme) private var scheme
    @State private var failure: String?
    let showRights: () -> Void

    var body: some View {
        VStack(spacing: 0) {
            PrivacyRow(
                title: String(localized: "android.privacy_rights_heading"), icon: "chevron_right",
                iconTint: AbastevoTheme.muted(scheme), action: showRights
            )
            .accessibilityIdentifier("privacy.rights")
            PrivacyDivider()
            PrivacyRow(
                title: String(localized: "android.privacy_external_deletion"),
                iconTint: AbastevoTheme.error(scheme), titleTint: AbastevoTheme.error(scheme), titleWeight: .medium,
                action: openDeletionGuide
            )
            .accessibilityAddTraits(.isLink)
            if let failure { PrivacyErrorText(text: failure) }
        }
    }

    private func openDeletionGuide() {
        failure = nil
        guard let site = PublicWebLinks.deletionGuide else { return }
        openURL(site) { accepted in
            if !accepted {
                failure = String(format: String(localized: "android.privacy_document_open_failed"), site.absoluteString)
            }
        }
    }
}

/// The rights and how to use them, then who controls the data and the short policy.
private struct PrivacyRightsSheet: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 16) {
                Text(String(localized: "android.privacy_rights_heading"))
                    .font(.headlineSmall)
                    .accessibilityAddTraits(.isHeader)
                Group {
                    Text(String(localized: "android.privacy_rights_body"))
                    Text(String(localized: "privacy.controller"))
                    Text(String(localized: "privacy.policy_summary"))
                }
                .font(.bodyMedium)
                .foregroundStyle(AbastevoTheme.muted(scheme))
                .textSelection(.enabled)
                Button(String(localized: "android.feed_close")) { dismiss() }
                    .buttonStyle(.abastevoWideOutlined)
                    .accessibilityIdentifier("privacy.rights.close")
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(24)
        }
        .abastevoDefaults()
        .background(AbastevoTheme.cardBackground(scheme).ignoresSafeArea())
    }
}
