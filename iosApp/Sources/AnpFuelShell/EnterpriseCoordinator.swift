import Foundation
import Combine
import SwiftUI
import AnpFuelCore

/// One driver-safe trip field read, kept in memory for the exact company session that asked for it.
struct EnterpriseTripFieldState: Equatable {
    let partition: EnterprisePartition
    let membershipId: String
    let enrollmentId: String
    let tripId: String
    /// Nil when the server lists no field for this member's trip.
    let field: EnterpriseTripField?
    let receivedAtMillis: Int64
}

/// The company selected in this app session after a server read and an ACTIVE device contact.
public struct EnterpriseActiveCompany: Equatable {
    public let partition: EnterprisePartition
    public internal(set) var summary: EnterpriseContextSummary
    public let employeeId: String?
    public let enrollment: EnterpriseEnrollment
    var panelGuide: EnterprisePanelGuide? = nil
    public let confirmedAtMillis: Int64
    /// When the server last told this device the company status above.
    public internal(set) var statusObservedAtMillis: Int64
    /// ACCESS_ENDED: held work is still offered to the server; no new command is accepted.
    public let locked: Bool
}

/// Abastevo Empresas on iOS: company access, device enrollment, the reference feed and
/// the per-organization protected queue of signed company commands.
///
/// Personal and company contexts never mix (ADR-025): every record belongs to the
/// partition it was created in, delivery runs only for the selected company, and a
/// switch or another account leaves earlier work isolated in its own partition.
/// The selection is memory-only and requires an online confirmation, as on Android.
/// iOS records no trip track or background location.
@MainActor
public final class EnterpriseCoordinator: ObservableObject {
    @Published public private(set) var contexts: [EnterpriseContextSummary] = []
    @Published public private(set) var contextsLoaded = false
    /// Names of the companies that suspended this account's access; display only (B-BR-EMP-644).
    @Published private(set) var suspendedCompanies: [String] = []
    @Published private(set) var contextsObservedAtMillis: Int64?
    /// Unsent work per company on this device, counted when the choice of company opens (B-BR-EMP-785).
    @Published private(set) var waitingWork = EnterpriseDeviceWork.none
    @Published public private(set) var isBusy = false
    @Published public private(set) var accessError: EnterpriseAccessError?
    /// What the pages say about the last contact with the server.
    @Published private(set) var report = EnterpriseCompanyReport()
    @Published public private(set) var active: EnterpriseActiveCompany?
    /// Whether the last company read still stands. Leaving the app, losing the connection or a failed read ends it.
    @Published private(set) var selectionConfirmed = false
    @Published public private(set) var snapshot: EnterprisePartitionSnapshot?
    @Published public private(set) var isDelivering = false
    @Published public private(set) var isRefreshingAssets = false
    @Published private(set) var isRefreshingMissions = false
    @Published private(set) var missionAccessError: EnterpriseAccessError?
    @Published private(set) var missionsRefreshed = false
    @Published private(set) var assetsRefreshFailed = false
    /// The open trip's driver-safe field read; memory only, bound to the exact company session and trip.
    @Published private(set) var tripField: EnterpriseTripFieldState?
    @Published private(set) var isRefreshingTripField = false
    @Published private(set) var tripFieldError: String?

    @Published public private(set) var invitationPreview: EnterpriseInvitationPreview?
    @Published public private(set) var invitationResult: EnterpriseInvitationAcknowledgement?
    @Published public private(set) var invitationError: EnterpriseAccessError?
    @Published public private(set) var invitationBusy = false
    public var invitationRetryAccept: Bool? { invitationDecision?.accept }

    /// Set by the owning view model; an offline simulation pauses network work.
    public var isOfflineProbe: @MainActor () -> Bool = { false }

    /// Watched while the company pages are open; its changes redraw them.
    let connection = EnterpriseConnection()
    private var connectionViewers = 0
    private var connectionRelays: Set<AnyCancellable> = []

    let sessions: AuthFlowSessionSource
    private let identity: IdentityCoordinator
    private let store: EnterprisePartitionStore
    private let uploads: UrlSessionSignedExchange
    private let companyExchange: UrlSessionSignedExchange
    private var company: EnterpriseCompanyClient
    private let entryHints = EnterpriseEntryHints()
    private var probedAccount: String?
    private var generation = UUID()
    private var trackingRequest: UUID?
    private var missionTask: Task<Void, Never>?
    private var tripFieldTask: Task<Void, Never>?
    private var tripFieldRequest: (id: UUID, tripId: String)?
    private static let missionProcessID = UUID()
    private var deliveryTask: Task<Void, Never>?
    private var deliveryToken: UUID?
    /// The driver asked for the delivery in progress, so its failure is named.
    private var deliveryAsked = false
    /// A company that is not selected, while "Send now" delivers its records before the account leaves.
    private var heldDelivery: EnterprisePartition?
    private var wakeTask: Task<Void, Never>?
    private var invitationCode: String?
    @Published private var invitationDecision: EnterpriseInvitationDecision?
    private struct InvitationOwner: Equatable {
        let account: String
        let family: String
        let origin: String
    }
    private var invitationOwner: InvitationOwner?
    private var currentInvitationOwner: InvitationOwner? {
        guard let account = accountId, let family = sessions.currentFamilyId() else { return nil }
        return InvitationOwner(account: account, family: family, origin: origin)
    }
    /// Renewed at every restart, so a late answer never shows on another visit.
    private var invitationVisit = UUID()

    init(sessions: AuthFlowSessionSource, identity: IdentityCoordinator, store: EnterprisePartitionStore = EnterprisePartitionStore()) {
        let exchange = UrlSessionSignedExchange()
        self.sessions = sessions
        self.identity = identity
        self.store = store
        self.uploads = UrlSessionSignedExchange(timeout: 60)
        self.companyExchange = exchange
        self.company = EnterpriseCompanyClient(origin: identity.signedTransport.origin, exchange: exchange, sessions: sessions)
        connection.objectWillChange.sink { [weak self] _ in self?.objectWillChange.send() }.store(in: &connectionRelays)
        connection.$isConnected.sink { [weak self] connected in
            if !connected { self?.unconfirm() }
        }.store(in: &connectionRelays)
    }

    // MARK: - Connection

    /// What the company pages show. Delivery in the background does not depend on it.
    var isOffline: Bool { isOfflineProbe() || (connectionViewers > 0 && !connection.isConnected) }

    /// The hub counts its appearances: a new sign-in replaces its content and may announce the new one first.
    func watchConnection() {
        connectionViewers += 1
        if connectionViewers == 1 { connection.watch() }
    }

    func stopWatchingConnection() {
        connectionViewers = max(0, connectionViewers - 1)
        if connectionViewers == 0 { connection.stop() }
    }

    // MARK: - Session and origin

    public var accountId: String? { sessions.currentAccountId() }

    public var origin: String { identity.signedTransport.origin }

    /// Company data needs a canonical HTTPS origin; local development origins stay personal only.
    public var isOriginSupported: Bool { EnterpriseValues.isCanonicalOrigin(origin) }

    private var syncClient: EnterpriseSyncClient {
        EnterpriseSyncClient(transport: identity.signedTransport, sessions: sessions, uploads: uploads)
    }

    func companyClient() -> EnterpriseCompanyClient {
        if company.origin != origin {
            company = EnterpriseCompanyClient(origin: origin, exchange: companyExchange, sessions: sessions)
        }
        return company
    }

    static func nowMillis() -> Int64 {
        Int64(Date().timeIntervalSince1970 * 1000)
    }

    /// Withdraws the selection when the account or origin changed under it.
    public func revalidate() {
        if let invitationOwner, invitationOwner != currentInvitationOwner { restartInvitation() }
        guard let current = active else { return }
        if accountId != current.partition.accountId || origin != current.partition.origin {
            leaveCompany()
            clearContexts()
            accessError = .stale
        }
    }

    private func clearContexts() {
        contexts = []
        contextsLoaded = false
        suspendedCompanies = []
        contextsObservedAtMillis = nil
        waitingWork = .none
    }

    /// Logout, account deletion or an origin switch: all company data leaves this device.
    public func purgeOwnedData() {
        cancelMissionRefresh()
        clearTripField()
        stopDelivery()
        generation = UUID()
        active = nil
        selectionConfirmed = false
        snapshot = nil
        clearContexts()
        accessError = nil
        report = EnterpriseCompanyReport()
        isBusy = false
        isRefreshingAssets = false
        restartInvitation()
        store.purgeAll()
        entryHints.forget()
        probedAccount = nil
        let client = company
        Task { await client.reset() }
    }

    // MARK: - Contexts

    /// The profile's "Company mode" entry (B-BR-EMP-ENTRY-01).
    var entry: EnterpriseEntry {
        EnterpriseEntry(
            signedIn: accountId != nil, hasSelection: active != nil, isBusy: isBusy,
            listedCompanies: contextsLoaded ? contexts.count + suspendedCompanies.count : nil,
            remembered: accountId.flatMap { entryHints.linked(accountId: $0, origin: origin) }
        )
    }

    /// Reads the company list once per account and app start, when this device never learned whether there is one.
    func checkEntry() {
        guard let accountId, probedAccount != accountId, entry.shouldProbe, isOriginSupported, !isOfflineProbe() else { return }
        probedAccount = accountId
        refreshContexts()
    }

    private func rememberEntry() {
        guard let accountId, let linked = entry.linkToRecord else { return }
        entryHints.record(linked, accountId: accountId, origin: origin)
    }

    public func refreshContexts() {
        revalidate()
        guard !isBusy else { return }
        guard accountId != nil else {
            accessError = .signInRequired
            return
        }
        guard isOriginSupported else {
            accessError = .unavailable
            return
        }
        guard !isOfflineProbe() else {
            accessError = .offline
            return
        }
        #if DEBUG && targetEnvironment(simulator)
        if InterfaceTestData.showsCompany { return showInterfaceTestCompanies() }
        #endif
        let client = companyClient()
        let token = generation
        isBusy = true
        accessError = nil
        Task { [weak self] in
            let result: Result<(contexts: [EnterpriseContextSummary], suspended: [String]), Error>
            do {
                result = .success(try await client.listContexts())
            } catch {
                result = .failure(error)
            }
            guard let self, self.generation == token else { return }
            self.isBusy = false
            switch result {
            case .success(let list):
                self.contexts = list.contexts
                self.suspendedCompanies = list.suspended
                self.contextsObservedAtMillis = Self.nowMillis()
                self.contextsLoaded = true
                self.rememberEntry()
                self.applyListedRestriction(list.contexts)
            case .failure(let error):
                self.companyReadFailed(error)
            }
        }
    }

    /// A refused access ends the company in use. Any other failure keeps it, unconfirmed, with its records at hand.
    private func companyReadFailed(_ error: Error) {
        let failure = Self.accessError(error)
        if failure.endsSelection { leaveCompany() }
        selectionConfirmed = false
        accessError = failure
    }

    /// The app was left or the connection was lost: what was read about the company may be outdated.
    func unconfirm() {
        if selectionConfirmed { selectionConfirmed = false }
    }

    /// Reads the company in use again. Nothing is left or lost while the answer is awaited.
    func reconfirm() {
        guard let current = active else { return }
        #if DEBUG && targetEnvironment(simulator)
        if InterfaceTestData.showsCompany {
            selectionConfirmed = true
            return
        }
        #endif
        select(current.summary)
    }

    /// A list that shows a restriction of the selected company applies at once. Only an exact company read,
    /// made when entering it, removes one (B-BR-EMP-171).
    private func applyListedRestriction(_ listed: [EnterpriseContextSummary]) {
        guard var current = active, let summary = listed.first(where: {
            $0.organizationId == current.summary.organizationId && $0.membershipId == current.summary.membershipId
        }) else { return }
        guard current.summary.dataMode == summary.dataMode else {
            leaveCompany()
            clearContexts()
            accessError = .accessDenied
            return
        }
        guard !summary.offersNewWork else { return }
        current.panelGuide = nil
        current.summary = summary
        current.statusObservedAtMillis = Self.nowMillis()
        active = current
    }

    /// Reads current membership, confirms the device and only then enters the company.
    public func select(_ summary: EnterpriseContextSummary) {
        revalidate()
        guard !isBusy, let account = accountId else {
            if accountId == nil { accessError = .signInRequired }
            return
        }
        guard !isOfflineProbe() else {
            accessError = .offline
            return
        }
        guard let partition = EnterprisePartition(accountId: account, origin: origin, organizationId: summary.organizationId) else {
            accessError = .unavailable
            return
        }
        #if DEBUG && targetEnvironment(simulator)
        if InterfaceTestData.showsCompany {
            leaveCompany()
            return enterInterfaceTestCompany(summary, partition: partition)
        }
        #endif
        let token = generation
        let client = companyClient()
        let sync = syncClient
        let store = self.store
        isBusy = true
        accessError = nil
        unconfirm()
        Task { [weak self] in
            let result: Result<(EnterpriseContextDetail, EnterpriseContactOutcome), Error>
            do {
                let detail = try await client.readContext(summary)
                guard self?.generation == token, self?.accountId == account, self?.origin == partition.origin else { return }
                store.purgeAccounts(except: account)
                let known = try EnterpriseCoordinator.heldWork(store, partition: partition, detail: detail).enrollment
                let outcome: EnterpriseContactOutcome
                do {
                    outcome = try await sync.confirmDevice(partition: partition, membershipId: summary.membershipId, known: known,
                                                           mode: detail.summary.dataMode)
                } catch EnterpriseSyncError.refused(let status, _, _) where (status == 403 || status == 404) && known != nil {
                    outcome = try await sync.confirmDevice(partition: partition, membershipId: summary.membershipId, known: nil,
                                                           mode: detail.summary.dataMode)
                }
                result = .success((detail, outcome))
            } catch {
                result = .failure(error)
            }
            guard let self, self.generation == token else { return }
            self.isBusy = false
            switch result {
            case .success(let value):
                self.applyContact(value.1, detail: value.0, partition: partition)
            case .failure(let error):
                self.companyReadFailed(error)
            }
        }
    }

