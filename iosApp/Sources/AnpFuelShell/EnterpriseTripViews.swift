import AnpFuelCore
import SwiftUI

// MARK: - Labels

enum EnterpriseTripLabels {
    static func state(_ trip: EnterpriseTripRecord, in snapshot: EnterprisePartitionSnapshot) -> String {
        if snapshot.queue.first(where: { $0.id == trip.startOperationId })?.status == .rejected {
            return String(localized: "android.enterprise_trips_start_refused_local")
        }
        return EnterpriseTripLifecycleLabels.state(trip.localState)
    }

    static func event(_ type: EnterpriseTripEventType) -> String {
        switch type {
        case .stop: return String(localized: "android.enterprise_trips_event_stop")
        case .arrival: return String(localized: "android.enterprise_trips_event_arrival")
        case .departure: return String(localized: "android.enterprise_trips_event_departure")
        case .note: return String(localized: "android.enterprise_trips_event_note")
        }
    }

    static func incident(_ kind: EnterpriseIncidentKind) -> String {
        switch kind {
        case .damage: return String(localized: "android.enterprise_incident_damage")
        case .breakdown: return String(localized: "android.enterprise_incident_breakdown")
        case .accident: return String(localized: "android.enterprise_incident_accident")
        case .theft: return String(localized: "android.enterprise_incident_theft")
        case .fineNotice: return String(localized: "android.enterprise_incident_fine")
        case .other: return String(localized: "android.enterprise_incident_other")
        }
    }

    static func started(_ trip: EnterpriseTripRecord) -> String {
        let time = EnterpriseLabels.dateTime(millis: trip.startedAtMillis)
        return String(localized: "android.enterprise_trips_started_at", defaultValue: "Started: \(time)")
    }

    static func finished(_ millis: Int64) -> String {
        let time = EnterpriseLabels.dateTime(millis: millis)
        return String(localized: "android.enterprise_trips_finished_at", defaultValue: "Finished: \(time)")
    }
}

// MARK: - Trips

/// The driver's trips on this device: assigned missions, a new trip and the logbook of each one.
@MainActor
struct EnterpriseTripsView: View {
    @ObservedObject var enterprise: EnterpriseCoordinator
    let partition: EnterprisePartition
    let membershipId: String
    @State private var saved: EnterpriseSavedNotice?

    var body: some View {
        EnterpriseStepScroll(step: saved) {
            CardPage {
                if let active = enterprise.active { EnterpriseCompanyHeader(summary: active.summary) }
                EnterpriseTripPageNotices(isOffline: enterprise.isOffline, sendFailed: enterprise.report.delivery != nil, saved: saved)
                if let held = enterprise.heldSnapshot(partition, membershipId: membershipId), !held.locked {
                    EnterpriseMissionSections(enterprise: enterprise) { saved = .record }
                    if enterprise.offersNewWork {
                        NavigationLink(String(localized: "android.enterprise_trips_start")) {
                            EnterpriseTripStartView(enterprise: enterprise) { saved = .record }
                        }
                        .buttonStyle(.abastevoWideFilled)
                        .accessibilityIdentifier("enterprise-trip-start")
                    }
                    if held.trips.isEmpty {
                        FormCard { Text(String(localized: "android.enterprise_trips_empty")) }
                    }
                    LongRows {
                        ForEach(held.trips.reversed()) { trip in
                            row(trip, in: held)
                        }
                    }
                } else {
                    unavailable
                }
            }
        }
        .pageTitle(String(localized: "android.enterprise_trips_title"))
    }

    private var unavailable: some View {
        EnterpriseRetryCard(message: String(localized: "android.enterprise_trips_unavailable"),
                            retryTitle: String(localized: "android.enterprise_trips_retry")) { enterprise.reopen() }
    }

    private func row(_ trip: EnterpriseTripRecord, in held: EnterprisePartitionSnapshot) -> some View {
        FormCard(spacing: 8) {
            Text(trip.assetLabel).font(.titleMedium)
            Text(EnterpriseTripLabels.started(trip))
            if let finished = trip.finishedAtMillis {
                Text(EnterpriseTripLabels.finished(finished))
            }
            Text(EnterpriseTripLabels.state(trip, in: held))
            if let start = held.queue.first(where: { $0.id == trip.startOperationId }) {
                EnterpriseSyncLines(item: start)
            }
            Text(EnterpriseTripReviewLabels.receipt(held.latestTripSubmission(trip)))
            NavigationLink(String(localized: "android.enterprise_trips_open_trip")) {
                EnterpriseTripDetailView(enterprise: enterprise, partition: partition, membershipId: membershipId, tripId: trip.id)
            }
        }
    }
}

// MARK: - One trip

private struct EnterpriseTripPhotoRequest: Identifiable {
    /// The operation whose record the photo documents.
    let id: String
    let title: String
}

