import AnpFuelCore
import SwiftUI

// MARK: - Shared by the trip, expense and fueling decisions

/// The company's reason under its own title (Android `enterprise_review_reason_title`).
struct EnterpriseReviewReason: View {
    let reason: String

    var body: some View {
        if !reason.isEmpty {
            VStack(alignment: .leading, spacing: 0) {
                Text(String(localized: "android.enterprise_review_reason_title")).font(.labelLarge)
                Text(verbatim: reason).privacySensitive()
            }
            .accessibilityElement(children: .combine)
        }
    }
}

/// Who has to act now (B-BR-EMP-781). It appears only below a decision that the company gave.
struct EnterpriseNextStepLine: View {
    let step: EnterpriseReviewNextStep?

    var body: some View {
        if let step { Text(EnterpriseNextStepLine.words(step)).font(.titleSmall) }
    }

    private static func words(_ step: EnterpriseReviewNextStep) -> String {
        switch step {
        case .company: return String(localized: "android.enterprise_review_next_company")
        case .author: return String(localized: "android.enterprise_review_next_author")
        case .tripAuthor: return String(localized: "android.enterprise_review_next_author_trip")
        case .blocked: return String(localized: "android.enterprise_review_next_blocked")
        case .closed: return String(localized: "android.enterprise_review_next_closed")
        case .approved: return String(localized: "android.enterprise_review_next_approved")
        }
    }
}

/// What the last step did. A new value brings the page back to its top, as on Android.
struct EnterpriseSavedNotice: Equatable {
    let id = UUID()
    let text: String

    static var record: EnterpriseSavedNotice { EnterpriseSavedNotice(text: String(localized: "android.enterprise_trips_saved")) }
    static var photo: EnterpriseSavedNotice { EnterpriseSavedNotice(text: String(localized: "android.enterprise_receipts_saved")) }
}

/// Scrolls the page inside it to the view with the id `top` when the step changes.
struct EnterpriseStepScroll<Step: Equatable, Page: View>: View {
    let step: Step
    @ViewBuilder let page: () -> Page

    var body: some View {
        ScrollViewReader { proxy in
            page().onChange(of: step) { _, _ in proxy.scrollTo(EnterpriseStepTop.id, anchor: .top) }
        }
    }
}

enum EnterpriseStepTop {
    static let id = "enterprise-step-top"
}

/// The first lines of every trip page: what the logbook is, the lost connection and the last saved step.
struct EnterpriseTripPageNotices: View {
    let isOffline: Bool
    /// "Send now" did not reach the company, or its session ended.
    let sendFailed: Bool
    let saved: EnterpriseSavedNotice?

    var body: some View {
        Text(String(localized: "android.enterprise_trips_logbook_notice")).font(.bodySmall).id(EnterpriseStepTop.id)
        if isOffline { EnterpriseLiveText(String(localized: "android.enterprise_trips_send_offline")) }
        if sendFailed {
            EnterpriseLiveText(String(localized: "android.enterprise_trips_send_failed")).accessibilityIdentifier("enterprise-trip-feedback")
        } else if let saved {
            EnterpriseLiveText(saved.text).id(saved.id).accessibilityIdentifier("enterprise-trip-saved")
        }
    }
}

// MARK: - Company decision on a trip

enum EnterpriseTripReviewLabels {
    static func receipt(_ item: EnterpriseQueueItem?) -> String {
        switch item?.status {
        case .pending?, .exhausted?: return String(localized: "android.enterprise_trips_review_ready")
        case .accepted?: return String(localized: "android.enterprise_trips_review_awaiting")
        case .inReview?: return String(localized: "android.enterprise_trips_review_needs")
        case .rejected?: return String(localized: "android.enterprise_trips_review_refused")
        case nil: return String(localized: "android.enterprise_trips_review_not_ready")
        }
    }

