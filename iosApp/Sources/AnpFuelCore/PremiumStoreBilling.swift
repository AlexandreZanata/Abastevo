import Foundation
#if canImport(FoundationNetworking)
import FoundationNetworking
#endif

/// Premium status and App Store purchase verification (B-BR-STORE-01..10).
/// The server decides access; this file only carries its answers.

public struct PremiumTierWire: Decodable, Equatable, Sendable {
    public let tier: String
    public let source: String
    public let validUntil: String?
}

public struct PremiumStoreProductWire: Decodable, Equatable, Sendable {
    public let productId: String
    public let planIds: [String]
}

public struct PremiumStoreOfferWire: Decodable, Equatable, Sendable {
    public let provider: String
    public let products: [PremiumStoreProductWire]
    public let accountBinding: String
    public let managementUrl: String

    fileprivate var isValidAppleOffer: Bool {
        guard provider == PremiumStoreBilling.appStoreProvider,
              managementUrl == "https://apps.apple.com/account/subscriptions",
              let token = UUID(uuidString: accountBinding),
              token.uuidString.lowercased() == accountBinding,
              !products.isEmpty,
              Set(products.map(\.productId)).count == products.count else { return false }
        return products.allSatisfy { item in
            item.planIds.isEmpty && item.productId.range(
                of: #"\A[A-Za-z0-9._-]{1,150}\z"#, options: .regularExpression
            ) != nil
        }
    }

    public func matches(productId: String, accountToken: UUID?) -> Bool {
        isValidAppleOffer && accountToken?.uuidString.lowercased() == accountBinding
            && products.contains { $0.productId == productId }
    }
}

public struct PremiumStatusWire: Decodable, Equatable, Sendable {
    public let policyVersion: Int
    public let state: String
    public let reason: String
    public let capabilities: [String]
    public let validUntil: String?
    public let retainedDataAccess: Bool
    public let paymentsConfigured: Bool
    public let tiers: [PremiumTierWire]
    public let storeOffers: [PremiumStoreOfferWire]

    private enum CodingKeys: String, CodingKey {
        case policyVersion, state, reason, capabilities, validUntil
        case retainedDataAccess, paymentsConfigured, tiers, storeOffers
    }

    public init(from decoder: Decoder) throws {
        let values = try decoder.container(keyedBy: CodingKeys.self)
        policyVersion = try values.decode(Int.self, forKey: .policyVersion)
        state = try values.decode(String.self, forKey: .state)
        reason = try values.decode(String.self, forKey: .reason)
        capabilities = try values.decodeIfPresent([String].self, forKey: .capabilities) ?? []
        validUntil = try values.decodeIfPresent(String.self, forKey: .validUntil)
        retainedDataAccess = try values.decode(Bool.self, forKey: .retainedDataAccess)
        paymentsConfigured = try values.decode(Bool.self, forKey: .paymentsConfigured)
        tiers = try values.decodeIfPresent([PremiumTierWire].self, forKey: .tiers) ?? []
        // A malformed catalog can disable sales, but cannot erase verified access.
        storeOffers = (try? values.decode([PremiumStoreOfferWire].self, forKey: .storeOffers)) ?? []
        guard policyVersion == 1, retainedDataAccess, reason.count <= 64,
              Set(capabilities).count == capabilities.count,
              capabilities.allSatisfy({ !$0.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty && $0.count <= 64 }),
              tiers.allSatisfy({ !$0.tier.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty && $0.tier.count <= 32 })
        else { throw PremiumApiError.invalid }
    }

    /// True while any source grants the Premium bundle.
    public var isPremiumActive: Bool {
        return !capabilities.isEmpty && (state == "ACTIVE" || state == "CANCELED" || state == "GRACE")
    }

    /// Sources that earn time and buy nothing (B-BR-ADS-06, B-BR-COIN-16).
    static let earnedSources: Set<String> = ["ads", "coins"]

    /// Active access that comes only from time earned with ads or coins. Unknown or missing active sources block checkout.
    public var onlyEarned: Bool {
        isPremiumActive && !tiers.isEmpty && tiers.allSatisfy { Self.earnedSources.contains($0.source) }
    }

    /// Android PremiumStatus.onlyAdEarned: the ads card already tells when this access ends.
    public var onlyAdEarned: Bool { onlyEarned && tiers.allSatisfy { $0.source == "ads" } }

    public var hasPaidSource: Bool { isPremiumActive && !onlyEarned }

    public var allowsAdOffer: Bool {
        guard reason != "account-inactive", !hasPaidSource else { return false }
        if onlyEarned { return true }
        return capabilities.isEmpty && tiers.isEmpty && ["NONE", "EXPIRED", "REVOKED"].contains(state)
    }

