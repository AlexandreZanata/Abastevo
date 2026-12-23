import SwiftUI
import AnpFuelCore

/// Terms precede both first-run entry points.
public struct TermsGateView: View {
    @ObservedObject var viewModel: AppStateViewModel
    @Environment(\.colorScheme) private var scheme
    @State private var hasReadSummary = false

    @State private var declined = false
    @State private var saveFailed = false

    public var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 16) {
                if declined {
                    Text(String(localized: "terms.declined"))
                        .font(.titleMedium)
                        .accessibilityAddTraits(.isHeader)
                    Button { declined = false } label: {
                        Text(String(localized: "terms.review_again")).frame(maxWidth: .infinity)
                    }
                    .buttonStyle(.abastevoFilled)
                } else {
                    termsContent
                }
            }
            .frame(maxWidth: 640, alignment: .leading)
            .padding(.horizontal, 16)
            .padding(.vertical, 24)
        }
        .frame(maxWidth: .infinity)
        .background(AbastevoTheme.screenBackground(scheme).ignoresSafeArea())
    }

    @ViewBuilder
    private var termsContent: some View {
        Text(String(localized: "android.terms_gate_title"))
            .font(.headlineMedium)
            .accessibilityAddTraits(.isHeader)
        Text(String(localized: "android.terms_gate_intro")).foregroundStyle(AbastevoTheme.muted(scheme))
        if viewModel.termsDocumentsChanged {
            Text(String(localized: "android.terms_gate_changed")).font(.titleSmall)
        }
        EnergiaCard {
            Text(String(localized: "android.terms_gate_point_purpose"))
            Text(String(localized: "android.terms_gate_point_community"))
            Text(String(localized: "android.terms_gate_point_privacy"))
            TermsDocumentLinks(includeDeletion: false)
            Text(TermsDocumentLinks.versions(TermsAcceptance.currentTerms, TermsAcceptance.currentPrivacy))
                .font(.bodySmall)
                .foregroundStyle(AbastevoTheme.muted(scheme))
        }
        .font(.bodyMedium)

        Button {
            hasReadSummary.toggle()
            if hasReadSummary { saveFailed = false }
        } label: {
            HStack(alignment: .top, spacing: 12) {
                AbIcon(hasReadSummary ? "check_box" : "check_box_outline_blank")
                    .foregroundStyle(hasReadSummary ? AbastevoTheme.primary(scheme) : AbastevoTheme.muted(scheme))
                Text(String(localized: "android.terms_gate_check"))
                    .multilineTextAlignment(.leading)
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
            .frame(minHeight: 48)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityRepresentation {
            Toggle(String(localized: "android.terms_gate_check"), isOn: $hasReadSummary)
        }
        Text(String(localized: "android.terms_gate_optional_note"))
            .font(.bodySmall)
            .foregroundStyle(AbastevoTheme.muted(scheme))
        if saveFailed {
            TermsFailureText(message: String(localized: "android.terms_gate_failed"))
        }
        Button {
            let ticked = hasReadSummary
            hasReadSummary = false
            if viewModel.acceptTerms(ticked: ticked) {
                IosHaptics.success()
            } else {
                saveFailed = true
            }
        } label: {
            Text(String(localized: "android.terms_gate_accept")).frame(maxWidth: .infinity)
        }
        .buttonStyle(.abastevoFilled)
        .disabled(!hasReadSummary)
        Button {
            hasReadSummary = false
            saveFailed = false
            declined = true
        } label: {
            Text(String(localized: "terms.decline"))
                .font(.labelLarge)
                .foregroundStyle(AbastevoTheme.accent(scheme))
                .frame(maxWidth: .infinity, minHeight: 48)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }
}

private struct TermsFailureText: View {
    let message: String
    @AccessibilityFocusState private var focused: Bool

    var body: some View {
        Text(message).foregroundStyle(AbastevoTheme.errorRed)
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
                if edition == nil {
                    AbIcon("open_in_new", size: 22)
                } else {
                    Image(systemName: "doc.text").accessibilityHidden(true)
                }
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
