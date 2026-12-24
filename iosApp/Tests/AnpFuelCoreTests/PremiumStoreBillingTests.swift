import XCTest
@testable import AnpFuelCore

/// B-BR-STORE-04/08/10: wire decoding, purchase availability and the
/// StoreKit finish rule. The JSON mirrors the Go status handler.
final class PremiumStoreBillingTests: XCTestCase {
    private func status(_ json: String) throws -> PremiumStatusWire {
        return try PremiumStoreBilling.decoder().decode(PremiumStatusWire.self, from: Data(json.utf8))
    }

    private let freeWithOffer = """
    {"policy_version":1,"state":"NONE","reason":"no-purchase","capabilities":[],"valid_until":null,
     "retained_data_access":true,"payments_configured":true,"tiers":[],
     "management_url":"https://play.google.com/store/account/subscriptions",
     "store_offers":[
       {"provider":"play","products":[{"product_id":"abastevo_premium","plan_ids":["monthly"]}],
        "account_binding":"\(String(repeating: "a", count: 64))","management_url":"https://play.google.com/store/account/subscriptions?package=com.anpfuel.app"},
       {"provider":"app_store","products":[{"product_id":"com.anpfuel.app.premium.monthly","plan_ids":[]},
        {"product_id":"com.anpfuel.app.premium.yearly","plan_ids":[]}],
        "account_binding":"6f1c2b8e-6d2a-8c3e-9a41-2b7d5e0c1f34","management_url":"https://apps.apple.com/account/subscriptions"}]}
    """

    func testCheckoutChecksSiblingPlansAndBindingBeforeCharging() throws {
        let offer = try XCTUnwrap(status(freeWithOffer).appStoreOffer)
        let sibling = try XCTUnwrap(offer.products.last?.productId)
        let account = try XCTUnwrap(UUID(uuidString: offer.accountBinding))
        func inspect(_ product: String, _ token: UUID?, _ verified: Bool, _ unfinished: Bool) -> PremiumCheckoutCheck {
            PremiumStoreBilling.checkExisting(offer: offer, product: product, account: token,
                                               verified: verified, unfinished: unfinished)
        }
        XCTAssertEqual(inspect("unrelated", nil, true, true), .unrelated)
        XCTAssertEqual(inspect(sibling, nil, false, true), .unverified)
        XCTAssertEqual(inspect(sibling, UUID(), true, true), .otherOwner)
        XCTAssertEqual(inspect(sibling, nil, true, false), .otherOwner)
        XCTAssertEqual(inspect(sibling, account, true, true), .verify)
        XCTAssertEqual(inspect(sibling, account, true, false), .restore)
        XCTAssertTrue(PremiumStoreBilling.canDisplayDuringRefresh(age: 60))
        XCTAssertFalse(PremiumStoreBilling.canDisplayDuringRefresh(age: 60.001))
        XCTAssertFalse(PremiumStoreBilling.canDisplayDuringRefresh(age: -1))
    }

    func testFreshPaidCapabilitiesRequireEveryGrantAndStrictFutureExpiry() throws {
        let wire = """
        {"policy_version":1,"state":"CANCELED","reason":"verified","capabilities":["professional.report"],
         "valid_until":"2026-12-23T12:00:00Z","retained_data_access":true,"payments_configured":true,
         "tiers":[{"tier":"PRO","source":"app_store","valid_until":null}],"store_offers":[]}
        """
        let active = try status(wire)
        let end = try XCTUnwrap(LedgerTime.parse("2026-12-23T12:00:00Z"))
        XCTAssertTrue(active.permits(["professional.report"], at: end - 1))
        XCTAssertFalse(active.permits(["professional.report"], at: end))
        XCTAssertFalse(active.permits([], at: end - 1))
        XCTAssertFalse(active.permits(["professional.report", "cloud.sync"], at: end - 1))
        let malformed = try status(wire.replacingOccurrences(of: "2026-12-23T12:00:00Z", with: "invalid"))
        XCTAssertFalse(malformed.permits(["professional.report"], at: end - 1))
        let expired = try status(wire.replacingOccurrences(of: "CANCELED", with: "EXPIRED"))
        XCTAssertFalse(expired.permits(["professional.report"], at: end - 1))
        let missing = wire.replacingOccurrences(of: "\"2026-12-23T12:00:00Z\"", with: "null")
        XCTAssertFalse(try status(missing).permits(["professional.report"], at: end))
        XCTAssertTrue(try status(missing.replacingOccurrences(of: "app_store", with: "admin")).permits(["professional.report"], at: end))
    }