    static func decision(_ state: EnterpriseTripAuthorReview.State) -> String {
        switch state {
        case .submitted: return String(localized: "android.enterprise_trips_review_awaiting")
        case .inReview: return String(localized: "android.enterprise_trips_review_checking")
        case .approved: return String(localized: "android.enterprise_trips_review_approved")
        case .returned: return String(localized: "android.enterprise_trips_review_returned")
        case .rejected: return String(localized: "android.enterprise_trips_review_rejected")
        }
    }
}

/// The decision that the driver asked for. It lives in memory only, for this exact account, company and trip, and as long
/// as the page of the trip.
@MainActor
final class EnterpriseTripReviewModel: ObservableObject {
    @Published private(set) var isReading = false
    @Published private(set) var error: String?
    @Published private var decision: EnterpriseTripAuthorReview?
    private var binding: EnterpriseTripReviewBinding?
    private var request: Task<Void, Never>?

    /// The decision on this exact submission, never on an earlier revision or another session.
    func shown(_ current: EnterpriseTripReviewBinding, revision: Int64) -> EnterpriseTripAuthorReview? {
        binding == current && decision?.revision == revision ? decision : nil
    }

    func check(_ current: EnterpriseTripReviewBinding, resubmit: Bool, enterprise: EnterpriseCoordinator) {
        guard request == nil else { return }
        if binding != current { decision = nil }
        binding = current
        error = nil
        isReading = true
        let previous = decision
        request = Task { [weak self] in
            var answer: EnterpriseTripAuthorReview?
            var failure: String?
            do {
                answer = try await enterprise.checkTripReview(current, previous: previous, resubmit: resubmit)
            } catch let refusal as AppValidationError {
                failure = refusal.message
            } catch {
                failure = String(localized: "android.enterprise_trips_review_unavailable")
            }
            guard let self, !Task.isCancelled, self.binding == current else { return }
            self.request = nil
            self.isReading = false
            self.error = failure
            if failure == nil { self.decision = answer }
        }
    }

    /// Another account, company or session never sees the answer.
    func keep(only current: EnterpriseTripReviewBinding?) {
        guard binding != current else { return }
        request?.cancel()
        request = nil
        binding = nil
        decision = nil
        error = nil
        isReading = false
    }
}

/// What the receipt of the submission proves and, once the company has it, its decision, the next step and the way back.
@MainActor
struct EnterpriseTripReviewLines: View {
    @ObservedObject var enterprise: EnterpriseCoordinator
    @ObservedObject var model: EnterpriseTripReviewModel
    let trip: EnterpriseTripRecord
    let addNote: (EnterpriseReturnedNoteRequest) -> Void

    var body: some View {
        let current = enterprise.tripReviewBinding(trip.id)
        VStack(alignment: .leading, spacing: 8) {
            if let current, let revision = enterprise.snapshot?.acceptedTripRevision(trip.id) {
                let shown = model.shown(current, revision: revision)
                answer(shown)
                if let shown, shown.state == .returned, enterprise.allowsTripResubmission {
                    correction(shown, current: current, revision: revision)
                }
                if model.isReading { ProgressView() }
                Button(String(localized: "android.enterprise_trips_review_refresh")) {
                    model.check(current, resubmit: false, enterprise: enterprise)
                }
                .disabled(model.isReading || enterprise.isOffline)
                .accessibilityIdentifier("enterprise-trip-review-refresh")
            } else {
                Text(EnterpriseTripReviewLabels.receipt(enterprise.snapshot?.latestTripSubmission(trip)))
            }
        }
        .onChange(of: current) { _, value in model.keep(only: value) }
    }