    /// A current server reply is still bounded by its paid-through date.
    public func permits(_ required: Set<String>, at nowMillis: Int64) -> Bool {
        guard nowMillis > 0, isPremiumActive, !required.isEmpty,
              required.isSubset(of: Set(capabilities)) else { return false }
        if let validUntil {
            guard let expiry = LedgerTime.parse(validUntil) else { return false }
            return expiry > nowMillis
        }
        return tiers.contains { $0.source == "admin" && $0.validUntil == nil }
    }

    /// The App Store offer, if the server sells through the App Store.
    public var appStoreOffer: PremiumStoreOfferWire? {
        let apple = storeOffers.filter { $0.provider == PremiumStoreBilling.appStoreProvider }
        guard paymentsConfigured, reason != "account-inactive", apple.count == 1,
              let only = apple.first, only.isValidAppleOffer else { return nil }
        return only
    }

    /// An explicit open-ended admin grant can cover one offline lease (Android VehiclePremiumAccess).
    public func vehicleAccessEnd(observedAtMillis: Int64) -> Int64? {
        guard isPremiumActive, capabilities.contains(VehicleCapabilityLease.capability) else { return nil }
        if let validUntil {
            guard let end = LedgerTime.parse(validUntil), end > observedAtMillis else { return nil }
            return end
        }
        guard tiers.contains(where: { $0.source == "admin" && $0.validUntil == nil }) else { return nil }
        let end = observedAtMillis.addingReportingOverflow(VehicleCapabilityLease.offlineLeaseMillis)
        return end.overflow ? nil : end.partialValue
    }
}

public struct PremiumReceiptWire: Decodable, Equatable, Sendable {
    public let operationId: String
    public let status: PremiumStatusWire
    public let replayed: Bool
}

public enum PremiumApiError: Error, Equatable {
    case invalid
    case authRequired
    case denied
    case retry
    case quota
    case unavailable
}

public enum PremiumPurchaseKind: String, Hashable, Sendable {
    case verify
    case restore
}

/// Sends a purchase command signed by the device key bound to the account
/// and returns the success body. `SignedRequestTransport` implements it.
public protocol PremiumRequestSigner: Sendable {
    func premiumSignedPost(
        path: String, body: Data, accountId: String, familyId: String, operationId: String
    ) async throws -> Data
}

extension SignedRequestTransport: PremiumRequestSigner {
    public func premiumSignedPost(
        path: String, body: Data, accountId: String, familyId: String, operationId: String
    ) async throws -> Data {
        guard let scope = ownerScope(), scope.hasPrefix("account:\(accountId):") else {
            throw PremiumApiError.authRequired
        }
        do {
            return try await signedRequest(
                method: "POST", path: path, body: body, idempotencyKey: operationId,
                expectedOwnerScope: scope, expectedSessionFamilyId: familyId
            ).body
        } catch let error as SignedTransportError {
            throw PremiumStoreBilling.error(signedTransport: error)
        }
    }
}

/// What the Premium screen may offer for the App Store (B-BR-STORE-04/10).
public enum PremiumPurchaseAvailability: Equatable {
    /// A subscription or another non-ad grant is active.
    case active
    case pending
    case managed
    case unknown
    /// The server does not sell through the App Store now.
    case unavailable
    /// Products and the appAccountToken to attach to the purchase.
    case available(productIds: [String], appAccountToken: UUID)
}

/// Whether an unfinished StoreKit transaction may be finished after the
/// server answered (B-BR-STORE-08).
public enum PremiumFinishDecision: Equatable {
    case finish
    case keepForRetry
}

/// In-memory only. Verify and restore have different server payload hashes.
/// Neither the original transaction identifier nor a receipt belongs in preferences or logs.
public struct PremiumPurchaseAttempts {
    public struct Key: Hashable {
        private let owner: String
        private let origin: String
        private let kind: PremiumPurchaseKind
        private let originalId: UInt64

        public init(owner: String, origin: String, kind: PremiumPurchaseKind, originalId: UInt64) {
            self.owner = owner
            self.origin = origin
            self.kind = kind
            self.originalId = originalId
        }
    }

    private var operations: [Key: String] = [:]
    private var inFlight: Set<Key> = []

    public init() {}

    public mutating func acquire(_ key: Key) -> String? {
        guard inFlight.insert(key).inserted else { return nil }
        let id = operations[key] ?? UUID().uuidString.lowercased()
        operations[key] = id
        return id
    }

    public mutating func release(_ key: Key, decision: PremiumFinishDecision) {
        inFlight.remove(key)
        if decision == .finish { operations[key] = nil }
    }
}

public enum PremiumCheckoutCheck: Equatable, Sendable {
    case unrelated, unverified, otherOwner, verify, restore
}