@MainActor
struct EnterpriseTripDetailView: View {
    @ObservedObject var enterprise: EnterpriseCoordinator
    let partition: EnterprisePartition
    let membershipId: String
    let tripId: String
    @StateObject private var review = EnterpriseTripReviewModel()
    @State private var photo: EnterpriseTripPhotoRequest?
    @State private var note: EnterpriseReturnedNoteRequest?
    @State private var saved: EnterpriseSavedNotice?
    @State private var error: String?

    var body: some View {
        EnterpriseStepScroll(step: saved) {
            CardPage {
                EnterpriseTripPageNotices(isOffline: enterprise.isOffline, sendFailed: enterprise.report.delivery != nil, saved: saved)
                if let held = enterprise.heldSnapshot(partition, membershipId: membershipId),
                   let trip = held.trips.first(where: { $0.id == tripId }) {
                    page(trip, in: held)
                } else {
                    Text(String(localized: "android.enterprise_trips_refusal_unknown"))
                }
            }
        }
        .pageTitle(String(localized: "android.enterprise_trips_title"))
        .onAppear {
            do { try enterprise.recoverTracking(tripId, partition: partition, membershipId: membershipId) }
            catch { self.error = EnterpriseCoordinator.accessMessage(.unavailable) }
        }
        .sheet(item: $photo) { request in
            EnterpriseTripPhotoSheet(enterprise: enterprise, partition: partition, membershipId: membershipId,
                                     operationId: request.id, title: request.title) { saved = .photo }
        }
        .sheet(item: $note) { request in
            EnterpriseReturnedNoteForm(enterprise: enterprise, request: request) { saved = .record }
        }
    }

    /// Android's order: the trip, its tracking, the records, the closing check, then what the driver can do.
    @ViewBuilder
    private func page(_ trip: EnterpriseTripRecord, in held: EnterprisePartitionSnapshot) -> some View {
        let entries = held.timeline(of: trip)
        header(trip, in: held)
        tracking(trip, in: held)
        Text(String(localized: "android.enterprise_trips_timeline"))
            .font(.titleMedium)
            .accessibilityAddTraits(.isHeader)
        ForEach(entries) { entry in
            record(entry, in: held)
        }
        if trip.localState == .finished {
            EnterpriseTripClosingCard(items: held.closingItems(of: trip), attachments: held.attachments)
        }
        actions(trip, in: held)
        Button(String(localized: "android.enterprise_trips_send_now")) {
            enterprise.sendRecordsNow(entries.map(\.id), partition: partition, membershipId: membershipId)
        }
        .disabled(enterprise.isOffline || enterprise.isDelivering)
        .accessibilityIdentifier("enterprise-trip-send")
    }

    private func header(_ trip: EnterpriseTripRecord, in held: EnterprisePartitionSnapshot) -> some View {
        let start = held.queue.first { $0.id == trip.startOperationId }?.status
        return FormCard(spacing: 8) {
            Text(trip.assetLabel).font(.titleMedium).accessibilityAddTraits(.isHeader)
            if trip.reviewWarningAccepted == true {
                Text(String(localized: "android.enterprise_trips_asset_warning_recorded"))
            }
            Text(EnterpriseTripLabels.state(trip, in: held))
            EnterpriseTripReviewLines(enterprise: enterprise, model: review, trip: trip) { note = $0 }
            if start == .inReview {
                Text(String(localized: "android.enterprise_trips_waiting_start_review"))
            }
            if start == .rejected {
                Text(String(localized: "android.enterprise_trips_start_refused_notice"))
            }
            if let mission = trip.missionId, let title = enterprise.missionRows.first(where: { $0.id == mission })?.item?.title {
                Text(String(localized: "android.enterprise_missions_trip_mission", defaultValue: "Mission trip: \(title)"))
            }
        }
    }

    /// Where the pilot allows the page: what an earlier recording left here, and the way to the privacy page.
    @ViewBuilder
    private func tracking(_ trip: EnterpriseTripRecord, in held: EnterprisePartitionSnapshot) -> some View {
        let records = held.trackingRecords(tripId: trip.id)
        let isOpen = held.openTrip(id: trip.id) != nil
        if isOpen || !records.isEmpty, let selected = enterprise.active, enterprise.canShowTrackingPolicy(for: selected) {
            FormCard(spacing: 8) {
                Text(String(localized: "android.enterprise_tracking_title")).font(.titleMedium).accessibilityAddTraits(.isHeader)
                if let stats = held.trackingBufferStats(tripId: trip.id) {
                    EnterpriseTrackingStatsView(stats: stats)
                }
                if !records.isEmpty { EnterpriseTrackingReceipts(records: records) }
                if isOpen {
                    NavigationLink(String(localized: "android.enterprise_tracking_indicator_open")) {
                        EnterpriseTrackingView(enterprise: enterprise, company: selected)
                    }
                }
            }
        }
    }

