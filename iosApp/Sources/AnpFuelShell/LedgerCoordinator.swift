import Foundation
import Combine
import SwiftUI
import AnpFuelCore

/// Vehicle ledger, monthly indicators, vehicle admission and private cloud sync for the SwiftUI shell.
///
/// Records live in `snapshot.ledgerEntries`; queue, acknowledgements, conflicts,
/// cursors and the capability lease live in `LedgerSyncStore`, one state per
/// account and origin. Network calls run on the signed transport actor and
/// URLSession; only published state changes on the main actor.
@MainActor
public final class LedgerCoordinator: ObservableObject {
    @Published public private(set) var syncState: LedgerSyncState?
    @Published public private(set) var isSyncing = false
    @Published public private(set) var isPulling = false
    @Published public private(set) var isWorking = false
    @Published public private(set) var notice: String?
    /// Why the last change to the entries was not kept. The pages of entries show it.
    @Published private(set) var entryIssue: String?
    @Published public private(set) var restorePreview: LedgerRestorePreview?
    private var restoreTask: Task<Void, Never>?
    private var restoreToken: UUID?

    private weak var host: AppStateViewModel?
    private let sessions: SignedSessionSource
    private let store: LedgerSyncStore
    private let efficiencyStore = LedgerEfficiencyPreferenceStore()
    private var dispatchTask: Task<Void, Never>?
    private var dispatchToken: UUID?
    private var wakeTask: Task<Void, Never>?
    private var migrated = false

    init(host: AppStateViewModel, sessions: SignedSessionSource, store: LedgerSyncStore = LedgerSyncStore()) {
        self.host = host
        self.sessions = sessions
        self.store = store
    }

    static func nowMillis() -> Int64 {
        return Int64(Date().timeIntervalSince1970 * 1000)
    }

    public var currentScope: LedgerSyncScope? {
        guard let host else { return nil }
        return LedgerSyncScope(accountId: host.currentAccountIdOrNil, origin: host.snapshot.apiEnvironment.origin)
    }

    private var records: [LedgerEntryRecord] {
        host?.snapshot.ledgerEntries ?? []
    }

    // MARK: - State

    /// Loads the state of the current account and origin; migrates first-ledger refuels once.
    public func refresh() {
        guard let host else { return }
        if let preview = restorePreview, preview.owner != host.accountDataExportScope { cancelRestore() }
        if !migrated {
            migrated = true
            let resolved = LedgerLegacyMigration.resolveFuels(host.snapshot.ledgerEntries, vehicles: host.snapshot.vehicles)
            if resolved != host.snapshot.ledgerEntries {
                host.snapshot.ledgerEntries = resolved
                host.persist()
            }
        }
        if let scope = currentScope {
            syncState = store.load(scope: scope)
        } else {
            syncState = nil
        }
    }

    @discardableResult
    private func save(_ state: LedgerSyncState) -> Bool {
        guard store.save(state) else {
            notice = String(localized: "ledger.scope.write_failed")
            entryIssue = notice
            return false
        }
        if currentScope == state.scope { syncState = state }
        return true
    }

    private func mutate(_ change: (LedgerSyncState) -> LedgerSyncState) {
        guard let scope = currentScope else { return }
        save(change(store.load(scope: scope)))
    }

    public func status(of record: LedgerEntryRecord) -> LedgerRecordSyncStatus {
        let status = LedgerSyncEngine.status(of: record, in: syncState)
        if status == .pending, let dataset = record.dataset, !canResolve(dataset) { return .paused }
        return status
    }

    public func dismissNotice() {
        notice = nil
    }

    func dismissEntryIssue() {
        entryIssue = nil
    }

    // MARK: - Entries

    /// The failure names the field, so the form marks it.
    func save(form: LedgerEntryForm, editing existing: LedgerEntryRecord?) -> Result<LedgerEntryRecord, LedgerFormError> {
        guard let host else { return .failure(.recordInvalid) }
        entryIssue = nil
        let result = form.save(
            id: existing?.id ?? LedgerIds.newId(), in: host.snapshot, timezone: TimeZone.current.identifier,
            write: { host.saveSelection($0) }
        )
        if case .success = result { queueEntries() }
        return result
    }