    /// The records of one company as they are on disk now, bound to the membership the server confirmed.
    private static func heldWork(_ store: EnterprisePartitionStore, partition: EnterprisePartition,
                                 detail: EnterpriseContextDetail) throws -> EnterprisePartitionSnapshot {
        let membershipId = detail.summary.membershipId
        var held = store.load(partition) ?? EnterprisePartitionSnapshot(partition: partition, membershipId: membershipId)
        try held.bindDataMode(detail.summary.dataMode)
        if held.membershipId != membershipId {
            held.membershipId = membershipId
            held.enrollment = nil
            held.reference = nil
            held.trackingPolicy = nil
            held.missionInbox = nil
            held.returnChecklists = nil
            held.checklistRuns = nil
        }
        return held
    }

    private func applyContact(_ outcome: EnterpriseContactOutcome, detail: EnterpriseContextDetail, partition: EnterprisePartition) {
        // Only now does the earlier company give way. The same one goes on without a break when nothing about it changed.
        let goesOn: Bool = active.map { (current: EnterpriseActiveCompany) -> Bool in
            current.partition == partition && !current.locked && outcome.verdict == .active &&
                current.summary.membershipId == detail.summary.membershipId &&
                current.enrollment.enrollmentId == outcome.enrollment.enrollmentId && current.employeeId == detail.employeeId
        } ?? false
        if !goesOn { leaveCompany() }
        report = EnterpriseCompanyReport()
        // Read again: the driver may have recorded something while the server answered.
        guard var snapshot = try? Self.heldWork(store, partition: partition, detail: detail) else {
            return companyReadFailed(EnterpriseAccessError.accessDenied)
        }
        // A re-enrolled device or another membership starts a new mission inbox and new checklist books.
        snapshot.dropForeignBindings(membershipId: detail.summary.membershipId, enrollmentId: outcome.enrollment.enrollmentId,
                                     employeeId: detail.employeeId)
        switch outcome.verdict {
        case .erase:
            store.erase(snapshot.partition)
            report.decide(.erased)
            return
        case .lock:
            snapshot.locked = true
            snapshot.enrollment = outcome.enrollment
            report.decide(.lockedForDelivery)
        case .active:
            snapshot.locked = false
            snapshot.enrollment = outcome.enrollment
        }
        guard accountId == snapshot.partition.accountId, origin == snapshot.partition.origin,
              store.save(snapshot) else {
            return companyReadFailed(EnterpriseAccessError.unavailable)
        }
        self.snapshot = snapshot
        let confirmed = Self.nowMillis()
        active = EnterpriseActiveCompany(
            partition: snapshot.partition,
            summary: detail.summary,
            employeeId: detail.employeeId,
            enrollment: outcome.enrollment,
            panelGuide: snapshot.locked ? nil : detail.panelGuide,
            confirmedAtMillis: confirmed,
            statusObservedAtMillis: confirmed,
            locked: snapshot.locked
        )
        selectionConfirmed = true
        if !snapshot.locked {
            refreshAssets()
        }
        deliverNow()
    }

    #if DEBUG && targetEnvironment(simulator)
    private func showInterfaceTestCompanies() {
        contexts = InterfaceTestData.companies
        suspendedCompanies = [InterfaceTestData.suspendedCompany]
        contextsObservedAtMillis = Self.nowMillis()
        contextsLoaded = true
        accessError = nil
    }

    /// Enters the invented company and records one of each kind with the same calls the pages make.
    private func enterInterfaceTestCompany(_ summary: EnterpriseContextSummary, partition: EnterprisePartition) {
        let now = Self.nowMillis()
        var held = InterfaceTestData.company(partition, received: Self.missionClock())
        do { try held.bindDataMode(summary.dataMode) } catch { return }
        guard let enrollment = held.enrollment, store.save(held) else { return }
        accessError = nil
        snapshot = held
        active = EnterpriseActiveCompany(
            partition: partition, summary: summary, employeeId: InterfaceTestData.employeeId, enrollment: enrollment,
            panelGuide: summary.dataMode == .synthetic ? .team : nil, confirmedAtMillis: now, statusObservedAtMillis: now, locked: false
        )
        selectionConfirmed = true
        recordInterfaceTestTrip(partition, membershipId: enrollment.membershipId, kilometres: "125430", finishes: true)
        if var past = snapshot {
            for index in past.queue.indices {
                past.queue[index].status = .accepted
                past.queue[index].entityRevision = 1
                past.queue[index].receivedAt = EnterpriseValues.formatInstant(epochMillis: now)
            }
            if summary.dataMode == .synthetic { past = InterfaceTestData.withTrackingHistory(past) }
            if store.save(past) { snapshot = past }
        }
        recordInterfaceTestTrip(partition, membershipId: enrollment.membershipId, kilometres: "125610", finishes: false)
        if var held = snapshot {
            // The company tells a driver about the open trip only after it accepts the start.
            if let start = held.queue.firstIndex(where: { $0.id == held.openTrip?.startOperationId }) {
                held.queue[start].status = .accepted
                held.queue[start].entityRevision = 1
                held.queue[start].receivedAt = EnterpriseValues.formatInstant(epochMillis: now)
            }
            let reviewed = InterfaceTestData.reviewed(held, nowMillis: now)
            if store.save(reviewed) { snapshot = reviewed }
        }
    }

    private func recordInterfaceTestTrip(_ partition: EnterprisePartition, membershipId: String, kilometres: String, finishes: Bool) {
        guard let asset = findAsset(InterfaceTestData.truckId), let meter = asset.meters.first,
              let value = EnterpriseValues.parseKilometres(kilometres) else { return }
        func reading(_ metres: Int64) -> EnterpriseMeterEvidence {
            .reading(meterId: meter.id, segmentId: meter.segmentId, kind: meter.kind, readingId: EnterpriseValues.newId(),
                     value: metres, modulus: meter.modulus)
        }
        _ = startTrip(assetId: asset.id, evidence: reading(value), departureRunId: nil)
        guard let trip = snapshot?.openTrip else { return }
        var form = EnterpriseFuelingFormInput()
        form.product = .dieselS10
        form.quantity = "180"
        form.paid = "1105"
        form.fill = .full
        form.payment = .fuelCard
        form.place = "Posto Exemplo Centro"
        _ = submitFueling(partition: partition, membershipId: membershipId, assetId: asset.id, form: form,
                          evidence: reading(value + 42_000), receipt: nil, linkedTripId: trip.id)
        if let toll = EnterpriseExpenseValues.entry(category: "TOLL", payer: .employee, paid: "24,80", company: "24,80") {
            _ = submitExpense(partition: partition, membershipId: membershipId, assetId: asset.id, values: toll, linkedTripId: trip.id)
        }
        if finishes, let binding = returnChecklistBinding(tripId: trip.id) {
            _ = finishTrip(evidence: reading(value + 96_000), tripId: trip.id, returnRunId: nil, expectedBinding: binding)
            if let ready = tripReviewBinding(trip.id) {
                do { try markTripReady(ready) } catch { return }
            }
            return
        }
        _ = recordTripEvent(tripId: trip.id, type: .stop, text: "Entrega na filial", expectedPartition: partition)
        if let report = EnterpriseIncidentDraft(kind: .damage, details: "Retrovisor direito trincado", location: nil, blocksUse: false) {
            _ = reportIncident(tripId: trip.id, draft: report, expectedPartition: partition)
        }
        _ = saveReading(assetId: asset.id, meterId: meter.id, raw: "125700", expectedPartition: partition)
    }
    #endif

    /// Back to the personal context; company work stays in its own partition.
    public func leaveCompany() {
        cancelMissionRefresh()
        clearTripField()
        stopDelivery()
        generation = UUID()
        active = nil
        selectionConfirmed = false
        snapshot = nil
        report.clearFailures()
        isRefreshingAssets = false
        isBusy = false
    }

    /// Opens the records of the company in use again after a page could not show them.
    func reopen() {
        revalidate()
        guard let current = active, let held = store.load(current.partition), held.membershipId == current.summary.membershipId,
              held.enrollment == current.enrollment else { return }
        snapshot = held
        deliverNow()
    }

    // MARK: - Reference feed

    public func refreshAssets() {
        guard let current = active, !current.locked, !isRefreshingAssets, !isOfflineProbe() else { return }
        let token = generation
        let sync = syncClient
        let prior = snapshot?.reference
        isRefreshingAssets = true
        assetsRefreshFailed = false
        let received = Self.nowMillis()
        Task { [weak self] in
            let result: Result<EnterpriseReferenceCache, Error>
            do {
                result = .success(try await sync.pullReference(partition: current.partition, enrollment: current.enrollment,
                                                               prior: prior, nowMillis: received))
            } catch {
                result = .failure(error)
            }
            guard let self, self.generation == token else { return }
            self.isRefreshingAssets = false
            switch result {
            case .success(let cache):
                self.report.clearFailures()
                self.mutate(current.partition) { $0.reference = cache }
            case .failure(let error):
                self.assetsRefreshFailed = true
                self.report.fail(EnterpriseCoordinator.accessError(error))
            }
        }
    }

    /// Assets of the current feed; an unconfirmed list or an ended assignment needs the person's review.
    public var assets: [EnterpriseReferenceAsset] {
        let values = snapshot?.reference?.assets ?? []
        return values.sorted { lhs, rhs in
            lhs.name.lowercased() == rhs.name.lowercased() ? lhs.id < rhs.id : lhs.name.lowercased() < rhs.name.lowercased()
        }
    }

    public var assetsConfirmed: Bool {
        snapshot?.reference?.isConfirmed(nowMillis: Self.nowMillis()) ?? false
    }

    public func findAsset(_ id: String) -> EnterpriseReferenceAsset? {
        snapshot?.reference?.assets.first { $0.id == id }
    }

    // MARK: - Commands

    func makeEnvelope(_ current: EnterpriseActiveCompany, now: Int64) -> EnterpriseEnvelope {
        EnterpriseEnvelope(
            partition: current.partition,
            membershipId: current.summary.membershipId,
            enrollmentId: current.enrollment.enrollmentId,
            operationId: EnterpriseValues.newId(),
            declared: EnterpriseTimeDeclaration.at(epochMillis: now, zone: TimeZone.current)
        )
    }

    /// `finishing` admits a suspended company: a trip started before may still end (B-BR-EMP-171). The server decides again.
    func writableCompany(finishing: Bool = false) throws -> EnterpriseActiveCompany {
        revalidate()
        guard let current = active else { throw AppValidationError(String(localized: "enterprise.context.choose_before_recording")) }
        if current.locked {
            throw AppValidationError(String(localized: "enterprise.custody.locked_new"))
        }
        guard finishing ? current.summary.offersFinish : current.summary.offersNewWork else {
            throw AppValidationError(EnterpriseStatusLabels.title(current.summary.status))
        }
        return current
    }

    /// Distribution never offers company capture or employee tracking. Held deliveries keep their original scope.
    func canUseCompanyDemoTools(_ selected: EnterpriseActiveCompany) -> Bool {
        #if DEBUG && targetEnvironment(simulator)
        guard InterfaceTestData.showsCompany, selected.summary.dataMode == .synthetic,
              selected.partition == active?.partition, selected.enrollment == active?.enrollment,
              active?.summary.dataMode == .synthetic, !selected.locked, active?.locked == false else { return false }
        return true
        #else
        return false
        #endif
    }

    var allowsCompanyPhotos: Bool {
        guard let active, active.summary.offersNewWork else { return false }
        return canUseCompanyDemoTools(active)
    }

    private func confirmedMode(_ partition: EnterprisePartition) throws -> EnterpriseDataMode {
        guard let active, active.partition == partition, !active.locked,
              let held = heldSnapshot(partition, membershipId: active.summary.membershipId), !held.locked,
              held.companyMode == active.summary.dataMode else { throw EnterpriseAccessError.stale }
        return active.summary.dataMode
    }

    var panelGeneration: UUID { generation }

    var currentPanelGuide: EnterprisePanelGuide? {
        guard !isBusy, accessError == nil, selectionConfirmed, !invitationBusy, !isOffline, let active, !active.locked,
              active.summary.offersNewWork, let held = heldSnapshot(active.partition, membershipId: active.summary.membershipId),
              !held.locked, held.companyMode == active.summary.dataMode else { return nil }
        return active.panelGuide
    }

    func panelDestination(_ link: EnterprisePanelLink, generation rendered: UUID, online: Bool, emptyInput: Bool) -> URL? {
        let guide = currentPanelGuide
        return link.destination(generation: rendered, current: generation, guide: guide, connected: online && !isOfflineProbe(),
                                signedIn: accountId != nil && isOriginSupported, busy: isBusy || invitationBusy,
                                confirmed: guide != nil, emptyInvitation: emptyInput && invitationPreview == nil &&
                                    invitationResult == nil && active == nil)
    }

    // MARK: - Member tracking policy

    /// A locked device or a changed enrollment no longer owns the answer or the screen.
    func canShowTrackingPolicy(for selected: EnterpriseActiveCompany) -> Bool {
        guard canUseCompanyDemoTools(selected), let active, !active.locked, active.enrollment == selected.enrollment,
              let held = heldSnapshot(selected.partition, membershipId: selected.summary.membershipId),
              !held.locked, held.enrollment == selected.enrollment else { return false }
        return true
    }

    /// A trip may outlive the process. Closing a stale recording never starts a location manager.
    func recoverTracking(_ tripId: String, partition: EnterprisePartition, membershipId: String) throws {
        guard let selected = active, selected.partition == partition, selected.summary.membershipId == membershipId,
              canShowTrackingPolicy(for: selected), let expected = heldSnapshot(partition, membershipId: membershipId),
              expected.trips.first(where: { $0.id == tripId }) != nil else { return }
        var current = expected
        guard try current.recoverUncollectedTracking(tripId: tripId, summary: String(localized: "android.enterprise_tracking_title"))
        else { return }
        guard store.save(current, replacing: expected) else { throw AppValidationError(Self.accessMessage(.unavailable)) }
        snapshot = current
        deliverNow()
    }