    func testDecodesStatusWithStoreOffers() throws {
        let decoded = try status(freeWithOffer)
        XCTAssertEqual(decoded.storeOffers.count, 2)
        XCTAssertEqual(decoded.appStoreOffer?.products.map(\.productId), ["com.anpfuel.app.premium.monthly", "com.anpfuel.app.premium.yearly"])
        XCTAssertFalse(decoded.isPremiumActive)
    }

    func testOlderServerWithoutOffersDecodesAsUnavailable() throws {
        let decoded = try status("""
        {"policy_version":1,"state":"NONE","reason":"payments-disabled","capabilities":[],"valid_until":null,
         "retained_data_access":true,"payments_configured":false,"management_url":"https://play.google.com/store/account/subscriptions"}
        """)
        XCTAssertEqual(decoded.storeOffers, [])
        XCTAssertEqual(PremiumStoreBilling.availability(for: decoded), .unavailable)
    }

    func testAvailabilityCarriesTheServerBindingAsAppAccountToken() throws {
        let decoded = try status(freeWithOffer)
        guard case .available(let ids, let token) = PremiumStoreBilling.availability(for: decoded) else {
            return XCTFail("App Store offer not available")
        }
        XCTAssertEqual(ids.count, 2)
        XCTAssertEqual(token.uuidString.lowercased(), "6f1c2b8e-6d2a-8c3e-9a41-2b7d5e0c1f34")
    }

    func testActivePremiumFromAnySourceHidesPurchase() throws {
        let decoded = try status("""
        {"policy_version":1,"state":"ACTIVE","reason":"verified-web","capabilities":["cloud.sync"],
         "valid_until":"2026-12-23T12:00:00Z","retained_data_access":true,"payments_configured":true,
         "tiers":[{"tier":"PRO","source":"web","valid_until":"2026-12-23T12:00:00Z"}],
         "store_offers":[{"provider":"app_store","products":[{"product_id":"p","plan_ids":[]}],
          "account_binding":"6f1c2b8e-6d2a-8c3e-9a41-2b7d5e0c1f34","management_url":"https://apps.apple.com/account/subscriptions"}]}
        """)
        XCTAssertTrue(decoded.isPremiumActive)
        XCTAssertEqual(decoded.tiers.first?.source, "web")
        XCTAssertEqual(PremiumStoreBilling.availability(for: decoded), .active)
    }

    func testMalformedBindingNeverStartsAPurchase() throws {
        let json = freeWithOffer.replacingOccurrences(of: "6f1c2b8e-6d2a-8c3e-9a41-2b7d5e0c1f34", with: "not-a-uuid")
        XCTAssertEqual(PremiumStoreBilling.availability(for: try status(json)), .unavailable)
    }

    func testFinishOnlyAfterAcceptanceOrDefinitiveRefusal() throws {
        let receipt = try PremiumStoreBilling.decoder().decode(PremiumReceiptWire.self, from: Data("""
        {"operation_id":"55555555-5555-4555-8555-555555555555","replayed":false,
         "status":{"policy_version":1,"state":"ACTIVE","reason":"verified","capabilities":["cloud.sync"],
          "valid_until":"2026-12-23T12:00:00Z","retained_data_access":true,"payments_configured":true,
          "tiers":[{"tier":"PRO","source":"app_store","valid_until":"2026-12-23T12:00:00Z"}],"store_offers":[]}}
        """.utf8))
        XCTAssertEqual(PremiumStoreBilling.finishDecision(for: .success(receipt)), .finish)
        XCTAssertEqual(PremiumStoreBilling.finishDecision(for: .failure(.denied)), .finish)
        XCTAssertEqual(PremiumStoreBilling.finishDecision(for: .failure(.invalid)), .finish)
        for retryable in [PremiumApiError.unavailable, .retry, .quota, .authRequired] {
            XCTAssertEqual(PremiumStoreBilling.finishDecision(for: .failure(retryable)), .keepForRetry)
        }
    }