    /// Keeps on the next record of the vehicle that a fill before it was not registered.
    func declareGap(before record: LedgerEntryRecord) {
        guard let host, keep(host.snapshot.storing(record.with(missedFillBefore: true)), in: host) else { return }
        queueEntries()
    }

    /// Deleting is always free: the local copy goes now and a tombstone keeps pulls from restoring it.
    /// False leaves the entry where it was.
    @discardableResult
    public func delete(_ record: LedgerEntryRecord) -> Bool {
        guard let host, keep(host.snapshot.removing(record), in: host) else { return false }
        if let dataset = record.dataset {
            let now = Self.nowMillis()
            mutate { LedgerSyncEngine.markDeleted($0, dataset: dataset, recordId: record.id, nowMillis: now) }
            dispatchPending()
        }
        return true
    }

    /// The entries on screen change only after the write succeeded. Otherwise the person reads why nothing changed.
    private func keep(_ next: PersistedAppSnapshot, in host: AppStateViewModel) -> Bool {
        entryIssue = nil
        guard host.saveSelection(next) else {
            entryIssue = LedgerFormError.notSaved.localizedMessage
            return false
        }
        return true
    }

    private func queueEntries() {
        let now = Self.nowMillis()
        mutate { LedgerSyncEngine.reconcile($0, records: records, nowMillis: now) }
        dispatchPending()
    }

    public func exportCsv() -> String {
        return LedgerCsvExport.build(records)
    }

    public func indicators(vehicle: VehicleRecord, year: Int, month: Int) -> Result<LedgerMonthlyIndicators, LedgerIndicatorError> {
        do {
            let result = try LedgerIndicators.monthly(
                vehicle: vehicle,
                records: records,
                year: year,
                month: month,
                timezone: TimeZone.current.identifier
            )
            return .success(result)
        } catch let error as LedgerIndicatorError {
            return .failure(error)
        } catch {
            return .failure(.inputOutOfBounds)
        }
    }

    // MARK: - Local estimated efficiency

    var estimateScope: LedgerEstimateScope? {
        guard let host, !host.isAuthWorking else { return nil }
        return LedgerEstimateScope(accountId: host.currentAccountIdOrNil, origin: host.snapshot.apiEnvironment.origin)
    }

    func estimatedEfficiency(for vehicleId: String, in scope: LedgerEstimateScope) -> LedgerEstimatedEfficiency? {
        guard scope == estimateScope, host?.snapshot.vehicles.contains(where: { $0.id == vehicleId }) == true else { return nil }
        return efficiencyStore.estimate(for: vehicleId, in: scope)
    }

    func setEstimatedEfficiency(
        _ estimate: LedgerEstimatedEfficiency?, for vehicleId: String, in scope: LedgerEstimateScope
    ) throws {
        guard scope == estimateScope, host?.snapshot.vehicles.contains(where: { $0.id == vehicleId }) == true else {
            throw LedgerEfficiencyPreferenceStore.Failure.invalidVehicle
        }
        try efficiencyStore.set(estimate, for: vehicleId, in: scope)
        objectWillChange.send()
    }

    func removeEstimatedEfficiency(for vehicleIds: Set<String>) throws {
        guard let scope = estimateScope else { throw LedgerEfficiencyPreferenceStore.Failure.unavailable }
        try efficiencyStore.removeVehicles(vehicleIds, in: scope)
        objectWillChange.send()
    }

    func eraseEstimatedEfficiency(in scope: LedgerEstimateScope) throws {
        try efficiencyStore.erase(scope)
        objectWillChange.send()
    }

    // MARK: - Vehicle admission