    func trackingPolicy(for selected: EnterpriseActiveCompany) -> EnterpriseTrackingPolicy? {
        guard canShowTrackingPolicy(for: selected), let policy = snapshot?.trackingPolicy,
              policy.matches(membershipId: selected.summary.membershipId,
                             enrollmentId: selected.enrollment.enrollmentId) else { return nil }
        return policy
    }

    var canReadTrackingPolicy: Bool {
        if isOfflineProbe() { return false }
        #if DEBUG && targetEnvironment(simulator)
        if InterfaceTestData.showsCompany { return false }
        #endif
        return true
    }

    func readTrackingPolicy(for selected: EnterpriseActiveCompany) async throws {
        revalidate()
        guard canShowTrackingPolicy(for: selected), canReadTrackingPolicy else { throw EnterpriseAccessError.stale }
        let token = generation
        let request = UUID()
        trackingRequest = request
        defer { if trackingRequest == request { trackingRequest = nil } }
        let response = try await companyClient().trackingPolicy(
            partition: selected.partition, membershipId: selected.summary.membershipId,
            enrollmentId: selected.enrollment.enrollmentId
        )
        try Task.checkCancellation()
        guard generation == token, trackingRequest == request, canReadTrackingPolicy,
              canShowTrackingPolicy(for: selected), var held = snapshot,
              response.matches(membershipId: held.membershipId, enrollmentId: selected.enrollment.enrollmentId)
        else { throw EnterpriseAccessError.stale }
        held.trackingPolicy = response
        guard store.save(held) else { throw EnterpriseAccessError.unavailable }
        snapshot = held
    }

    // MARK: - Missions

    private func cancelMissionRefresh() {
        missionTask?.cancel()
        missionTask = nil
        isRefreshingMissions = false
        missionAccessError = nil
        missionsRefreshed = false
    }

    private var boundMissionInbox: EnterpriseMissionInbox? {
        guard let current = active, !current.locked, current.partition.accountId == accountId,
              current.partition.origin == origin, let held = snapshot, held.partition == current.partition,
              let employee = current.employeeId, let inbox = held.missionInbox,
              inbox.matches(membershipId: current.summary.membershipId, enrollmentId: current.enrollment.enrollmentId, employeeId: employee) else {
            return nil
        }
        return inbox
    }

    var missionRows: [EnterpriseMissionRow] {
        guard let inbox = boundMissionInbox, let held = snapshot else { return [] }
        return inbox.rows(queue: held.queue, trips: held.trips)
    }

    var missionsLoaded: Bool { boundMissionInbox != nil }
    var missionAgeMillis: Int64? {
        guard let inbox = boundMissionInbox else { return nil }
        return Self.missionClock().age(of: inbox.received)
    }
    var missionsTruncated: Bool { boundMissionInbox?.page.truncated == true }
    var canRefreshMissions: Bool {
        !isRefreshingMissions && !isOffline && active?.locked == false && active?.employeeId != nil
    }

    func missionAssetId(_ id: String) -> String? {
        boundMissionInbox?.page.items.first { $0.id == id }?.assetId
    }

    private static func missionClock() -> EnterpriseMissionClock {
        EnterpriseMissionClock(
            processID: missionProcessID, elapsedMillis: Int64(ProcessInfo.processInfo.systemUptime * 1000),
            wallMillis: nowMillis()
        )
    }

    func refreshMissions() {
        revalidate()
        guard canRefreshMissions, let current = active, let employee = current.employeeId else { return }
        let token = generation
        let selected = companyClient()
        isRefreshingMissions = true
        missionAccessError = nil
        missionsRefreshed = false
        missionTask = Task { [weak self] in
            let result: Result<EnterpriseMissionPage, Error>
            do {
                result = .success(try await selected.missions(partition: current.partition, employeeId: employee,
                                                              mode: current.summary.dataMode))
            } catch {
                result = .failure(error)
            }
            guard let self, generation == token else { return }
            isRefreshingMissions = false
            missionTask = nil
            guard !Task.isCancelled, !isOfflineProbe(), let selected = active, !selected.locked,
                  selected.partition == current.partition, selected.summary.membershipId == current.summary.membershipId,
                  selected.enrollment.enrollmentId == current.enrollment.enrollmentId, selected.employeeId == employee,
                  current.partition.accountId == accountId, current.partition.origin == origin,
                  var held = snapshot, held.partition == current.partition else { return }
            do {
                let page = try result.get()
                let received = Self.missionClock()
                if var inbox = boundMissionInbox {
                    try inbox.refresh(page, received: received)
                    held.missionInbox = inbox
                } else {
                    held.missionInbox = try EnterpriseMissionInbox(
                        membershipId: current.summary.membershipId, enrollmentId: current.enrollment.enrollmentId,
                        employeeId: employee, page: page, received: received
                    )
                }
                guard store.save(held) else { throw EnterpriseAccessError.unavailable }
                snapshot = held
                missionsRefreshed = true
            } catch {
                missionAccessError = Self.accessError(error)
            }
        }
    }

    func respondToMission(_ id: String, response: EnterpriseMissionResponse, reason: String?) -> Result<Void, AppValidationError> {
        do {
            let current = try writableCompany()
            guard var inbox = boundMissionInbox, let item = inbox.page.items.first(where: { $0.id == id }) else {
                throw EnterpriseMissionError.notAnswerable
            }
            let now = Self.nowMillis()
            let operation = try EnterpriseOperationBuilder.respondToMission(
                envelope: makeEnvelope(current, now: now), missionId: id, revision: item.revision, response: response, reason: reason
            )
            try inbox.addAnswer(missionId: id, operationId: operation.operationId, revision: item.revision, response: response)
            let summary = response == .accept
                ? String(localized: "android.enterprise_missions_accept")
                : String(localized: "android.enterprise_missions_decline")
            try enqueue(
                EnterpriseQueueItem(operation: operation, kind: .missionResponse, summary: summary, createdAtMillis: now),
                partition: current.partition
            ) { held in
                held.missionInbox = inbox
            }
            return .success(())
        } catch let error as EnterpriseMissionError {
            return .failure(Self.missionValidation(error))
        } catch EnterpriseOperationError.malformed {
            return .failure(AppValidationError(String(localized: "enterprise.meter.reason_invalid")))
        } catch {
            return .failure(Self.validation(error))
        }
    }

    static func missionValidation(_ error: EnterpriseMissionError) -> AppValidationError {
        let message: String
        switch error {
        case .notAccepted: message = String(localized: "android.enterprise_missions_start_not_confirmed")
        case .alreadyStarted: message = String(localized: "android.enterprise_missions_start_already")
        case .wrongAsset: message = String(localized: "android.enterprise_missions_refusal_wrong_vehicle")
        case .notAnswerable: message = String(localized: "android.enterprise_missions_refusal_not_answerable")
        case .alreadyAnswered: message = String(localized: "android.enterprise_missions_refusal_answered")
        case .invalidPage, .foreignBinding: message = String(localized: "android.enterprise_missions_unavailable")
        }
        return AppValidationError(message)
    }

    // MARK: - Trip field

    private func clearTripField() {
        tripFieldTask?.cancel()
        tripFieldTask = nil
        tripFieldRequest = nil
        tripField = nil
        isRefreshingTripField = false
        tripFieldError = nil
    }

    /// The server lists a trip only after its start was ACCEPTED; a start receipt dismissed later was accepted.
    func tripFieldAvailable(tripId: String) -> Bool {
        guard let current = active, !current.locked, let held = snapshot, held.partition == current.partition,
              let trip = held.openTrip(id: tripId) else { return false }
        let start = held.queue.first { $0.id == trip.startOperationId }
        return start == nil || start?.status == .accepted
    }

    var canRefreshTripField: Bool { !isRefreshingTripField && !isOffline }

    /// The read of this exact open trip, company session and enrollment, if any.
    func tripFieldState(tripId: String) -> EnterpriseTripFieldState? {
        guard let state = tripField, let current = active, !current.locked, state.partition == current.partition,
              state.membershipId == current.summary.membershipId, state.enrollmentId == current.enrollment.enrollmentId,
              state.tripId == tripId, snapshot?.openTrip(id: tripId) != nil else { return nil }
        return state
    }

    /// The plan that this open trip follows; a newer one waits for its driver (BR-ROUTE-006).
    func tripRoute(tripId: String) -> EnterpriseRouteHandover? {
        guard let current = active, !current.locked, let held = snapshot, held.partition == current.partition else { return nil }
        guard let state = tripFieldState(tripId: tripId) else { return held.routeHandover(tripId: tripId, incoming: nil) }
        guard let plan = state.field?.plan else { return nil }
        return held.routeHandover(tripId: tripId, incoming: plan)
    }

    private func keepRoute(_ plan: EnterpriseRoutePlan, tripId: String, in partition: EnterprisePartition) {
        guard let route = snapshot?.routeHandover(tripId: tripId, incoming: plan),
              snapshot?.openTrip(id: tripId)?.routePlan != route.active else { return }
        mutate(partition) { $0.keepRoutePlan(route.active, tripId: tripId) }
    }

    /// Reads the open trip's driver-safe projection, at most every five minutes unless forced.
    func refreshTripField(tripId: String, force: Bool = false) {
        revalidate()
        // The page of another open trip no longer needs its answer.
        if let request = tripFieldRequest, request.tripId != tripId { clearTripField() }
        guard tripFieldTask == nil, canRefreshTripField, tripFieldAvailable(tripId: tripId), let current = active,
              current.partition.accountId == accountId, current.partition.origin == origin else { return }
        if !force, let held = tripFieldState(tripId: tripId), Self.nowMillis() - held.receivedAtMillis < 300_000 { return }
        #if DEBUG && targetEnvironment(simulator)
        if InterfaceTestData.showsCompany {
            tripField = EnterpriseTripFieldState(
                partition: current.partition, membershipId: current.summary.membershipId, enrollmentId: current.enrollment.enrollmentId,
                tripId: tripId, field: InterfaceTestData.tripField(tripId, nowMillis: Self.nowMillis()), receivedAtMillis: Self.nowMillis()
            )
            return
        }
        #endif
        let token = generation
        let request = UUID()
        let sync = syncClient
        tripFieldRequest = (request, tripId)
        isRefreshingTripField = true
        tripFieldError = nil
        tripFieldTask = Task { [weak self] in
            let result: Result<EnterpriseTripField?, Error>
            do {
                result = .success(try await sync.tripField(partition: current.partition, enrollment: current.enrollment, tripId: tripId))
            } catch {
                result = .failure(error)
            }
            guard let self, self.generation == token, self.tripFieldRequest?.id == request else { return }
            self.tripFieldRequest = nil
            self.isRefreshingTripField = false
            self.tripFieldTask = nil
            guard !Task.isCancelled, let selected = self.active, !selected.locked, selected.partition == current.partition,
                  selected.summary.membershipId == current.summary.membershipId, selected.enrollment == current.enrollment,
                  current.partition.accountId == self.accountId, self.snapshot?.openTrip(id: tripId) != nil else { return }
            switch result {
            case .success(let field):
                self.tripField = EnterpriseTripFieldState(
                    partition: current.partition, membershipId: current.summary.membershipId,
                    enrollmentId: current.enrollment.enrollmentId, tripId: tripId, field: field, receivedAtMillis: Self.nowMillis()
                )
                if let plan = field?.plan { self.keepRoute(plan, tripId: tripId, in: current.partition) }
            case .failure(let error):
                self.tripFieldError = Self.syncMessage(error)
            }
        }
    }

    /// `trip.start` for an assigned asset with a reading or a written reason.
    public func startTrip(
        assetId: String, evidence: EnterpriseMeterEvidence, departureRunId: String?, missionId: String? = nil,
        reviewWarningAccepted: Bool = false
    ) -> Result<Void, AppValidationError> {
        do {
            let current = try writableCompany()
            guard let employee = current.employeeId else {
                throw AppValidationError(String(localized: "enterprise.driver.unknown"))
            }
            guard let asset = findAsset(assetId) else { throw AppValidationError(String(localized: "enterprise.assets.choose_from_list")) }
            if snapshot?.openTrip(assetId: asset.id) != nil {
                throw AppValidationError(String(localized: "android.enterprise_trips_refusal_asset"))
            }
            if let missionId {
                guard let held = snapshot, let inbox = boundMissionInbox else { throw EnterpriseMissionError.notAccepted }
                try inbox.readyTrip(missionId: missionId, assetId: assetId, queue: held.queue, trips: held.trips)
            }
            let now = Self.nowMillis()
            let tripId = EnterpriseValues.newId()
            let operation = try EnterpriseOperationBuilder.startTrip(
                envelope: makeEnvelope(current, now: now), tripId: tripId, assetId: asset.id, driverEmployeeId: employee,
                evidence: evidence, departureRunId: departureRunId, missionId: missionId
            )
            let label = Self.assetLabel(asset)
            var meterId: String?
            if case .reading(let id, _, _, _, _, _) = evidence { meterId = id }
            try enqueue(EnterpriseQueueItem(operation: operation, kind: .tripStart, summary: String(localized: "enterprise.queue.trip_start", defaultValue: "Trip start · \(label)"),
                                            createdAtMillis: now), partition: current.partition) { snapshot in
                snapshot.trips.append(EnterpriseTripRecord(id: tripId, assetId: asset.id, assetLabel: label,
                                                           startOperationId: operation.operationId, startedAtMillis: now,
                                                           startMeterId: meterId, missionId: missionId,
                                                           departureRunId: departureRunId,
                                                           authorMembershipId: current.summary.membershipId,
                                                           reviewWarningAccepted: reviewWarningAccepted ? true : nil))
            }
            return .success(())
        } catch let error as EnterpriseMissionError {
            return .failure(Self.missionValidation(error))
        } catch {
            return .failure(Self.validation(error))
        }
    }