    func testHttpErrorMapping() {
        XCTAssertEqual(PremiumStoreBilling.error(httpStatus: 400, code: "subscription.invalid"), .invalid)
        XCTAssertEqual(PremiumStoreBilling.error(httpStatus: 401, code: nil), .authRequired)
        XCTAssertEqual(PremiumStoreBilling.error(httpStatus: 403, code: "subscription.proof-denied"), .denied)
        XCTAssertEqual(PremiumStoreBilling.error(httpStatus: 409, code: "subscription.retry-verification"), .retry)
        XCTAssertEqual(PremiumStoreBilling.error(httpStatus: 429, code: "subscription.quota"), .quota)
        XCTAssertEqual(PremiumStoreBilling.error(httpStatus: 503, code: "subscription.unavailable"), .unavailable)
    }

    func testSignedTransportFailuresKeepRetryOrSignInMeaning() {
        XCTAssertEqual(PremiumStoreBilling.error(signedTransport: .refused(status: 403, code: "subscription.proof-denied", retryAfterSeconds: nil)), .denied)
        XCTAssertEqual(PremiumStoreBilling.error(signedTransport: .refused(status: 503, code: nil, retryAfterSeconds: nil)), .unavailable)
        XCTAssertEqual(PremiumStoreBilling.error(signedTransport: .sessionRequired), .authRequired)
        XCTAssertEqual(PremiumStoreBilling.error(signedTransport: .identityUnavailable), .authRequired)
        XCTAssertEqual(PremiumStoreBilling.error(signedTransport: .offline), .unavailable)
    }

    func testPurchaseBodyIsTheSignedAppStoreCommand() throws {
        let body = try PremiumStoreBilling.purchaseBody(
            familyId: "11111111-1111-4111-8111-111111111111",
            accessToken: "synthetic-access",
            operationId: "55555555-5555-4555-8555-55555555555A",
            originalTransactionId: 2_000_000_123_456_789
        )
        let json = try XCTUnwrap(JSONSerialization.jsonObject(with: body) as? [String: String])
        XCTAssertEqual(json["provider"], "app_store")
        XCTAssertEqual(json["purchase_token"], "2000000123456789")
        XCTAssertEqual(json["operation_id"], "55555555-5555-4555-8555-55555555555a")
        XCTAssertEqual(PremiumStoreBilling.purchasePath(.restore), "/v1/premium/purchases/restore")
    }

    func testOnlyFreeExpiredAndRevokedStatusesAllowCheckout() throws {
        for state in ["NONE", "EXPIRED", "REVOKED"] {
            let value = try status(freeWithOffer.replacingOccurrences(of: "NONE", with: state))
            guard case .available = PremiumStoreBilling.availability(for: value) else {
                return XCTFail("Expected eligible state \(state)")
            }
        }
        for state in ["ACTIVE", "CANCELED", "GRACE", "HOLD", "PAUSED", "PENDING", "UNKNOWN", "FUTURE"] {
            let value = try status(freeWithOffer.replacingOccurrences(of: "NONE", with: state))
            if case .available = PremiumStoreBilling.availability(for: value) {
                XCTFail("Unexpected checkout for \(state)")
            }
        }
    }

    func testCatalogMatchesTheConfiguredStoreIdBoundsAndRefusesAnInactiveOwner() throws {
        for size in [1, 150, 151] {
            let product = String(repeating: "x", count: size)
            let decoded = try status(freeWithOffer.replacingOccurrences(of: "com.anpfuel.app.premium.monthly", with: product))
            XCTAssertEqual(decoded.appStoreOffer != nil, size <= 150)
        }
        let inactive = try status(freeWithOffer.replacingOccurrences(of: "no-purchase", with: "account-inactive"))
        XCTAssertEqual(PremiumStoreBilling.availability(for: inactive), .unavailable)
    }

    func testAmbiguousOrInvalidAppleCatalogIsUnavailableWithoutLosingStatus() throws {
        for (original, replacement) in [
            ("\"provider\":\"play\"", "\"provider\":\"app_store\""),
            (".premium.yearly", ".premium.monthly"),
            (".premium.yearly", ".premium yearly"),
            ("https://apps.apple.com/account/subscriptions", "https://example.invalid"),
            ("\"payments_configured\":true", "\"payments_configured\":false"),
            ("\"plan_ids\":[]", "\"plan_ids\":[\"monthly\"]"),
            ("6f1c2b8e-", "6F1C2B8E-"),
        ] {
            let decoded = try status(freeWithOffer.replacingOccurrences(of: original, with: replacement))
            XCTAssertNil(decoded.appStoreOffer)
            XCTAssertEqual(decoded.state, "NONE")
        }
        XCTAssertThrowsError(try status(freeWithOffer.replacingOccurrences(of: "\"policy_version\":1", with: "\"policy_version\":2")))
        XCTAssertThrowsError(try status(freeWithOffer.replacingOccurrences(of: "\"retained_data_access\":true", with: "\"retained_data_access\":false")))
    }