/// An in-memory, single-attempt guard. StoreKit does not emit a transaction for an Ask to Buy refusal.
public struct PremiumApprovalRequest: Identifiable, Equatable, Sendable {
    public let id = UUID()
    private let productId: String
    private let catalog: Set<String>
    private let binding: UUID

    public init?(productId: String, status: PremiumStatusWire) {
        guard case .available(let ids, let token) = PremiumStoreBilling.availability(for: status),
              ids.contains(productId) else { return nil }
        self.productId = productId
        catalog = Set(ids)
        binding = token
    }

    public func matches(_ fresh: PremiumStatusWire) -> Bool {
        guard case .available(let ids, let token) = PremiumStoreBilling.availability(for: fresh) else { return false }
        return token == binding && Set(ids) == catalog && ids.contains(productId)
    }

    public func canReopenPlans(
        confirmation: UUID?, fresh: PremiumStatusWire, loadedProducts: [String], ownershipClear: Bool
    ) -> Bool {
        confirmation == id && ownershipClear && matches(fresh)
            && loadedProducts.count == catalog.count && Set(loadedProducts) == catalog
    }
}

public enum PremiumStoreBilling {
    public static func canDisplayDuringRefresh(
        age: TimeInterval, state: String? = nil, awaitingApproval: Bool = false
    ) -> Bool {
        !awaitingApproval && state != "PENDING" && age.isFinite && (0...60).contains(age)
    }

    public static func checkExisting(
        offer: PremiumStoreOfferWire, product: String, account: UUID?, verified: Bool, unfinished: Bool
    ) -> PremiumCheckoutCheck {
        guard offer.products.contains(where: { $0.productId == product }) else { return .unrelated }
        guard verified else { return .unverified }
        guard offer.matches(productId: product, accountToken: account) else { return .otherOwner }
        return unfinished ? .verify : .restore
    }

    public static let appStoreProvider = "app_store"
    public static let statusPath = "/v1/premium/status"

    public static func purchasePath(_ kind: PremiumPurchaseKind) -> String {
        return "/v1/premium/purchases/" + kind.rawValue
    }

    public static func availability(for status: PremiumStatusWire) -> PremiumPurchaseAvailability {
        if status.hasPaidSource { return .active }
        if !status.onlyEarned {
            switch status.state {
            case "PENDING": return .pending
            case "ACTIVE", "CANCELED", "GRACE", "HOLD", "PAUSED": return .managed
            case "NONE", "EXPIRED", "REVOKED": break
            default: return .unknown
            }
            guard status.capabilities.isEmpty, status.tiers.isEmpty else { return .unavailable }
        }
        guard let offer = status.appStoreOffer,
              let token = UUID(uuidString: offer.accountBinding) else { return .unavailable }
        return .available(productIds: offer.products.map(\.productId), appAccountToken: token)
    }

    /// Android's single free month, using the introductory terms and eligibility from StoreKit.
    public static func highlightsTrial(
        eligible: Bool, freeTrial: Bool, price: Decimal, introductoryMonths: Int,
        periodCount: Int, renewalPrice: Decimal, monthlyOrYearly: Bool
    ) -> Bool {
        eligible && freeTrial && price == 0 && introductoryMonths == 1
            && periodCount == 1 && renewalPrice > 0 && monthlyOrYearly
    }

    public static func receipt(_ data: Data, operationId: String) throws -> PremiumReceiptWire {
        guard let receipt = try? decoder().decode(PremiumReceiptWire.self, from: data),
              receipt.operationId == operationId else { throw PremiumApiError.unavailable }
        return receipt
    }

    /// Accepted or definitively refused purchases are finished; transport,
    /// session, quota and provider failures keep the transaction for retry.
    public static func finishDecision(for result: Result<PremiumReceiptWire, PremiumApiError>) -> PremiumFinishDecision {
        switch result {
        case .success(let receipt):
            // HTTP success alone cannot settle a still-pending payment.
            return receipt.status.state == "PENDING" ? .keepForRetry : .finish
        case .failure(let error):
            return error == .denied || error == .invalid ? .finish : .keepForRetry
        }
    }

    /// Maps a signed transport failure: refusals keep their HTTP meaning,
    /// a missing session or device identity needs a new sign-in, and
    /// network failures stay retryable.
    public static func error(signedTransport error: SignedTransportError) -> PremiumApiError {
        switch error {
        case .refused(let status, let code, _):
            // A challenge, key registration or binding failure is not a purchase verdict.
            if status == 400 && code != "subscription.invalid" { return .unavailable }
            if status == 403 && code != "subscription.proof-denied" { return .authRequired }
            return Self.error(httpStatus: status, code: code)
        case .sessionRequired, .identityUnavailable, .signingUnavailable:
            return .authRequired
        case .invalidRequest:
            return .unavailable
        case .originUnavailable, .offline, .oversizedResponse, .invalidResponse:
            return .unavailable
        }
    }