    public func admissionForNewVehicle() -> VehicleAdmissionOutcome {
        guard let host else { return .premiumRequired }
        let scope = currentScope
        let now = Self.nowMillis()
        let session: PortableAuth.Session?
        switch host.authFlow.rehydrate() {
        case .active(let stored), .needsRefresh(let stored):
            session = stored
        case .pendingKeyAccount, .loggedOut:
            session = nil
        }
        let state: LedgerSyncState?
        if let scope, !host.isAuthWorking, let session, session.accountId == scope.accountId,
           !session.familyId.isEmpty, session.absoluteExpiresAt > now / 1000 {
            state = syncState?.scope == scope ? syncState : store.load(scope: scope)
        } else {
            state = nil
        }
        return VehicleAdmission.outcomeForNewVehicle(
            registered: host.snapshot.vehicles.count,
            accountId: scope?.accountId,
            origin: host.snapshot.apiEnvironment.origin,
            observation: state?.premiumObservation,
            lease: state?.vehicleLease,
            nowMillis: now
        )
    }

    public static func admissionMessage(_ outcome: VehicleAdmissionOutcome) -> String {
        switch outcome {
        case .accept:
            return String(localized: "ledger.admission_allowed")
        case .premiumRequired:
            return String(localized: "android.vehicle_premium_required_message")
        case .capacityExceeded:
            return String(localized: "android.vehicle_max_reached")
        case .hostedAuthorityRequired:
            return String(localized: "ledger.verify_subscription")
        }
    }

    public func refreshPremiumProof() async {
        guard let host, !host.isOfflineSimulation, currentScope != nil else { return }
        await host.premiumStore.refresh(withPlans: false)
    }

    /// Called synchronously for the exact owner of a verified status or receipt. A refusal clears the lease.
    func applyPremiumStatus(_ status: PremiumStatusWire?, accountId: String, origin: String) {
        guard let scope = currentScope, scope.accountId == accountId, scope.origin == origin else { return }
        let now = Self.nowMillis()
        let observation = status.map { fresh in
            PremiumCapabilityObservation(
                accountId: accountId, origin: origin, observedAtMillis: now,
                active: fresh.isPremiumActive, capabilities: fresh.capabilities,
                validUntilMillis: fresh.validUntil.flatMap { LedgerTime.parse($0) }
                    ?? fresh.vehicleAccessEnd(observedAtMillis: now)
            )
        }
        mutate { state in
            var next = state
            next.premiumObservation = observation
            next.vehicleLease = observation?.vehicleLease()
            if observation?.grants("professional.write") == true && next.paidUploadsPaused {
                next.paidUploadsPaused = false
                next.pauseCode = nil
            }
            return next
        }
        if observation != nil { dispatchPending() }
    }

    // MARK: - Sync

    private func makeClient(for scope: LedgerSyncScope) -> LedgerSyncClient? {
        guard let host else { return nil }
        let transport = host.identity.signedTransport
        guard transport.origin == scope.origin else { return nil }
        return LedgerSyncClient(transport: transport, sessions: sessions)
    }

    func analysisClient(for owner: AccountDataExportScope) -> (String, LedgerSyncClient)? {
        guard let host, host.accountDataExportScope == owner,
              let scope = currentScope, scope.origin == owner.origin,
              let client = makeClient(for: scope) else { return nil }
        return (scope.accountId, client)
    }

    private struct ReadyClient {
        let scope: LedgerSyncScope
        let client: LedgerSyncClient
    }

    private func readyClient() -> ReadyClient? {
        guard let host else { return nil }
        guard let scope = currentScope else {
            notice = String(localized: "ledger.sync.sign_in")
            return nil
        }
        guard !host.isOfflineSimulation else {
            notice = String(localized: "ledger.sync.offline")
            return nil
        }
        guard let client = makeClient(for: scope) else {
            notice = String(localized: "ledger.sync.invalid_origin")
            return nil
        }
        return ReadyClient(scope: scope, client: client)
    }

    // MARK: - Device and dataset participation

    var participation: LedgerParticipation {
        host?.snapshot.ledgerParticipation ?? LedgerParticipation()
    }