    func testRestorationRequiresCatalogProductAndCurrentOwnerToken() throws {
        let offer = try XCTUnwrap(status(freeWithOffer).appStoreOffer)
        let token = try XCTUnwrap(UUID(uuidString: offer.accountBinding))
        let product = "com.anpfuel.app.premium.monthly"
        XCTAssertTrue(offer.matches(productId: product, accountToken: token))
        XCTAssertFalse(offer.matches(productId: product, accountToken: nil))
        XCTAssertFalse(offer.matches(productId: product, accountToken: UUID()))
        XCTAssertFalse(offer.matches(productId: "other", accountToken: token))
    }

    func testOnlyAnEligibleSingleFreeMonthWithPaidRenewalGetsTheTrialHeadline() {
        func trial(
            eligible: Bool = true, freeTrial: Bool = true, price: Decimal = 0,
            months: Int = 1, count: Int = 1, renewal: Decimal = 12, regularPeriod: Bool = true
        ) -> Bool {
            PremiumStoreBilling.highlightsTrial(
                eligible: eligible, freeTrial: freeTrial, price: price, introductoryMonths: months,
                periodCount: count, renewalPrice: renewal, monthlyOrYearly: regularPeriod
            )
        }
        XCTAssertTrue(trial())
        XCTAssertFalse(trial(eligible: false))
        XCTAssertFalse(trial(freeTrial: false))
        XCTAssertFalse(trial(price: 1))
        XCTAssertFalse(trial(months: 0))
        XCTAssertFalse(trial(months: 2))
        XCTAssertFalse(trial(count: 2))
        XCTAssertFalse(trial(renewal: 0))
        XCTAssertFalse(trial(regularPeriod: false))
    }

    func testRetryIdsAreScopedToOwnerActionAndSubscriptionAndNeverInFlightTwice() throws {
        var attempts = PremiumPurchaseAttempts()
        let key = PremiumPurchaseAttempts.Key(owner: "owner", origin: "one", kind: .verify, originalId: 7)
        let original = try XCTUnwrap(attempts.acquire(key))
        XCTAssertNil(attempts.acquire(key))
        attempts.release(key, decision: .keepForRetry)
        XCTAssertEqual(attempts.acquire(key), original)
        for different in [
            PremiumPurchaseAttempts.Key(owner: "owner", origin: "one", kind: .restore, originalId: 7),
            PremiumPurchaseAttempts.Key(owner: "other", origin: "one", kind: .verify, originalId: 7),
            PremiumPurchaseAttempts.Key(owner: "owner", origin: "two", kind: .verify, originalId: 7),
            PremiumPurchaseAttempts.Key(owner: "owner", origin: "one", kind: .verify, originalId: 8),
        ] {
            XCTAssertNotEqual(try XCTUnwrap(attempts.acquire(different)), original)
        }
        attempts.release(key, decision: .finish)
        XCTAssertNotEqual(try XCTUnwrap(attempts.acquire(key)), original)
    }

    func testMismatchedReceiptOrSigningFailureNeverFinishesTheTransaction() throws {
        let expected = "55555555-5555-4555-8555-555555555555"
        let data = Data("""
        {"operation_id":"\(expected)","replayed":true,"status":\(freeWithOffer)}
        """.utf8)
        let receipt = try PremiumStoreBilling.receipt(data, operationId: expected)
        XCTAssertTrue(receipt.replayed)
        XCTAssertFalse(receipt.status.isPremiumActive)
        XCTAssertThrowsError(try PremiumStoreBilling.receipt(data, operationId: UUID().uuidString))
        for error in [
            SignedTransportError.invalidRequest,
            .refused(status: 403, code: "identity.denied", retryAfterSeconds: nil),
            .refused(status: 400, code: nil, retryAfterSeconds: nil),
        ] {
            let mapped = PremiumStoreBilling.error(signedTransport: error)
            XCTAssertEqual(PremiumStoreBilling.finishDecision(for: .failure(mapped)), .keepForRetry)
        }
    }