    @ViewBuilder
    private func answer(_ shown: EnterpriseTripAuthorReview?) -> some View {
        if let shown {
            EnterpriseLiveText(EnterpriseTripReviewLabels.decision(shown.state))
            if let time = EnterpriseValues.parseInstantMillis(shown.recordedAt) {
                Text(String(format: String(localized: "android.enterprise_trips_review_recorded"),
                            locale: Locale.current, shown.revision, EnterpriseLabels.dateTime(millis: time)))
                    .font(.bodySmall)
            }
            EnterpriseReviewReason(reason: shown.reason)
            EnterpriseNextStepLine(step: EnterpriseReviewNextStep.of(shown.state, canCorrect: enterprise.allowsTripResubmission))
        } else {
            Text(String(localized: "android.enterprise_trips_review_awaiting"))
        }
        if let error = model.error {
            EnterpriseLiveText(error)
        } else if shown == nil {
            Text(String(localized: "android.enterprise_trips_review_not_received"))
        }
    }

    /// The driver answers with a note; readings, times and the vehicle stay with the company.
    @ViewBuilder
    private func correction(_ shown: EnterpriseTripAuthorReview, current: EnterpriseTripReviewBinding, revision: Int64) -> some View {
        let waits = enterprise.snapshot?.hasUnconfirmedEntries(trip) == true
        Text(String(localized: "android.enterprise_review_trip_company_fixes")).font(.bodySmall)
        Button(String(localized: "android.enterprise_review_trip_note")) {
            addNote(EnterpriseReturnedNoteRequest(binding: current, review: shown))
        }
        .disabled(model.isReading)
        .accessibilityIdentifier("enterprise-trip-note")
        if waits { EnterpriseLiveText(String(localized: "android.enterprise_review_trip_entry_waiting")) }
        Button(String(localized: "android.enterprise_trips_review_resubmit")) {
            model.check(current, resubmit: true, enterprise: enterprise)
        }
        .buttonStyle(.abastevoWideFilled)
        .disabled(waits || model.isReading || revision >= 1_000_000 || enterprise.isOffline)
        .accessibilityIdentifier("enterprise-trip-resubmit")
    }
}

// MARK: - Note on a returned trip

/// The exact return that asked for the note.
struct EnterpriseReturnedNoteRequest: Identifiable {
    let id = UUID()
    let binding: EnterpriseTripReviewBinding
    let review: EnterpriseTripAuthorReview
}

/// B-BR-EMP-782: free text only; the form says the instant that the note declares.
@MainActor
struct EnterpriseReturnedNoteForm: View {
    @Environment(\.dismiss) private var dismiss
    @ObservedObject var enterprise: EnterpriseCoordinator
    let request: EnterpriseReturnedNoteRequest
    let onSaved: () -> Void
    @State private var text = ""
    @State private var error: String?

    var body: some View {
        NavigationStack {
            CardPage {
                FormCard(spacing: 8) {
                    Text(String(localized: "android.enterprise_review_trip_note_title"))
                        .font(.titleMedium)
                        .accessibilityAddTraits(.isHeader)
                    Text(String(localized: "android.enterprise_review_trip_note_time"))
                    FormField(String(localized: "android.enterprise_trips_event_text_note"), text: $text, axis: .vertical)
                    if let error { EnterpriseLiveText(error).enterpriseError() }
                    Button(String(localized: "android.enterprise_review_trip_note_save"), action: save)
                        .buttonStyle(.abastevoWideFilled)
                        .disabled(text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                        .accessibilityIdentifier("enterprise-trip-save-note")
                    Button(String(localized: "android.enterprise_trips_cancel")) { dismiss() }
                        .buttonStyle(.abastevoWideText)
                }
            }
            .rootPageTitle(String(localized: "android.enterprise_trips_title"))
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    PageBackButton { dismiss() }
                }
            }
        }
        .abastevoDefaults()
        // The form stays only while the return that asked for it is still the current one.
        .onChange(of: enterprise.tripReviewBinding(request.binding.tripId)) { _, value in
            if value != request.binding { dismiss() }
        }
    }

    private func save() {
        switch enterprise.addReturnedNote(request.binding, returning: request.review, text: text) {
        case .success:
            onSaved()
            dismiss()
        case .failure(let failure):
            error = failure.message
        }
    }
}