    /// `trip.finish` of the open trip; it depends on the start until the server received it.
    func finishTrip(
        evidence: EnterpriseMeterEvidence, tripId: String, returnRunId: String?,
        expectedBinding: EnterpriseReturnChecklistBinding
    ) -> Result<Void, AppValidationError> {
        do {
            let current = try writableCompany(finishing: true)
            guard let trip = snapshot?.openTrip(id: tripId),
                  returnChecklistBinding(tripId: trip.id) == expectedBinding else {
                throw AppValidationError(String(localized: "enterprise.trip.none_open"))
            }
            if let returnRunId {
                guard let completed = returnChecklistCompletion(tripId: trip.id, runId: returnRunId),
                      snapshot?.queue.first(where: { $0.id == completed.operationId })?.status == .accepted else {
                    throw AppValidationError(String(localized: "enterprise.trip_transition.wait_return"))
                }
            }
            let startItem = snapshot?.queue.first { $0.id == trip.startOperationId }
            if startItem?.status == .rejected {
                throw AppValidationError(String(localized: "enterprise.trip.start_refused"))
            }
            // Only an ACCEPTED start is a trip on the server; a held or dismissed one keeps the dependency.
            let dependency: String? = startItem?.status == .accepted ? nil : trip.startOperationId
            let now = Self.nowMillis()
            guard now >= (trip.lifecycle?.last?.declaredAtMillis ?? trip.startedAtMillis) else {
                throw AppValidationError(String(localized: "enterprise.trip_transition.changed"))
            }
            let operation = try EnterpriseOperationBuilder.finishTrip(
                envelope: makeEnvelope(current, now: now), tripId: trip.id, evidence: evidence,
                startOperationId: dependency, returnRunId: returnRunId
            )
            try enqueue(EnterpriseQueueItem(operation: operation, kind: .tripFinish,
                                            summary: String(localized: "enterprise.queue.trip_finish", defaultValue: "Trip end · \(trip.assetLabel)"), createdAtMillis: now),
                        partition: current.partition) { snapshot in
                if let index = snapshot.trips.firstIndex(where: { $0.id == trip.id }) {
                    snapshot.trips[index].finishOperationId = operation.operationId
                    snapshot.trips[index].finishedAtMillis = now
                }
            }
            return .success(())
        } catch {
            return .failure(Self.validation(error))
        }
    }

    public func transitionTrip(
        _ action: EnterpriseTripTransitionAction, tripId: String, reasonText: String,
        expectedPartition: EnterprisePartition
    ) -> Result<Void, AppValidationError> {
        do {
            let current = try writableCompany()
            guard current.partition == expectedPartition, let original = snapshot?.openTrip(id: tripId),
                  original.admits(action) else {
                throw AppValidationError(String(localized: "enterprise.trip_transition.changed"))
            }
            let start = snapshot?.queue.first { $0.id == original.startOperationId }
            if start?.status == .rejected {
                throw AppValidationError(String(localized: "enterprise.trip.start_refused"))
            }
            let reason = reasonText.trimmingCharacters(in: .whitespacesAndNewlines)
            if action == .cancel && reason.isEmpty {
                throw AppValidationError(String(localized: "enterprise.trip_transition.reason_required"))
            }
            let now = Self.nowMillis()
            let operation = try EnterpriseOperationBuilder.transitionTrip(
                envelope: makeEnvelope(current, now: now), tripId: tripId, action: action,
                expectedRevision: original.nextLifecycleRevision, reason: reason.isEmpty ? nil : reason,
                startOperationId: start?.status == .accepted ? nil : original.startOperationId
            )
            var changed = original
            try changed.recordTransition(action, operationId: operation.operationId, declaredAtMillis: now)
            let label = EnterpriseTripLifecycleLabels.action(action)
            try enqueue(EnterpriseQueueItem(operation: operation, kind: .tripLifecycle, summary: label, createdAtMillis: now),
                        partition: current.partition) { snapshot in
                if let index = snapshot.trips.firstIndex(where: { $0.id == tripId }) {
                    snapshot.trips[index] = changed
                }
            }
            return .success(())
        } catch {
            return .failure(Self.validation(error))
        }
    }

    /// Removes a trip whose start the server refused; nothing else is ever discarded locally.
    public func dismissRefusedTrip(_ tripId: String) {
        guard let current = active, let trip = snapshot?.trips.first(where: { $0.id == tripId }),
              snapshot?.queue.first(where: { $0.id == trip.startOperationId })?.status == .rejected else {
            return
        }
        mutate(current.partition) { snapshot in
            // Its unsent steps become final first, so removing the trip never releases them to the server.
            EnterpriseQueue.refuseCommandsOfRejectedStarts(in: &snapshot)
            snapshot.trips.removeAll { $0.id == tripId }
        }
    }

    /// The open trip of this vehicle and its latest finished ones (B-BR-EMP-638). A missing start leaves costs independent.
    func costTrips(assetId: String?, partition: EnterprisePartition, membershipId: String) -> [EnterpriseTripRecord] {
        guard let active, !active.locked, active.partition == partition, partition.accountId == accountId,
              partition.origin == origin, active.summary.membershipId == membershipId,
              let held = snapshot, held.partition == partition, held.membershipId == membershipId,
              held.enrollment == active.enrollment, let employee = active.employeeId, let assetId else { return [] }
        return held.offeredCostTrips(assetId: assetId, employeeId: employee)
    }

    /// The choice is checked again at save, also when newer finished trips pushed it out of the offered list.
    private func checkCostTrip(_ id: String?, assetId: String, company: EnterpriseActiveCompany) throws {
        guard let id else { return }
        guard let held = snapshot, held.partition == company.partition, let employee = company.employeeId,
              held.costTrips(assetId: assetId, employeeId: employee).contains(where: { $0.id == id }) else {
            throw AppValidationError(String(localized: "android.enterprise_cost_trip_changed"))
        }
    }

    /// Record the immutable expense first. An optional photo always has a separate local outcome.
    func submitExpense(
        partition: EnterprisePartition, membershipId: String, assetId: String, values: EnterpriseExpenseValues,
        linkedTripId: String?
    ) -> Result<String, AppValidationError> {
        do {
            let current = try writableCompany()
            guard current.partition == partition, partition.accountId == accountId, partition.origin == origin,
                  current.summary.membershipId == membershipId, current.enrollment.membershipId == membershipId,
                  let held = snapshot, held.partition == partition, held.membershipId == membershipId,
                  held.enrollment == current.enrollment else { throw EnterpriseAccessError.stale }
            guard let asset = findAsset(assetId) else { throw AppValidationError(String(localized: "enterprise.assets.choose_from_list")) }
            try checkCostTrip(linkedTripId, assetId: asset.id, company: current)
            let now = Self.nowMillis()
            let operation = try EnterpriseOperationBuilder.submitExpense(
                envelope: makeEnvelope(current, now: now), expenseId: EnterpriseValues.newId(), assetId: asset.id,
                category: values.category, paidCentavos: values.paid, companyCentavos: values.company,
                payer: values.payer, linkedTripId: linkedTripId
            )
            let label = "\(Self.categoryLabel(values.category)) · \(AbastevoTheme.formatCentavos(values.paid))"
            let item = EnterpriseQueueItem(
                operation: operation, kind: .expense,
                summary: String(localized: "enterprise.queue.expense", defaultValue: "Expense · \(label)"), createdAtMillis: now
            )
            guard item.expenseFact(partition: partition, enrollment: current.enrollment) != nil else {
                throw AppValidationError(String(localized: "android.enterprise_expenses_save_failed"))
            }
            try enqueue(item, partition: partition) { _ in }
            return .success(item.id)
        } catch {
            return .failure(Self.validation(error))
        }
    }

    /// Writes the fueling and its optional, separate receipt target before delivery.
    func submitFueling(
        partition: EnterprisePartition, membershipId: String, assetId: String, form: EnterpriseFuelingFormInput,
        evidence: EnterpriseMeterEvidence, receipt: Data?, linkedTripId: String? = nil
    ) -> Result<EnterpriseFuelingSave, AppValidationError> {
        do {
            let current = try writableCompany()
            guard current.partition == partition, current.summary.membershipId == membershipId,
                  let responsibleId = current.employeeId else {
                throw AppValidationError(String(localized: "android.enterprise_fuelings_responsible_unknown"))
            }
            guard let asset = findAsset(assetId) else {
                throw AppValidationError(String(localized: "enterprise.assets.choose_from_list"))
            }
            try checkCostTrip(linkedTripId, assetId: asset.id, company: current)
            let input = try form.makeInput(asset: asset, responsibleId: responsibleId, evidence: evidence)
            let now = Self.nowMillis()
            let id = EnterpriseValues.newId()
            let operation = try EnterpriseFuelingOperations.build(
                envelope: makeEnvelope(current, now: now), fuelingId: id, input: input, linkedTripId: linkedTripId
            )
            let label = Self.assetLabel(asset)
            let saved = try EnterpriseFuelingSave.persist(receipt: receipt, save: {
                try enqueue(EnterpriseQueueItem(
                    operation: operation, kind: .fueling,
                    summary: String(localized: "enterprise.fueling.queue_title", defaultValue: "Fueling · \(label)"),
                    createdAtMillis: now
                ), partition: current.partition) { _ in }
            }, attach: { photo in
                // This second write rechecks ownership and permission against the just-committed operation.
                try attachCostReceipt(photo, kind: .fueling, operationId: operation.operationId,
                                      partition: partition, membershipId: membershipId).get()
            })
            return .success(saved)
        } catch is EnterpriseOperationError {
            return .failure(AppValidationError(String(localized: "android.enterprise_fuelings_capture_invalid")))
        } catch {
            return .failure(Self.validation(error))
        }
    }

    func attachCostReceipt(
        _ bytes: Data, kind: EnterpriseCommandKind, operationId: String, partition: EnterprisePartition, membershipId: String
    ) -> Result<Void, AppValidationError> {
        do {
            let current = try writableCompany()
            let held = try photoSnapshot(current, partition: partition, membershipId: membershipId)
            guard let owner = held.queue.first(where: { $0.id == operationId && $0.kind == kind }),
                  owner.status != .rejected, ownsCost(owner, company: current) else {
                throw AppValidationError(String(localized: "android.enterprise_receipts_local_unknown_record"))
            }
            try savePhoto(bytes, owner: owner, targetKind: kind == .expense ? "EXPENSE" : "FUELING",
                          targetId: owner.operation.entityId, in: held)
            return .success(())
        } catch {
            return .failure(Self.validation(error))
        }
    }

    /// A photo of a departure or final reading, or of a reported problem (EMP-DOC-004, B-BR-EMP-372).
    func attachTripPhoto(
        _ bytes: Data, operationId: String, partition: EnterprisePartition, membershipId: String
    ) -> Result<Void, AppValidationError> {
        do {
            let current = try writableCompany()
            let held = try photoSnapshot(current, partition: partition, membershipId: membershipId)
            guard let owner = held.queue.first(where: { $0.id == operationId }) else {
                throw AppValidationError(String(localized: "android.enterprise_receipts_local_unknown_record"))
            }
            if let readingId = held.readingPhotoTarget(operationId) {
                try savePhoto(bytes, owner: owner, targetKind: "METER_READING", targetId: readingId, in: held)
            } else if held.admitsIncidentPhoto(operationId) {
                try savePhoto(bytes, owner: owner, targetKind: EnterpriseIncidentOperations.attachmentTarget,
                              targetId: owner.operation.entityId, in: held)
            } else {
                throw AppValidationError(String(localized: "android.enterprise_receipts_local_unknown_record"))
            }
            return .success(())
        } catch {
            return .failure(Self.validation(error))
        }
    }

    private func photoSnapshot(
        _ current: EnterpriseActiveCompany, partition: EnterprisePartition, membershipId: String
    ) throws -> EnterprisePartitionSnapshot {
        guard allowsCompanyPhotos, current.partition == partition, current.summary.membershipId == membershipId,
              partition.accountId == accountId, partition.origin == origin, current.enrollment.membershipId == membershipId,
              let held = snapshot, !held.locked, held.partition == partition,
              held.membershipId == membershipId, held.enrollment == current.enrollment else {
            throw AppValidationError(String(localized: "android.enterprise_receipts_local_unknown_record"))
        }
        return held
    }

    private func savePhoto(
        _ bytes: Data, owner: EnterpriseQueueItem, targetKind: String, targetId: String, in snapshot: EnterprisePartitionSnapshot
    ) throws {
        var held = snapshot
        var attachment = try prepareReceipt(
            bytes, partition: held.partition, operation: owner.operation, targetKind: targetKind, targetId: targetId
        )
        if owner.status.isReceived && !owner.holdsOrphanCost { attachment.status = .pending }
        held.attachments.append(attachment)
        guard store.save(held) else {
            store.deleteReceipt(partition: held.partition, documentId: attachment.documentId)
            throw AppValidationError(String(localized: "android.enterprise_receipts_local_invalid"))
        }
        self.snapshot = held
        deliverNow()
    }

    private func prepareReceipt(
        _ receipt: Data, partition: EnterprisePartition, operation: EnterpriseSealedOperation, targetKind: String, targetId: String
    ) throws -> EnterpriseAttachmentItem {
        guard !receipt.isEmpty, receipt.count <= EnterpriseAttachmentWire.maxBytes else {
            throw AppValidationError(String(localized: "android.enterprise_receipts_refused_too_large"))
        }
        guard receipt.count >= 4, receipt.starts(with: [0xff, 0xd8, 0xff]), receipt.suffix(2).elementsEqual([0xff, 0xd9]) else {
            throw AppValidationError(String(localized: "android.enterprise_receipts_refused_unsupported"))
        }
        let attachments = snapshot?.attachments ?? []
        guard attachments.count < 500 else {
            throw AppValidationError(String(localized: "android.enterprise_receipts_local_full"))
        }
        let pendingBytes = attachments.filter {
            $0.status == .waitingOwner || $0.status == .pending || $0.status == .exhausted
        }.reduce(Int64(0)) { total, item in total + item.bytes }
        guard pendingBytes + Int64(receipt.count) <= 16 * 1024 * 1024 else {
            throw AppValidationError(String(localized: "android.enterprise_receipts_local_budget"))
        }
        let documentId = EnterpriseValues.newId()
        guard store.saveReceipt(receipt, partition: partition, documentId: documentId) else {
            throw AppValidationError(String(localized: "android.enterprise_receipts_local_invalid"))
        }
        return EnterpriseAttachmentItem(
            documentId: documentId, declarationId: EnterpriseValues.newId(), linkId: EnterpriseValues.newId(),
            sha256: EnterpriseCanonicalJson.sha256Hex(receipt), bytes: Int64(receipt.count),
            targetKind: targetKind, targetId: targetId, ownerOperationId: operation.operationId
        )
    }

