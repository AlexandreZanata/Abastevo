import Foundation
import StoreKit
import SwiftUI
import AnpFuelCore

/// A StoreKit price and the introductory terms actually available to this customer.
struct PremiumPlan: Identifiable {
    let product: Product
    let trial: Bool
    var id: String { product.id }

    static func load(_ product: Product) async -> Self? {
        guard product.type == .autoRenewable, let subscription = product.subscription,
              product.price > 0, !product.displayPrice.isEmpty else { return nil }
        guard let intro = subscription.introductoryOffer else { return Self(product: product, trial: false) }
        let renewal = subscription.subscriptionPeriod
        let trial = PremiumStoreBilling.highlightsTrial(
            eligible: await subscription.isEligibleForIntroOffer,
            freeTrial: intro.paymentMode == .freeTrial, price: intro.price,
            introductoryMonths: intro.period.unit == .month ? intro.period.value : 0,
            periodCount: intro.periodCount, renewalPrice: product.price,
            monthlyOrYearly: renewal.value == 1 && (renewal.unit == .month || renewal.unit == .year)
        )
        return Self(product: product, trial: trial)
    }
}

/// Keep signed commands, status reads and StoreKit callbacks in order, including across actor suspensions.
@MainActor
public final class PremiumStoreModel: ObservableObject {
    public enum Phase: Equatable {
        case idle, loading, purchasing, verifying, restoring
        case message(String)
    }

    @Published public private(set) var status: PremiumStatusWire?
    @Published private(set) var plans: [PremiumPlan] = []
    @Published public private(set) var phase: Phase = .idle
    @Published private(set) var isWorking = false
    @Published private(set) var approval: PremiumApprovalRequest?
    @Published private(set) var needsVerification = false
    @Published public var showManageSheet = false

    @Published private(set) var adOffer: AdRewardOffer?
    @Published private(set) var adMessage: String?
    @Published private(set) var needsAdPrivacy = false
    @Published private(set) var watching = false
    private var rewardFlow = AdRewardFlow()
    private let rewardPlayer = RewardedAdPlayer()
    private var rewardSheet: UUID?

    private struct Owner: Equatable {
        let account: String
        let family: String
        let origin: String
        let generation: UUID
    }

    private let client: AbastevoHttpClient
    private let authFlow: AuthFlow
    private let sessions: SignedSessionSource
    private let signer: () -> PremiumRequestSigner?
    private let isOffline: () -> Bool
    private let isAuthenticating: () -> Bool
    private let onStatus: (PremiumStatusWire?, String, String) -> Void
    private var displayOwner: Owner?
    private var verifiedAt: Date?
    private var profileReadAt: Date?
    private var generation = UUID()
    private var updates: Task<Void, Never>?
    private var storeRevision = UUID()
    private var lastJob = UUID()
    private var tail: Task<Void, Never>?
    private var attempts = PremiumPurchaseAttempts()
    private var finished: [UInt64: Date] = [:]

    public init(
        client: AbastevoHttpClient, authFlow: AuthFlow,
        signer: @escaping () -> PremiumRequestSigner?,
        isOffline: @escaping () -> Bool,
        isAuthenticating: @escaping () -> Bool,
        onStatus: @escaping (PremiumStatusWire?, String, String) -> Void
    ) {
        self.client = client
        self.authFlow = authFlow
        self.sessions = AuthFlowSessionSource(flow: authFlow)
        self.signer = signer
        self.isOffline = isOffline
        self.isAuthenticating = isAuthenticating
        self.onStatus = onStatus
    }

    deinit {
        updates?.cancel()
        tail?.cancel()
    }

    private var owner: Owner? {
        guard !isAuthenticating() else { return nil }
        switch authFlow.rehydrate() {
        case .active(let session), .needsRefresh(let session):
            return Owner(
                account: session.accountId, family: session.familyId,
                origin: client.environment.origin, generation: generation
            )
        case .pendingKeyAccount, .loggedOut:
            return nil
        }
    }

    public var availability: PremiumPurchaseAvailability {
        guard let status else { return .unavailable }
        let server = PremiumStoreBilling.availability(for: status)
        if approval != nil, case .available = server { return .pending }
        return server
    }

    /// Logout, deletion or an origin switch immediately retires every pending callback for that session.
    func invalidate() {
        generation = UUID()
        rewardFlow = AdRewardFlow()
        adOffer = nil
        adMessage = nil
        watching = false
        tail?.cancel()
        tail = nil
        attempts = PremiumPurchaseAttempts()
        finished.removeAll()
        displayOwner = nil
        verifiedAt = nil
        profileReadAt = nil
        approval = nil
        needsVerification = false
        isWorking = false
        showManageSheet = false
        status = nil
        plans = []
        phase = .idle
    }

