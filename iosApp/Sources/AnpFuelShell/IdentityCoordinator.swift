import Foundation
import Combine
import SwiftUI
import AnpFuelCore
#if canImport(UIKit)
import UIKit
#endif

/// Device contributor identity and the signed community write queue for the SwiftUI shell.
///
/// Network work runs off the main actor: the transport is an actor, the
/// gateway is nonisolated, and account refreshes go through
/// `AuthBlockingWork`. Only published state changes on the main actor.
@MainActor
public final class IdentityCoordinator: ObservableObject {
    @Published public private(set) var outboxItems: [CommunityOutboxItem] = []
    @Published public private(set) var ownObservations: [OwnObservation] = []
    @Published public private(set) var ownHistoryState: PublicReadState = .unavailable
    @Published public private(set) var identityNotice: String?
    @Published public private(set) var isDispatching = false
    @Published public private(set) var contributorId: String?

    /// Set by the owning view model; an offline simulation pauses dispatch.
    public var isOfflineProbe: @MainActor () -> Bool = { false }

    private let signer: IosDeviceProofSigner
    private let identityStore: IosDeviceIdentityKeychainStore
    private let sessions: AuthFlowSessionSource
    private let exchange: UrlSessionSignedExchange
    private let outboxStore: CommunityOutboxStore
    private let recoveryStore = CaptureRecoveryStore()
    private var recoveryTimer: Task<Void, Never>?
    private var pendingRecoveryPurge = false
    private let photoCache: IosTransientPhotoCache
    private var origin: String
    private var transport: SignedRequestTransport
    private var client: CommunityWriteClient
    private var dispatchTask: Task<Void, Never>?
    private var dispatchToken: UUID?
    private var wakeTask: Task<Void, Never>?
    private var activationObserver: AnyCancellable?

    init(authFlow: AuthFlow, signer: IosDeviceProofSigner, photoCache: IosTransientPhotoCache, environment: ApiEnvironment) {
        let store = IosDeviceIdentityKeychainStore()
        let source = AuthFlowSessionSource(flow: authFlow)
        let exchange = UrlSessionSignedExchange()
        let pair = IdentityCoordinator.makeClient(
            origin: environment.origin,
            signer: signer,
            identityStore: store,
            exchange: exchange,
            sessions: source,
            photoCache: photoCache
        )
        self.signer = signer
        self.identityStore = store
        self.sessions = source
        self.exchange = exchange
        self.outboxStore = CommunityOutboxStore()
        self.photoCache = photoCache
        self.origin = environment.origin
        self.transport = pair.0
        self.client = pair.1
    }

    private static func makeClient(
        origin: String,
        signer: IosDeviceProofSigner,
        identityStore: IosDeviceIdentityKeychainStore,
        exchange: UrlSessionSignedExchange,
        sessions: AuthFlowSessionSource,
        photoCache: IosTransientPhotoCache
    ) -> (SignedRequestTransport, CommunityWriteClient) {
        let transport = SignedRequestTransport(
            origin: origin,
            signer: signer,
            identityStore: identityStore,
            exchange: exchange,
            sessions: sessions
        )
        let client = CommunityWriteClient(
            transport: transport,
            exchange: exchange,
            sessions: sessions,
            photoBytes: { id in try photoCache.checkedBytes(id: id) }
        )
        return (transport, client)
    }

    /// The signed transport of the current origin, for other owner-signed
    /// commands such as Premium purchase verification.
    public var signedTransport: SignedRequestTransport { transport }
    var communityGateway: CommunityWriteClient { client }

    /// Loads the queue, observes app activation and resumes pending writes.
    public func start() {
        _ = recoverCapture()
        outboxItems = outboxStore.load()
        contributorId = transport.storedIdentity()?.contributorId
        #if canImport(UIKit)
        activationObserver = NotificationCenter.default
            .publisher(for: UIApplication.didBecomeActiveNotification)
            .receive(on: RunLoop.main)
            .sink { [weak self] _ in
                _ = self?.recoverCapture()
                self?.dispatchPending()
            }
        #endif
        dispatchPending()
    }