    var uploadCountIfEnabled: Int {
        guard var state = syncState, participation.deviceEnabled else { return 0 }
        state.enabled = true
        state.consentedDatasets = participation.datasets
        let preview = LedgerSyncEngine.reconcile(state, records: records, nowMillis: Self.nowMillis())
        return preview.commands.filter {
            !$0.isDelete && $0.status == .pending && participation.datasets.contains($0.dataset)
        }.count
    }

    func canResolve(_ dataset: LedgerDataset) -> Bool {
        guard let state = syncState, state.scope == currentScope else { return false }
        return participation.activeDatasets(in: state).contains(dataset)
    }

    @discardableResult
    private func saveParticipation(_ choice: LedgerParticipation) -> Bool {
        guard let host else { return false }
        cancelRestore()
        stopDispatch()
        var snapshot = host.snapshot
        snapshot.ledgerParticipation = choice
        guard host.saveSelection(snapshot) else {
            notice = String(localized: "ledger.scope.write_failed")
            return false
        }
        notice = nil
        return true
    }

    func setDeviceEnabled(_ enabled: Bool) {
        guard !isWorking else { return }
        var choice = participation
        choice.deviceEnabled = enabled
        if saveParticipation(choice), enabled { dispatchPending() }
    }

    func setDatasetEnabled(_ dataset: LedgerDataset, enabled: Bool) {
        guard !isWorking else { return }
        var choice = participation
        choice.setDataset(dataset, enabled: enabled)
        if LedgerParticipation.needsConsent(enabling: enabled, state: currentScope.map { store.load(scope: $0) }) {
            requestConsent([dataset], enabled: true, adopting: choice)
        } else if saveParticipation(choice) {
            dispatchPending()
        }
    }

    /// Revocation takes effect here before the signed withdrawal, even while offline.
    public func setSyncEnabled(_ enabled: Bool) {
        guard !isWorking, let scope = currentScope else { return }
        cancelRestore()
        stopDispatch()
        let requested = enabled ? participation.datasets : LedgerDataset.allCases
        if !enabled {
            guard save(LedgerSyncEngine.disableLocally(store.load(scope: scope))) else { return }
        } else if requested.isEmpty {
            // Participation with every dataset paused sends no request and grants no upload rights.
            var state = store.load(scope: scope)
            state.enabled = true
            state.consentRevision = nil
            state.consentedDatasets = []
            notice = nil
            save(state)
            return
        }
        requestConsent(requested, enabled: enabled)
    }

    private func requestConsent(_ datasets: [LedgerDataset], enabled: Bool, adopting choice: LedgerParticipation? = nil) {
        cancelRestore()
        guard let ready = readyClient(), let owner = host?.accountDataExportScope else {
            if !enabled { notice = String(localized: "ledger.sync.revoke_pending") }
            if enabled, notice == nil { notice = String(localized: "ledger.sync.sign_in") }
            return
        }
        let scope = ready.scope
        let client = ready.client
        let original = participation
        isWorking = true
        notice = nil
        Task { [weak self] in
            guard let self else { return }
            defer { self.isWorking = false }
            do {
                let status = try await client.setConsent(accountId: scope.accountId, datasets: datasets, enabled: enabled)
                guard self.currentScope == scope, self.host?.accountDataExportScope == owner,
                      self.participation == original else { return }
                let previous = self.store.load(scope: scope)
                guard choice == nil || previous.enabled else { return }
                let next = LedgerSyncEngine.reconcile(
                    LedgerSyncEngine.applyConsent(previous, status: status, enabled: enabled),
                    records: self.records,
                    nowMillis: Self.nowMillis()
                )
                // A local dataset stays off until both the signed grant and its metadata are durable.
                guard self.save(next) else { return }
                if let choice, !self.saveParticipation(choice) { return }
                self.notice = enabled
                    ? String(localized: "ledger.sync.enabled_notice")
                    : String(localized: "ledger.sync.disabled_notice")
                if enabled { self.dispatchPending() }
            } catch {
                guard self.currentScope == scope, self.host?.accountDataExportScope == owner else { return }
                self.notice = enabled ? Self.describe(error) : String(localized: "ledger.sync.revoke_pending")
            }
        }
    }