    /// Reads the applicable departure checklist of an asset on the company channel.
    public func loadChecklist(assetId: String, context: String) async -> Result<EnterpriseChecklistApplicable, AppValidationError> {
        guard let current = active, !isOfflineProbe() else {
            return .failure(AppValidationError(String(localized: "enterprise.checklist.connect")))
        }
        #if DEBUG && targetEnvironment(simulator)
        if InterfaceTestData.showsCompany {
            return .success(InterfaceTestData.checklist(assetId: assetId, context: context, nowMillis: Self.nowMillis()))
        }
        #endif
        do {
            let applicable = try await companyClient().applicableChecklist(
                organizationId: current.partition.organizationId, assetId: assetId, context: context, mode: current.summary.dataMode
            )
            return .success(applicable)
        } catch {
            return .failure(AppValidationError(Self.accessMessage(Self.accessError(error))))
        }
    }

    /// Starts the company's current questions, or goes on with the unfinished run of this vehicle and moment.
    func startChecklistRun(_ applicable: EnterpriseChecklistApplicable) -> Result<Void, AppValidationError> {
        checklistChange(finishing: false) { book in _ = try book.start(applicable, nowMillis: Self.nowMillis()) }
    }

    /// Saved at once, so closing the page or the app loses no answer.
    func answerChecklistRun(_ runId: String, position: Int, answer: EnterpriseChecklistAnswer, note: String) -> Result<Void, AppValidationError> {
        let written = note.trimmingCharacters(in: .whitespacesAndNewlines)
        return checklistChange(finishing: true) { book in
            try book.answer(runId: runId, position: position, answer: answer, note: written, nowMillis: Self.nowMillis())
        }
    }

    /// `check.run.complete`; the finished run and its command are saved together.
    func completeChecklistRun(_ run: EnterpriseChecklistRun, acknowledged: Bool) -> Result<Void, AppValidationError> {
        do {
            let current = try writableCompany(finishing: true)
            guard var book = snapshot?.currentChecklistRuns else { throw EnterpriseReturnChecklistError.binding }
            let now = Self.nowMillis()
            let operation = try book.complete(runId: run.id, envelope: makeEnvelope(current, now: now), acknowledged: acknowledged, nowMillis: now)
            let label = findAsset(run.applicable.assetId).map { Self.assetLabel($0) } ?? (run.applicable.name ?? "")
            let context = run.applicable.context
            let summary = context == "DEPARTURE"
                ? String(localized: "enterprise.queue.checklist", defaultValue: "Departure checklist · \(label)")
                : "\(EnterpriseLabels.checklistContext(context)) · \(label)"
            try enqueue(EnterpriseQueueItem(operation: operation, kind: .checklist, summary: summary, createdAtMillis: now),
                        partition: current.partition) { $0.checklistRuns = book }
            return .success(())
        } catch {
            return .failure(returnChecklistFailure(error))
        }
    }

    /// The departure checklist a new trip of this vehicle relies on.
    func latestDeparture(assetId: String) -> EnterpriseChecklistRun? {
        snapshot?.latestDeparture(assetId: assetId, nowMillis: Self.nowMillis())
    }

    /// Asks for the company's own result of the runs it received. A failed read keeps the earlier words on the page.
    func readChecklistResults(assetId: String) async {
        guard let current = active, !current.locked, !isOffline else { return }
        #if DEBUG && targetEnvironment(simulator)
        if InterfaceTestData.showsCompany { return }
        #endif
        let token = generation
        for run in snapshot?.readableChecklistRuns(assetId: assetId) ?? [] {
            guard let result = try? await companyClient().checklistRun(
                organizationId: current.partition.organizationId, assetId: assetId, runId: run.id, context: run.applicable.context,
                mode: current.summary.dataMode
            ), generation == token, !Task.isCancelled else { return }
            do { try saveChecklistRuns(current) { book in try book.remember(result) } } catch { return }
        }
    }

    private func checklistChange(finishing: Bool, _ change: (inout EnterpriseChecklistRunBook) throws -> Void) -> Result<Void, AppValidationError> {
        do {
            try saveChecklistRuns(try writableCompany(finishing: finishing), change)
            return .success(())
        } catch {
            return .failure(returnChecklistFailure(error))
        }
    }

    private func saveChecklistRuns(_ current: EnterpriseActiveCompany,
                                   _ change: (inout EnterpriseChecklistRunBook) throws -> Void) throws {
        guard var held = heldSnapshot(current.partition, membershipId: current.summary.membershipId) else {
            throw EnterpriseReturnChecklistError.binding
        }
        var book = held.currentChecklistRuns
            ?? EnterpriseChecklistRunBook(membershipId: held.membershipId, enrollmentId: current.enrollment.enrollmentId)
        try change(&book)
        held.checklistRuns = book
        guard store.save(held) else { throw EnterpriseReturnChecklistError.unavailable }
        snapshot = held
    }

    func returnChecklistBinding(tripId: String) -> EnterpriseReturnChecklistBinding? {
        guard let current = active, current.partition.accountId == accountId, current.partition.origin == origin,
              !current.locked, snapshot?.partition == current.partition, let trip = snapshot?.openTrip(id: tripId) else { return nil }
        return EnterpriseReturnChecklistBinding(partition: current.partition, membershipId: current.summary.membershipId,
                                                enrollmentId: current.enrollment.enrollmentId, tripId: trip.id,
                                                assetId: trip.assetId, generation: generation)
    }

    func returnChecklistBook(_ binding: EnterpriseReturnChecklistBinding) -> EnterpriseReturnChecklistBook? {
        guard returnChecklistBinding(tripId: binding.tripId) == binding, let trip = snapshot?.openTrip(id: binding.tripId),
              let book = snapshot?.returnChecklists, book.matches(membershipId: binding.membershipId, enrollmentId: binding.enrollmentId) else {
            return nil
        }
        return book.bound(to: trip)
    }

    func refreshReturnChecklist(_ binding: EnterpriseReturnChecklistBinding) async -> Result<Void, AppValidationError> {
        guard returnChecklistBinding(tripId: binding.tripId) == binding, !isOfflineProbe() else {
            return .failure(AppValidationError(String(localized: "enterprise.checklist.connect")))
        }
        do {
            let applicable = try await companyClient().applicableChecklist(organizationId: binding.partition.organizationId,
                                                                           assetId: binding.assetId, context: "RETURN",
                                                                           mode: confirmedMode(binding.partition))
            guard !Task.isCancelled else { return .success(()) }
            try changeReturnChecklist(binding) { book, _ in try book.remember(applicable) }
            return .success(())
        } catch {
            if !Task.isCancelled { return .failure(returnChecklistFailure(error)) }
            return .success(())
        }
    }

    func startReturnChecklist(_ binding: EnterpriseReturnChecklistBinding) -> Result<Void, AppValidationError> {
        do {
            let rejected = (returnChecklistBook(binding)?.draft?.completion).flatMap { completed in
                snapshot?.queue.first(where: { $0.id == completed.operationId })?.status == .rejected ? completed.runId : nil
            }
            try changeReturnChecklist(binding) { book, trip in
                _ = try book.start(trip: trip, nowMillis: Self.nowMillis(), rejectedRunId: rejected)
            }
            return .success(())
        } catch { return .failure(returnChecklistFailure(error)) }
    }

    func updateReturnChecklist(_ binding: EnterpriseReturnChecklistBinding, draftId: String,
                               position: Int, answer: EnterpriseChecklistAnswer?, note: String) -> Result<Void, AppValidationError> {
        do {
            try changeReturnChecklist(binding) { book, trip in
                guard var draft = book.draft, draft.id == draftId else { throw EnterpriseReturnChecklistError.binding }
                try draft.update(position: position, answer: answer, note: note, nowMillis: Self.nowMillis())
                try book.replace(draft, trip: trip)
            }
            return .success(())
        } catch { return .failure(returnChecklistFailure(error)) }
    }

    func acknowledgeReturnChecklist(_ binding: EnterpriseReturnChecklistBinding, draftId: String,
                                    acknowledged: Bool) -> Result<Void, AppValidationError> {
        do {
            try changeReturnChecklist(binding) { book, trip in
                guard var draft = book.draft, draft.id == draftId else { throw EnterpriseReturnChecklistError.binding }
                try draft.acknowledge(acknowledged, nowMillis: Self.nowMillis())
                try book.replace(draft, trip: trip)
            }
            return .success(())
        } catch { return .failure(returnChecklistFailure(error)) }
    }

    func completeReturnChecklist(_ binding: EnterpriseReturnChecklistBinding, draftId: String) -> Result<Void, AppValidationError> {
        do {
            let company = try writableCompany(finishing: true)
            guard returnChecklistBinding(tripId: binding.tripId) == binding, let trip = snapshot?.openTrip(id: binding.tripId),
                  var book = returnChecklistBook(binding), var draft = book.draft, draft.id == draftId, draft.matches(trip) else {
                throw EnterpriseReturnChecklistError.binding
            }
            let now = Self.nowMillis()
            let operation = try draft.complete(envelope: makeEnvelope(company, now: now), nowMillis: now)
            try book.replace(draft, trip: trip)
            try enqueue(EnterpriseQueueItem(operation: operation, kind: .checklist,
                                            summary: String(localized: "enterprise.checklist.return_title"), createdAtMillis: now),
                        partition: binding.partition) { snapshot in
                snapshot.returnChecklists = book
            }
            return .success(())
        } catch { return .failure(returnChecklistFailure(error)) }
    }

    public func returnChecklistCompletion(tripId: String, runId: String) -> EnterpriseReturnChecklistCompletion? {
        guard let binding = returnChecklistBinding(tripId: tripId), let trip = snapshot?.openTrip(id: tripId),
              let draft = returnChecklistBook(binding)?.draft, draft.matches(trip),
              let completed = draft.completion, completed.tripId == trip.id, completed.runId == runId,
              completed.completedAtMillis >= trip.startedAtMillis, completed.completedAtMillis <= Self.nowMillis(),
              let item = snapshot?.queue.first(where: { $0.id == completed.operationId }), item.kind == .checklist,
              item.operation.entityId == completed.runId, item.operation.type == EnterpriseOperationBuilder.checklistComplete,
              item.status != .rejected,
              let fields = try? EnterpriseCanonicalJson.parse(item.operation.canonical).objectValue,
              fields["membership_id"]?.textValue == binding.membershipId,
              fields["enrollment_id"]?.textValue == binding.enrollmentId,
              fields["owner_account_id"]?.textValue == binding.partition.accountId,
              fields["api_origin"]?.textValue == binding.partition.origin,
              fields["org_id"]?.textValue == binding.partition.organizationId,
              let payload = fields["payload"]?.objectValue, payload["context"]?.textValue == "RETURN",
              payload["asset_id"]?.textValue == trip.assetId else { return nil }
        return completed
    }

    func refreshReturnChecklistRun(_ binding: EnterpriseReturnChecklistBinding,
                                   completion: EnterpriseReturnChecklistCompletion) async -> Result<Void, AppValidationError> {
        guard !isOfflineProbe(), returnChecklistCompletion(tripId: binding.tripId, runId: completion.runId) == completion,
              snapshot?.queue.first(where: { $0.id == completion.operationId })?.status == .accepted else {
            return .failure(AppValidationError(String(localized: "enterprise.checklist.connect")))
        }
        do {
            let run = try await companyClient().checklistRun(organizationId: binding.partition.organizationId,
                                                            assetId: binding.assetId, runId: completion.runId, context: "RETURN",
                                                            mode: confirmedMode(binding.partition))
            guard !Task.isCancelled else { return .success(()) }
            try changeReturnChecklist(binding) { book, _ in try book.rememberRun(run) }
            return .success(())
        } catch {
            if !Task.isCancelled { return .failure(returnChecklistFailure(error)) }
            return .success(())
        }
    }

    private func changeReturnChecklist(_ binding: EnterpriseReturnChecklistBinding,
                                       _ change: (inout EnterpriseReturnChecklistBook, EnterpriseTripRecord) throws -> Void) throws {
        _ = try writableCompany(finishing: true)
        guard returnChecklistBinding(tripId: binding.tripId) == binding, var held = snapshot, let trip = held.openTrip(id: binding.tripId) else {
            throw EnterpriseReturnChecklistError.binding
        }
        var book = held.returnChecklists ?? EnterpriseReturnChecklistBook(membershipId: binding.membershipId, enrollmentId: binding.enrollmentId)
        guard book.matches(membershipId: binding.membershipId, enrollmentId: binding.enrollmentId) else {
            throw EnterpriseReturnChecklistError.binding
        }
        book = book.bound(to: trip)
        try change(&book, trip)
        held.returnChecklists = book
        guard store.save(held) else { throw EnterpriseReturnChecklistError.unavailable }
        snapshot = held
    }

    private func returnChecklistFailure(_ error: Error) -> AppValidationError {
        if let validation = error as? AppValidationError { return validation }
        if let issue = error as? EnterpriseReturnChecklistError {
            switch issue {
            case .binding, .unavailable:
                return AppValidationError(String(localized: "android.enterprise_checklists_save_failed"))
            case .notRequired:
                return AppValidationError(String(localized: "android.enterprise_checklists_none_required"))
            case .expired:
                return AppValidationError(String(localized: "android.enterprise_checklists_expired"))
            case .beforeStart:
                return AppValidationError(String(localized: "android.enterprise_checklists_refusal_before_start"))
            case .acknowledgementRequired:
                return AppValidationError(String(localized: "android.enterprise_checklists_refusal_ack"))
            case .full:
                return AppValidationError(String(localized: "android.enterprise_checklists_refusal_full"))
            case .invalid:
                return AppValidationError(String(localized: "android.enterprise_checklists_refusal_invalid"))
            }
        }
        if let issue = error as? EnterpriseChecklistFailure {
            switch issue {
            case .photoRequired:
                return AppValidationError(String(localized: "enterprise.checklist.photo_contact_fleet"))
            case .answerNotAllowed:
                return AppValidationError(String(localized: "android.enterprise_checklists_refusal_not_allowed"))
            case .incomplete:
                return AppValidationError(String(localized: "android.enterprise_checklists_refusal_incomplete"))
            case .invalid:
                return AppValidationError(String(localized: "android.enterprise_checklists_refusal_invalid"))
            }
        }
        if error is EnterpriseAccessError { return AppValidationError(Self.accessMessage(Self.accessError(error))) }
        return AppValidationError(String(localized: "android.enterprise_checklists_refusal_other"))
    }