    private func perform(_ action: @escaping @MainActor (Owner) async -> Void) async {
        if let displayOwner, displayOwner != owner { invalidate() }
        guard let context = owner else {
            invalidate()
            phase = .message(String(localized: "android.premium_signed_out_title"))
            return
        }
        isWorking = true
        let ticket = UUID()
        lastJob = ticket
        let previous = tail
        let job = Task { @MainActor [weak self] in
            await previous?.value
            guard let self, self.generation == context.generation else { return }
            guard self.owner == context, !Task.isCancelled else {
                self.invalidate()
                return
            }
            self.isWorking = true
            await action(context)
            if self.generation == context.generation {
                if self.owner != context { self.invalidate() }
                else if self.lastJob == ticket { self.isWorking = false }
            }
        }
        tail = job
        await job.value
    }

    /// Subscribe once at launch, even when the Premium sheet is never opened.
    public func start() {
        guard updates == nil else { return }
        foregrounded()
        updates = Task { [weak self] in
            for await event in StoreKit.Transaction.updates {
                guard !Task.isCancelled, let self else { return }
                guard self.owner != nil else { continue }
                // Retire an ownership check in progress before this event waits on the serial queue.
                self.storeRevision = UUID()
                await self.perform { [self] context in
                    await self.process([event], kind: .verify, context: context)
                }
            }
        }
    }

    func foregrounded() {
        guard owner != nil, !isOffline() else { return }
        Task { [weak self] in await self?.retryVerification() }
    }

    func retryVerification() async {
        await perform { [self] context in
            var events: [VerificationResult<StoreKit.Transaction>] = []
            for await event in StoreKit.Transaction.unfinished {
                guard owner == context else { return }
                events.append(event)
            }
            if !events.isEmpty {
                await process(events, kind: .verify, context: context)
            } else if needsVerification {
                needsVerification = false
                await reload(context, withPlans: true)
            }
        }
    }

    /// Serialize with StoreKit verification. Never reuse a status that predates this request.
    func verifiedAccess(_ required: Set<String>, for scope: AccountDataExportScope) async -> PremiumStatusWire? {
        guard let expected = owner, expected.origin == scope.origin, expected.family == scope.sessionFamilyId,
              scope.ownerScope.hasPrefix("account:\(expected.account):"), !isOffline() else { return nil }
        var reply: PremiumStatusWire?
        await perform { [self] context in
            guard context == expected, let fresh = await readStatus(context) else { return }
            guard owner == expected else { return }
            phase = .idle
            reply = fresh
        }
        guard !Task.isCancelled, owner == expected, !isOffline(), let reply, status == reply,
              reply.permits(required, at: LedgerCoordinator.nowMillis()) else { return nil }
        return reply
    }

    public func refresh(withPlans: Bool = true) async {
        await perform { [self] context in await reload(context, withPlans: withPlans) }
    }

    /// The profile shows whether Premium is on. It opens often, so it reads the server at most once a minute.
    func refreshIfStale() async {
        guard owner != nil, !isOffline(), !isWorking,
              profileReadAt.map({ -$0.timeIntervalSinceNow > 60 }) ?? true,
              verifiedAt.map({ -$0.timeIntervalSinceNow > 60 }) ?? true else { return }
        profileReadAt = Date()
        await refresh(withPlans: false)
    }

    func openRewards(_ id: UUID) {
        if rewardSheet != id {
            rewardSheet = id
            if !watching { adMessage = nil }
        }
    }

    func closeRewards(_ id: UUID) {
        if rewardSheet == id {
            rewardSheet = nil
            adOffer = nil
        }
    }

    private func canPlay(_ context: Owner) -> Bool {
        owner == context && displayOwner == context && !isOffline() && !needsVerification
            && approval == nil && !showManageSheet && status?.allowsAdOffer == true
    }

    private func rewardOffer(_ context: Owner, ticket: String?) async throws -> AdRewardOffer {
        let live = try await liveSession(context)
        guard owner == context, let environment = ApiEnvironment(rawValue: context.origin) else {
            throw PremiumApiError.authRequired
        }
        return try await client.fetchAdRewardOffer(
            familyId: live.familyId, accessToken: live.accessToken, ticket: ticket, environment: environment
        )
    }

    private func updateOffer(_ context: Owner) async {
        guard let sheet = rewardSheet, let placement = RewardedAdPlayer.placement, canPlay(context) else {
            adOffer = nil
            return
        }
        do {
            let offer = try await rewardOffer(context, ticket: nil)
            guard rewardSheet == sheet, canPlay(context) else { return }
            adOffer = offer.matches(placement.unit) ? offer : nil
        } catch {
            guard owner == context, rewardSheet == sheet else { return }
            if adOffer != nil { adMessage = String(localized: "android.premium_ads_error") }
            adOffer = nil
        }
    }