    public func syncNow() {
        let now = Self.nowMillis()
        mutate { LedgerSyncEngine.syncNow($0, records: records, participation: participation, nowMillis: now) }
        dispatchPending()
    }

    public func dispatchPending() {
        guard dispatchTask == nil, let host, host.hasAcceptedTerms, !host.isOfflineSimulation, let scope = currentScope,
              let client = makeClient(for: scope) else {
            return
        }
        guard LedgerSyncEngine.nextDispatchable(store.load(scope: scope), nowMillis: Self.nowMillis(), participation: participation) != nil else {
            scheduleWake()
            return
        }
        let token = UUID()
        dispatchToken = token
        isSyncing = true
        dispatchTask = Task { [weak self] in
            await self?.drain(scope: scope, client: client, token: token)
        }
    }

    private func stopDispatch() {
        dispatchTask?.cancel()
        dispatchTask = nil
        dispatchToken = nil
        wakeTask?.cancel()
        wakeTask = nil
        isSyncing = false
    }

    private func drain(scope: LedgerSyncScope, client: LedgerSyncClient, token: UUID) async {
        defer {
            if dispatchToken == token {
                dispatchToken = nil
                dispatchTask = nil
                isSyncing = false
                scheduleWake()
            }
        }
        for _ in 0..<25 {
            if Task.isCancelled || dispatchToken != token || currentScope != scope ||
                host?.hasAcceptedTerms != true || host?.isOfflineSimulation != false { break }
            let state = store.load(scope: scope)
            guard let command = LedgerSyncEngine.nextDispatchable(state, nowMillis: Self.nowMillis(), participation: participation) else { break }
            let result = await LedgerSyncDispatcher.dispatch(command, scope: scope, gateway: client, nowMillis: Self.nowMillis())
            guard dispatchToken == token, currentScope == scope else { break }
            let fresh = store.load(scope: scope)
            guard save(LedgerSyncDispatcher.apply(result, to: fresh, records: records, nowMillis: Self.nowMillis())) else { break }
            if case .some(.signInRequired) = result.failure { break }
            if case .some(.retry) = result.failure { break }
        }
    }

    private func scheduleWake() {
        wakeTask?.cancel()
        wakeTask = nil
        guard let scope = currentScope, let wake = LedgerSyncEngine.nextWakeMillis(store.load(scope: scope), participation: participation) else { return }
        let now = Self.nowMillis()
        let delayMillis = min(max(wake - now, 1_000), 300_000)
        wakeTask = Task { [weak self] in
            try? await Task.sleep(nanoseconds: UInt64(delayMillis) * 1_000_000)
            if Task.isCancelled { return }
            self?.dispatchPending()
        }
    }

    // MARK: - Assisted restore

    public func previewRestore() {
        beginRestore(nil)
    }

    public func confirmRestore() {
        guard let preview = restorePreview else { return }
        beginRestore(preview)
    }

    public func cancelRestore() {
        restoreToken = nil
        restoreTask?.cancel()
        restoreTask = nil
        restorePreview = nil
        isPulling = false
    }

    private func beginRestore(_ preview: LedgerRestorePreview?) {
        guard !isPulling, !isWorking, let ready = readyClient() else { return }
        guard let host, host.hasAcceptedTerms, let owner = host.accountDataExportScope else {
            cancelRestore()
            notice = String(localized: "ledger.sync.sign_in")
            return
        }
        let state = store.load(scope: ready.scope)
        let choice = participation
        guard state.consentRevision != nil, !choice.activeDatasets(in: state).isEmpty,
              preview?.isValid(owner: owner, state: state, nowMillis: Self.nowMillis(), participation: choice) ?? true else {
            cancelRestore()
            notice = String(localized: "android.ledger_sync_stale")
            return
        }
        let token = UUID()
        restoreToken = token
        isPulling = true
        notice = nil
        restorePreview = nil
        restoreTask = Task { [weak self] in
            await self?.runRestore(preview, token: token, owner: owner, start: state, choice: choice, client: ready.client)
        }
    }

