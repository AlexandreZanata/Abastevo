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

    var body: some View {
        CardPage {
            if let active = enterprise.active { EnterpriseCompanyHeader(summary: active.summary) }
            Text(String(localized: "android.enterprise_trips_logbook_notice")).font(.bodySmall)
            if enterprise.isOfflineProbe() {
                Text(String(localized: "android.enterprise_trips_send_offline"))
            }
            if let held = enterprise.heldSnapshot(partition, membershipId: membershipId), !held.locked {
                EnterpriseMissionSections(enterprise: enterprise)
                if enterprise.offersNewWork && held.openTrip == nil {
                    NavigationLink(String(localized: "android.enterprise_trips_start")) {
                        EnterpriseTripStartView(enterprise: enterprise)
                    }
                    .buttonStyle(.abastevoWideFilled)
                    .accessibilityIdentifier("enterprise-trip-start")
                }
                if held.trips.isEmpty {
                    FormCard { Text(String(localized: "android.enterprise_trips_empty")) }
                }
                ForEach(held.trips.reversed()) { trip in
                    row(trip, in: held)
                }
            } else {
                Text(String(localized: "android.enterprise_trips_unavailable"))
            }
        }
        .pageTitle(String(localized: "android.enterprise_trips_title"))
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
    @State private var photo: EnterpriseTripPhotoRequest?
    @State private var error: String?

    var body: some View {
        CardPage {
            if let held = enterprise.heldSnapshot(partition, membershipId: membershipId),
               let trip = held.trips.first(where: { $0.id == tripId }) {
                let entries = held.timeline(of: trip)
                header(trip, in: held)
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
                let tracking = held.trackingRecords(tripId: trip.id)
                if !tracking.isEmpty, let selected = enterprise.active, enterprise.canShowTrackingPolicy(for: selected) {
                    PageSection(String(localized: "android.enterprise_tracking_title")) {
                        if let stats = held.trackingBufferStats(tripId: trip.id) {
                            EnterpriseTrackingStatsView(stats: stats)
                        }
                        EnterpriseTrackingReceipts(records: tracking)
                    }
                }
                if held.openTrip?.id == trip.id, let selected = enterprise.active,
                   enterprise.canShowTrackingPolicy(for: selected) {
                    NavigationLink(String(localized: "android.enterprise_tracking_indicator_open")) {
                        EnterpriseTrackingView(enterprise: enterprise, company: selected)
                    }
                }
                Button(String(localized: "android.enterprise_trips_send_now")) {
                    enterprise.sendRecordsNow(entries.map(\.id), partition: partition, membershipId: membershipId)
                }
                .disabled(enterprise.isOfflineProbe() || enterprise.isDelivering)
            } else {
                Text(String(localized: "android.enterprise_trips_refusal_unknown"))
            }
        }
        .pageTitle(String(localized: "android.enterprise_trips_title"))
        .onAppear {
            do { try enterprise.recoverTracking(tripId, partition: partition, membershipId: membershipId) }
            catch { self.error = EnterpriseCoordinator.accessMessage(.unavailable) }
        }
        .sheet(item: $photo) { request in
            EnterpriseTripPhotoSheet(enterprise: enterprise, partition: partition, membershipId: membershipId,
                                     operationId: request.id, title: request.title)
        }
    }

    private func header(_ trip: EnterpriseTripRecord, in held: EnterprisePartitionSnapshot) -> some View {
        let start = held.queue.first { $0.id == trip.startOperationId }?.status
        return FormCard(spacing: 8) {
            Text(trip.assetLabel).font(.titleMedium).accessibilityAddTraits(.isHeader)
            Text(EnterpriseTripLabels.state(trip, in: held))
            EnterpriseTripReviewLines(enterprise: enterprise, trip: trip)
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
        let isOpen = held.openTrip?.id == trip.id && !held.locked
        if isOpen && enterprise.allowsTripSubmission {
            if enterprise.offersNewWork {
                NavigationLink(String(localized: "android.enterprise_trips_add_event")) {
                    EnterpriseTripEventForm(enterprise: enterprise, partition: partition, tripId: trip.id)
                }
                .buttonStyle(.abastevoWideFilled)
                .accessibilityIdentifier("enterprise-trip-add-event")
                if let employee = enterprise.active?.employeeId, held.incidentTrip(tripId: trip.id, employeeId: employee) != nil {
                    NavigationLink(String(localized: "android.enterprise_incident_new")) {
                        EnterpriseIncidentForm(enterprise: enterprise, partition: partition, trip: trip)
                    }
                    .accessibilityIdentifier("enterprise-trip-report")
                }
                EnterpriseTripLifecycleControls(enterprise: enterprise, trip: trip, actions: [.pause, .resume])
            }
            NavigationLink(String(localized: "android.enterprise_trips_finish")) {
                EnterpriseTripFinishView(enterprise: enterprise, trip: trip)
            }
            .accessibilityIdentifier("enterprise-trip-finish")
            if enterprise.offersNewWork {
                EnterpriseTripLifecycleControls(enterprise: enterprise, trip: trip, actions: [.cancel])
            }
        }
        if isOpen {
            if let field = enterprise.tripFieldState(tripId: trip.id)?.field {
                EnterpriseTripFieldCards(field: field)
            }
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
            Text(error).foregroundStyle(AbastevoTheme.errorRed)
        }
    }

    private func markReady() {
        error = nil
        do {
            guard let binding = enterprise.tripReviewBinding(tripId) else { throw EnterpriseAccessError.stale }
            try enterprise.markTripReady(binding)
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
            ForEach(photos) { photo in
                Text(EnterpriseCoordinator.attachmentLabel(photo)).font(.bodySmall).foregroundStyle(.secondary)
            }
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
        case .event(let fact): return joined(EnterpriseTripLabels.event(fact.type), fact.text)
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
                    if let error { Text(error).foregroundStyle(AbastevoTheme.errorRed) }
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
        case .success: dismiss()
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
                if let error { Text(error).foregroundStyle(AbastevoTheme.errorRed) }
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
        case .success: dismiss()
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
                if let error { Text(error).foregroundStyle(AbastevoTheme.errorRed) }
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
        case .success: dismiss()
        case .failure(let failure): error = failure.message
        }
    }
}

// MARK: - Start and finish

/// Reading input shared by the trip start and finish: a meter reading or a written reason.
struct EnterpriseEvidenceFields: View {
    let title: String
    let meters: [EnterpriseReferenceMeter]
    @Binding var meterId: String?
    @Binding var valueText: String
    @Binding var reasonText: String

    var body: some View {
        Text(title).font(.titleSmall)
        if meters.isEmpty {
            Text(String(localized: "android.enterprise_trips_no_meter"))
        }
        ForEach(meters) { meter in
            ChoiceRow(title: EnterpriseLabels.meter(meter.kind), selected: meterId == meter.id) { meterId = meter.id }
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
        if let meter = meters.first(where: { $0.id == meterId }) {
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
    @Environment(\.dismiss) private var dismiss
    @State private var assetId: String?
    @State private var warningAccepted = false
    @State private var meterId: String?
    @State private var valueText = ""
    @State private var reasonText = ""
    @State private var applicable: EnterpriseChecklistApplicable?
    @State private var checklistMessage: String?
    @State private var checklistConsulted = false
    @State private var checklistFailed = false
    @State private var skipChecklist = false
    @State private var departureRunId: String?
    @State private var outcome: EnterpriseChecklistOutcome?
    @State private var showChecklist = false
    @State private var checklistStartedAt = ""
    @State private var loading = false
    @State private var error: String?

    init(enterprise: EnterpriseCoordinator, missionId: String? = nil) {
        self.enterprise = enterprise
        self.missionId = missionId
    }

    private var missionAssetId: String? { missionId.flatMap { enterprise.missionAssetId($0) } }

    private var asset: EnterpriseReferenceAsset? {
        assetId.flatMap { enterprise.findAsset($0) }
    }

    private var checklistReady: Bool {
        if outcome == .blocking { return false }
        if departureRunId != nil { return true }
        if checklistConsulted && applicable?.required == false { return true }
        return checklistFailed && skipChecklist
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
            if let applicable {
                NavigationStack {
                    EnterpriseChecklistView(enterprise: enterprise, applicable: applicable, startedAt: checklistStartedAt) { runId, result in
                        departureRunId = runId
                        outcome = result
                        showChecklist = false
                    }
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
                resetChecklist()
                assetId = id
                warningAccepted = accepted
                meterId = enterprise.findAsset(id)?.meters.first?.id
            }
        )
    }

    private func form(_ asset: EnterpriseReferenceAsset) -> some View {
        FormCard(spacing: 8) {
            Text(String(localized: "android.enterprise_trips_start_title")).font(.titleMedium).accessibilityAddTraits(.isHeader)
            EnterpriseChosenAsset(asset: asset, warningAccepted: warningAccepted) {
                resetChecklist()
                assetId = nil
            }
            departureChecklist(asset)
            EnterpriseEvidenceFields(title: String(localized: "android.enterprise_trips_departure_value"), meters: asset.meters,
                                     meterId: $meterId, valueText: $valueText, reasonText: $reasonText)
            if let error { Text(error).foregroundStyle(AbastevoTheme.errorRed) }
            Button(String(localized: "android.enterprise_trips_save_start"), action: start)
                .buttonStyle(.abastevoWideFilled)
                .disabled(!checklistReady || !hasReading)
                .accessibilityIdentifier("enterprise-trip-save-start")
            Button(String(localized: "android.enterprise_trips_cancel")) { dismiss() }
                .buttonStyle(.abastevoWideText)
        }
    }

    private func departureChecklist(_ asset: EnterpriseReferenceAsset) -> some View {
        FormCard(spacing: 8) {
            if loading {
                ProgressView(String(localized: "enterprise.checklist.loading"))
            } else if let outcome {
                let result = EnterpriseLabels.checklistOutcome(outcome)
                Text(String(localized: "android.enterprise_checklists_trip_last", defaultValue: "Departure checklist: \(result)"))
                if outcome == .blocking {
                    Text(String(localized: "android.enterprise_checklists_trip_blocked")).foregroundStyle(AbastevoTheme.errorRed)
                }
            } else if checklistConsulted && applicable?.required == false {
                Text(String(localized: "android.enterprise_checklists_none_required"))
            } else {
                Text(String(localized: "android.enterprise_checklists_trip_none"))
            }
            if let checklistMessage { Text(checklistMessage).font(.bodySmall) }
            if checklistFailed {
                Toggle(String(localized: "enterprise.checklist.skip"), isOn: $skipChecklist)
            }
            Button(String(localized: "android.enterprise_checklists_departure_title")) { consultChecklist(asset.id) }
                .disabled(loading)
        }
    }

    private func resetChecklist() {
        applicable = nil
        checklistMessage = nil
        checklistConsulted = false
        checklistFailed = false
        skipChecklist = false
        departureRunId = nil
        outcome = nil
        warningAccepted = false
        error = nil
    }

    private func consultChecklist(_ id: String) {
        loading = true
        checklistMessage = nil
        Task {
            let result = await enterprise.loadChecklist(assetId: id, context: "DEPARTURE")
            guard assetId == id else { return }
            loading = false
            switch result {
            case .success(let value):
                applicable = value
                checklistConsulted = true
                checklistFailed = false
                if value.required {
                    checklistStartedAt = EnterpriseValues.formatInstant(epochMillis: EnterpriseLabels.nowMillis())
                    showChecklist = true
                }
            case .failure(let failure):
                checklistFailed = true
                checklistMessage = failure.message
            }
        }
    }

    private func start() {
        guard let asset else { return }
        let parsed = EnterpriseEvidenceFields.evidence(meters: asset.meters, meterId: meterId, valueText: valueText, reasonText: reasonText)
        guard let evidence = parsed.0 else {
            error = parsed.1
            return
        }
        switch enterprise.startTrip(assetId: asset.id, evidence: evidence, departureRunId: departureRunId, missionId: missionId) {
        case .success:
            dismiss()
        case .failure(let failure):
            error = failure.message
        }
    }
}

struct EnterpriseTripFinishView: View {
    @ObservedObject var enterprise: EnterpriseCoordinator
    let trip: EnterpriseTripRecord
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
        enterprise.findAsset(trip.assetId)?.meters ?? []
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
                if let error { Text(error).foregroundStyle(AbastevoTheme.errorRed) }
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
                meterId = trip.startMeterId.flatMap { id in meters.contains { $0.id == id } ? id : nil } ?? meters.first?.id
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
            dismiss()
        case .failure(let failure):
            error = failure.message
        }
    }
}

// MARK: - Company decision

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

/// What the receipt of the submission proves and, once the company has it, the decision the driver asks for.
/// The answer lives in memory only, for this exact account, company and trip.
@MainActor
private struct EnterpriseTripReviewLines: View {
    @ObservedObject var enterprise: EnterpriseCoordinator
    let trip: EnterpriseTripRecord
    @State private var binding: EnterpriseTripReviewBinding?
    @State private var decision: EnterpriseTripAuthorReview?
    @State private var request: Task<Void, Never>?
    @State private var error: String?

    var body: some View {
        let current = enterprise.tripReviewBinding(trip.id)
        VStack(alignment: .leading, spacing: 8) {
            if let current, let revision = enterprise.snapshot?.acceptedTripRevision(trip.id) {
                let shown = binding == current && decision?.revision == revision ? decision : nil
                answer(shown)
                if let shown, shown.state == .returned, revision < 1_000_000, enterprise.allowsTripResubmission {
                    Button(String(localized: "android.enterprise_trips_review_resubmit")) { check(current, resubmit: true) }
                        .buttonStyle(.abastevoWideFilled)
                        .disabled(request != nil || enterprise.isOfflineProbe())
                }
                if request != nil { ProgressView() }
                Button(String(localized: "android.enterprise_trips_review_refresh")) { check(current, resubmit: false) }
                    .disabled(request != nil || enterprise.isOfflineProbe())
            } else {
                Text(EnterpriseTripReviewLabels.receipt(enterprise.snapshot?.latestTripSubmission(trip)))
            }
        }
        .onChange(of: current) { _, value in
            if value != binding { clear() }
        }
        .onDisappear { clear() }
    }

    @ViewBuilder
    private func answer(_ shown: EnterpriseTripAuthorReview?) -> some View {
        if let shown {
            Text(EnterpriseTripReviewLabels.decision(shown.state))
            if let time = EnterpriseValues.parseInstantMillis(shown.recordedAt) {
                Text(String(format: String(localized: "android.enterprise_trips_review_recorded"),
                            locale: Locale.current, shown.revision, EnterpriseLabels.dateTime(millis: time)))
                    .font(.bodySmall)
            }
            if !shown.reason.isEmpty {
                Text(verbatim: shown.reason).privacySensitive()
            }
        } else {
            Text(String(localized: "android.enterprise_trips_review_awaiting"))
        }
        if let error {
            Text(error).foregroundStyle(AbastevoTheme.errorRed)
        } else if shown == nil {
            Text(String(localized: "android.enterprise_trips_review_not_received"))
        }
    }

    private func check(_ current: EnterpriseTripReviewBinding, resubmit: Bool) {
        guard request == nil else { return }
        if binding != current { decision = nil }
        binding = current
        error = nil
        request = Task { @MainActor in
            defer { if !Task.isCancelled { request = nil } }
            do {
                let answer = try await enterprise.checkTripReview(current, previous: decision, resubmit: resubmit)
                guard !Task.isCancelled, binding == current else { return }
                decision = answer
            } catch let failure as AppValidationError {
                if !Task.isCancelled { self.error = failure.message }
            } catch {
                if !Task.isCancelled { self.error = String(localized: "android.enterprise_trips_review_unavailable") }
            }
        }
    }

    private func clear() {
        request?.cancel()
        request = nil
        binding = nil
        decision = nil
        error = nil
    }
}