    private func record(_ entry: EnterpriseTripTimelineEntry, in held: EnterprisePartitionSnapshot) -> some View {
        let title = photoTitle(entry, in: held)
        return EnterpriseTripRecordCard(
            entry: entry, photos: held.attachments.filter { $0.ownerOperationId == entry.id }, photoTitle: title
        ) {
            if let title { photo = EnterpriseTripPhotoRequest(id: entry.id, title: title) }
        }
    }

    /// Only a reading or a problem the company did not refuse takes a photo.
    private func photoTitle(_ entry: EnterpriseTripTimelineEntry, in held: EnterprisePartitionSnapshot) -> String? {
        guard enterprise.allowsCompanyPhotos else { return nil }
        if held.readingPhotoTarget(entry.id) != nil { return String(localized: "android.enterprise_receipts_add_reading_photo") }
        if held.admitsIncidentPhoto(entry.id) { return String(localized: "android.enterprise_incident_photo") }
        return nil
    }

    @ViewBuilder
    private func actions(_ trip: EnterpriseTripRecord, in held: EnterprisePartitionSnapshot) -> some View {
        let isOpen = held.openTrip(id: trip.id) != nil && !held.locked
        if isOpen && enterprise.allowsTripSubmission {
            if enterprise.offersNewWork {
                NavigationLink(String(localized: "android.enterprise_trips_add_event")) {
                    EnterpriseTripEventForm(enterprise: enterprise, partition: partition, tripId: trip.id) { saved = .record }
                }
                .buttonStyle(.abastevoWideFilled)
                .accessibilityIdentifier("enterprise-trip-add-event")
                if let employee = enterprise.active?.employeeId, held.incidentTrip(tripId: trip.id, employeeId: employee) != nil {
                    NavigationLink(String(localized: "android.enterprise_incident_new")) {
                        EnterpriseIncidentForm(enterprise: enterprise, partition: partition, trip: trip) { saved = .record }
                    }
                    .accessibilityIdentifier("enterprise-trip-report")
                }
                EnterpriseTripLifecycleControls(enterprise: enterprise, trip: trip, actions: [.pause, .resume]) { saved = .record }
            }
            NavigationLink(String(localized: "android.enterprise_trips_finish")) {
                EnterpriseTripFinishView(enterprise: enterprise, trip: trip) { saved = .record }
            }
            .accessibilityIdentifier("enterprise-trip-finish")
            if enterprise.offersNewWork {
                EnterpriseTripLifecycleControls(enterprise: enterprise, trip: trip, actions: [.cancel]) { saved = .record }
            }
        }
        if isOpen {
            EnterpriseTripFieldCards(
                field: enterprise.tripFieldState(tripId: trip.id)?.field, route: enterprise.tripRoute(tripId: trip.id),
                accept: enterprise.allowsTripSubmission && enterprise.offersNewWork ? { accept($0) } : nil
            )
            EnterpriseTripAuthorizationSection(enterprise: enterprise, tripId: trip.id)
        }
        EnterpriseTripDestinationAction(
            destination: .trip(trip.id, trips: held.trips, missions: enterprise.missionRows)
        )
        if held.canMarkReady(trip) && enterprise.allowsTripSubmission {
            Button(String(localized: "android.enterprise_trips_mark_ready")) { markReady() }
                .buttonStyle(.abastevoWideFilled)
                .accessibilityIdentifier("enterprise-trip-ready")
        }
        if let error {
            Text(error).enterpriseError()
        }
    }

    private func accept(_ plan: EnterpriseRoutePlan) {
        error = nil
        switch enterprise.acceptRoutePlan(plan, tripId: tripId, expectedPartition: partition) {
        case .success: saved = .record
        case .failure(let failure): error = failure.message
        }
    }

    private func markReady() {
        error = nil
        do {
            guard let binding = enterprise.tripReviewBinding(tripId) else { throw EnterpriseAccessError.stale }
            try enterprise.markTripReady(binding)
            saved = .record
        } catch let failure as AppValidationError {
            error = failure.message
        } catch {
            self.error = String(localized: "enterprise.trip_transition.changed")
        }
    }
}

/// One record of the trip with its own time, reading, delivery state and photos.
private struct EnterpriseTripRecordCard: View {
    let entry: EnterpriseTripTimelineEntry
    let photos: [EnterpriseAttachmentItem]
    let photoTitle: String?
    let addPhoto: () -> Void

    var body: some View {
        FormCard(spacing: 8) {
            Text(title).font(.titleSmall)
            Text(EnterpriseLabels.dateTime(millis: entry.atMillis))
            if let evidence { Text(EnterpriseLabels.reading(evidence)) }
            if let item = entry.item { EnterpriseSyncLines(item: item) }
            EnterprisePhotoRows(photos: photos)
            if let photoTitle { Button(photoTitle, action: addPhoto) }
        }
        .privacySensitive()
    }