    /// Switching origin happens only while signed out; queued items keep their own origin and refuse elsewhere.
    public func updateEnvironment(_ environment: ApiEnvironment) {
        guard environment.origin != origin else { return }
        discardCapture()
        stopDispatch()
        outboxItems.removeAll { $0.kind == .stationSuggestion }
        persist()
        origin = environment.origin
        let pair = IdentityCoordinator.makeClient(
            origin: environment.origin,
            signer: signer,
            identityStore: identityStore,
            exchange: exchange,
            sessions: sessions,
            photoCache: photoCache
        )
        transport = pair.0
        client = pair.1
        contributorId = transport.storedIdentity()?.contributorId
        ownObservations = []
        ownHistoryState = .unavailable
    }

    public var hasAccount: Bool {
        sessions.currentAccountId() != nil
    }

    // MARK: - Identity

    /// After any login: register the device key when needed and bind it to the account, then resume the queue.
    public func afterSignIn() {
        _ = recoverCapture()
        let transport = self.transport
        Task { [weak self] in
            do {
                let record = try await transport.ensureIdentity()
                self?.contributorId = record.contributorId
                self?.identityNotice = nil
            } catch {
                self?.identityNotice = IdentityCoordinator.describe(error)
            }
            self?.dispatchPending()
        }
    }

    /// Logout: owner data leaves the device and the next request proves identity again.
    public func purgeOwnedData() {
        discardCapture()
        stopDispatch()
        wakeTask?.cancel()
        wakeTask = nil
        for item in outboxItems {
            if let id = item.price?.photo?.photoId { photoCache.delete(id: id) }
        }
        outboxItems = []
        outboxStore.purge()
        ownObservations = []
        ownHistoryState = .unavailable
        identityNotice = nil
        let transport = self.transport
        Task {
            await transport.forgetProofs()
        }
    }

    /// Account deletion also forgets the registered contributor; the view model resets the device key.
    public func forgetDeviceIdentity() {
        purgeOwnedData()
        identityStore.clear()
        contributorId = nil
    }

    // MARK: - One interrupted review, without photo bytes or transfer authority

    private var recoveryScope: String? {
        guard let owner = transport.ownerScope() else { return nil }
        return origin + "\u{0}" + owner
    }

    func recoverCapture() -> CaptureRecovery? {
        if pendingRecoveryPurge {
            discardCapture()
            return nil
        }
        guard recoveryStore.exists, let scope = recoveryScope else { return nil }
        do {
            let value = try recoveryStore.read(scope: scope, now: Self.nowMillis())
            if let value { scheduleRecoveryExpiry(value) }
            return value
        } catch {
            return nil
        }
    }

    func saveCapture(_ item: CaptureRecovery) -> Bool {
        if pendingRecoveryPurge && !discardCapture() { return false }
        guard let scope = recoveryScope else { return false }
        do {
            let now = Self.nowMillis()
            if let current = try recoveryStore.read(scope: scope, now: now), current.id != item.id { return false }
            try recoveryStore.write(item, scope: scope, now: now)
            scheduleRecoveryExpiry(item)
            return true
        } catch {
            return false
        }
    }

    @discardableResult
    func discardCapture(_ id: UUID? = nil) -> Bool {
        do {
            if let id {
                guard recoveryStore.exists else { return true }
                guard let scope = recoveryScope else { return false }
                if let existing = try recoveryStore.read(scope: scope, now: Self.nowMillis()), existing.id != id {
                    return true
                }
            }
            recoveryTimer?.cancel()
            recoveryTimer = nil
            try recoveryStore.purge()
            pendingRecoveryPurge = false
            return true
        } catch {
            pendingRecoveryPurge = true
            return false
        }
    }