    func testOnlyExplicitOpenEndedAdminGrantGetsAnUndatedLocalVehicleLease() throws {
        let active = freeWithOffer
            .replacingOccurrences(of: "NONE", with: "ACTIVE")
            .replacingOccurrences(of: "\"capabilities\":[]", with: "\"capabilities\":[\"vehicles.multiple\"]")
        XCTAssertNil(try status(active).vehicleAccessEnd(observedAtMillis: 100))
        let admin = active.replacingOccurrences(of: "\"tiers\":[]", with: "\"tiers\":[{\"tier\":\"PRO\",\"source\":\"admin\",\"valid_until\":null}]")
        XCTAssertEqual(try status(admin).vehicleAccessEnd(observedAtMillis: 100), 86_400_100)
        let malformed = admin.replacingOccurrences(of: "\"valid_until\":null", with: "\"valid_until\":\"bad\"")
        XCTAssertNil(try status(malformed).vehicleAccessEnd(observedAtMillis: 100))
    }

    func testARecentObservationCannotAuthorizeAnExpiredOrUndatedExtraVehicle() {
        let now: Int64 = 42_000
        for expiry in [now, now - 1, nil] {
            let observation = PremiumCapabilityObservation(
                accountId: "owner", origin: "origin", observedAtMillis: now - 100,
                active: true, capabilities: ["vehicles.multiple"], validUntilMillis: expiry
            )
            XCTAssertEqual(VehicleAdmission.outcomeForNewVehicle(
                registered: 1, accountId: "owner", origin: "origin",
                observation: observation, lease: observation.vehicleLease(), nowMillis: now
            ), .premiumRequired)
        }
    }
}

extension PremiumStoreBillingTests {
    func testReleasingAnApprovalPromptNeedsTheExactRequestAndCompleteReconciliation() throws {
        let ready = try status(freeWithOffer)
        let monthly = "com.anpfuel.app.premium.monthly"
        let yearly = "com.anpfuel.app.premium.yearly"
        let request = try XCTUnwrap(PremiumApprovalRequest(productId: monthly, status: ready))
        let other = try XCTUnwrap(PremiumApprovalRequest(productId: monthly, status: ready))
        XCTAssertNil(PremiumApprovalRequest(productId: "undeclared", status: ready))
        func permits(_ confirmation: UUID?, _ fresh: PremiumStatusWire, _ products: [String], _ clear: Bool) -> Bool {
            request.canReopenPlans(confirmation: confirmation, fresh: fresh, loadedProducts: products, ownershipClear: clear)
        }
        XCTAssertFalse(permits(nil, ready, [monthly, yearly], true))
        XCTAssertFalse(permits(other.id, ready, [monthly, yearly], true))
        XCTAssertFalse(permits(request.id, ready, [monthly, yearly], false))
        XCTAssertFalse(permits(request.id, ready, [monthly], true))
        XCTAssertFalse(permits(request.id, ready, [monthly, yearly, "extra"], true))
        XCTAssertFalse(permits(request.id, ready, [monthly, monthly, yearly], true))
        XCTAssertTrue(permits(request.id, ready, [yearly, monthly], true))
        let reordered = freeWithOffer.replacingOccurrences(of: monthly, with: "temporary")
            .replacingOccurrences(of: yearly, with: monthly)
            .replacingOccurrences(of: "temporary", with: yearly)
        XCTAssertTrue(try permits(request.id, status(reordered), [monthly, yearly], true))
        for changed in [
            freeWithOffer.replacingOccurrences(of: "6f1c2b8e-", with: "7f1c2b8e-"),
            freeWithOffer.replacingOccurrences(of: yearly, with: "another"),
            freeWithOffer.replacingOccurrences(of: "no-purchase", with: "account-inactive"),
            freeWithOffer.replacingOccurrences(of: "\"payments_configured\":true", with: "\"payments_configured\":false")
        ] {
            XCTAssertFalse(try permits(request.id, status(changed), [monthly, yearly], true))
        }
        for state in ["PENDING", "ACTIVE", "CANCELED", "GRACE", "HOLD", "PAUSED", "UNKNOWN", "FUTURE"] {
            let current = try status(freeWithOffer.replacingOccurrences(of: "NONE", with: state))
            XCTAssertFalse(permits(request.id, current, [monthly, yearly], true))
            XCTAssertNil(PremiumApprovalRequest(productId: monthly, status: current))
        }
    }