    private var evidence: EnterpriseMeterEvidence? {
        switch entry.content {
        case .start(let evidence), .finish(let evidence): return evidence
        case .event, .lifecycle, .incident, .submission: return nil
        }
    }

    private var title: String {
        switch entry.content {
        case .start: return String(localized: "android.enterprise_trips_record_start")
        case .finish: return String(localized: "android.enterprise_trips_record_finish")
        case .submission: return String(localized: "android.enterprise_trips_record_submission")
        case .incident(let fact): return EnterpriseTripLabels.incident(fact.report.kind)
        case .event(let fact):
            if fact.type == .note, let revision = fact.text.flatMap(EnterpriseRouteHandover.acknowledgedRevision) {
                return String(format: String(localized: "android.enterprise_work_journal_ack"), locale: Locale.current, revision)
            }
            return joined(EnterpriseTripLabels.event(fact.type), fact.text)
        case .lifecycle(let fact): return joined(EnterpriseTripLifecycleLabels.record(fact.action), entry.item?.transitionReason)
        }
    }

    private func joined(_ title: String, _ words: String?) -> String {
        words.map { "\(title): \($0)" } ?? title
    }
}

/// One photo of a reading or a problem, bound to the record it documents.
@MainActor
private struct EnterpriseTripPhotoSheet: View {
    @Environment(\.dismiss) private var dismiss
    @ObservedObject var enterprise: EnterpriseCoordinator
    let partition: EnterprisePartition
    let membershipId: String
    let operationId: String
    let title: String
    let onSaved: () -> Void
    @State private var bytes: Data?
    @State private var preparing = false
    @State private var error: String?

    var body: some View {
        NavigationStack {
            CardPage {
                FormCard {
                    EnterpriseCostPhotoInput(bytes: $bytes, preparing: $preparing) {
                        enterprise.heldSnapshot(partition, membershipId: membershipId)?.locked == false
                    }
                    Button(String(localized: "android.enterprise_receipts_save"), action: save)
                        .buttonStyle(.abastevoWideFilled)
                        .disabled(bytes == nil || preparing)
                    if let error { Text(error).enterpriseError() }
                    Button(String(localized: "android.enterprise_trips_cancel")) { dismiss() }
                        .buttonStyle(.abastevoWideText)
                }
            }
            .rootPageTitle(title)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    PageBackButton { dismiss() }
                }
            }
        }
    }

    private func save() {
        guard let bytes else { return }
        switch enterprise.attachTripPhoto(bytes, operationId: operationId, partition: partition, membershipId: membershipId) {
        case .success:
            onSaved()
            dismiss()
        case .failure(let failure): error = failure.message
        }
    }
}

// MARK: - Closing check

/// Each item keeps its own record and photo state. There is no total and no decision here (B-BR-EMP-522..526).
private struct EnterpriseTripClosingCard: View {
    let items: [EnterpriseClosingItem]
    let attachments: [EnterpriseAttachmentItem]

    var body: some View {
        FormCard(spacing: 8) {
            Text(String(localized: "android.enterprise_trip_closing_title")).font(.titleMedium).accessibilityAddTraits(.isHeader)
            Text(String(localized: "android.enterprise_trip_closing_intro")).font(.bodySmall)
            if !items.contains(where: { $0.kind == .fueling || $0.kind == .expense }) {
                Text(String(localized: "android.enterprise_trip_closing_none"))
            }
            ForEach(items) { item in
                row(item)
            }
            Text(String(localized: "android.enterprise_trip_closing_no_decision")).font(.bodySmall)
        }
        .privacySensitive()
    }

    private func row(_ item: EnterpriseClosingItem) -> some View {
        let photos = attachments.filter { $0.ownerOperationId == item.id }.count
        return VStack(alignment: .leading, spacing: 2) {
            Text(title(item)).font(.labelLarge)
            Text(EnterpriseLabels.dateTime(millis: item.atMillis)).font(.bodySmall)
            if let record = item.item {
                Text(state(record))
                if let code = record.lastCode, record.status == .inReview || record.status == .rejected {
                    let reason = EnterpriseCoordinator.codeLabel(code)
                    Text(String(localized: "android.enterprise_trips_reason", defaultValue: "Reason: \(reason)"))
                }
            }
            Text(evidence(item.evidence))
            if photos > 0 {
                Text(String(localized: "android.enterprise_trip_closing_photos", defaultValue: "Photos: \(photos)")).font(.bodySmall)
            }
        }
        .accessibilityElement(children: .combine)
    }