    private func restoreIsCurrent(
        _ token: UUID, _ owner: AccountDataExportScope, _ start: LedgerSyncState, _ choice: LedgerParticipation
    ) -> Bool {
        guard restoreToken == token, participation == choice, currentScope == start.scope, host?.hasAcceptedTerms == true,
              host?.accountDataExportScope == owner else { return false }
        let state = store.load(scope: start.scope)
        return state.enabled && state.consentRevision == start.consentRevision &&
            state.consentedDatasets == start.consentedDatasets
    }

    private func runRestore(
        _ preview: LedgerRestorePreview?, token: UUID, owner: AccountDataExportScope,
        start: LedgerSyncState, choice: LedgerParticipation, client: LedgerSyncClient
    ) async {
        defer {
            if restoreToken == token {
                restoreTask = nil
                restoreToken = nil
                isPulling = false
            }
        }
        do {
            let read = try await LedgerRestoreRead.fetch(
                scope: start.scope, datasets: preview?.requiredDatasets ?? choice.activeDatasets(in: start), gateway: client
            ) { [weak self] in
                await self?.restoreIsCurrent(token, owner, start, choice) == true
            }
            try Task.checkCancellation()
            guard restoreIsCurrent(token, owner, start, choice), let host else { throw LedgerRestoreError.stale }
            let state = store.load(scope: start.scope)
            let now = Self.nowMillis()
            guard let preview else {
                restorePreview = try LedgerRestorePreview(
                    owner: owner, state: state, records: records, read: read, nowMillis: now, participation: choice
                )
                return
            }
            // The checked journal and the snapshot share one commit ID. Publish only after the decision.
            let result = try preview.confirm(owner: owner, state: state, records: records, read: read, nowMillis: now, participation: choice)
            var snapshot = host.snapshot
            snapshot.ledgerEntries = result.records
            host.snapshot = try store.commitRestore(result.state, replacing: state, snapshot: snapshot)
            syncState = result.state
            notice = preview.unreadable > 0
                ? String(localized: "android.ledger_sync_partial")
                : String(localized: "android.ledger_sync_restored")
        } catch {
            guard restoreToken == token, !Task.isCancelled, host?.accountDataExportScope == owner else { return }
            switch error {
            case LedgerRestoreError.stale: notice = String(localized: "android.ledger_sync_stale")
            case LedgerRestoreError.persistence: notice = String(localized: "android.ledger_sync_error")
            default: notice = Self.describe(error)
            }
        }
    }

    // MARK: - Conflicts

    public func resolveConflict(_ conflict: LedgerConflict, choice: LedgerConflictChoice) {
        guard canResolve(conflict.dataset), let host, let scope = currentScope else { return }
        let local = host.snapshot.ledgerEntries.first { $0.id == conflict.recordId && $0.dataset == conflict.dataset }
        let now = Self.nowMillis()
        switch LedgerSyncEngine.resolve(store.load(scope: scope), conflictKey: conflict.key, choice: choice, localRecord: local, nowMillis: now) {
        case .requeued(let next):
            closeConflict(LedgerSyncEngine.reconcile(next, records: host.snapshot.ledgerEntries, nowMillis: now))
            dispatchPending()
        case .adoptServer(let next, let record):
            var snapshot = host.snapshot
            if let index = snapshot.ledgerEntries.firstIndex(where: { $0.id == record.id && $0.dataset == record.dataset }) {
                snapshot.ledgerEntries[index] = record
            } else {
                snapshot.ledgerEntries.insert(record, at: 0)
            }
            closeConflict(LedgerSyncEngine.reconcile(next, records: snapshot.ledgerEntries, nowMillis: now), writing: snapshot)
        case .removeLocal(let next):
            var snapshot = host.snapshot
            snapshot.ledgerEntries.removeAll { $0.id == conflict.recordId && $0.dataset == conflict.dataset }
            closeConflict(next, writing: snapshot)
        case .unavailable(let code):
            notice = Self.codeLabel(code)
        }
    }