    func testPendingReceiptWithoutOffersGrantsNothingAndCannotFinishOrUseTheDisplayCache() throws {
        let id = "55555555-5555-4555-8555-555555555555"
        let receipt = try PremiumStoreBilling.receipt(Data("""
        {"operation_id":"\(id)","replayed":false,
         "status":{"policy_version":1,"state":"PENDING","reason":"state-ineligible","capabilities":[],
          "retained_data_access":true,"payments_configured":true,"tiers":[]}}
        """.utf8), operationId: id)
        XCTAssertFalse(receipt.status.isPremiumActive)
        XCTAssertNil(receipt.status.vehicleAccessEnd(observedAtMillis: 0))
        XCTAssertEqual(PremiumStoreBilling.availability(for: receipt.status), .pending)
        XCTAssertEqual(PremiumStoreBilling.finishDecision(for: .success(receipt)), .keepForRetry)
        XCTAssertFalse(PremiumStoreBilling.canDisplayDuringRefresh(age: 1, state: "PENDING"))
        XCTAssertFalse(PremiumStoreBilling.canDisplayDuringRefresh(age: 1, state: "NONE", awaitingApproval: true))
        XCTAssertTrue(PremiumStoreBilling.canDisplayDuringRefresh(age: 1, state: "ACTIVE"))
    }
}

extension PremiumStoreBillingTests {
    func testEarnedTimeGrantsAccessWithoutSubstitutingForAStorePurchase() throws {
        let expiry = "2026-12-23T12:00:00Z"
        let tier = #"{"tier":"PRO","source":"ads","valid_until":"\#(expiry)"}"#
        let json = freeWithOffer.replacingOccurrences(of: #""state":"NONE""#, with: #""state":"ACTIVE""#)
            .replacingOccurrences(of: #""capabilities":[],"valid_until":null"#,
                                  with: #""capabilities":["vehicles.multiple"],"valid_until":"\#(expiry)""#)
            .replacingOccurrences(of: #""tiers":[]"#, with: #""tiers":[\#(tier)]"#)
        let access = try status(json)
        let until = try XCTUnwrap(LedgerTime.parse(expiry))
        XCTAssertTrue(access.isPremiumActive)
        XCTAssertTrue(access.permits(["vehicles.multiple"], at: until - 1))
        XCTAssertFalse(access.permits(["vehicles.multiple"], at: until))
        let pending = try XCTUnwrap(PremiumApprovalRequest(productId: "com.anpfuel.app.premium.monthly",
                                                          status: status(freeWithOffer)))
        XCTAssertTrue(pending.matches(access))
        XCTAssertEqual(PremiumStoreBilling.availability(for: access), try PremiumStoreBilling.availability(for: status(freeWithOffer)))
        for source in ["play", "web", "app_store", "admin", "unknown", "future", "ADS", "COINS"] {
            let mixed = try status(json.replacingOccurrences(of: tier, with: tier + "," + tier.replacingOccurrences(of: "ads", with: source)))
            XCTAssertEqual(PremiumStoreBilling.availability(for: mixed), .active)
            XCTAssertFalse(pending.matches(mixed))
        }
        // B-BR-COIN-16: coin time is not a purchase and does not close one.
        let coins = tier.replacingOccurrences(of: "ads", with: "coins")
        for tiers in [coins, tier + "," + coins] {
            let earned = try status(json.replacingOccurrences(of: tier, with: tiers))
            XCTAssertTrue(earned.isPremiumActive)
            XCTAssertFalse(earned.hasPaidSource)
            XCTAssertTrue(earned.allowsAdOffer)
            XCTAssertTrue(pending.matches(earned))
            XCTAssertEqual(PremiumStoreBilling.availability(for: earned), try PremiumStoreBilling.availability(for: status(freeWithOffer)))
        }
        XCTAssertEqual(try PremiumStoreBilling.availability(for: status(json.replacingOccurrences(of: tier, with: ""))), .active)
        XCTAssertEqual(try PremiumStoreBilling.availability(for: status(json.replacingOccurrences(of: "app_store", with: "other"))), .unavailable)
        XCTAssertEqual(try PremiumStoreBilling.availability(for: status(json.replacingOccurrences(of: "ACTIVE", with: "PENDING"))), .pending)
    }
}