    func enqueue(_ item: EnterpriseQueueItem, partition: EnterprisePartition,
                 update: (inout EnterprisePartitionSnapshot) -> Void) throws {
        guard var current = snapshot, current.partition == partition else {
            throw AppValidationError(String(localized: "enterprise.context.choose_before_recording"))
        }
        do {
            try EnterpriseQueue.enqueue(item, into: &current, employeeId: active?.employeeId)
        } catch EnterpriseQueueError.tripUnavailable {
            throw AppValidationError(String(localized: "android.enterprise_cost_trip_changed"))
        } catch EnterpriseQueueError.full {
            throw AppValidationError(String(localized: "enterprise.queue.full"))
        } catch EnterpriseQueueError.locked {
            throw AppValidationError(String(localized: "enterprise.custody.locked_new"))
        }
        guard let expected = snapshot else { throw AppValidationError(Self.accessMessage(.unavailable)) }
        update(&current)
        if item.kind == .tripFinish || item.kind == .tripLifecycle {
            guard let active, active.partition == current.partition, active.enrollment == current.enrollment else {
                throw AppValidationError(Self.accessMessage(.stale))
            }
            try current.followTracking(tripId: item.operation.entityId, envelope: makeEnvelope(active, now: item.createdAtMillis),
                                       summary: String(localized: "android.enterprise_tracking_title"))
        }
        guard store.save(current, replacing: expected) else { throw AppValidationError(Self.accessMessage(.unavailable)) }
        snapshot = current
        deliverNow()
    }

    public func retryNow(_ id: String) {
        guard let current = active else { return }
        mutate(current.partition) { EnterpriseQueue.retryNow(id: id, in: &$0) }
        deliverNow(asked: true)
    }

    /// Delivers what is due and asks for pending decisions. Waits already counted are not reset.
    func checkNow() {
        guard let current = active else { return }
        mutate(current.partition) { EnterpriseQueue.askReviewsNow(in: &$0) }
        deliverNow(asked: true)
    }

    public func dismiss(_ id: String) {
        guard let current = active else { return }
        mutate(current.partition) { EnterpriseQueue.dismiss(id: id, in: &$0) }
    }

    /// Applies a change to a partition: the selected one in memory, any other on disk only.
    private func mutate(_ partition: EnterprisePartition, _ change: (inout EnterprisePartitionSnapshot) -> Void) {
        let isSelected = snapshot?.partition == partition
        guard let expected = isSelected ? snapshot : store.load(partition) else { return }
        var current = expected
        change(&current)
        guard store.save(current, replacing: expected) else {
            // Do not display a receipt that has not been saved, or immediately redeliver the old snapshot.
            if isSelected {
                stopDelivery()
                report.fail(.unavailable)
            }
            return
        }
        if isSelected { snapshot = current }
    }

    // MARK: - Delivery

    /// `asked` is the driver's own "Send now", also when a delivery is already under way.
    public func deliverNow(asked: Bool = false) {
        #if DEBUG && targetEnvironment(simulator)
        if InterfaceTestData.showsCompany { return }
        #endif
        guard let current = active, !isOfflineProbe(), accountId == current.partition.accountId else { return }
        if asked {
            deliveryAsked = true
            if report.delivery != nil { report.askDelivery() }
        }
        guard deliveryTask == nil else { return }
        let token = UUID()
        deliveryToken = token
        isDelivering = true
        wakeTask?.cancel()
        wakeTask = nil
        deliveryTask = Task { [weak self] in
            await self?.drain(current, token: token)
        }
    }

    private func stopDelivery() {
        deliveryTask?.cancel()
        deliveryTask = nil
        deliveryToken = nil
        deliveryAsked = false
        heldDelivery = nil
        wakeTask?.cancel()
        wakeTask = nil
        isDelivering = false
    }

    // MARK: - Work of every company on this device

    /// Counts and a size only. A read that fails is announced as unchecked and never as nothing.
    func deviceWork() -> EnterpriseDeviceWork {
        guard let accountId, isOriginSupported else { return .none }
        return store.deviceWork(accountId: accountId, origin: origin)
    }

    func countWaitingWork() {
        waitingWork = deviceWork()
    }

    /// B-BR-EMP-783: "Send now" offers the held work of every company of this account once, each with its own device
    /// contact and enrollment. No company is selected by it, and what is not confirmed stays here.
    func deliverEveryCompany() async {
        #if DEBUG && targetEnvironment(simulator)
        if InterfaceTestData.showsCompany { return }
        #endif
        guard !isOfflineProbe(), let account = accountId, isOriginSupported else { return }
        let token = generation
        deliverNow()
        await deliveryTask?.value
        let companies = store.heldPartitions(accountId: account, origin: origin)?.snapshots ?? []
        for held in companies where held.partition != active?.partition && EnterprisePartitionWork(held).items > 0 {
            await deliverHeld(held, generation: token)
        }
    }

    private func deliverHeld(_ held: EnterprisePartitionSnapshot, generation token: UUID) async {
        guard let known = held.enrollment, let mode = held.companyMode,
              let contact = try? await syncClient.confirmDevice(partition: held.partition, membershipId: held.membershipId, known: known, mode: mode),
              generation == token, deliveryTask == nil, contact.enrollment.enrollmentId == known.enrollmentId,
              accountId == held.partition.accountId, origin == held.partition.origin else { return }
        switch contact.verdict {
        case .erase: return store.erase(held.partition)
        case .lock: mutate(held.partition) { $0.locked = true }
        case .active: break
        }
        let company = EnterpriseActiveCompany(
            partition: held.partition,
            summary: EnterpriseContextSummary(organizationId: held.partition.organizationId, membershipId: held.membershipId, name: "",
                                              status: nil, dataMode: mode),
            employeeId: nil, enrollment: known, confirmedAtMillis: Self.nowMillis(), statusObservedAtMillis: Self.nowMillis(), locked: held.locked
        )
        let delivery = UUID()
        deliveryToken = delivery
        heldDelivery = held.partition
        isDelivering = true
        deliveryTask = Task { [weak self] in await self?.drain(company, token: delivery) }
        await deliveryTask?.value
    }

    private func drain(_ current: EnterpriseActiveCompany, token: UUID) async {
        defer {
            if deliveryToken == token {
                deliveryToken = nil
                deliveryTask = nil
                deliveryAsked = false
                heldDelivery = nil
                isDelivering = false
                scheduleWake()
            }
        }
        let sync = syncClient
        var askContact = false
        for _ in 0..<10 {
            guard deliveryToken == token, !Task.isCancelled, !isOfflineProbe(),
                  let held = store.load(current.partition) else { return }
            let batch = EnterpriseQueue.dueBatch(held, nowMillis: Self.nowMillis())
            if batch.isEmpty { break }
            do {
                let acks = try await sync.deliver(partition: current.partition, operations: batch.map { $0.operation })
                guard deliveryToken == token, !Task.isCancelled else { return }
                deliveryAnswered(current)
                mutate(current.partition) { EnterpriseQueue.apply(acks, to: &$0, nowMillis: Self.nowMillis()) }
            } catch {
                guard deliveryToken == token, !Task.isCancelled else { return }
                let failure = EnterpriseSyncError(errorValue: error)
                let ids = batch.map { $0.id }
                switch failure {
                case .offline:
                    deliveryStopped(current, .offline)
                    mutate(current.partition) {
                        EnterpriseQueue.applyFailure(ids: ids, code: "OFFLINE", countsAttempt: false, to: &$0,
                                                     nowMillis: Self.nowMillis(), retryAfterMillis: nil)
                    }
                    return
                case .signInRequired:
                    deliveryStopped(current, .signInRequired)
                    return
                case .refused(let status, let code, let retryAfter):
                    mutate(current.partition) {
                        EnterpriseQueue.applyFailure(ids: ids, code: code ?? "HTTP_\(status)", countsAttempt: true, to: &$0,
                                                     nowMillis: Self.nowMillis(), retryAfterMillis: retryAfter.map { $0 * 1000 })
                    }
                    askContact = status == 403 || status == 404
                    if askContact || status == 401 || status == 429 || status >= 500 {
                        deliveryStopped(current, failure.accessError)
                        break
                    }
                    continue
                case .unavailable, .invalidResponse:
                    deliveryStopped(current, .unavailable)
                    mutate(current.partition) {
                        EnterpriseQueue.applyFailure(ids: ids, code: "UNAVAILABLE", countsAttempt: true, to: &$0,
                                                     nowMillis: Self.nowMillis(), retryAfterMillis: nil)
                    }
                }
                break
            }
        }
        await deliverAttachments(current, token: token)
        await askReviews(current, token: token)
        if askContact {
            await recheckDevice(current, token: token)
        }
    }

    /// Only the company in use speaks on the pages; the others report where "Send now" asked for them.
    private func deliveryAnswered(_ current: EnterpriseActiveCompany) {
        guard active?.partition == current.partition, report.failure != nil || report.delivery != nil else { return }
        report.clearFailures()
    }

    private func deliveryStopped(_ current: EnterpriseActiveCompany, _ error: EnterpriseAccessError) {
        guard active?.partition == current.partition else { return }
        var next = report
        next.stopDelivery(error, asked: deliveryAsked)
        if next != report { report = next }
    }

    private func deliverAttachments(_ current: EnterpriseActiveCompany, token: UUID) async {
        let sync = syncClient
        for _ in 0..<5 {
            guard attachmentDeliveryIsCurrent(current, token: token),
                  let held = store.load(current.partition),
                  let item = EnterpriseQueue.dueAttachment(held, nowMillis: Self.nowMillis()) else { return }
            guard let content = store.loadReceipt(partition: current.partition, documentId: item.documentId),
                  EnterpriseCanonicalJson.sha256Hex(content) == item.sha256 else {
                finishAttachment(item, partition: current.partition, storage: nil, refused: "LOCAL_COPY_MISSING", failure: nil, retryAfter: nil)
                continue
            }
            var refusalSource = EnterpriseAttachmentWire.RefusalSource.signedSession
            do {
                let session = try await sync.openAttachment(
                    partition: current.partition, enrollment: current.enrollment, declarationId: item.declarationId,
                    documentId: item.documentId, linkId: item.linkId, sha256: item.sha256, bytes: item.bytes,
                    targetKind: item.targetKind, targetId: item.targetId
                )
                guard attachmentDeliveryIsCurrent(current, token: token) else { return }
                var storage = session.storage
                if storage == .uploading {
                    guard let capability = session.capability else {
                        finishAttachment(item, partition: current.partition, storage: nil, refused: nil, failure: "UPLOAD_WINDOW_CLOSED", retryAfter: nil)
                        continue
                    }
                    refusalSource = .capabilityUpload
                    storage = try await sync.upload(partition: current.partition, documentId: item.documentId,
                                                    capability: capability, content: content)
                }
                guard attachmentDeliveryIsCurrent(current, token: token) else { return }
                finishAttachment(item, partition: current.partition, storage: storage, refused: nil, failure: nil, retryAfter: nil)
            } catch {
                guard attachmentDeliveryIsCurrent(current, token: token) else { return }
                let failure = EnterpriseSyncError(errorValue: error)
                switch failure {
                case .offline, .signInRequired:
                    deliveryStopped(current, failure.accessError)
                    return
                case .refused(let status, let code, let retryAfter):
                    let isFinalRefusal = EnterpriseAttachmentWire.isFinalRefusal(status: status, code: code, source: refusalSource)
                    finishAttachment(item, partition: current.partition, storage: nil, refused: isFinalRefusal ? (code ?? "REFUSED") : nil,
                                     failure: code ?? "HTTP_\(status)", retryAfter: retryAfter.map { $0 * 1000 })
                case .unavailable, .invalidResponse:
                    finishAttachment(item, partition: current.partition, storage: nil, refused: nil, failure: "UNAVAILABLE", retryAfter: nil)
                }
            }
        }
    }

    /// Held records wait for the company. Their decision is asked for once per turn, apart from delivery.
    private func askReviews(_ current: EnterpriseActiveCompany, token: UUID) async {
        guard attachmentDeliveryIsCurrent(current, token: token), let held = store.load(current.partition) else { return }
        let expected = EnterpriseQueue.dueReviews(held, nowMillis: Self.nowMillis())
        if expected.isEmpty { return }
        var retryAfter: Int64?
        var wasAsked = true
        do {
            let answers = try await syncClient.reviewResults(partition: current.partition, enrollment: current.enrollment, expected: expected)
            guard attachmentDeliveryIsCurrent(current, token: token) else { return }
            deliveryAnswered(current)
            mutate(current.partition) { EnterpriseQueue.applyReviews(answers, for: expected, to: &$0, nowMillis: Self.nowMillis()) }
            return
        } catch {
            guard attachmentDeliveryIsCurrent(current, token: token) else { return }
            let failure = EnterpriseSyncError(errorValue: error)
            deliveryStopped(current, failure.accessError)
            switch failure {
            case .offline, .signInRequired: wasAsked = false
            case .refused(_, _, let seconds): retryAfter = seconds.map { $0 * 1000 }
            case .unavailable, .invalidResponse: break
            }
        }
        mutate(current.partition) {
            EnterpriseQueue.applyReviewFailure(expected, countsAttempt: wasAsked, to: &$0, nowMillis: Self.nowMillis(),
                                               retryAfterMillis: retryAfter)
        }
    }