    private func scheduleRecoveryExpiry(_ value: CaptureRecovery) {
        recoveryTimer?.cancel()
        let remaining = max(0, value.expires - Self.nowMillis())
        recoveryTimer = Task { [weak self] in
            do { try await Task.sleep(for: .milliseconds(remaining)) } catch { return }
            guard !Task.isCancelled else { return }
            _ = self?.recoverCapture()
        }
    }

    // MARK: - Queue

    @discardableResult
    public func enqueue(kind: CommunityWriteKind, price: CommunityPriceDraft?, text: CommunityTextDraft?) -> CommunityOutboxItem? {
        guard let scope = transport.ownerScope() else { return nil }
        let waitsForAccount = kind.requiresAccount && !hasAccount
        let item = CommunityOutboxItem(
            id: UUID().uuidString.lowercased(),
            kind: kind,
            ownerScope: scope,
            origin: origin,
            createdAtMillis: Self.nowMillis(),
            price: price,
            text: text,
            status: waitsForAccount ? .draft : .pending,
            lastCode: waitsForAccount ? CommunityOutbox.signInRequiredCode : nil
        )
        outboxItems = CommunityOutbox.enqueue(item, into: outboxItems)
        persist()
        dispatchPending()
        return item
    }

    func enqueueReview(_ drafts: [CommunityPriceDraft]) -> [CommunityOutboxItem]? {
        guard let scope = transport.ownerScope(),
              let batch = CommunityOutbox.review(drafts, owner: scope, origin: origin, now: Self.nowMillis()) else { return nil }
        let ids = Set(batch.map(\.id))
        guard !outboxItems.contains(where: { ids.contains($0.id) }) else { return nil }
        let next = CommunityOutbox.prune(batch + outboxItems)
        guard outboxStore.save(next) else { return nil }
        outboxItems = next
        dispatchPending()
        return batch
    }

    public func retryNow(_ id: String) {
        outboxItems = CommunityOutbox.retryNow(outboxItems, id: id)
        persist()
        dispatchPending()
    }

    public func discard(_ id: String) {
        if let item = outboxItems.first(where: { $0.id == id }) {
            cleanupPhoto(of: item)
        }
        outboxItems.removeAll { $0.id == id }
        persist()
    }

    /// Stops a price that is still waiting. It stays in the private list, as on Android, and its photo goes away.
    func cancelContribution(_ id: String) {
        outboxItems = CommunityOutbox.cancel(outboxItems, id: id)
        persist()
        if let item = outboxItems.first(where: { $0.id == id }), item.status == .cancelled { cleanupPhoto(of: item) }
    }

    public func items(of kind: CommunityWriteKind) -> [CommunityOutboxItem] {
        outboxItems.filter { $0.kind == kind }
    }

    var stationSuggestionItems: [CommunityOutboxItem] {
        guard hasAccount, let scope = transport.ownerScope() else { return [] }
        return outboxItems.filter { $0.kind == .stationSuggestion && $0.ownerScope == scope && $0.origin == origin }
    }

    func enqueueStationSuggestion(_ proposal: StationIntakeProposal) -> CommunityOutboxItem? {
        guard hasAccount, let scope = transport.ownerScope() else { return nil }
        if let pending = stationSuggestionItems.first(where: { !$0.status.isTerminal && $0.stationProposal == proposal }) {
            return pending
        }
        let item = CommunityOutboxItem(
            id: UUID().uuidString.lowercased(), kind: .stationSuggestion, ownerScope: scope,
            origin: origin, createdAtMillis: Self.nowMillis(), stationProposal: proposal
        )
        outboxItems = CommunityOutbox.enqueue(item, into: outboxItems)
        persist()
        dispatchPending()
        return item
    }

    func ownedStationComments(stationId: String, fuel: FuelProduct) -> Set<String> {
        guard hasAccount, let ownerScope = transport.ownerScope() else { return [] }
        return CommunityOutbox.ownedStationCommentIds(outboxItems, ownerScope: ownerScope, origin: origin, stationId: stationId, fuel: fuel)
    }