    /// Maps an HTTP status and the server error code to a client error.
    public static func error(httpStatus: Int, code: String?) -> PremiumApiError {
        switch httpStatus {
        case 400: return .invalid
        case 401: return .authRequired
        case 403: return .denied
        case 409: return .retry
        case 429: return .quota
        default:
            return code == "subscription.retry-verification" ? .retry : .unavailable
        }
    }

    /// The exact JSON body of a purchase command, signed byte for byte.
    public static func purchaseBody(
        familyId: String,
        accessToken: String,
        operationId: String,
        originalTransactionId: UInt64
    ) throws -> Data {
        let body: [String: String] = [
            "family_id": familyId,
            "access_token": accessToken,
            "operation_id": operationId.lowercased(),
            "purchase_token": String(originalTransactionId),
            "provider": appStoreProvider,
        ]
        return try JSONSerialization.data(withJSONObject: body, options: [.sortedKeys])
    }

    public static func decoder() -> JSONDecoder {
        let decoder = JSONDecoder()
        decoder.keyDecodingStrategy = .convertFromSnakeCase
        return decoder
    }
}

extension AbastevoHttpClient {
    public func fetchPremiumStatus(
        familyId: String, accessToken: String, environment: ApiEnvironment
    ) async throws -> PremiumStatusWire {
        let body = try JSONSerialization.data(
            withJSONObject: ["family_id": familyId, "access_token": accessToken],
            options: [.sortedKeys]
        )
        let data = try await premiumPost(path: PremiumStoreBilling.statusPath, body: body, environment: environment)
        do {
            return try PremiumStoreBilling.decoder().decode(PremiumStatusWire.self, from: data)
        } catch {
            throw PremiumApiError.invalid
        }
    }

    /// Sends an App Store purchase to the server. The caller reuses
    /// operationId when retrying the same transaction.
    public func submitAppStorePurchase(
        kind: PremiumPurchaseKind,
        originalTransactionId: UInt64,
        operationId: String,
        familyId: String,
        accessToken: String,
        accountId: String,
        signer: PremiumRequestSigner
    ) async throws -> PremiumReceiptWire {
        let path = PremiumStoreBilling.purchasePath(kind)
        let body = try PremiumStoreBilling.purchaseBody(
            familyId: familyId,
            accessToken: accessToken,
            operationId: operationId,
            originalTransactionId: originalTransactionId
        )
        let data: Data
        do {
            data = try await signer.premiumSignedPost(
                path: path, body: body, accountId: accountId, familyId: familyId,
                operationId: operationId.lowercased()
            )
        } catch let error as PremiumApiError {
            throw error
        } catch {
            throw PremiumApiError.unavailable
        }
        return try PremiumStoreBilling.receipt(data, operationId: operationId.lowercased())
    }

    public func fetchAdRewardOffer(
        familyId: String, accessToken: String, ticket: String?, environment: ApiEnvironment
    ) async throws -> AdRewardOffer {
        let body = try AdRewardRequest.offer(family: familyId, access: accessToken, ticket: ticket)
        let data = try await premiumPost(path: AdRewardRequest.offerPath, body: body, environment: environment)
        return try AdRewardOffer.decode(data)
    }

    private func premiumPost(path: String, body: Data, environment: ApiEnvironment) async throws -> Data {
#if DEBUG && targetEnvironment(simulator)
        if InterfaceTestData.isActive { return try InterfaceTestData.premiumReply(path: path) }
#endif
        guard let url = environment.join(path) else { throw PremiumApiError.invalid }
        var request = URLRequest(url: url)
        request.httpMethod = "POST"
        request.httpBody = body
        request.setValue("no-store", forHTTPHeaderField: "Cache-Control")
        request.setValue("application/json", forHTTPHeaderField: "Accept")
        request.setValue("application/json", forHTTPHeaderField: "Content-Type")
        let exchange: (Data, URLResponse)
        do {
            exchange = try await session.data(for: request, delegate: RedirectRefusal())
        } catch {
            throw PremiumApiError.unavailable
        }
        let (data, response) = exchange
        guard data.count <= 512 * 1024, let http = response as? HTTPURLResponse else {
            throw PremiumApiError.unavailable
        }
        guard (200..<300).contains(http.statusCode) else {
            var code: String?
            if let json = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
               let error = json["error"] as? [String: Any] {
                code = error["code"] as? String
            }
            throw PremiumStoreBilling.error(httpStatus: http.statusCode, code: code)
        }
        return data
    }
}

public extension AbastevoHttpClient {
    func publicApplePlanIds() async throws -> [String] {
        let data = try await publicRead(path: "/v1/premium/catalog", maxBytes: 64 * 1024)
        return try PublicApplePlans.identifiers(data)
    }
}