    private func title(_ item: EnterpriseClosingItem) -> String {
        let amount = EnterpriseLabels.reais(item.paidCentavos ?? 0)
        switch item.kind {
        case .departureReading: return String(localized: "android.enterprise_trip_closing_departure")
        case .finalReading: return String(localized: "android.enterprise_trip_closing_final")
        case .fueling: return String(localized: "android.enterprise_trip_closing_fueling", defaultValue: "Fueling · R$ \(amount)")
        case .expense: return String(localized: "android.enterprise_trip_closing_expense", defaultValue: "Expense · R$ \(amount)")
        }
    }

    private func state(_ record: EnterpriseQueueItem) -> String {
        switch record.status {
        case .accepted: return String(localized: "android.enterprise_trip_closing_record_accepted")
        case .inReview: return String(localized: "android.enterprise_trip_closing_record_needs_review")
        case .rejected: return String(localized: "android.enterprise_trip_closing_record_refused")
        case .pending, .exhausted: return String(localized: "android.enterprise_trip_closing_record_saved")
        }
    }

    private func evidence(_ state: EnterpriseClosingEvidence) -> String {
        switch state {
        case .missing: return String(localized: "android.enterprise_trip_closing_evidence_missing")
        case .pending: return String(localized: "android.enterprise_trip_closing_evidence_pending")
        case .available: return String(localized: "android.enterprise_trip_closing_evidence_available")
        }
    }
}

// MARK: - Logbook forms

@MainActor
private struct EnterpriseTripEventForm: View {
    @Environment(\.dismiss) private var dismiss
    @ObservedObject var enterprise: EnterpriseCoordinator
    let partition: EnterprisePartition
    let tripId: String
    let onSaved: () -> Void
    @State private var type = EnterpriseTripEventType.stop
    @State private var text = ""
    @State private var error: String?

    var body: some View {
        CardPage {
            FormCard(spacing: 8) {
                Text(String(localized: "android.enterprise_trips_add_event")).font(.titleMedium).accessibilityAddTraits(.isHeader)
                ForEach(EnterpriseTripEventType.allCases, id: \.self) { kind in
                    ChoiceRow(title: EnterpriseTripLabels.event(kind), selected: type == kind) { type = kind }
                }
                FormField(type.requiresText ? String(localized: "android.enterprise_trips_event_text_note")
                          : String(localized: "android.enterprise_trips_event_text_optional"), text: $text, axis: .vertical)
                if let error { Text(error).enterpriseError() }
                Button(String(localized: "android.enterprise_trips_save_event"), action: save)
                    .buttonStyle(.abastevoWideFilled)
                    .disabled(type.requiresText && text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                    .accessibilityIdentifier("enterprise-trip-save-event")
                Button(String(localized: "android.enterprise_trips_cancel")) { dismiss() }
                    .buttonStyle(.abastevoWideText)
            }
        }
        .pageTitle(String(localized: "android.enterprise_trips_title"))
    }

    private func save() {
        switch enterprise.recordTripEvent(tripId: tripId, type: type, text: text, expectedPartition: partition) {
        case .success:
            onSaved()
            dismiss()
        case .failure(let failure): error = failure.message
        }
    }
}

/// The text stays in memory until it is signed. The kind and whether the vehicle can go on both need an answer.
@MainActor
private struct EnterpriseIncidentForm: View {
    @Environment(\.dismiss) private var dismiss
    @ObservedObject var enterprise: EnterpriseCoordinator
    let partition: EnterprisePartition
    let trip: EnterpriseTripRecord
    let onSaved: () -> Void
    @State private var kind: EnterpriseIncidentKind?
    @State private var details = ""
    @State private var position = ""
    @State private var blocksUse: Bool?
    @State private var error: String?

    private var draft: EnterpriseIncidentDraft? {
        guard let kind, let blocksUse else { return nil }
        let place = position.trimmingCharacters(in: .whitespacesAndNewlines)
        return EnterpriseIncidentDraft(
            kind: kind, details: details.trimmingCharacters(in: .whitespacesAndNewlines), location: place.isEmpty ? nil : place,
            blocksUse: blocksUse
        )
    }

    var body: some View {
        CardPage {
            FormCard(spacing: 8) {
                Text(String(localized: "android.enterprise_incident_new")).font(.titleMedium).accessibilityAddTraits(.isHeader)
                Text(trip.assetLabel)
                ForEach(EnterpriseIncidentKind.allCases, id: \.self) { option in
                    ChoiceRow(title: EnterpriseTripLabels.incident(option), selected: kind == option) { kind = option }
                }
                Text(String(localized: "android.enterprise_incident_privacy")).font(.bodyMedium)
                FormField(String(localized: "android.enterprise_incident_description"), text: $details)
                    .accessibilityIdentifier("enterprise-incident-description")
                TextCounter(text: details, limit: EnterpriseIncidentDraft.maxDescription)
                FormField(String(localized: "android.enterprise_incident_position"), text: $position)
                TextCounter(text: position, limit: EnterpriseIncidentDraft.maxLocation)
                answer
                if let error { Text(error).enterpriseError() }
                Button(String(localized: "android.enterprise_incident_save"), action: save)
                    .buttonStyle(.abastevoWideFilled)
                    .disabled(draft == nil)
                    .accessibilityIdentifier("enterprise-incident-save")
                Button(String(localized: "android.enterprise_trips_cancel")) { dismiss() }
                    .buttonStyle(.abastevoWideText)
            }
        }
        .privacySensitive()
        .pageTitle(String(localized: "android.enterprise_trips_title"))
    }