    func watchAd() async {
        guard let sheet = rewardSheet, !watching, !isWorking, let expected = owner,
              let displayed = adOffer, displayed.mayRequest, let placement = RewardedAdPlayer.placement,
              displayed.matches(placement.unit), canPlay(expected) else { return }
        watching = true
        adMessage = String(localized: "android.premium_ads_loading")
        await perform { [self] context in
            guard expected == context, sheet == rewardSheet else { return }
            guard await readStatus(context) != nil, canPlay(context), rewardSheet == sheet else {
                if owner == context { adOffer = nil; adMessage = nil }
                return
            }
            phase = .idle
            let flow = rewardFlow
            let result = await flow.watch(
                unit: placement.unit, offer: displayed,
                current: { self.owner == context && self.rewardFlow === flow },
                read: { try await self.rewardOffer(context, ticket: $0) },
                issue: { operation in
                    let live = try await self.liveSession(context)
                    guard self.rewardSheet == sheet, self.canPlay(context), let signer = self.signer() else {
                        throw PremiumApiError.authRequired
                    }
                    return try await AdRewardRequest.signedIssue(owner: context.account, family: live.familyId,
                        access: live.accessToken, operation: operation, signer: signer)
                },
                play: { id in
                    await self.rewardPlayer.play(ticket: id, unit: placement.unit) { [weak self] in
                        self?.rewardSheet == sheet && self?.canPlay(context) == true && self?.rewardFlow === flow
                    }
                },
                confirming: { self.adMessage = String(localized: "android.premium_ads_confirming") }
            )
            needsAdPrivacy = rewardPlayer.privacyRequired
            guard owner == context, flow === rewardFlow else { return }
            if let updated = flow.lastOffer, rewardSheet == sheet { adOffer = updated }
            adMessage = RewardOfferCard.message(result)
            switch result {
            case .credited, .confirming:
                await reload(context, withPlans: true)
            case .refused, .unavailable:
                await updateOffer(context)
            case .signIn:
                adOffer = nil
            default: break
            }
        }
        if owner == expected { watching = false }
    }

    func openAdPrivacy() async {
        guard !isWorking, !watching, needsAdPrivacy else { return }
        do {
            try await rewardPlayer.privacyOptions()
            needsAdPrivacy = rewardPlayer.privacyRequired
        } catch { adMessage = String(localized: "android.premium_ads_error") }
    }

    private func reload(_ context: Owner, withPlans: Bool) async {
        guard await readStatus(context) != nil else { return }
        phase = .idle
        if withPlans, rewardSheet != nil {
            await updateOffer(context)
            guard owner == context else { return }
        }
        guard withPlans, AppStore.canMakePayments,
              case .available(let ids, _) = availability else { return }
        phase = .loading
        do {
            let loaded = try await loadPlans(ids, context: context)
            guard owner == context else { return }
            plans = loaded
            phase = loaded.isEmpty ? .message(String(localized: "premium.app_store_offline")) : .idle
        } catch {
            guard owner == context else { return }
            plans = []
            phase = .message(String(localized: "premium.app_store_offline"))
        }
    }

    private func loadPlans(_ ids: [String], context: Owner) async throws -> [PremiumPlan] {
        let products = try await Product.products(for: ids)
        var loaded: [PremiumPlan] = []
        for id in ids {
            guard owner == context, !Task.isCancelled else { throw CancellationError() }
            if let product = products.first(where: { $0.id == id }), let plan = await PremiumPlan.load(product) {
                loaded.append(plan)
            }
        }
        return loaded
    }

    private func liveSession(_ context: Owner) async throws -> PortableAuth.Session {
        guard !isOffline() else { throw PremiumApiError.unavailable }
        // Refresh transport failure may leave the same local owner with a valid offline lease.
        guard let session = await sessions.liveSession() else { throw PremiumApiError.unavailable }
        guard owner == context, !isOffline(),
              session.accountId == context.account, session.familyId == context.family
        else { throw PremiumApiError.authRequired }
        return session
    }

    /// Only a fresh, scoped server response updates the ledger. A network failure preserves a valid offline lease.
    private func readStatus(_ context: Owner) async -> PremiumStatusWire? {
        guard owner == context else { return nil }
        if displayOwner != context || !PremiumStoreBilling.canDisplayDuringRefresh(
            age: -(verifiedAt?.timeIntervalSinceNow ?? 1), state: status?.state, awaitingApproval: approval != nil
        ) {
            status = nil
            plans = []
        }
        phase = .loading
        do {
            let current = try await liveSession(context)
            // Capture the request destination on the main actor before handing proof to the transport.
            guard owner == context, let environment = ApiEnvironment(rawValue: context.origin) else { return nil }
            let fresh = try await client.fetchPremiumStatus(
                familyId: current.familyId, accessToken: current.accessToken, environment: environment
            )
            guard owner == context else { return nil }
            if status?.appStoreOffer != fresh.appStoreOffer { plans = [] }
            displayOwner = context
            status = fresh
            if !canPlay(context) { adOffer = nil }
            if fresh.hasPaidSource { approval = nil }
            verifiedAt = fresh.state == "PENDING" || approval != nil ? nil : Date()
            if fresh.state == "PENDING" || approval != nil { plans = [] }
            onStatus(fresh, context.account, context.origin)
            return fresh
        } catch {
            guard owner == context else { return nil }
            status = nil
            adOffer = nil
            plans = []
            switch error as? PremiumApiError {
            case .invalid, .denied, .authRequired:
                onStatus(nil, context.account, context.origin)
                phase = .message(String(localized: "premium.session_expired"))
            default:
                phase = .message(String(localized: "android.premium_offline"))
            }
            return nil
        }
    }

