import SwiftUI
import AnpFuelCore

/// Android's synchronization card on the company home: this queue only, never a claim about other devices.
struct EnterpriseSyncHomeCard: View {
    @ObservedObject var enterprise: EnterpriseCoordinator

    var body: some View {
        FormCard(spacing: 12) {
            Text(String(localized: "android.enterprise_sync_title")).font(.titleMedium).accessibilityAddTraits(.isHeader)
            Text(String(localized: "android.enterprise_sync_local_scope"))
            if let overview = enterprise.snapshot.map(EnterpriseSyncOverview.init) {
                let pending = overview.pending.count
                Text(String(localized: "android.enterprise_sync_pending_count", defaultValue: "Pending records on this device: \(pending)"))
                EnterpriseUnconfirmedPhotos(count: overview.unconfirmedPhotos)
                if let latest = overview.latestReceiptMillis {
                    let time = EnterpriseLabels.dateTime(millis: latest)
                    Text(String(localized: "android.enterprise_sync_latest_receipt", defaultValue: "Latest retained server receipt: \(time)"))
                }
                if let oldest = overview.oldestPendingMillis {
                    let time = EnterpriseLabels.dateTime(millis: oldest)
                    Text(String(localized: "android.enterprise_sync_oldest_declared", defaultValue: "Oldest pending author-declared time: \(time)"))
                }
            }
            NavigationLink(String(localized: "android.enterprise_sync_open")) {
                EnterpriseSyncView(enterprise: enterprise)
            }
            .buttonStyle(.abastevoWideOutlined)
        }
    }
}

private struct EnterpriseUnconfirmedPhotos: View {
    let count: Int

    var body: some View {
        if count > 0 {
            Text(String(localized: "android.enterprise_sync_attachments_pending", defaultValue: "Attachments with unconfirmed upload: \(count)"))
        }
    }
}

/// The records of this company on this device, grouped by what is known about each.
struct EnterpriseSyncView: View {
    @ObservedObject var enterprise: EnterpriseCoordinator
    @State private var mode = EnterpriseSyncMode.pending
    @State private var checkWait: Int64?
    @State private var wasChecked = false

    /// Android's order. A paused record is still only saved on this device.
    private static let groups: [EnterpriseQueueStatus] = [.pending, .inReview, .rejected, .accepted]

    var body: some View {
        CardPage {
            if let snapshot = enterprise.snapshot {
                let overview = EnterpriseSyncOverview(snapshot)
                controls(snapshot)
                feedback(snapshot, overview)
                modes
                counts(overview)
                records(overview.items(mode), in: snapshot)
                if mode == .pending { refusedTrips(snapshot) }
            } else {
                EnterpriseLiveText(String(localized: "android.enterprise_sync_unavailable"))
            }
        }
        .pageTitle(String(localized: "android.enterprise_sync_title"))
        .refreshable { check() }
    }

    @ViewBuilder
    private func controls(_ snapshot: EnterprisePartitionSnapshot) -> some View {
        let offline = enterprise.isOffline
        Text(String(localized: "android.enterprise_sync_local_scope"))
        Text(String(localized: "enterprise.queue.offline_notice")).font(.bodySmall)
        if offline {
            EnterpriseLiveText(String(localized: "android.enterprise_sync_offline"))
        }
        if let failure = enterprise.report.delivery {
            EnterpriseLiveText(Self.words(failure)).accessibilityIdentifier("enterprise-sync-error")
        }
        Button(String(localized: "android.enterprise_sync_check"), action: check)
            .buttonStyle(.abastevoWideFilled)
            .disabled(offline || enterprise.isDelivering || snapshot.locked)
            .accessibilityIdentifier("enterprise-sync-check")
        if enterprise.isDelivering {
            ProgressView(String(localized: "enterprise.queue.sending"))
        }
    }

    /// Why the last check stopped (Android `EnterpriseSyncScreen`).
    private static func words(_ failure: EnterpriseAccessError) -> String {
        switch failure {
        case .signInRequired, .freshAuthRequired: return String(localized: "android.enterprise_sync_sign_in")
        case .rateLimited: return String(localized: "android.enterprise_sync_limited")
        case .stale: return String(localized: "android.enterprise_sync_stale")
        default:
            return failure.endsSelection ? String(localized: "android.enterprise_sync_denied")
                : String(localized: "android.enterprise_sync_unavailable")
        }
    }

    @ViewBuilder
    private func feedback(_ snapshot: EnterprisePartitionSnapshot, _ overview: EnterpriseSyncOverview) -> some View {
        let held = snapshot.queue.filter { $0.status == .exhausted }.count
        if wasChecked && held > 0 {
            Text(String(
                localized: "android.enterprise_sync_manual_attention",
                defaultValue: "Records needing attention after this check: \(held). They could not be sent and remain preserved on this device."
            ))
        }
        if let checkWait {
            Text(String(
                localized: "android.enterprise_sync_manual_wait",
                defaultValue: "A stored retry delay is still active: at least \(checkWait) seconds at this check. Checking does not reset it."
            ))
        }
        EnterpriseUnconfirmedPhotos(count: overview.unconfirmedPhotos)
    }