    private func attachmentDeliveryIsCurrent(_ current: EnterpriseActiveCompany, token: UUID) -> Bool {
        if heldDelivery == current.partition {
            return deliveryToken == token && !Task.isCancelled && !isOfflineProbe() && accountId == current.partition.accountId &&
                origin == current.partition.origin && store.load(current.partition)?.locked == false
        }
        guard let active else { return false }
        return deliveryToken == token && !Task.isCancelled && !isOfflineProbe() && !active.locked &&
            accountId == current.partition.accountId && active.partition == current.partition &&
            active.enrollment.enrollmentId == current.enrollment.enrollmentId &&
            active.enrollment.membershipId == current.enrollment.membershipId
    }

    private func finishAttachment(_ item: EnterpriseAttachmentItem, partition: EnterprisePartition, storage: EnterpriseAttachmentStorage?,
                                  refused: String?, failure: String?, retryAfter: Int64?) {
        let isSelected = snapshot?.partition == partition
        guard var held = isSelected ? snapshot : store.load(partition) else { return }
        EnterpriseQueue.applyAttachment(id: item.id, storage: storage, refusedCode: refused, failureCode: failure, to: &held,
                                        nowMillis: Self.nowMillis(), retryAfterMillis: retryAfter)
        guard store.save(held) else { return }
        if isSelected { snapshot = held }
        if let status = held.attachments.first(where: { $0.id == item.id })?.status, status == .delivered || status == .refused {
            store.deleteReceipt(partition: partition, documentId: item.documentId)
        }
    }

    /// A whole-delivery 403/404 only asks the exact device contact once; only its verdict changes custody.
    private func recheckDevice(_ current: EnterpriseActiveCompany, token: UUID) async {
        guard deliveryToken == token else { return }
        do {
            let outcome = try await syncClient.confirmDevice(partition: current.partition, membershipId: current.summary.membershipId,
                                                             known: current.enrollment, mode: current.summary.dataMode)
            guard deliveryToken == token, active?.partition == current.partition else { return }
            switch outcome.verdict {
            case .active:
                break
            case .lock:
                cancelMissionRefresh()
                clearTripField()
                mutate(current.partition) { $0.locked = true }
                active = EnterpriseActiveCompany(partition: current.partition, summary: current.summary, employeeId: current.employeeId,
                                                 enrollment: outcome.enrollment, confirmedAtMillis: Self.nowMillis(),
                                                 statusObservedAtMillis: current.statusObservedAtMillis, locked: true)
                report.decide(.lockedRetained)
            case .erase:
                cancelMissionRefresh()
                clearTripField()
                stopDelivery()
                store.erase(current.partition)
                active = nil
                selectionConfirmed = false
                snapshot = nil
                report.decide(.erased)
            }
        } catch {
            // Generic refusals, outages and malformed answers never become an erase or lock.
        }
    }

    private func scheduleWake() {
        wakeTask?.cancel()
        wakeTask = nil
        guard active != nil, let held = snapshot,
              let wake = [EnterpriseQueue.nextWakeMillis(held), EnterpriseQueue.nextReviewMillis(held)].compactMap({ $0 }).min() else { return }
        let delay = min(max(wake - Self.nowMillis(), 1_000), 300_000)
        wakeTask = Task { [weak self] in
            try? await Task.sleep(nanoseconds: UInt64(delay) * 1_000_000)
            if Task.isCancelled { return }
            self?.deliverNow()
        }
    }

    // MARK: - Invitations

    public func previewInvitation(code: String) {
        guard !invitationBusy, invitationDecision == nil else { return }
        restartInvitation()
        let normalized = EnterpriseCompanyWire.normalizeInvitationCode(code)
        guard !normalized.isEmpty, normalized.count <= 160 else {
            invitationError = .invalidCode
            return
        }
        guard let owner = currentInvitationOwner else {
            invitationError = .signInRequired
            return
        }
        guard isOriginSupported, !isOfflineProbe() else {
            invitationError = isOriginSupported ? .offline : .unavailable
            return
        }
        let client = companyClient()
        let visit = invitationVisit
        invitationOwner = owner
        invitationBusy = true
        Task { [weak self] in
            let result: Result<EnterpriseInvitationPreview, Error>
            do {
                result = .success(try await client.previewInvitation(code: normalized))
            } catch {
                result = .failure(error)
            }
            guard let self, self.invitationVisit == visit else { return }
            guard self.currentInvitationOwner == owner else { return self.restartInvitation() }
            self.invitationBusy = false
            switch result {
            case .success(let preview):
                self.invitationCode = normalized
                self.invitationPreview = preview
            case .failure(let error):
                self.invitationError = EnterpriseCoordinator.accessError(error)
            }
        }
    }

    /// One operation id per decision; a retry repeats the same decision with the same id.
    public func decideInvitation(accept: Bool) {
        guard !invitationBusy, let code = invitationCode, let preview = invitationPreview, invitationResult == nil else { return }
        guard let owner = invitationOwner, owner == currentInvitationOwner else { return restartInvitation() }
        guard !isOfflineProbe() else {
            invitationError = .offline
            return
        }
        guard let decision = EnterpriseInvitationDecision(accept: accept, retrying: invitationDecision) else { return }
        let operationId = decision.operationId
        invitationDecision = decision
        invitationError = nil
        invitationBusy = true
        let client = companyClient()
        let visit = invitationVisit
        Task { [weak self] in
            let result: Result<EnterpriseInvitationAcknowledgement, Error>
            do {
                if accept {
                    result = .success(try await client.acceptInvitation(code: code, consentDigest: preview.consentDigest,
                                                                        operationId: operationId))
                } else {
                    result = .success(try await client.declineInvitation(code: code, operationId: operationId))
                }
            } catch {
                result = .failure(error)
            }
            guard let self else { return }
            guard self.invitationVisit == visit else {
                // The page was left, but the company may already be there: the list is read again.
                if accept, self.currentInvitationOwner == owner { self.contextsLoaded = false }
                return
            }
            guard self.currentInvitationOwner == owner else { return self.restartInvitation() }
            self.invitationBusy = false
            switch result {
            case .success(let ack):
                guard ack.matches(preview: preview, accepting: accept) else {
                    self.invitationError = .accessDenied
                    return
                }
                self.invitationResult = ack
                self.invitationDecision = nil
                self.invitationCode = nil
                self.contextsLoaded = false
                if ack.isActive, let account = self.accountId {
                    self.entryHints.record(true, accountId: account, origin: self.origin)
                }
            case .failure(let error):
                let failure = EnterpriseCoordinator.accessError(error)
                self.invitationError = failure
                if failure == .invalidCode || failure == .alreadyMember || failure == .conflict {
                    self.invitationDecision = nil
                }
            }
        }
    }

    public func restartInvitation() {
        invitationVisit = UUID()
        invitationCode = nil
        invitationPreview = nil
        invitationResult = nil
        invitationError = nil
        invitationDecision = nil
        invitationOwner = nil
        invitationBusy = false
    }

    // MARK: - Labels

    static func accessError(_ error: Error) -> EnterpriseAccessError {
        if let access = error as? EnterpriseAccessError { return access }
        if let sync = error as? EnterpriseSyncError { return sync.accessError }
        return .unavailable
    }

    static func validation(_ error: Error) -> AppValidationError {
        if let validation = error as? AppValidationError { return validation }
        if let operation = error as? EnterpriseOperationError {
            switch operation {
            case .malformed: return AppValidationError(String(localized: "android.enterprise_trips_capture_invalid"))
            case .unsupported: return AppValidationError(String(localized: "enterprise.queue.unsupported"))
            }
        }
        return AppValidationError(String(localized: "enterprise.queue.save_failed"))
    }

    public static func accessMessage(_ error: EnterpriseAccessError) -> String {
        switch error {
        case .signInRequired: return String(localized: "enterprise.access.sign_in")
        case .freshAuthRequired: return String(localized: "android.enterprise_invitation_fresh_required")
        case .invalidCode: return String(localized: "android.enterprise_invitation_invalid")
        case .unavailable: return String(localized: "android.enterprise_invitation_unavailable")
        case .conflict: return String(localized: "enterprise.access.conflict")
        case .alreadyMember: return String(localized: "android.enterprise_invitation_already_member")
        case .managedRestricted: return String(localized: "enterprise.access.managed")
        case .rateLimited: return String(localized: "android.enterprise_invitation_limited")
        case .stale: return String(localized: "enterprise.access.stale")
        case .accessDenied: return String(localized: "android.enterprise_context_denied")
        case .offline: return String(localized: "enterprise.access.offline")
        case .entitlementRequired: return String(localized: "enterprise.access.plan_required")
        case .membershipSuspended: return String(localized: "enterprise.access.membership_ended")
        case .organizationSuspended: return String(localized: "enterprise.access.company_suspended")
        case .deviceRevoked: return String(localized: "android.enterprise_sync_reason_device")
        }
    }

    static func syncMessage(_ error: Error) -> String {
        accessMessage(accessError(error))
    }

    /// Android's words for one photo. The app does not read the later check of a received file, so it only says that it arrived.
    public static func attachmentLabel(_ item: EnterpriseAttachmentItem, orphan: Bool = false) -> String {
        switch item.status {
        case .delivered: return String(localized: "enterprise.photo.delivered")
        case .refused:
            return item.lastCode == "LOCAL_COPY_MISSING" ? String(localized: "android.enterprise_receipts_label_missing")
                : String(localized: "android.enterprise_receipts_label_refused")
        case .waitingOwner: return String(localized: "android.enterprise_receipts_label_saved")
        case .pending:
            return orphan ? String(localized: "android.enterprise_receipts_label_saved") : String(localized: "android.enterprise_receipts_label_sending")
        case .exhausted:
            return orphan ? String(localized: "android.enterprise_receipts_label_saved") : String(localized: "android.enterprise_receipts_label_attention")
        }
    }

    /// Why a photo was refused; nil for every other state.
    static func attachmentReason(_ item: EnterpriseAttachmentItem) -> String? {
        guard item.status == .refused, let code = item.lastCode, code != "LOCAL_COPY_MISSING" else { return nil }
        switch code {
        case "OWNER_REJECTED": return String(localized: "android.enterprise_receipts_refusal_owner")
        case "FORBIDDEN": return String(localized: "android.enterprise_receipts_refusal_forbidden")
        case "VALIDATION_FAILED": return String(localized: "android.enterprise_receipts_refusal_validation")
        case "CONFLICT": return String(localized: "android.enterprise_receipts_refusal_conflict")
        case "OPERATION_ID_REUSED": return String(localized: "android.enterprise_receipts_refusal_reused")
        case "QUARANTINED": return String(localized: "android.enterprise_receipts_refusal_quarantined")
        case "FAILED", "REPLACED", "DELETED": return String(localized: "android.enterprise_receipts_refusal_failed")
        default: return codeLabel(code)
        }
    }

    public static func codeLabel(_ code: String?) -> String {
        switch code ?? "" {
        case "OFFLINE": return String(localized: "enterprise.code.offline")
        case "UNAVAILABLE": return String(localized: "enterprise.code.unavailable")
        case "DEPENDENCY_PENDING": return String(localized: "enterprise.code.dependency_pending")
        case "MALFORMED": return String(localized: "android.enterprise_sync_reason_malformed")
        case "FORBIDDEN": return String(localized: "android.enterprise_sync_reason_forbidden")
        case "DEVICE_REVOKED": return String(localized: "android.enterprise_sync_reason_device")
        case "MEMBERSHIP_ENDED": return String(localized: "android.enterprise_sync_reason_membership")
        case "INTAKE_WINDOW_CLOSED": return String(localized: "android.enterprise_sync_reason_window")
        case "ORG_SUSPENDED": return String(localized: "android.enterprise_sync_reason_suspended")
        case "OPERATION_ID_REUSED": return String(localized: "android.enterprise_sync_reason_reused")
        case "ENTITLEMENT_REQUIRED": return String(localized: "enterprise.code.entitlement_required")
        case "ASSET_UNAVAILABLE": return String(localized: "android.enterprise_sync_reason_asset_unavailable")
        case "ASSET_BUSY": return String(localized: "android.enterprise_sync_reason_asset_busy")
        case "TRIP_ALREADY_CLOSED": return String(localized: "android.enterprise_sync_reason_trip_closed")
        case "PERMISSION_CHANGED": return String(localized: "android.enterprise_sync_reason_permission_changed")
        case "PERIOD_LOCKED": return String(localized: "android.enterprise_sync_reason_period_locked")
        case "STALE_REVISION": return String(localized: "android.enterprise_sync_reason_revision")
        case "ORPHAN_REFERENCE": return String(localized: "android.enterprise_sync_reason_orphan")
        case "ACCESS_ENDED_BEFORE_RECEIPT": return String(localized: "android.enterprise_sync_reason_access_ended")
        case "ORG_SUSPENDED_GRACE": return String(localized: "android.enterprise_sync_reason_suspended_review")
        case "PLAN_CHANGED": return String(localized: "android.enterprise_sync_reason_plan")
        case "OWNER_REJECTED": return String(localized: "android.enterprise_receipts_refusal_owner")
        case EnterpriseQueue.startRejectedCode: return String(localized: "enterprise.code.start_rejected")
        case "LOCAL_COPY_MISSING": return String(localized: "android.enterprise_sync_file_missing")
        case "UPLOAD_WINDOW_CLOSED": return String(localized: "android.enterprise_sync_reason_window")
        case "": return String(localized: "enterprise.code.none")
        default: return code ?? ""
        }
    }

    public static func categoryLabel(_ category: String) -> String {
        switch category {
        case "FINE": return String(localized: "android.enterprise_expenses_category_fine")
        case "INSURANCE": return String(localized: "android.enterprise_expenses_category_insurance")
        case "LEASE": return String(localized: "android.enterprise_expenses_category_lease")
        case "MAINTENANCE": return String(localized: "android.enterprise_expenses_category_maintenance")
        case "OTHER": return String(localized: "android.enterprise_expenses_category_other")
        case "PARKING": return String(localized: "android.enterprise_expenses_category_parking")
        case "TOLL": return String(localized: "android.enterprise_expenses_category_toll")
        default: return category
        }
    }