    /// The conflict closes only when the entry it changes is on the phone. A failed write keeps it open and says so.
    private func closeConflict(_ next: LedgerSyncState, writing snapshot: PersistedAppSnapshot? = nil) {
        if let snapshot, host?.saveSelection(snapshot) != true {
            notice = LedgerFormError.notSaved.localizedMessage
            return
        }
        if save(next) { notice = String(localized: "android.ledger_sync_resolved") }
    }

    /// Reads the server's current copy again (for example after an offline conflict).
    public func refreshConflictCurrent(_ conflict: LedgerConflict) {
        guard canResolve(conflict.dataset), let ready = readyClient() else { return }
        let scope = ready.scope
        let client = ready.client
        let vehicleId = LedgerWire.decodePayload(json: conflict.proposedPayloadJson, dataset: conflict.dataset)?.vehicleId
        isWorking = true
        Task { [weak self] in
            let current = await LedgerSyncDispatcher.lookupCurrent(
                dataset: conflict.dataset,
                recordId: conflict.recordId,
                vehicleId: vehicleId,
                scope: scope,
                gateway: client
            )
            guard let self else { return }
            self.isWorking = false
            guard self.currentScope == scope, self.canResolve(conflict.dataset) else { return }
            self.mutate { LedgerSyncEngine.updateConflictCurrent($0, conflictKey: conflict.key, current: current) }
            if current.state == .unknown {
                self.notice = String(localized: "ledger.sync.read_failed")
            }
        }
    }

    // MARK: - Free exit

    /// Erases the account's ledger in the cloud (free). Local records stay on this device and are not uploaded again.
    public func eraseCloudLedger() {
        cancelRestore()
        guard let ready = readyClient() else { return }
        let scope = ready.scope
        let client = ready.client
        stopDispatch()
        isWorking = true
        notice = nil
        Task { [weak self] in
            do {
                try await client.eraseAll(accountId: scope.accountId)
                guard let self else { return }
                self.isWorking = false
                guard self.currentScope == scope else { return }
                let entries = self.records
                self.mutate { LedgerSyncEngine.applyErasure($0, records: entries) }
                self.notice = String(localized: "ledger.sync.erased_notice")
            } catch {
                guard let self else { return }
                self.isWorking = false
                self.notice = Self.describe(error)
            }
        }
    }

    /// Logout and account deletion: this owner's queue, acknowledgements, cursors and lease leave the device.
    public func purgeOwnedData(accountId: String?) {
        cancelRestore()
        stopDispatch()
        if let accountId {
            store.purge(accountId: accountId)
        }
        syncState = nil
        notice = nil
        entryIssue = nil
    }

    // MARK: - Labels

    public static func codeLabel(_ code: String?) -> String {
        switch code ?? "" {
        case "ledger.capability-required":
            return String(localized: "ledger.refusal.capability")
        case "ledger.invalid", "http-400":
            return String(localized: "ledger.refusal.invalid")
        case "ledger.auth-required", "http-401":
            return String(localized: "ledger.refusal.sign_in_again")
        case "ledger.not-found", "http-404":
            return String(localized: "ledger.refusal.missing")
        case "ledger.conflict":
            return String(localized: "ledger.refusal.conflict")
        case "ledger.offline":
            return String(localized: "ledger.refusal.offline")
        case "ledger.sign-in-required":
            return String(localized: "ledger.refusal.sign_in")
        case "ledger.current-unknown":
            return String(localized: "ledger.refusal.refresh_current")
        case "ledger.current-missing":
            return String(localized: "ledger.refusal.current_missing")
        case "ledger.current-undecodable":
            return String(localized: "ledger.refusal.current_undecodable")
        case "ledger.local-invalid":
            return String(localized: "ledger.refusal.local_invalid")
        case "":
            return String(localized: "ledger.refusal.no_detail")
        default:
            return code ?? ""
        }
    }