    private var modes: some View {
        VStack(spacing: 4) {
            Button(String(localized: "android.enterprise_sync_pending")) { mode = .pending }
                .disabled(mode == .pending)
                .accessibilityAddTraits(mode == .pending ? .isSelected : [])
                .accessibilityIdentifier("enterprise-sync-mode-pending")
            Button(String(localized: "android.enterprise_sync_history")) { mode = .history }
                .disabled(mode == .history)
                .accessibilityAddTraits(mode == .history ? .isSelected : [])
                .accessibilityIdentifier("enterprise-sync-mode-history")
        }
        .buttonStyle(.abastevoWideText)
    }

    private func counts(_ overview: EnterpriseSyncOverview) -> some View {
        let format = String(localized: "android.enterprise_sync_counts")
        return Text(String(format: format, locale: Locale.current, overview.saved, overview.review, overview.refused(mode), overview.accepted))
    }

    @ViewBuilder
    private func records(_ items: [EnterpriseQueueItem], in snapshot: EnterprisePartitionSnapshot) -> some View {
        if items.isEmpty {
            Text(mode == .pending ? String(localized: "android.enterprise_sync_empty_pending")
                 : String(localized: "android.enterprise_sync_empty_history"))
        }
        ForEach(Self.groups, id: \.self) { group in
            let members = items.filter { $0.status == group || (group == .pending && $0.status == .exhausted) }
            if !members.isEmpty {
                Text(EnterpriseLabels.group(group)).font(.titleLarge).accessibilityAddTraits(.isHeader)
                ForEach(members) { item in
                    NavigationLink {
                        EnterpriseSyncRecordView(enterprise: enterprise, operationId: item.id)
                    } label: {
                        FormCard(spacing: 8) {
                            Text(item.summary).font(.titleMedium)
                            EnterpriseSyncFacts(item: item, photos: snapshot.photos(of: item))
                        }
                        .accessibilityElement(children: .combine)
                    }
                    .buttonStyle(.plain)
                    .privacySensitive()
                }
            }
        }
    }

    @ViewBuilder
    private func refusedTrips(_ snapshot: EnterprisePartitionSnapshot) -> some View {
        let trips = snapshot.trips.filter { trip in
            snapshot.queue.first(where: { $0.id == trip.startOperationId })?.status == .rejected
        }
        if !trips.isEmpty {
            PageSection(String(localized: "enterprise.queue.rejected_trips")) {
                ForEach(trips) { trip in
                    Text(trip.assetLabel).font(.titleSmall)
                    Button(String(localized: "enterprise.queue.remove")) { enterprise.dismissRefusedTrip(trip.id) }
                        .buttonStyle(.abastevoWideText)
                }
            }
        }
    }

    private func check() {
        wasChecked = true
        let now = EnterpriseLabels.nowMillis()
        let wait = enterprise.snapshot.flatMap(EnterpriseQueue.nextWakeMillis).map { $0 - now } ?? 0
        checkWait = wait > 0 ? (wait + 999) / 1000 : nil
        enterprise.checkNow()
    }
}

private extension EnterprisePartitionSnapshot {
    func photos(of item: EnterpriseQueueItem) -> [EnterpriseAttachmentItem] {
        attachments.filter { $0.ownerOperationId == item.id }
    }
}

/// What is known about one record. A send attempt is never shown as acceptance.
private struct EnterpriseSyncFacts: View {
    let item: EnterpriseQueueItem
    let photos: [EnterpriseAttachmentItem]

    var body: some View {
        Text(EnterpriseLabels.delivery(item)).font(.titleMedium)
        if item.status == .inReview {
            Text(String(localized: "android.enterprise_sync_review_unresolved"))
        }
        if let code = item.lastCode, item.status.isFinal {
            Text(EnterpriseCoordinator.codeLabel(code))
        }
        if item.requestedCostTrip {
            Text(String(localized: "android.enterprise_cost_trip_requested"))
        }
        if item.dismissedFromQueue == true {
            Text(String(localized: "android.enterprise_sync_hidden"))
        }
        let declared = EnterpriseLabels.dateTime(millis: item.createdAtMillis)
        Text(String(localized: "android.enterprise_sync_declared_at", defaultValue: "Author-declared time: \(declared)"))
        let waiting = photos.filter { $0.status != .delivered && $0.status != .refused }.count
        if waiting > 0 {
            Text(String(localized: "android.enterprise_sync_attachments", defaultValue: "Declared attachments: \(waiting) · upload unconfirmed"))
        }
    }
}

/// One record with its receipt, the company's decision and its photos.
struct EnterpriseSyncRecordView: View {
    @ObservedObject var enterprise: EnterpriseCoordinator
    let operationId: String
    @State private var confirmsHiding = false