    func recordStationReply(
        _ reply: PublicStationComment, fuel: FuelProduct, text: String, ownerScope: String, operationId: String
    ) {
        guard hasAccount, transport.ownerScope() == ownerScope else { return }
        let item = CommunityOutboxItem(
            id: operationId, kind: .stationComment, ownerScope: ownerScope, origin: origin,
            createdAtMillis: Self.nowMillis(),
            text: CommunityTextDraft(text: text, stationId: reply.stationId, product: fuel, parentId: reply.parentId),
            status: .accepted, receiptId: reply.id, serverState: "PUBLISHED"
        )
        outboxItems = CommunityOutbox.enqueue(item, into: outboxItems)
        persist()
    }

    func forgetStationCommentReceipt(_ id: String, ownerScope: String) {
        guard hasAccount, transport.ownerScope() == ownerScope else { return }
        outboxItems.removeAll {
            $0.kind == .stationComment && $0.origin == origin && $0.ownerScope == ownerScope
                && $0.receiptId?.lowercased() == id.lowercased()
        }
        persist()
    }

    public func dispatchPending() {
        guard dispatchTask == nil, !isOfflineProbe() else { return }
        let client = self.client
        let token = UUID()
        dispatchToken = token
        isDispatching = true
        dispatchTask = Task { [weak self] in
            await self?.drain(client: client, token: token)
        }
    }

    private func stopDispatch() {
        dispatchTask?.cancel()
        dispatchTask = nil
        dispatchToken = nil
        isDispatching = false
    }

    private func drain(client: CommunityWriteClient, token: UUID) async {
        defer {
            if dispatchToken == token {
                dispatchToken = nil
                dispatchTask = nil
                isDispatching = false
                scheduleWake()
            }
        }
        if hasAccount, let scope = transport.ownerScope() {
            outboxItems = CommunityOutbox.resumeAfterSignIn(outboxItems, ownerScope: scope, origin: origin)
            persist()
        }
        for _ in 0..<12 {
            if Task.isCancelled || dispatchToken != token || isOfflineProbe() { break }
            guard let item = CommunityOutbox.nextEligible(outboxItems, nowMillis: Self.nowMillis()) else { break }
            let context = CommunityDispatchContext(
                nowMillis: Self.nowMillis(),
                ownerScope: transport.ownerScope(),
                origin: origin,
                hasAccount: hasAccount
            )
            let updated = await CommunityOutboxDispatcher.run(item, context: context, gateway: client)
            guard dispatchToken == token else { break }
            replace(updated)
            if updated.status.isTerminal {
                cleanupPhoto(of: updated)
            }
        }
    }

    private func scheduleWake() {
        wakeTask?.cancel()
        wakeTask = nil
        let now = Self.nowMillis()
        guard let wake = CommunityOutbox.nextWakeMillis(outboxItems, nowMillis: now) else { return }
        let delayMillis = min(max(wake - now, 1_000), 300_000)
        wakeTask = Task { [weak self] in
            try? await Task.sleep(nanoseconds: UInt64(delayMillis) * 1_000_000)
            if Task.isCancelled { return }
            self?.dispatchPending()
        }
    }

    private func replace(_ item: CommunityOutboxItem) {
        var next = item
        // A command cancelled while its request was on the way only changes when the server really took it.
        if item.status != .accepted, outboxItems.first(where: { $0.id == item.id })?.status == .cancelled {
            next.status = .cancelled
        }
        outboxItems = CommunityOutbox.replacing(next, in: outboxItems)
        persist()
    }

    private func cleanupPhoto(of item: CommunityOutboxItem) {
        if let photoId = item.price?.photo?.photoId, !CommunityOutbox.needsPhoto(of: item, in: outboxItems) {
            photoCache.delete(id: photoId)
        }
    }

    private func persist() {
        outboxStore.save(outboxItems)
    }

    // MARK: - Owner reads and direct actions

