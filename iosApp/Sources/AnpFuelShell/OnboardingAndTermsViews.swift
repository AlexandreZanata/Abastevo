import SwiftUI
import AnpFuelCore

/// Terms precede both first-run entry points.
public struct TermsGateView: View {
    @ObservedObject var viewModel: AppStateViewModel
    @Environment(\.colorScheme) private var scheme
    @ScaledMetric(relativeTo: .body) private var textScale: CGFloat = 1
    @State private var hasReadSummary = false
    @State private var declined = false
    @State private var saveFailed = false
    @State private var textBottom: CGFloat = 0
    @State private var textLimit: CGFloat = 0

    public var body: some View {
        GeometryReader { box in
            Group {
                if declined {
                    ScrollView { refusal }
                } else if box.size.height >= 560 * textScale {
                    // With room for the links above them, the tick and the actions stay in view while the text scrolls.
                    pinned
                } else {
                    ScrollView {
                        summary
                        decision
                    }
                }
            }
            .frame(maxWidth: 560)
            .padding(.horizontal, 16)
            .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .top)
        }
        .foregroundStyle(AbastevoTheme.primary(scheme))
        .background(AbastevoTheme.screenBackground(scheme).ignoresSafeArea())
    }

    /// An iOS app cannot close itself, so refusing leads here.
    private var refusal: some View {
        VStack(alignment: .leading, spacing: 16) {
            Text(String(localized: "terms.declined")).font(.titleMedium).accessibilityAddTraits(.isHeader)
            Button(String(localized: "terms.review_again")) { declined = false }.buttonStyle(.abastevoWideFilled)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(.vertical, 24)
    }

    private var pinned: some View {
        VStack(spacing: 0) {
            ScrollView {
                summary.onGeometryChange(for: CGFloat.self) { $0.frame(in: .global).maxY } action: { textBottom = $0 }
            }
            .onGeometryChange(for: CGFloat.self) { $0.frame(in: .global).maxY } action: { textLimit = $0 }
            // Text continues under the line; without it the card looks cut by mistake.
            RowDivider().opacity(textBottom > textLimit + 1 ? 1 : 0)
            decision
        }
    }

    private var summary: some View {
        VStack(alignment: .leading, spacing: 16) {
            Text(String(localized: "android.terms_gate_title")).font(.headlineMedium).accessibilityAddTraits(.isHeader)
            Text(String(localized: "android.terms_gate_intro")).font(.bodyLarge).foregroundStyle(AbastevoTheme.muted(scheme))
            if viewModel.termsDocumentsChanged {
                Text(String(localized: "android.terms_gate_changed")).font(.bodyLarge).foregroundStyle(WarningColors.accent(scheme))
            }
            documents
            Text(String(localized: "android.terms_gate_optional_note"))
                .font(.bodySmall)
                .foregroundStyle(AbastevoTheme.muted(scheme))
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(.top, 24)
        .padding(.bottom, 16)
    }

    private var documents: some View {
        VStack(alignment: .leading, spacing: 12) {
            TermsDocumentLinks(includeDeletion: false)
            Text(String(localized: "android.terms_gate_point_purpose"))
            Text(String(localized: "android.terms_gate_point_community"))
            Text(String(localized: "android.terms_gate_point_privacy"))
            Text(TermsDocumentLinks.versions(TermsAcceptance.currentTerms, TermsAcceptance.currentPrivacy))
                .font(.bodySmall)
                .foregroundStyle(AbastevoTheme.muted(scheme))
        }
        .font(.bodyMedium)
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(16)
        .background(AbastevoTheme.cardBackground(scheme))
        .abastevoCardOutline(AbastevoTheme.cardBorder(scheme))
    }

    private var decision: some View {
        VStack(alignment: .leading, spacing: 8) {
            tick
            if saveFailed { TermsFailureText(message: String(localized: "android.terms_gate_failed")) }
            Button(String(localized: "android.terms_gate_accept"), action: accept)
                .buttonStyle(.abastevoWideFilled)
                .disabled(!hasReadSummary)
            Button(String(localized: "terms.decline")) {
                hasReadSummary = false
                saveFailed = false
                declined = true
            }
            .buttonStyle(.abastevoWideText)
        }
        .padding(.bottom, 16)
    }

    private var tick: some View {
        Button {
            hasReadSummary.toggle()
            if hasReadSummary { saveFailed = false }
        } label: {
            HStack(alignment: .top, spacing: 12) {
                AbIcon(hasReadSummary ? "check_box" : "check_box_outline_blank")
                    .foregroundStyle(hasReadSummary ? AbastevoTheme.primary(scheme) : AbastevoTheme.muted(scheme))
                Text(String(localized: "android.terms_gate_check"))
                    .font(.bodyLarge)
                    .multilineTextAlignment(.leading)
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
            .padding(.vertical, 8)
            .frame(minHeight: 48)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityRepresentation {
            Toggle(String(localized: "android.terms_gate_check"), isOn: $hasReadSummary)
        }
    }

    private func accept() {
        let ticked = hasReadSummary
        hasReadSummary = false
        if viewModel.acceptTerms(ticked: ticked) { IosHaptics.success() } else { saveFailed = true }
    }
}

private struct TermsFailureText: View {
    @Environment(\.colorScheme) private var scheme
    let message: String
    @AccessibilityFocusState private var focused: Bool

    var body: some View {
        Text(message).font(.bodyMedium).foregroundStyle(AbastevoTheme.error(scheme))
            .textSelection(.enabled)
            .accessibilityFocused($focused)
            .onAppear { focused = true }
    }
}

private struct TermsDocumentLinks: View {
    @Environment(\.openURL) private var openURL
    @Environment(\.colorScheme) private var scheme
    @State private var failedAddress: String?
    @State private var selected: PublishedDocuments.Article?
    let includeDeletion: Bool

    static func versions(_ terms: String, _ privacy: String) -> String {
        String(format: String(localized: "android.terms_gate_versions"), terms, privacy)
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            document(String(localized: "android.terms_gate_read_terms"), "https://abastevo.com.br/termos/",
                     edition: PublishedDocuments.current?.terms)
            document(String(localized: "android.terms_gate_read_privacy"), "https://abastevo.com.br/privacidade/",
                     edition: PublishedDocuments.current?.privacy)
            if includeDeletion {
                document(String(localized: "android.privacy_external_deletion"), "https://abastevo.com.br/excluir-conta/")
            }
            if let failedAddress {
                TermsFailureText(message: String(format: String(localized: "android.terms_gate_open_failed"), failedAddress))
            }
        }
        .sheet(item: $selected) { article in
            DocumentReader(article: article)
        }
    }

    private func document(_ title: String, _ address: String, edition: PublishedDocuments.Article? = nil) -> some View {
        Button {
            failedAddress = nil
            if let edition {
                selected = edition
                return
            }
            guard let url = URL(string: address) else {
                failedAddress = address
                return
            }
            openURL(url) { accepted in
                if !accepted { failedAddress = address }
            }
        } label: {
            HStack(spacing: 8) {
                Text(title)
                    .font(.labelLarge)
                    .multilineTextAlignment(.leading)
                    .frame(maxWidth: .infinity, alignment: .leading)
                AbIcon("open_in_new")
            }
            .foregroundStyle(AbastevoTheme.accent(scheme))
            .padding(.horizontal, 12)
            .frame(minHeight: 48)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(edition == nil ? .isLink : [])
    }
}

extension View {
    func historicalWeekConfirmation(_ pending: Binding<AnpSurveyCatalogEntry?>,
                                    confirm: @escaping (AnpSurveyCatalogEntry) -> Void) -> some View {
        alert(String(localized: "android.week_picker_confirm_title"), isPresented: Binding(
            get: { pending.wrappedValue != nil },
            set: { if !$0 { pending.wrappedValue = nil } }
        ), presenting: pending.wrappedValue) { entry in
            Button(String(localized: "android.week_picker_download_week")) { confirm(entry) }
            Button(String(localized: "android.action_cancel"), role: .cancel) {}
        } message: { entry in
            let question = String(localized: "android.week_picker_confirm_message", defaultValue: "Download and import ANP data for \(AnpWeekText.range(entry.week))? This may take a few minutes.")
            let note = entry.operationalNote.map { String(localized: "android.week_picker_operational_note", defaultValue: "Note: \($0)") }
            Text([question, note].compactMap { $0 }.joined(separator: "\n\n"))
        }
    }
}

public struct PrivacyDocumentSheet: View {
    @Environment(\.dismiss) private var dismiss
    @ObservedObject var viewModel: AppStateViewModel
    @State private var confirming = false
    @State private var removalFailed = false

    public var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 16) {
                    Text(String(localized: "privacy.controller")).font(.titleSmall)
                    Text(String(localized: "privacy.policy_summary"))
                    if let record = viewModel.acceptedTerms {
                        acceptanceCard(record)
                    }
                    EnergiaCard {
                        Text(String(localized: "android.privacy_rights_heading"))
                            .font(.titleMedium).accessibilityAddTraits(.isHeader)
                        Text(String(localized: "android.privacy_rights_body")).textSelection(.enabled)
                        Button(String(localized: "privacy.ocr_consent")) {
                            viewModel.activeSheet = .trainingConsent
                        }
                    }
                }
                .frame(maxWidth: 640, alignment: .leading)
                .padding(20)
            }
            .rootPageTitle(String(localized: "privacy.policy_title"))
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    PageBackButton { dismiss() }
                }
            }
            .alert(String(localized: "android.terms_revoke_title"), isPresented: $confirming) {
                Button(String(localized: "android.terms_revoke_confirm"), role: .destructive) {
                    removalFailed = !viewModel.revokeTerms()
                }
                Button(String(localized: "android.action_cancel"), role: .cancel) {}
            } message: {
                Text(String(localized: "android.terms_revoke_body"))
            }
        }
    }

    private func acceptanceCard(_ record: TermsAcceptance) -> some View {
        let local = Date(timeIntervalSince1970: TimeInterval(record.acceptedAtMillis) / 1_000)
            .formatted(date: .abbreviated, time: .shortened)
        return EnergiaCard {
            Text(String(localized: "android.terms_record_heading"))
                .font(.titleMedium).accessibilityAddTraits(.isHeader)
            Text(String(format: String(localized: "android.terms_record_accepted"), local))
            Text(TermsDocumentLinks.versions(record.termsVersion, record.privacyVersion))
                .font(.bodySmall).foregroundStyle(.secondary)
            TermsDocumentLinks(includeDeletion: true)
            Button(String(localized: "android.terms_revoke"), role: .destructive) {
                removalFailed = false
                confirming = true
            }
            .buttonStyle(.abastevoOutlined)
            if removalFailed {
                TermsFailureText(message: String(localized: "android.terms_revoke_failed"))
            }
        }
    }
}