    /// Ask StoreKit locally. Only the explicit Restore action can initiate AppStore.sync().
    private func allowsNewPurchase(_ context: Owner, offer: PremiumStoreOfferWire) async -> Bool {
        for unfinished in [true, false] {
            let entries = unfinished ? StoreKit.Transaction.unfinished : StoreKit.Transaction.currentEntitlements
            for await event in entries {
                guard owner == context, !Task.isCancelled else { return false }
                guard case .verified(let transaction) = event else {
                    phase = .message(String(localized: "premium.unverified_transaction"))
                    return false
                }
                guard transaction.productType == .autoRenewable else { continue }
                switch PremiumStoreBilling.checkExisting(
                    offer: offer, product: transaction.productID, account: transaction.appAccountToken,
                    verified: true, unfinished: unfinished
                ) {
                case .unrelated:
                    phase = .message(String(localized: "premium.ownership_unknown"))
                case .unverified: phase = .message(String(localized: "premium.unverified_transaction"))
                case .otherOwner: phase = .message(String(localized: "premium.other_account"))
                case .restore: phase = .message(String(localized: "premium.restore_existing"))
                case .verify:
                    await process([event], kind: .verify, context: context)
                }
                return false
            }
        }
        return !Task.isCancelled && owner == context
    }

    /// Acknowledging a declined request only rechecks the catalog. Never launch a purchase or infer a refusal.
    func recheckApproval(confirmed request: PremiumApprovalRequest) async {
        guard !isWorking, !showManageSheet, !needsVerification, AppStore.canMakePayments,
              approval == request, owner == displayOwner, let status, request.matches(status) else { return }
        await perform { [self] context in
            let revision = storeRevision
            guard approval == request, displayOwner == context, let fresh = await readStatus(context) else { return }
            guard owner == context else { return }
            guard approval == request else { phase = .idle; return }
            guard request.matches(fresh), let offer = fresh.appStoreOffer else {
                phase = .message(String(localized: "premium.recheck_blocked"))
                return
            }
            let loaded: [PremiumPlan]
            do {
                loaded = try await loadPlans(offer.products.map(\.productId), context: context)
            } catch {
                guard owner == context else { return }
                phase = .message(String(localized: "premium.app_store_offline"))
                return
            }
            guard owner == context, approval == request else { return }
            guard revision == storeRevision, !isOffline(), AppStore.canMakePayments,
                  loaded.count == offer.products.count else {
                phase = .message(String(localized: "premium.recheck_blocked"))
                return
            }
            let clear = await allowsNewPurchase(context, offer: offer)
            guard clear, owner == context, approval == request,
                  let confirmedStatus = await readStatus(context), owner == context else { return }
            guard let pending = approval else { phase = .idle; return }
            guard revision == storeRevision, !isOffline(), !Task.isCancelled, !needsVerification,
                  !showManageSheet, AppStore.canMakePayments,
                  pending.canReopenPlans(confirmation: request.id, fresh: confirmedStatus,
                                         loadedProducts: loaded.map(\.id), ownershipClear: clear) else {
                phase = .message(String(localized: "premium.recheck_blocked"))
                return
            }
            approval = nil
            plans = loaded
            phase = .message(String(localized: "premium.recheck_ready"))
        }
    }

    func purchase(_ plan: PremiumPlan) async {
        guard !isWorking, !showManageSheet, !needsVerification, AppStore.canMakePayments,
              owner == displayOwner, case .available(let previousIds, let previousToken) = availability else { return }
        await perform { [self] context in
            let revision = storeRevision
            // Another channel or storefront may have changed while the sheet was visible.
            await reload(context, withPlans: true)
            guard owner == context, AppStore.canMakePayments, !needsVerification,
                  case .available(let ids, let token) = availability, previousToken == token,
                  Set(ids) == Set(previousIds), ids.contains(plan.id),
                  let fresh = plans.first(where: { $0.id == plan.id }),
                  fresh.trial == plan.trial, fresh.product.price == plan.product.price,
                  fresh.product.displayPrice == plan.product.displayPrice,
                  fresh.product.subscription?.subscriptionPeriod == plan.product.subscription?.subscriptionPeriod
            else { return }
            guard let current = status, let offer = current.appStoreOffer,
                  let attempt = PremiumApprovalRequest(productId: plan.id, status: current),
                  await allowsNewPurchase(context, offer: offer), revision == storeRevision,
                  owner == context, !isOffline(), !showManageSheet, AppStore.canMakePayments else { return }
            phase = .purchasing
            do {
                let result = try await fresh.product.purchase(options: [.appAccountToken(token)])
                guard owner == context else { return }
                switch result {
                case .success(let event):
                    await process([event], kind: .verify, context: context)
                case .pending:
                    approval = attempt
                    verifiedAt = nil
                    plans = []
                    phase = .idle
                case .userCancelled:
                    phase = .message(String(localized: "android.premium_purchase_cancelled"))
                @unknown default:
                    phase = .message(String(localized: "premium.purchase_incomplete"))
                }
            } catch {
                guard owner == context else { return }
                phase = .message(String(localized: "premium.purchase_incomplete"))
            }
        }
    }

