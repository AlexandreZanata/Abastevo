#if DEBUG && targetEnvironment(simulator)
import Foundation

/// Invented answers to the signed-in requests of the interface tests. Without one the request fails on the simulator.
extension InterfaceTestData {
    static func accountReply(path: String) -> AuthHttpReply? {
        guard showsCompany, path == "/v1/accounts/profile" else { return nil }
        let body: [String: Any] = [
            "account_id": "00000000-0000-4000-8000-000000000401", "public_name": "Motorista Exemplo", "name": "Motorista Exemplo",
            "profile_complete": true, "has_account_key": true, "recovery_email_hint": NSNull(), "providers": [String](),
        ]
        guard let data = try? JSONSerialization.data(withJSONObject: body) else { return nil }
        return AuthHttpReply(status: 200, body: data)
    }

    static func premiumReply(path: String, now: Date = Date()) throws -> Data {
        guard showsCompany, path == PremiumStoreBilling.statusPath else { throw PremiumApiError.unavailable }
        let end = now.addingTimeInterval(20 * 86_400).ISO8601Format()
        return try JSONSerialization.data(withJSONObject: [
            "policy_version": 1, "state": "ACTIVE", "reason": "", "capabilities": ["vehicles.multiple"], "valid_until": end,
            "retained_data_access": true, "payments_configured": true,
            "tiers": [["tier": "premium", "source": "app_store", "valid_until": end]],
        ])
    }

    static func ownDriver() throws -> CommunityDriver {
        guard showsCompany else { throw HttpClientError.unavailable }
        let body = #"{"public_alias":"abcd-2345-efgh","public_name":"Motorista Exemplo","contributions":128,"has_photo":false}"#
        return try JSONDecoder().decode(CommunityDriver.self, from: Data(body.utf8))
    }
}
#endif