    /// Private owner history from `GET /v1/contributors/me/observations` (signed by this device key).
    public func refreshOwnHistory() async {
        guard !isOfflineProbe() else {
            ownHistoryState = .unavailable
            return
        }
        ownHistoryState = .loading
        do {
            let page = try await client.ownObservations(limit: 50)
            ownObservations = page.items
            ownHistoryState = .loaded
        } catch {
            ownHistoryState = .unavailable
            identityNotice = Self.describe(error)
        }
    }

    /// Refreshes the validation state of accepted price receipts (RECEIVED and VALIDATING).
    public func refreshAcceptedStatuses() async {
        guard !isOfflineProbe() else { return }
        let open: Set<String> = ["RECEIVED", "VALIDATING"]
        let targets = outboxItems.filter { item in
            item.kind == .priceObservation && item.status == .accepted && open.contains(item.serverState ?? "")
        }
        for item in targets.prefix(10) {
            guard let receiptId = item.receiptId,
                  let observation = try? await client.observationStatus(id: receiptId),
                  var current = outboxItems.first(where: { $0.id == item.id }) else {
                continue
            }
            current.serverState = observation.validationState
            replace(current)
        }
    }

    /// Asks the server once whether it validated one of these sent prices; the queue stays as it is.
    func isValidated(_ ids: [String]) async -> Bool {
        guard !isOfflineProbe() else { return false }
        let client = client
        return await ContributionValidation.isConfirmed(ids, in: outboxItems) { try await client.observationStatus(id: $0).validationState }
    }

    /// Requests a two-minute camera window for evidence. A refusal never authorizes capture.
    /// `fix` is the position of a member of Abastevo Coins (B-BR-COIN-03).
    public func authorizePhotoCapture(
        stationId: String, fix: PresenceFix? = nil
    ) async -> Result<PhotoCaptureGrant, PhotoCaptureRefusal> {
        guard !isOfflineProbe(), CommunityWire.isUuid(stationId), let owner = transport.ownerScope() else {
            return .failure(.authorizationRequired)
        }
        let currentOrigin = origin
        do {
            let grant = try await client.authorizePhotoCapture(
                stationId: stationId,
                clientCaptureId: UUID().uuidString.lowercased(),
                expectedOwnerScope: owner,
                fix: fix
            )
            guard origin == currentOrigin, owner == transport.ownerScope() else { return .failure(.authorizationRequired) }
            identityNotice = nil
            return .success(grant)
        } catch {
            guard origin == currentOrigin, owner == transport.ownerScope() else { return .failure(.authorizationRequired) }
            identityNotice = Self.describe(error)
            return .failure(PhotoCaptureRefusal(error))
        }
    }

    public func voteStationComment(commentId: String, valid: Bool) async -> Result<StationCommentTally, AppValidationError> {
        guard !isOfflineProbe() else {
            return .failure(AppValidationError(String(localized: "identity.vote_sign_in")))
        }
        do {
            let tally = try await client.voteStationComment(commentId: commentId, valid: valid)
            return .success(tally)
        } catch {
            return .failure(AppValidationError(Self.describe(error)))
        }
    }

    // MARK: - Labels

    static func nowMillis() -> Int64 {
        Int64(Date().timeIntervalSince1970 * 1000)
    }

    public static func statusLabel(for item: CommunityOutboxItem) -> String {
        switch item.status {
        case .draft:
            return String(localized: "identity.outbox_draft")
        case .pending:
            if item.attempts == 0 {
                return String(localized: "android.profile_contributions_state_queued")
            }
            return String(localized: "identity.outbox_retry", defaultValue: "Pending: automatic retry (\(item.attempts.formatted()))")
        case .accepted:
            return String(localized: "identity.outbox_accepted", defaultValue: "Accepted by the server · \(serverStateLabel(item.serverState))")
        case .refused:
            return String(localized: "identity.outbox_refused", defaultValue: "Refused by the server · \(codeLabel(item.lastCode))")
        case .expired:
            return String(localized: "identity.outbox_expired", defaultValue: "Expired · \(codeLabel(item.lastCode))")
        case .unconfirmed:
            return String(
                localized: "identity.outbox_unconfirmed",
                defaultValue: "This might have reached the server. Reload the comments and send it again only if it is missing."
            )
        case .cancelled:
            return String(localized: "android.profile_contributions_state_cancelled")
        }
    }