    /// Store authentication is requested only from the explicit Restore button.
    public func restore() async {
        guard !isWorking else { return }
        await perform { [self] context in
            guard let fresh = await readStatus(context) else { return }
            guard fresh.appStoreOffer != nil else {
                phase = .message(String(localized: "premium.iphone_subscription_unavailable"))
                return
            }
            phase = .restoring
            do {
                try await AppStore.sync()
            } catch {
                guard owner == context else { return }
                phase = .message(String(localized: "premium.restore_offline"))
                return
            }
            var events: [VerificationResult<StoreKit.Transaction>] = []
            for await event in StoreKit.Transaction.currentEntitlements {
                guard owner == context else { return }
                events.append(event)
            }
            guard owner == context else { return }
            await process(events, kind: .restore, context: context)
        }
    }

    private func process(
        _ events: [VerificationResult<StoreKit.Transaction>], kind: PremiumPurchaseKind, context: Owner
    ) async {
        guard owner == context else { return }
        var verified: [StoreKit.Transaction] = []
        var unverified = false
        for event in events {
            switch event {
            case .verified(let transaction):
                guard transaction.productType == .autoRenewable else { continue }
                if kind == .verify, finished[transaction.id] == transaction.signedDate { continue }
                verified.append(transaction)
            case .unverified:
                unverified = true
            }
        }
        guard !verified.isEmpty else {
            if unverified { phase = .message(String(localized: "premium.unverified_transaction")) }
            else if kind == .restore {
                phase = approval != nil || status?.state == "PENDING"
                    ? .idle : .message(String(localized: "premium.no_subscription"))
            }
            else if phase == .purchasing { phase = .idle }
            return
        }
        guard let fresh = await readStatus(context) else {
            if owner == context && kind == .verify { needsVerification = true }
            return
        }
        guard let offer = fresh.appStoreOffer else {
            phase = .message(String(localized: "premium.iphone_subscription_unavailable"))
            return
        }
        let catalog = verified.filter { transaction in
            offer.products.contains { $0.productId == transaction.productID }
        }
        let mine = catalog.filter { offer.matches(productId: $0.productID, accountToken: $0.appAccountToken) }
        guard !mine.isEmpty else {
            if !catalog.isEmpty {
                phase = .message(String(localized: "premium.other_account"))
            } else if unverified {
                phase = .message(String(localized: "premium.unverified_transaction"))
            } else {
                phase = .message(String(localized: "premium.no_subscription"))
            }
            return
        }

        phase = .verifying
        var accepted = false
        var pendingReceipt = false
        var failure: PremiumApiError?
        for transaction in mine {
            guard owner == context else { return }
            let key = PremiumPurchaseAttempts.Key(
                owner: context.account, origin: context.origin, kind: kind, originalId: transaction.originalID
            )
            guard let operation = attempts.acquire(key) else { continue }
            let result: Result<PremiumReceiptWire, PremiumApiError>
            do {
                let session = try await liveSession(context)
                guard let signer = signer() else { throw PremiumApiError.authRequired }
                let receipt = try await client.submitAppStorePurchase(
                    kind: kind, originalTransactionId: transaction.originalID, operationId: operation,
                    familyId: session.familyId, accessToken: session.accessToken, accountId: context.account, signer: signer
                )
                result = .success(receipt)
            } catch {
                result = .failure(error as? PremiumApiError ?? .unavailable)
            }
            guard owner == context else { return }
            let decision = PremiumStoreBilling.finishDecision(for: result)
            attempts.release(key, decision: decision)
            switch result {
            case .success(let receipt):
                if receipt.status.state == "PENDING" { pendingReceipt = true }
                else { accepted = true }
                displayOwner = context
                if receipt.status.hasPaidSource { approval = nil }
                verifiedAt = receipt.status.state == "PENDING" || approval != nil ? nil : Date()
                status = receipt.status
                if !canPlay(context) { adOffer = nil }
                plans = []
                onStatus(receipt.status, context.account, context.origin)
            case .failure(let error):
                if failure == nil || decision == .keepForRetry { failure = error }
            }
            if decision == .finish {
                finished[transaction.id] = transaction.signedDate
                await transaction.finish()
            }
        }
        guard owner == context else { return }
        let retry = failure.map { PremiumStoreBilling.finishDecision(for: .failure($0)) == .keepForRetry } ?? false
        if kind == .verify { needsVerification = retry || pendingReceipt }
        if status?.state == "PENDING", pendingReceipt {
            phase = .idle
        } else if accepted {
            phase = kind == .restore && status?.hasPaidSource == true
                ? .message(String(localized: "android.premium_restore_done")) : .idle
        } else if failure == .authRequired {
            phase = .message(String(localized: "premium.session_expired"))
        } else if retry {
            phase = .message(String(localized: "premium.verify_retry"))
        } else {
            phase = .message(String(localized: "android.premium_purchase_denied"))
        }
    }
}