    public static func roleLabel(_ role: String) -> String {
        switch role {
        case "OWNER": return String(localized: "android.enterprise_role_owner")
        case "ADMIN": return String(localized: "android.enterprise_role_admin")
        case "FLEET_MANAGER": return String(localized: "android.enterprise_role_fleet_manager")
        case "SUPERVISOR": return String(localized: "android.enterprise_role_supervisor")
        case "FINANCE": return String(localized: "android.enterprise_role_finance")
        case "APPROVER": return String(localized: "android.enterprise_role_approver")
        case "DRIVER": return String(localized: "android.enterprise_role_driver")
        case "OPERATIONS_STAFF": return String(localized: "android.enterprise_role_operations_staff")
        case "AUDITOR": return String(localized: "android.enterprise_role_auditor")
        case "DATA_MANAGER": return String(localized: "android.enterprise_role_data_manager")
        default: return String(localized: "android.enterprise_role_unknown")
        }
    }

    public static func assetLabel(_ asset: EnterpriseReferenceAsset) -> String {
        var parts = [asset.name]
        if !asset.fleetNumber.isEmpty { parts.append(asset.fleetNumber) }
        if !asset.plate.isEmpty { parts.append(asset.plate) }
        return parts.joined(separator: " · ")
    }
}

extension EnterpriseSyncError {
    /// Any thrown value as a delivery failure class.
    init(errorValue: Error) {
        if let known = errorValue as? EnterpriseSyncError {
            self = known
        } else if errorValue is EnterpriseAccessError {
            self = .unavailable
        } else {
            self = .invalidResponse
        }
    }
}

/// A detail may outlive its selected company in a navigation stack. Do not reuse its actions after re-entry.
struct EnterpriseTripReviewBinding: Equatable {
    let generation: UUID
    let familyId: String
    let partition: EnterprisePartition
    let membershipId: String
    let enrollment: EnterpriseEnrollment
    let tripId: String
}

extension EnterpriseCoordinator {
    func tripReviewBinding(_ tripId: String) -> EnterpriseTripReviewBinding? {
        guard let active, !active.locked, active.partition.accountId == accountId, active.partition.origin == origin,
              let family = sessions.currentFamilyId(), let held = snapshot, !held.locked,
              held.partition == active.partition, held.membershipId == active.summary.membershipId,
              held.enrollment == active.enrollment, let trip = held.trips.first(where: { $0.id == tripId }),
              trip.localState == .finished, held.ownsTrip(trip) else { return nil }
        return EnterpriseTripReviewBinding(
            generation: generation, familyId: family, partition: active.partition,
            membershipId: active.summary.membershipId, enrollment: active.enrollment, tripId: tripId
        )
    }

    /// A correction is new work for the company.
    var allowsTripResubmission: Bool { active.map { !$0.locked && $0.summary.offersNewWork } ?? false }

    /// The first submission ends a trip, so a suspended company still takes it.
    var allowsTripSubmission: Bool { active.map { !$0.locked && $0.summary.offersFinish } ?? false }

    func markTripReady(_ binding: EnterpriseTripReviewBinding) throws {
        try saveSubmission(binding, returning: nil)
    }

    private func saveSubmission(_ binding: EnterpriseTripReviewBinding, returning review: EnterpriseTripAuthorReview?) throws {
        guard tripReviewBinding(binding.tripId) == binding,
              review == nil ? allowsTripSubmission : allowsTripResubmission, let current = active,
              var held = snapshot else { throw EnterpriseAccessError.stale }
        let now = Self.nowMillis()
        do {
            try held.enqueueTripSubmission(
                envelope: makeEnvelope(current, now: now), tripId: binding.tripId, returning: review,
                summary: String(localized: "android.enterprise_trips_record_submission"), nowMillis: now
            )
        } catch EnterpriseQueueError.full {
            throw AppValidationError(String(localized: "enterprise.queue.full"))
        } catch EnterpriseQueueError.entryNotReceived {
            throw AppValidationError(String(localized: "android.enterprise_review_trip_entry_waiting"))
        } catch {
            throw AppValidationError(String(localized: "enterprise.trip_transition.changed"))
        }
        guard store.save(held) else { throw AppValidationError(String(localized: "enterprise.queue.save_failed")) }
        snapshot = held
        deliverNow()
    }

    /// B-BR-EMP-782: a note for the exact return on the screen, with the finish's own declaration of time.
    func addReturnedNote(
        _ binding: EnterpriseTripReviewBinding, returning review: EnterpriseTripAuthorReview, text: String
    ) -> Result<Void, AppValidationError> {
        guard tripReviewBinding(binding.tripId) == binding, allowsTripResubmission, var held = snapshot else {
            return .failure(AppValidationError(Self.accessMessage(.stale)))
        }
        do {
            try held.enqueueReturnedNote(
                operationId: EnterpriseValues.newId(), eventId: EnterpriseValues.newId(), returning: review, text: text,
                summary: EnterpriseTripLabels.event(.note), nowMillis: Self.nowMillis()
            )
        } catch EnterpriseQueueError.full {
            return .failure(AppValidationError(String(localized: "enterprise.queue.full")))
        } catch is EnterpriseOperationError {
            return .failure(AppValidationError(String(localized: "android.enterprise_trips_capture_invalid")))
        } catch {
            return .failure(Self.validation(error))
        }
        guard store.save(held) else { return .failure(AppValidationError(String(localized: "enterprise.queue.save_failed"))) }
        snapshot = held
        deliverNow()
        return .success(())
    }

    /// A fresh read is mandatory even when the screen already contains a return.
    /// Nil is a locally queued resubmission, never a claim of server acceptance.
    func checkTripReview(
        _ binding: EnterpriseTripReviewBinding, previous: EnterpriseTripAuthorReview?, resubmit: Bool
    ) async throws -> EnterpriseTripAuthorReview? {
        guard !isOfflineProbe(), tripReviewBinding(binding.tripId) == binding,
              let revision = snapshot?.acceptedTripRevision(binding.tripId),
              !resubmit || (allowsTripResubmission && previous?.state == .returned && previous?.revision == revision &&
                            previous?.tripId == binding.tripId) else { throw EnterpriseAccessError.stale }
        #if DEBUG && targetEnvironment(simulator)
        if InterfaceTestData.showsCompany {
            return InterfaceTestData.returnedTrip(binding.tripId, revision: revision, nowMillis: Self.nowMillis())
        }
        #endif
        let decision = try await companyClient().tripAuthorReview(
            partition: binding.partition, tripId: binding.tripId, familyId: binding.familyId,
            mode: confirmedMode(binding.partition)
        )
        try Task.checkCancellation()
        guard !isOfflineProbe(), tripReviewBinding(binding.tripId) == binding,
              snapshot?.acceptedTripRevision(binding.tripId) == revision,
              decision.canReplace(previous, revision: revision) else { throw EnterpriseAccessError.stale }
        if resubmit && decision.confirmsReturn(previous) {
            try saveSubmission(binding, returning: decision)
            return nil
        }
        return decision
    }
}

struct EnterpriseFuelingReviewBinding: Equatable {
    let generation: UUID
    let familyId: String
    let partition: EnterprisePartition
    let enrollment: EnterpriseEnrollment
    let employeeId: String
    let operationId: String
    let fuelingId: String
    let payloadDigest: String
    let receiptRevision: Int64
    let receivedAt: String
}

extension EnterpriseCoordinator {
    private func ownsCost(_ item: EnterpriseQueueItem, company: EnterpriseActiveCompany) -> Bool {
        if item.kind == .expense {
            return item.expenseFact(partition: company.partition, enrollment: company.enrollment) != nil
        }
        guard item.kind == .fueling, let employee = company.employeeId else { return false }
        return item.ownedFuelingId(partition: company.partition, enrollment: company.enrollment, employeeId: employee) != nil
    }

    /// Ask the existing company queue to deliver due work. Only resume exhausted items of this record.
    func sendCostNow(_ item: EnterpriseQueueItem, partition: EnterprisePartition, membershipId: String) throws {
        guard !isDelivering, !isOfflineProbe(), let active, !active.locked,
              active.partition == partition, partition.accountId == accountId, partition.origin == origin,
              active.summary.membershipId == membershipId, active.enrollment.membershipId == membershipId,
              var held = snapshot, held.partition == partition, !held.locked,
              held.membershipId == membershipId, held.enrollment == active.enrollment,
              held.queue.first(where: { $0.id == item.id }) == item, ownsCost(item, company: active),
              item.canSendFueling(attachments: held.attachments) || item.canSendExpense(attachments: held.attachments) else {
            throw EnterpriseAccessError.stale
        }
        var paused: [String] = []
        if item.status == .exhausted { paused.append(item.id) }
        if item.status.isReceived {
            paused += held.attachments.filter { (item.ownsFuelingReceipt($0) || item.ownsExpenseReceipt($0)) && $0.status == .exhausted }.map(\.id)
        }
        if !paused.isEmpty {
            for id in paused { EnterpriseQueue.retryNow(id: id, in: &held) }
            guard store.save(held) else { throw EnterpriseAccessError.unavailable }
            snapshot = held
        }
        deliverNow(asked: true)
    }

    func fuelingReviewBinding(_ operationId: String) -> EnterpriseFuelingReviewBinding? {
        guard let active, !active.locked, active.partition.accountId == accountId, active.partition.origin == origin,
              active.summary.organizationId == active.partition.organizationId,
              active.summary.membershipId == active.enrollment.membershipId,
              let employee = active.employeeId, let family = sessions.currentFamilyId(),
              let held = snapshot, !held.locked, held.partition == active.partition,
              held.membershipId == active.summary.membershipId, held.enrollment == active.enrollment,
              let item = held.queue.first(where: { $0.id == operationId }),
              let revision = item.entityRevision, let receivedAt = item.receivedAt,
              let fueling = item.acceptedFuelingId(
                  partition: held.partition, enrollment: active.enrollment, employeeId: employee
              ) else { return nil }
        return EnterpriseFuelingReviewBinding(
            generation: generation, familyId: family, partition: held.partition, enrollment: active.enrollment,
            employeeId: employee, operationId: item.id, fuelingId: fueling, payloadDigest: item.operation.payloadDigest,
            receiptRevision: revision, receivedAt: receivedAt
        )
    }

    func checkFuelingReview(_ binding: EnterpriseFuelingReviewBinding) async throws -> EnterpriseFuelingAuthorReview {
        try Task.checkCancellation()
        guard !isOfflineProbe(), fuelingReviewBinding(binding.operationId) == binding else { throw EnterpriseAccessError.stale }
        #if DEBUG && targetEnvironment(simulator)
        if InterfaceTestData.showsCompany, let item = snapshot?.queue.first(where: { $0.id == binding.operationId }),
           let fact = EnterpriseFuelingOperations.fact(item.operation, partition: binding.partition) {
            return InterfaceTestData.returnedFueling(fact, nowMillis: Self.nowMillis())
        }
        #endif
        let decision = try await companyClient().fuelingAuthorReview(
            partition: binding.partition, fuelingId: binding.fuelingId, familyId: binding.familyId,
            mode: confirmedMode(binding.partition)
        )
        try Task.checkCancellation()
        guard !isOfflineProbe(), fuelingReviewBinding(binding.operationId) == binding else { throw EnterpriseAccessError.stale }
        return decision
    }
}

struct EnterpriseExpenseReviewBinding: Equatable {
    let generation: UUID
    let familyId: String
    let partition: EnterprisePartition
    let enrollment: EnterpriseEnrollment
    let employeeId: String?
    let operationId: String
    let receiptRevision: Int64
    let receivedAt: String
    let digest: String
    let original: EnterpriseExpenseFact
}

extension EnterpriseCoordinator {
    func expenseReviewBinding(_ operationId: String) -> EnterpriseExpenseReviewBinding? {
        guard let active, !active.locked, active.partition.accountId == accountId, active.partition.origin == origin,
              active.summary.organizationId == active.partition.organizationId,
              active.enrollment.membershipId == active.summary.membershipId,
              let family = sessions.currentFamilyId(), let held = snapshot, !held.locked, held.partition == active.partition,
              held.membershipId == active.summary.membershipId, held.enrollment == active.enrollment,
              let owner = held.queue.first(where: { $0.id == operationId }), owner.hasAcceptedExpenseReceipt,
              let revision = owner.entityRevision, let receivedAt = owner.receivedAt,
              let original = owner.expenseFact(partition: held.partition, enrollment: active.enrollment) else { return nil }
        return EnterpriseExpenseReviewBinding(
            generation: generation, familyId: family, partition: held.partition, enrollment: active.enrollment,
            employeeId: active.employeeId, operationId: owner.id, receiptRevision: revision, receivedAt: receivedAt,
            digest: owner.operation.payloadDigest, original: original
        )
    }

    var allowsExpenseCorrection: Bool { active.map { !$0.locked && $0.summary.offersNewWork } ?? false }

    private func validateExpenseContext(_ binding: EnterpriseExpenseReviewBinding) throws {
        try Task.checkCancellation()
        guard !isOfflineProbe(), expenseReviewBinding(binding.operationId) == binding else { throw EnterpriseAccessError.stale }
    }

    /// Re-read on every attempt, even after an uncertain reply. Changed history stops the write.
    func checkExpenseReview(
        _ binding: EnterpriseExpenseReviewBinding, previous: EnterpriseExpenseAuthorReview?, correction: EnterpriseExpenseCorrection?
    ) async throws -> (decision: EnterpriseExpenseAuthorReview, changed: Bool) {
        try validateExpenseContext(binding)
        if let correction {
            guard allowsExpenseCorrection, let previous, correction.matches(previous),
                  previous.expenseId == binding.original.id, previous.assetId == binding.original.assetId else {
                throw EnterpriseAccessError.stale
            }
        }
        let client = companyClient()
        let latest = try await client.expenseAuthorReview(
            partition: binding.partition, original: binding.original, familyId: binding.familyId
        )
        try validateExpenseContext(binding)
        guard latest.canReplace(previous) else { throw EnterpriseAccessError.conflict }
        guard let correction else { return (latest, false) }
        guard latest == previous, correction.matches(latest) else { return (latest, true) }
        guard allowsExpenseCorrection else { throw EnterpriseAccessError.stale }
        let updated = try await client.correctExpense(
            partition: binding.partition, correction: correction, familyId: binding.familyId
        )
        try validateExpenseContext(binding)
        return (updated, false)
    }
}