    @ViewBuilder
    private var answer: some View {
        Text(String(localized: "android.enterprise_incident_question")).font(.titleSmall)
        ChoiceRow(title: String(localized: "android.enterprise_incident_yes"), selected: blocksUse == false) { blocksUse = false }
        ChoiceRow(title: String(localized: "android.enterprise_incident_no"), selected: blocksUse == true) { blocksUse = true }
    }

    private func save() {
        guard let draft else { return }
        switch enterprise.reportIncident(tripId: trip.id, draft: draft, expectedPartition: partition) {
        case .success:
            onSaved()
            dismiss()
        case .failure(let failure): error = failure.message
        }
    }
}

// MARK: - Start and finish

/// Reading input shared by the trip start and finish: a meter reading or a written reason.
struct EnterpriseEvidenceFields: View {
    let title: String
    let meters: [EnterpriseReferenceMeter]
    /// The `choiceId` of the chosen meter; nil declares that there is no reading.
    @Binding var meterId: String?
    @Binding var valueText: String
    @Binding var reasonText: String

    var body: some View {
        Text(title).font(.titleSmall)
        if meters.isEmpty {
            Text(String(localized: "android.enterprise_trips_no_meter"))
        }
        ForEach(meters, id: \.choiceId) { meter in
            ChoiceRow(title: EnterpriseLabels.meter(meter.kind), selected: meterId == meter.choiceId) { meterId = meter.choiceId }
        }
        ChoiceRow(title: String(localized: "android.enterprise_trips_reading_absent"), selected: meterId == nil) { meterId = nil }
        if meterId == nil {
            FormField(String(localized: "android.enterprise_trips_absence_reason"), text: $reasonText, axis: .vertical)
        } else {
            FormField(title, text: $valueText).keyboardType(.decimalPad)
        }
    }

    /// The evidence, or nil with the message to show.
    static func evidence(meters: [EnterpriseReferenceMeter], meterId: String?, valueText: String, reasonText: String) -> (EnterpriseMeterEvidence?, String?) {
        if let meter = meters.first(where: { $0.choiceId == meterId }) {
            let parsedValue = meter.kind == .odometer ? EnterpriseValues.parseKilometres(valueText) : EnterpriseValues.parseHours(valueText)
            guard let value = parsedValue else {
                return (nil, meter.kind == .odometer
                    ? String(localized: "enterprise.meter.km_invalid")
                    : String(localized: "enterprise.meter.hours_invalid"))
            }
            if let modulus = meter.modulus, value >= modulus {
                return (nil, String(localized: "enterprise.meter.over_limit"))
            }
            return (.reading(meterId: meter.id, segmentId: meter.segmentId, kind: meter.kind, readingId: EnterpriseValues.newId(),
                             value: value, modulus: meter.modulus), nil)
        }
        let reason = reasonText.trimmingCharacters(in: .whitespacesAndNewlines)
        guard EnterpriseValues.isValidText(reason, maxScalars: EnterpriseValues.maxReasonScalars) else {
            return (nil, String(localized: "enterprise.meter.reason_invalid"))
        }
        return (.missing(reason: reason), nil)
    }
}

struct EnterpriseTripStartView: View {
    @ObservedObject var enterprise: EnterpriseCoordinator
    let missionId: String?
    let onSaved: () -> Void
    @Environment(\.dismiss) private var dismiss
    @State private var assetId: String?
    @State private var warningAccepted = false
    @State private var meterId: String?
    @State private var valueText = ""
    @State private var reasonText = ""
    @State private var showChecklist = false
    /// The company answered that this vehicle needs no departure checklist.
    @State private var needsNoChecklist = false
    @State private var error: String?

    init(enterprise: EnterpriseCoordinator, missionId: String? = nil, onSaved: @escaping () -> Void) {
        self.enterprise = enterprise
        self.missionId = missionId
        self.onSaved = onSaved
    }

    private var missionAssetId: String? { missionId.flatMap { enterprise.missionAssetId($0) } }

    private var asset: EnterpriseReferenceAsset? {
        assetId.flatMap { enterprise.findAsset($0) }
    }

    private var hasReading: Bool {
        !(meterId == nil ? reasonText : valueText).trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
    }

