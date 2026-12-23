import AnpFuelCore
import SwiftUI

public struct TrainingConsentSheetView: View {
    @Environment(\.dismiss) private var dismiss
    let model: TrainingConsentModel
    let onSignIn: () -> Void

    public var body: some View {
        NavigationStack {
            CardPage {
                TrainingConsentCard(model: model, onSignIn: onSignIn)
                PageSection(String(localized: "android.privacy_rights_heading")) {
                    Text(String(localized: "android.privacy_rights_body"))
                        .textSelection(.enabled)
                }
            }
            .rootPageTitle(String(localized: "privacy.ocr_training"))
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    PageBackButton { dismiss() }
                }
            }
        }
    }
}

/// The optional photo training: its document, the unticked box and the way back, all in one card.
struct TrainingConsentCard: View {
    @Environment(\.locale) private var locale
    @Environment(\.colorScheme) private var scheme
    @State private var showReader = false
    let model: TrainingConsentModel
    let onSignIn: () -> Void

    private var hasDocument: Bool { TrainingTermsContract.verifiedDigestMatches() }

    var body: some View {
        FormCard {
            Text(String(localized: "android.privacy_training_heading")).font(.titleMedium).accessibilityAddTraits(.isHeader)
            Text(String(localized: "android.privacy_training_unavailable"))
            Text(String(localized: "android.privacy_training_optional"))
            document
            if model.hasOwner {
                preferenceStatus
                if hasDocument, !model.confirmedGrant, !model.termsSuperseded, !model.isPendingRevocation { decision }
                withdrawal
            } else {
                Button(String(localized: "android.privacy_sign_in"), action: onSignIn).buttonStyle(.abastevoText)
            }
        }
        .task(id: model.reviewID) { model.refresh() }
        .onChange(of: model.reviewID) { _, _ in showReader = false }
        .sheet(isPresented: $showReader) {
            TrainingTermsReader(model: model)
                .id(model.reviewID)
        }
    }

    @ViewBuilder
    private var document: some View {
        if hasDocument {
            Text(String(localized: "android.privacy_terms_language"))
            Button(String(localized: "android.privacy_read_terms")) { showReader = true }
                .buttonStyle(.abastevoWideOutlined)
            Text(verbatim: TrainingTermsContract.version).font(.bodySmall)
        } else {
            Text(String(localized: "android.privacy_terms_unavailable"))
        }
    }

    @ViewBuilder
    private var decision: some View {
        // A tap always does something: before the whole document was shown it opens it.
        ConsentCheck(isOn: model.review?.checked == true) { checked in
            if model.review?.read == true { model.checkTerms(checked) } else { showReader = true }
        }
        .disabled(!model.canGrant)
        Button(String(localized: "android.privacy_confirm_preference")) { model.grant() }
            .buttonStyle(.abastevoWideFilled)
            .disabled(!model.canGrant || model.review?.canConfirm != true)
    }

    @ViewBuilder
    private var withdrawal: some View {
        Button(String(localized: "android.privacy_revoke_delete")) { model.revoke() }
            .buttonStyle(.abastevoWideOutlined)
            .disabled(model.isPendingRevocation)
        Text(String(localized: "android.privacy_deletion_receipt_note")).font(.bodySmall)
        Button(String(localized: "android.action_retry")) { model.refresh() }
            .buttonStyle(.abastevoText)
            .disabled(model.isBusy)
    }

    @ViewBuilder
    private var preferenceStatus: some View {
        if model.isPendingRevocation {
            Text(String(localized: "android.privacy_revocation_pending"))
        } else if model.isOffline {
            Text(String(localized: "android.privacy_offline"))
        } else if model.confirmedGrant {
            Text(String(localized: "android.privacy_preference_received"))
            if let version = model.status?.termsVersion ?? model.receipt?.termsVersion,
               let date = model.status?.decidedAt ?? model.receipt?.decidedAt {
                Text(String(
                    localized: "android.privacy_recorded_details",
                    defaultValue: "Terms \(version) · decision recorded by the server on \(date.formatted(.dateTime.year().month().day().hour().minute().locale(locale)))"
                ))
                .font(.bodySmall)
                .foregroundStyle(.secondary)
            }
        } else if model.receipt?.state == .revoked {
            Text(String(localized: "privacy.revocation_received"))
        } else if model.status != nil {
            Text(String(localized: "android.privacy_preference_off"))
        }
        if model.status?.needsRegrant == true || model.termsSuperseded {
            Text(String(localized: "android.training_consent_regrant"))
        }
        if let refusal = model.refusal, refusal != .termsOutdated {
            Text(message(for: refusal))
                .foregroundStyle(.secondary)
        }
        if model.isBusy {
            ProgressView()
                .accessibilityLabel(String(localized: "privacy.checking_preference"))
        }
    }