    public static func serverStateLabel(_ state: String?) -> String {
        switch state ?? "" {
        case "RECEIVED": return String(localized: "identity.received")
        case "VALIDATING": return String(localized: "identity.validating")
        case "VALIDATED": return String(localized: "identity.validated")
        case "REJECTED": return String(localized: "identity.rejected")
        case "PENDING_REVIEW": return String(localized: "identity.moderation")
        case "PUBLISHED": return String(localized: "android.map_published")
        case "pending": return String(localized: "station.suggestion.pending")
        case "cancelled": return String(localized: "station.suggestion.cancelled")
        case "approved": return String(localized: "station.suggestion.approved")
        case "rejected": return String(localized: "station.suggestion.rejected")
        default: return String(localized: "identity.recorded")
        }
    }

    public static func codeLabel(_ code: String?) -> String {
        switch code ?? "" {
        case CommunityOutbox.ownerChangedCode: return String(localized: "identity.other_owner")
        case CommunityOutbox.attemptsExhaustedCode: return String(localized: "identity.attempts_exhausted")
        case "contribution.photo-expired": return String(localized: "identity.photo_expired")
        case "contribution.photo-rejected": return String(localized: "identity.photo_refused")
        case "community.quota-exceeded", "feedback.quota-exceeded": return String(localized: "identity.quota_exceeded")
        case "community.capture-ineligible": return String(localized: "identity.capture_ineligible")
        case "community.account-blocked": return String(localized: "identity.account_blocked")
        case "feedback.text-too-long", "feedback.text-invalid": return String(localized: "identity.invalid_text")
        case "intake.session-invalid": return String(localized: "android.suggest_signin")
        case "intake.author-forbidden": return String(localized: "station.suggestion.author_forbidden")
        case "intake.quota-exceeded": return String(localized: "android.suggest_quota")
        case "intake.idempotency-conflict": return String(localized: "android.suggest_conflict")
        case "intake.bad-request", "intake.invalid": return String(localized: "android.suggest_invalid")
        case "account.binding-cross-account-refused": return String(localized: "identity.cross_account")
        case "": return String(localized: "identity.no_detail")
        default: return code ?? ""
        }
    }

    public static func describe(_ error: Error) -> String {
        if let write = error as? CommunityWriteError {
            switch write {
            case .signInRequired: return String(localized: "identity.sign_in_required")
            case .photoExpired: return String(localized: "identity.photo_expired_message")
            case .photoRejected: return String(localized: "identity.photo_refused_message")
            case .mediaPending: return String(localized: "identity.photo_pending")
            case .invalidReceipt: return String(localized: "identity.invalid_receipt")
            case .invalid(let code): return String(localized: "identity.invalid", defaultValue: "Data refused (\(code)).")
            }
        }
        if let transport = error as? SignedTransportError {
            switch transport {
            case .offline: return String(localized: "identity.offline")
            case .identityUnavailable, .signingUnavailable: return String(localized: "identity.key_unavailable")
            case .sessionRequired: return String(localized: "identity.sign_in_required")
            case .originUnavailable, .invalidRequest: return String(localized: "identity.origin_invalid")
            case .oversizedResponse, .invalidResponse: return String(localized: "identity.response_invalid")
            case .refused(let status, let code, _):
                let label = codeLabel(code ?? ("http-" + String(status)))
                return String(localized: "identity.server_refused", defaultValue: "The server refused the request (\(label)).")
            }
        }
        return String(localized: "identity.unavailable")
    }
}