    var body: some View {
        CardPage {
            if let asset {
                form(asset)
            } else {
                picker
            }
        }
        .pageTitle(String(localized: "android.enterprise_trips_title"))
        .sheet(isPresented: $showChecklist) {
            if let asset, let active = enterprise.active { checklist(asset, company: active) }
        }
    }

    /// The same page as in Checklists: an unfinished one goes on, and closing it loses no answer.
    private func checklist(_ asset: EnterpriseReferenceAsset, company: EnterpriseActiveCompany) -> some View {
        NavigationStack {
            EnterpriseChecklistRunView(
                enterprise: enterprise, partition: company.partition, membershipId: company.summary.membershipId, assetId: asset.id,
                vehicle: EnterpriseCoordinator.assetLabel(asset), context: "DEPARTURE", onRead: { needsNoChecklist = !$0.required }
            )
            .environment(\.isRootPage, true)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    PageBackButton { showChecklist = false }.accessibilityIdentifier("enterprise-trip-departure-close")
                }
            }
        }
    }

    @ViewBuilder
    private var picker: some View {
        if let missionAssetId, enterprise.findAsset(missionAssetId) == nil {
            FormCard {
                Text(String(localized: "android.enterprise_missions_vehicle_unknown"))
                Button(String(localized: "android.enterprise_assets_refresh")) { enterprise.refreshAssets() }
                    .disabled(enterprise.isRefreshingAssets)
            }
        }
        // An implement is towed and never drives a trip.
        EnterpriseAssetPicker(
            enterprise: enterprise, accepts: { $0.kind != "IMPLEMENT" && (missionAssetId == nil || $0.id == missionAssetId) },
            onChoose: { id, accepted in
                needsNoChecklist = false
                error = nil
                assetId = id
                warningAccepted = accepted
                meterId = enterprise.findAsset(id)?.meters.first?.choiceId
            }
        )
    }

    private func form(_ asset: EnterpriseReferenceAsset) -> some View {
        let departure = enterprise.latestDeparture(assetId: asset.id)
        return FormCard(spacing: 8) {
            Text(String(localized: "android.enterprise_trips_start_title")).font(.titleMedium).accessibilityAddTraits(.isHeader)
            EnterpriseChosenAsset(asset: asset, warningAccepted: warningAccepted) {
                warningAccepted = false
                error = nil
                assetId = nil
            }
            departureChecklist(departure)
            EnterpriseEvidenceFields(title: String(localized: "android.enterprise_trips_departure_value"), meters: asset.meters,
                                     meterId: $meterId, valueText: $valueText, reasonText: $reasonText)
            if let error { Text(error).enterpriseError() }
            Button(String(localized: "android.enterprise_trips_save_start"), action: start)
                .buttonStyle(.abastevoWideFilled)
                .disabled(departure?.blocksStart == true || !hasReading)
                .accessibilityIdentifier("enterprise-trip-save-start")
            Button(String(localized: "android.enterprise_trips_cancel")) { dismiss() }
                .buttonStyle(.abastevoWideText)
        }
    }

    /// Only a blocking result stops the start. Any other state informs and leaves the decision to the driver.
    private func departureChecklist(_ departure: EnterpriseChecklistRun?) -> some View {
        FormCard(spacing: 8) {
            if let outcome = departure?.outcome {
                let result = EnterpriseLabels.checklistOutcome(outcome)
                Text(String(localized: "android.enterprise_checklists_trip_last", defaultValue: "Departure checklist: \(result)"))
                EnterpriseOutcomeLine(outcome: outcome)
                if outcome == .blocking {
                    EnterpriseLiveText(String(localized: "android.enterprise_checklists_trip_blocked"))
                }
            } else if needsNoChecklist {
                Text(String(localized: "android.enterprise_checklists_none_required"))
            } else {
                Text(String(localized: "android.enterprise_checklists_trip_none"))
            }
            Button(String(localized: "android.enterprise_checklists_departure_title")) { showChecklist = true }
                .accessibilityIdentifier("enterprise-trip-departure-open")
        }
    }

    private func start() {
        guard let asset else { return }
        // Asked again now: the run may have been refused or have expired while the form was open.
        let departure = enterprise.latestDeparture(assetId: asset.id)
        if departure?.blocksStart == true { return }
        let parsed = EnterpriseEvidenceFields.evidence(meters: asset.meters, meterId: meterId, valueText: valueText, reasonText: reasonText)
        guard let evidence = parsed.0 else {
            error = parsed.1
            return
        }
        switch enterprise.startTrip(assetId: asset.id, evidence: evidence, departureRunId: departure?.id, missionId: missionId,
                                    reviewWarningAccepted: warningAccepted) {
        case .success:
            onSaved()
            dismiss()
        case .failure(let failure):
            error = failure.message
        }
    }
}