struct PremiumEntryButton: View {
    var compact = false
    var guest = false
    let action: () -> Void

    var body: some View {
        GoldEntryCard(
            title: compact ? String(localized: "premium.title") : String(localized: "android.premium_entry_title"),
            subtitle: compact ? nil
                : guest ? String(localized: "android.premium_vehicle_benefit") : String(localized: "android.premium_entry_subtitle"),
            action: action
        ) {
            Image(systemName: "crown.fill").accessibilityHidden(true)
        }
    }
}

struct PremiumGuestOverview: View {
    @ObservedObject var host: AppStateViewModel
    @Environment(\.dismiss) private var dismiss
    let signIn: () -> Void

    var body: some View {
        NavigationStack {
            ScrollView {
                RowsCard {
                    VStack(alignment: .leading, spacing: 12) {
                        HStack(spacing: 12) {
                            AbIcon("directions_car")
                            Text(String(localized: "android.premium_vehicle_benefit")).font(.titleLarge)
                        }
                        .accessibilityElement(children: .combine)
                        .accessibilityAddTraits(.isHeader)
                        Text(String(localized: "android.premium_vehicle_benefit_detail")).font(.bodyMedium)
                        RowDivider()
                        StorePricePreview(host: host, all: true)
                        Text(String(localized: "android.premium_signed_out_title")).font(.titleMedium)
                        Text(String(localized: "android.premium_signed_out_message")).font(.bodyMedium)
                        Button(action: signIn) {
                            Text(String(localized: "android.profile_action_sign_in")).frame(maxWidth: .infinity)
                        }
                        .buttonStyle(.abastevoFilled)
                    }
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(16)
                }
                .padding(16)
            }
            .rootPageTitle(String(localized: "premium.title"))
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    PageBackButton { dismiss() }
                }
            }
        }
    }
}

public struct PremiumStoreSheetView: View {
    @ObservedObject var model: PremiumStoreModel
    @Environment(\.dismiss) private var dismiss
    @Environment(\.scenePhase) private var scenePhase
    @State private var rewardSheet = UUID()
    @State private var confirmingApproval: PremiumApprovalRequest?

    public init(model: PremiumStoreModel) {
        self.model = model
    }