    public static func describe(_ error: Error) -> String {
        if let sync = error as? LedgerSyncError {
            switch sync {
            case .signInRequired: return String(localized: "ledger.sync.sign_in_continue")
            case .ownerMismatch: return String(localized: "ledger.sync.owner_changed")
            case .invalidCommand: return String(localized: "ledger.sync.invalid_command")
            case .invalidReceipt, .invalidPage: return String(localized: "ledger.sync.invalid_response")
            }
        }
        if let transport = error as? SignedTransportError, case .refused(_, let code, _) = transport, let code,
           code.hasPrefix("ledger.") {
            return String(localized: "ledger.sync.refused_server", defaultValue: "Server refused (\(codeLabel(code))).")
        }
        return IdentityCoordinator.describe(error)
    }

    public static func statusLabel(_ status: LedgerRecordSyncStatus) -> String {
        switch status {
        case .localOnly: return String(localized: "android.ledger_entry_state_local")
        case .reviewRequired: return String(localized: "ledger.status.review_required")
        case .pending: return String(localized: "android.ledger_entry_state_pending")
        case .synced(let revision): return String(localized: "ledger.status.synced", defaultValue: "Synced (revision \(revision.formatted()))")
        case .conflict: return String(localized: "android.ledger_entry_state_conflict")
        case .refused(let code): return String(localized: "ledger.status.refused", defaultValue: "Refused · \(codeLabel(code))")
        case .paused: return String(localized: "ledger.status.paused")
        case .erasedFromCloud: return String(localized: "ledger.status.erased")
        }
    }

    public static func reasonLabel(_ reason: String) -> String {
        switch reason {
        case "no-records": return String(localized: "ledger.reason.no_records")
        case "odometer-missing": return String(localized: "ledger.reason.odometer_missing")
        case "odometer-unit-unverified": return String(localized: "ledger.reason.odometer_unverified")
        case "declared-fill-gap": return String(localized: "ledger.reason.declared_gap")
        case "odometer-segment-boundary": return String(localized: "ledger.reason.odometer_reset")
        case "distance-nonpositive": return String(localized: "ledger.reason.distance")
        case "full-anchors-required": return String(localized: "ledger.reason.full_tanks")
        case "unsupported-mixed-method": return String(localized: "ledger.reason.mixed_fuel")
        case "unsupported-gnv-method": return String(localized: "ledger.reason.cng")
        case "incompatible-unit": return String(localized: "ledger.reason.incompatible_unit")
        case "phev-shared-distance": return String(localized: "ledger.reason.phev_shared")
        case "energy-unmeasured": return String(localized: "ledger.reason.energy_unmeasured")
        case "partial-measurement": return String(localized: "ledger.reason.partial_energy")
        case "charge-cost-missing": return String(localized: "ledger.reason.charge_cost_missing")
        case "soc-inconsistent": return String(localized: "ledger.reason.soc")
        case "comparison-baseline-zero": return String(localized: "ledger.reason.baseline_zero")
        case "input-out-of-bounds": return String(localized: "ledger.reason.out_of_bounds")
        case "unmatched-period-window": return String(localized: "ledger.reason.period_mismatch")
        default:
            if reason.hasPrefix("baseline-incomplete: ") {
                return String(localized: "ledger.reason.baseline_incomplete", defaultValue: "previous month incomplete: \(reasonLabel(String(reason.dropFirst("baseline-incomplete: ".count))))")
            }
            if reason.hasPrefix("current-incomplete: ") {
                return String(localized: "ledger.reason.current_incomplete", defaultValue: "current month incomplete: \(reasonLabel(String(reason.dropFirst("current-incomplete: ".count))))")
            }
            return reason
        }
    }
}