struct EnterpriseTripFinishView: View {
    @ObservedObject var enterprise: EnterpriseCoordinator
    let trip: EnterpriseTripRecord
    let onSaved: () -> Void
    @Environment(\.dismiss) private var dismiss
    @State private var meterId: String?
    @State private var valueText = ""
    @State private var reasonText = ""
    @State private var error: String?
    @State private var binding: EnterpriseReturnChecklistBinding?
    @State private var completedReturn: EnterpriseReturnChecklistCompletion?
    @State private var checkedReturn = false
    @State private var showReturn = false
    @State private var confirmUnlinked = false

    private var meters: [EnterpriseReferenceMeter] {
        enterprise.snapshot?.finishMeters(trip) ?? []
    }

    private var waitsForReturn: Bool { !checkedReturn || (completedReturn != nil && !canLinkReturn) }

    var body: some View {
        CardPage {
            FormCard(spacing: 8) {
                Text(String(localized: "android.enterprise_trips_finish")).font(.titleMedium).accessibilityAddTraits(.isHeader)
                EnterpriseEvidenceFields(title: String(localized: "android.enterprise_trips_final_value"), meters: meters,
                                         meterId: $meterId, valueText: $valueText, reasonText: $reasonText)
                if let warning {
                    Text(warning == .belowPrevious ? String(localized: "android.enterprise_trips_warning_below")
                         : String(localized: "android.enterprise_trips_warning_rate"))
                }
                returnChecklist
                if let error { Text(error).enterpriseError() }
                Button(String(localized: "android.enterprise_trips_save_finish")) { finish(returnRunId: completedReturn?.runId) }
                    .buttonStyle(.abastevoWideFilled)
                    .disabled(waitsForReturn)
                    .accessibilityIdentifier("enterprise-trip-save-finish")
                if waitsForReturn {
                    Button(String(localized: "enterprise.trip_transition.finish_unlinked")) { confirmUnlinked = true }
                        .disabled(binding == nil)
                }
                Button(String(localized: "android.enterprise_trips_cancel")) { dismiss() }
                    .buttonStyle(.abastevoWideText)
            }
        }
        .pageTitle(String(localized: "android.enterprise_trips_title"))
        .onAppear {
            if binding == nil {
                binding = enterprise.returnChecklistBinding(tripId: trip.id)
                meterId = meters.first?.choiceId
            }
        }
        .sheet(isPresented: $showReturn) {
            NavigationStack {
                EnterpriseReturnChecklistView(enterprise: enterprise, trip: trip) { completion in
                    completedReturn = completion
                    checkedReturn = true
                    showReturn = false
                }
            }
        }
        .confirmationDialog(String(localized: "enterprise.trip_transition.finish_unlinked"), isPresented: $confirmUnlinked) {
            Button(String(localized: "enterprise.trip_transition.finish_unlinked")) { finish(returnRunId: nil) }
        } message: {
            Text(String(localized: "enterprise.trip_transition.finish_unlinked_explanation"))
        }
    }

    @ViewBuilder
    private var returnChecklist: some View {
        Button(String(localized: "enterprise.checklist.return_title")) { showReturn = true }
            .disabled(binding == nil)
        if let completedReturn {
            if let item = enterprise.snapshot?.queue.first(where: { $0.id == completedReturn.operationId }) {
                EnterpriseSyncLines(item: item)
            }
            if !canLinkReturn {
                Text(String(localized: "enterprise.trip_transition.wait_return"))
            }
        }
    }

    /// A hint about the typed reading against the departure of this trip; it never refuses the finish.
    private var warning: EnterpriseFuelingReadingWarning? {
        guard meterId != nil, let departure = enterprise.snapshot?.queue.first(where: { $0.id == trip.startOperationId })?.tripEvidence,
              let typed = EnterpriseEvidenceFields.evidence(
                  meters: meters, meterId: meterId, valueText: valueText, reasonText: reasonText
              ).0 else { return nil }
        return EnterpriseFuelingReadingWarning.compare(
            current: typed, previous: departure, elapsedMillis: EnterpriseLabels.nowMillis() - trip.startedAtMillis
        )
    }

    private var canLinkReturn: Bool {
        guard let completedReturn else { return false }
        return enterprise.snapshot?.queue.first(where: { $0.id == completedReturn.operationId })?.status == .accepted
    }

    private func finish(returnRunId: String?) {
        guard let binding else {
            error = String(localized: "enterprise.trip_transition.changed")
            return
        }
        let parsed = EnterpriseEvidenceFields.evidence(meters: meters, meterId: meterId, valueText: valueText, reasonText: reasonText)
        guard let evidence = parsed.0 else {
            error = parsed.1
            return
        }
        switch enterprise.finishTrip(evidence: evidence, tripId: trip.id, returnRunId: returnRunId, expectedBinding: binding) {
        case .success:
            onSaved()
            dismiss()
        case .failure(let failure):
            error = failure.message
        }
    }
}