    public var body: some View {
        NavigationStack {
            CardPage {
                statusSection
                RewardOfferCard(model: model)
                purchaseSection
                capabilitiesSection
                GroupTitle(text: String(localized: "android.premium_actions_section_title"))
                RowsCard {
                    ToolRow(icon: "refresh", title: String(localized: "android.premium_refresh_status")) {
                        Task { await model.refresh() }
                    }
                    RowDivider()
                    ToolRow(icon: "credit_card", title: String(localized: "premium.manage_app_store")) {
                        model.showManageSheet = true
                    }
                    RowDivider()
                    ToolRow(icon: "history", title: String(localized: "android.premium_restore")) {
                        Task { await model.restore() }
                    }
                }
                .disabled(model.isWorking)
                Text(String(localized: "premium.cancel_and_delete")).font(.bodySmall).foregroundStyle(.secondary)
                FlowRow {
                    if let terms = PublicWebLinks.terms { Link(String(localized: "premium.terms_eula"), destination: terms) }
                    if let privacy = PublicWebLinks.privacy { Link(String(localized: "premium.privacy_policy"), destination: privacy) }
                }
                .buttonStyle(.abastevoText)
            }
            .rootPageTitle(String(localized: "premium.title"))
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    PageBackButton { dismiss() }
                }
            }
            .manageSubscriptionsSheet(isPresented: $model.showManageSheet)
            .confirmationDialog(
                String(localized: "premium.recheck_title"),
                isPresented: Binding(get: { confirmingApproval != nil }, set: { if !$0 { confirmingApproval = nil } }),
                titleVisibility: .visible, presenting: confirmingApproval
            ) { request in
                Button(String(localized: "premium.recheck_confirm")) {
                    Task { await model.recheckApproval(confirmed: request) }
                }
                Button(String(localized: "android.action_cancel"), role: .cancel) {}
            } message: { _ in
                Text(String(localized: "premium.recheck_detail"))
            }
            .onChange(of: model.approval?.id) { _, _ in confirmingApproval = nil }
            .task {
                model.openRewards(rewardSheet)
                if !model.watching { await model.refresh() }
            }
            .onDisappear { model.closeRewards(rewardSheet) }
            .refreshable { await model.refresh() }
            .onChange(of: model.showManageSheet) { _, shown in
                if !shown { Task { await model.refresh() } }
            }
            .onChange(of: scenePhase) { _, phase in
                if phase == .active && !model.isWorking && !model.showManageSheet {
                    Task { await model.refresh() }
                }
            }
        }
    }

    private var statusSection: some View {
        PageSection(String(localized: "android.premium_status_section_title")) {
            if let status = model.status {
                Text(Self.stateLabel(status)).font(.titleMedium)
                if let until = status.validUntil, status.hasPaidSource, let label = Self.dateLabel(until) {
                    LabeledContent(String(localized: "premium.valid_until"), value: label)
                }
                ForEach(Array(status.tiers.enumerated()), id: \.offset) { _, tier in
                    VStack(alignment: .leading, spacing: 4) {
                        if tier.source == "ads", let until = tier.validUntil, let label = Self.dateLabel(until) {
                            Text(String(format: String(localized: "android.premium_ads_earned_until"), label))
                        } else {
                            LabeledContent(String(localized: "premium.source"), value: Self.sourceLabel(tier.source))
                            if let until = tier.validUntil, let label = Self.dateLabel(until) {
                                LabeledContent(String(localized: "premium.valid_until"), value: label)
                                    .font(.bodySmall)
                            }
                        }
                    }
                }
                Text(String(localized: "android.premium_retained")).font(.bodySmall)
            }
            switch model.phase {
            case .loading:
                if model.status == nil {
                    VStack(alignment: .leading, spacing: 10) {
                        Capsule().fill(.quaternary).frame(maxWidth: 160, minHeight: 18, maxHeight: 18)
                        Capsule().fill(.quaternary).frame(height: 14)
                        Capsule().fill(.quaternary).frame(maxWidth: 240, minHeight: 14, maxHeight: 14)
                    }
                    .accessibilityHidden(true)
                }
                ProgressView(String(localized: "android.premium_loading"))
            case .verifying:
                ProgressView(String(localized: "android.premium_purchase_verifying"))
            case .purchasing:
                ProgressView(String(localized: "premium.subscribe_app_store"))
            case .restoring:
                ProgressView(String(localized: "android.premium_restore"))
            case .message(let text):
                Text(text).font(.bodyMedium)
            case .idle:
                EmptyView()
            }
            if model.needsVerification {
                Button(String(localized: "android.action_retry")) {
                    Task { await model.retryVerification() }
                }
                .buttonStyle(.abastevoWideOutlined)
                .disabled(model.isWorking)
            }
        }
    }

    @ViewBuilder
    private var purchaseSection: some View {
        switch model.availability {
        case .active:
            PageSection { Text(String(localized: "premium.active_platforms")) }
        case .pending:
            PageSection {
                if let request = model.approval, let status = model.status, status.state != "PENDING" {
                    Text(String(localized: "premium.approval_pending"))
                    if request.matches(status), AppStore.canMakePayments {
                        Button(String(localized: "premium.recheck_action")) { confirmingApproval = request }
                            .buttonStyle(.abastevoWideOutlined)
                            .disabled(model.isWorking || model.needsVerification)
                    } else {
                        Text(String(localized: "premium.recheck_blocked"))
                    }
                } else {
                    Text(String(localized: "premium.payment_pending"))
                }
            }
        case .managed:
            PageSection { Text(String(localized: "android.premium_management_guidance")) }
        case .unavailable:
            if model.status != nil {
                PageSection { Text(String(localized: "premium.iphone_subscription_unavailable")).foregroundStyle(.secondary) }
            }
        case .unknown:
            Button(String(localized: "android.action_retry")) { Task { await model.refresh() } }
                .buttonStyle(.abastevoWideOutlined)
                .disabled(model.isWorking)
        case .available:
            if !AppStore.canMakePayments {
                PageSection { Text(String(localized: "premium.restricted")) }
            } else if model.plans.isEmpty {
                if !model.isWorking && !model.needsVerification {
                    Button(String(localized: "android.action_retry")) {
                        Task { await model.refresh() }
                    }
                    .buttonStyle(.abastevoWideOutlined)
                }
            } else {
                VStack(alignment: .leading, spacing: 12) {
                    GroupTitle(text: String(localized: "premium.subscribe_app_store"))
                    ForEach(model.plans) { plan in
                        PremiumPlanCard(plan: plan) {
                            Task { await model.purchase(plan) }
                        }
                        .disabled(model.isWorking || model.needsVerification)
                    }
                }
            }
        }
    }

    @ViewBuilder
    private var capabilitiesSection: some View {
        if let status = model.status, status.isPremiumActive {
            // Only what this app delivers (B-BR-STORE-13). Nothing here uses the bundle's cloud capabilities.
            let labels = [
                ("vehicles.multiple", String(localized: "android.premium_vehicle_benefit")),
                ("alerts.advanced", String(localized: "android.premium_capability_advanced_alerts")),
                ("professional.write", String(localized: "android.premium_capability_professional_write")),
                ("professional.report", String(localized: "android.premium_capability_professional_report")),
            ].filter { status.capabilities.contains($0.0) }
            if !labels.isEmpty {
                PageSection(String(localized: "android.premium_capabilities_title")) {
                    ForEach(labels, id: \.0) { item in
                        HStack(spacing: 10) {
                            AbIcon("check").foregroundStyle(AbastevoTheme.accentLight)
                            Text(item.1).font(.bodyMedium)
                        }
                    }
                }
            }
        }
    }

    static func priceLine(_ product: Product) -> String {
        guard let period = product.subscription?.subscriptionPeriod else {
            return product.displayPrice
        }
        let components: DateComponents
        let unit: NSCalendar.Unit
        switch period.unit {
        case .day:
            components = DateComponents(day: period.value)
            unit = .day
        case .week:
            components = DateComponents(weekOfMonth: period.value)
            unit = .weekOfMonth
        case .month:
            components = DateComponents(month: period.value)
            unit = .month
        case .year:
            components = DateComponents(year: period.value)
            unit = .year
        @unknown default:
            return product.displayPrice
        }
        let formatter = DateComponentsFormatter()
        formatter.allowedUnits = unit
        formatter.unitsStyle = .full
        guard let interval = formatter.string(from: components) else { return product.displayPrice }
        return String(localized: "premium.price_period", defaultValue: "\(product.displayPrice) / \(interval)")
    }

    static func stateLabel(_ status: PremiumStatusWire) -> String {
        if ["ACTIVE", "CANCELED", "GRACE"].contains(status.state) && !status.isPremiumActive {
            return String(localized: "android.premium_status_unknown")
        }
        switch status.state {
        case "ACTIVE": return String(localized: "android.premium_status_active")
        case "CANCELED": return String(localized: "android.premium_status_canceled")
        case "GRACE": return String(localized: "android.premium_status_grace")
        case "HOLD": return String(localized: "android.premium_status_hold")
        case "PAUSED": return String(localized: "android.premium_status_paused")
        case "PENDING": return String(localized: "premium.payment_pending")
        case "EXPIRED": return String(localized: "android.premium_status_expired")
        case "REVOKED": return String(localized: "android.premium_status_revoked")
        case "NONE": return String(localized: "android.premium_status_none")
        default: return String(localized: "android.premium_status_unknown")
        }
    }

    static func sourceLabel(_ source: String) -> String {
        switch source {
        case "app_store": return String(localized: "premium.source_app_store")
        case "play": return String(localized: "premium.source_play")
        case "web": return String(localized: "premium.source_web")
        case "admin": return String(localized: "premium.source_admin")
        case "ads": return String(localized: "premium.source_ads")
        default: return String(localized: "premium.source_unknown")
        }
    }

    static func dateLabel(_ iso: String) -> String? {
        let precise = ISO8601DateFormatter()
        precise.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        let plain = ISO8601DateFormatter()
        plain.formatOptions = [.withInternetDateTime]
        guard let date = precise.date(from: iso) ?? plain.date(from: iso) else { return nil }
        return date.formatted(date: .abbreviated, time: .shortened)
    }
}