    private func message(for refusal: TrainingConsentError) -> String {
        switch refusal {
        case .signInRequired: return String(localized: "android.privacy_sign_in")
        case .termsOutdated: return String(localized: "android.training_consent_regrant")
        case .staleRevision, .conflict: return String(localized: "privacy.decision_conflict")
        case .invalid: return String(localized: "privacy.decision_invalid")
        case .offline: return String(localized: "android.privacy_offline")
        case .unavailable: return String(localized: "android.privacy_request_failed")
        case .localStorage: return String(localized: "privacy.decision_storage_failed")
        }
    }
}

/// Material's box and its text as one control; VoiceOver hears a switch.
private struct ConsentCheck: View {
    @Environment(\.colorScheme) private var scheme
    let isOn: Bool
    let change: (Bool) -> Void

    var body: some View {
        Button { change(!isOn) } label: {
            HStack(alignment: .top, spacing: 12) {
                AbIcon(isOn ? "check_box" : "check_box_outline_blank")
                    .foregroundStyle(isOn ? AbastevoTheme.primary(scheme) : AbastevoTheme.muted(scheme))
                Text(String(localized: "android.privacy_consent_check"))
                    .font(.bodyMedium)
                    .multilineTextAlignment(.leading)
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
            .frame(minHeight: 48)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityRepresentation {
            Toggle(String(localized: "android.privacy_consent_check"), isOn: Binding(get: { isOn }, set: change))
        }
    }
}

/// The complete document with the unticked box under it, always in sight as on Android.
private struct TrainingTermsReader: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(\.colorScheme) private var scheme
    @Environment(\.dynamicTypeSize) private var typeSize
    @State private var checked = false
    let model: TrainingConsentModel

    /// Large accessibility text would leave no room for the document above a fixed footer.
    private var scrollsFooter: Bool { typeSize.isAccessibilitySize }

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 16) {
                    Text(verbatim: TrainingTermsContract.fullTextPtBr)
                        .textSelection(.enabled)
                    Text(String(
                        localized: "android.privacy_digest",
                        defaultValue: "Document SHA-256: \(TrainingTermsContract.digestSha256)"
                    ))
                    .font(.bodySmall)
                    if scrollsFooter { footer }
                }
                .padding(.horizontal, 20)
                .padding(.vertical, 12)
                .frame(maxWidth: 680)
                .frame(maxWidth: .infinity)
            }
            .safeAreaInset(edge: .bottom, spacing: 0) {
                if !scrollsFooter {
                    footer
                        .padding(.horizontal, 20)
                        .padding(.vertical, 8)
                        .frame(maxWidth: 680)
                        .frame(maxWidth: .infinity)
                        .background(AbastevoTheme.screenBackground(scheme).ignoresSafeArea())
                }
            }
            .rootPageTitle(String(localized: "android.privacy_read_terms"))
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    PageBackButton { dismiss() }
                }
            }
        }
    }

    private var footer: some View {
        VStack(alignment: .leading, spacing: 8) {
            if model.canGrant {
                Text(String(localized: "android.privacy_modal_hint"))
                    .font(.bodySmall)
                    .foregroundStyle(AbastevoTheme.muted(scheme))
                ConsentCheck(isOn: checked) { checked = $0 }
                Button(String(localized: "android.privacy_accept_record"), action: confirm)
                    .buttonStyle(.abastevoWideFilled)
                    .disabled(!checked)
            }
            Button(String(localized: "android.privacy_finish_reading")) {
                model.finishReading()
                dismiss()
            }
            .buttonStyle(.abastevoText)
            .frame(maxWidth: .infinity)
        }
    }

    private func confirm() {
        guard checked, model.canGrant else { return }
        model.finishReading()
        model.checkTerms(true)
        model.grant()
        dismiss()
    }
}