    var body: some View {
        CardPage {
            if let snapshot = enterprise.snapshot, let item = snapshot.queue.first(where: { $0.id == operationId }) {
                let photos = snapshot.photos(of: item)
                Text(item.summary).font(.titleLarge).accessibilityAddTraits(.isHeader)
                EnterpriseSyncFacts(item: item, photos: photos)
                receipt(item)
                if let resolution = item.resolution { EnterpriseReviewDecisionCard(resolution: resolution) }
                ForEach(Array(photos.enumerated()), id: \.element.id) { entry in
                    photo(entry.element, number: entry.offset + 1, orphan: item.holdsOrphanCost)
                }
                actions(item, in: snapshot)
            } else {
                Text(String(localized: "android.enterprise_sync_unavailable"))
            }
        }
        .privacySensitive()
        .pageTitle(String(localized: "android.enterprise_sync_title"))
        .alert(String(localized: "android.enterprise_sync_hide_title"), isPresented: $confirmsHiding) {
            Button(String(localized: "android.enterprise_sync_hide_confirm")) { enterprise.dismiss(operationId) }
            Button(String(localized: "android.enterprise_sync_cancel"), role: .cancel) {}
        } message: {
            Text(String(localized: "android.enterprise_sync_hide_copy"))
        }
    }

    @ViewBuilder
    private func receipt(_ item: EnterpriseQueueItem) -> some View {
        if let received = item.receivedAt.flatMap(EnterpriseValues.parseInstantMillis) {
            Text(String(localized: "android.enterprise_sync_acceptance_separate"))
            let time = EnterpriseLabels.dateTime(millis: received)
            Text(String(localized: "android.enterprise_sync_receipt_at", defaultValue: "Confirmed server receipt: \(time)"))
        }
        if let decided = item.resolution.flatMap({ EnterpriseValues.parseInstantMillis($0.resolvedAt) }) {
            let time = EnterpriseLabels.dateTime(millis: decided)
            Text(String(localized: "android.enterprise_sync_review_history", defaultValue: "Confirmed review decision: \(time)"))
        }
        if item.clockSkew == true {
            Text(String(localized: "android.enterprise_sync_clock_warning"))
        }
    }

    private func photo(_ photo: EnterpriseAttachmentItem, number: Int, orphan: Bool) -> some View {
        FormCard(spacing: 8) {
            Text(String(localized: "android.enterprise_sync_attachment", defaultValue: "Attachment \(number)")).font(.titleMedium)
            Text(EnterpriseCoordinator.attachmentLabel(photo, orphan: orphan))
            if let reason = EnterpriseCoordinator.attachmentReason(photo) {
                Text(String(localized: "android.enterprise_receipts_reason", defaultValue: "Reason: \(reason)"))
            }
            if photo.status == .exhausted && !orphan {
                Button(String(localized: "enterprise.queue.retry_now")) { enterprise.retryNow(photo.id) }
                    .buttonStyle(.abastevoWideOutlined)
            }
            if photo.status == .delivered || photo.status == .refused {
                Button(String(localized: "enterprise.queue.dismiss")) { enterprise.dismiss(photo.id) }
                    .buttonStyle(.abastevoWideText)
            }
        }
    }

    @ViewBuilder
    private func actions(_ item: EnterpriseQueueItem, in snapshot: EnterprisePartitionSnapshot) -> some View {
        if item.status == .exhausted || (item.status == .pending && item.attempts > 0) {
            Button(String(localized: "enterprise.queue.retry_now")) { enterprise.retryNow(item.id) }
                .buttonStyle(.abastevoWideOutlined)
        }
        if EnterpriseQueue.canDismiss(item, in: snapshot) {
            if item.isRefused {
                Button(String(localized: "android.enterprise_sync_hide")) { confirmsHiding = true }
                    .buttonStyle(.abastevoWideText)
                    .accessibilityIdentifier("enterprise-sync-hide")
            } else {
                Button(String(localized: "enterprise.queue.dismiss")) { enterprise.dismiss(item.id) }
                    .buttonStyle(.abastevoWideText)
            }
        }
    }
}

/// The company's own words about a held record. Who decided is never shown.
private struct EnterpriseReviewDecisionCard: View {
    let resolution: EnterpriseReviewResolution

    var body: some View {
        FormCard(spacing: 8) {
            Text(String(localized: "android.enterprise_sync_review_decision_title"))
                .font(.titleMedium)
                .accessibilityAddTraits(.isHeader)
            if resolution.reason.isEmpty {
                Text(String(localized: "android.enterprise_sync_review_no_reason"))
            } else {
                let reason = resolution.reason
                Text(String(localized: "android.enterprise_sync_review_reason", defaultValue: "Reviewer’s reason: \(reason)"))
            }
            if let decided = EnterpriseValues.parseInstantMillis(resolution.resolvedAt) {
                let time = EnterpriseLabels.dateTime(millis: decided)
                Text(String(localized: "android.enterprise_sync_review_decided_at", defaultValue: "Decision recorded by the server: \(time)"))
            }
            Text(String(localized: "android.enterprise_sync_review_original_kept"))
        }
        .accessibilityElement(children: .combine)
        .accessibilityIdentifier("enterprise-sync-review-decision")
    }
}