private struct PremiumPlanCard: View {
    @Environment(\.colorScheme) private var scheme
    let plan: PremiumPlan
    let purchase: () -> Void

    var body: some View {
        let price = PremiumStoreSheetView.priceLine(plan.product)
        let background = plan.trial ? AbastevoTheme.darkBg : AbastevoTheme.cardBackground(scheme)
        VStack(alignment: .leading, spacing: 12) {
            Label(plan.product.displayName, systemImage: "crown.fill")
                .font(.titleMedium)
                .foregroundStyle(plan.trial ? Color(red: 1, green: 0.835, blue: 0.31) : Color.primary)
                .accessibilityAddTraits(.isHeader)
            if plan.trial {
                Text(String(localized: "android.premium_trial_title"))
                    .font(.displaySmall)
                    .foregroundStyle(AbastevoTheme.accentDark)
                    .accessibilityAddTraits(.isHeader)
            }
            Label(String(localized: "android.premium_vehicle_benefit"), systemImage: "car")
            Text(String(localized: "android.premium_vehicle_benefit_detail")).font(.bodyMedium)
            Divider()
            if plan.trial {
                Text(String(localized: "android.premium_trial_renewal", defaultValue: "Then \(price)"))
                    .font(.titleLarge)
                Text(String(localized: "premium.trial_terms")).font(.bodyMedium)
            } else {
                Text(price).font(.titleLarge)
            }
            Text(String(localized: "premium.store_disclosure")).font(.bodySmall)
            Button(action: purchase) {
                Text(plan.trial ? String(localized: "android.premium_trial_start") : String(localized: "android.premium_store_subscribe"))
                    .font(.titleMedium)
                    .frame(maxWidth: .infinity, minHeight: 44)
                    .foregroundStyle(plan.trial || scheme == .dark ? AbastevoTheme.ink : AbastevoTheme.paper)
            }
            .buttonStyle(.borderedProminent)
            .tint(plan.trial ? AbastevoTheme.accentDark : AbastevoTheme.accent(scheme))
            .accessibilityHint(plan.trial ? String(localized: "android.premium_trial_renewal", defaultValue: "Then \(price)") : price)
        }
        .foregroundStyle(plan.trial ? Color.white : Color.primary)
        .padding(16)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(LinearGradient(
            colors: [plan.trial ? AbastevoTheme.accentDark.opacity(0.12) : Color.clear, Color.clear],
            startPoint: .topLeading, endPoint: .bottomTrailing
        ).background(background))
        .abastevoCardOutline(AbastevoTheme.cardBorder(plan.trial ? .dark : scheme))
    }
}
