import XCTest
@testable import AnpFuelCore

/// A Google account confirms its public name before anything shows it (Android's CONFIRM_NAME step).
final class PendingPublicNameTests: XCTestCase {
    private func token(_ payload: String) -> String {
        ["{\"alg\":\"none\"}", payload, "sig"].map { PortableBase64Url.encode(Data($0.utf8)) }.joined(separator: ".")
    }

    private func profile(
        _ id: String = "a", complete: Bool, providers: Set<String> = [PortableAuth.providerGoogle]
    ) -> PortableAuth.Profile {
        PortableAuth.Profile(
            accountId: id, publicName: "Conta", name: nil, profileComplete: complete, recoveryEmailHint: nil,
            hasAccountKey: false, providers: providers
        )
    }

    func testTheNameComesFromTheGoogleTokenOnlyWhenNothingWasTyped() {
        let google = token("{\"name\":\"José Exemplo\",\"sub\":\"1\"}")
        XCTAssertEqual(PendingPublicName(accountId: "a", typed: "", idToken: google).suggestion, "José Exemplo")
        XCTAssertEqual(PendingPublicName(accountId: "a", typed: "  \n", idToken: google).suggestion, "José Exemplo")
        XCTAssertEqual(PendingPublicName(accountId: "a", typed: "Ana", idToken: google).suggestion, "Ana")
    }

    func testAnUnreadableTokenLeavesTheFieldEmpty() {
        for bad in ["", "a", "a.b", "a.%%%.c", token("[]"), token("{\"name\":7}"), token("{\"email\":\"x\"}")] {
            XCTAssertEqual(PendingPublicName(accountId: "a", typed: "", idToken: bad).suggestion, "", bad)
        }
    }

    func testALongNameIsCut() {
        let google = token("{\"name\":\"\(String(repeating: "á", count: 400))\"}")
        XCTAssertEqual(PendingPublicName(accountId: "a", typed: "", idToken: google).suggestion.count, 256)
    }

    func testTheStepShowsRightAfterTheLoginAndUntilTheProfileIsComplete() {
        let pending = PendingPublicName(accountId: "a", typed: "Ana", idToken: "")
        XCTAssertTrue(PendingPublicName.isNeeded(accountId: "a", profile: nil, pending: pending))
        XCTAssertTrue(PendingPublicName.isNeeded(accountId: "a", profile: profile(complete: false), pending: nil), "On a later opening")
        XCTAssertTrue(PendingPublicName.isNeeded(accountId: "a", profile: profile(complete: false), pending: pending))
        XCTAssertFalse(PendingPublicName.isNeeded(accountId: "a", profile: profile(complete: true), pending: pending))
        XCTAssertFalse(PendingPublicName.isNeeded(accountId: "a", profile: nil, pending: nil))
    }

    func testOnlyTheSignedInGoogleAccountIsAsked() {
        let pending = PendingPublicName(accountId: "a", typed: "Ana", idToken: "")
        XCTAssertFalse(PendingPublicName.isNeeded(accountId: nil, profile: nil, pending: pending))
        XCTAssertFalse(PendingPublicName.isNeeded(accountId: "b", profile: nil, pending: pending))
        XCTAssertFalse(PendingPublicName.isNeeded(accountId: "b", profile: profile("a", complete: false), pending: nil))
        XCTAssertFalse(
            PendingPublicName.isNeeded(accountId: "a", profile: profile(complete: false, providers: []), pending: nil),
            "An account key is asked for its name by the protection card"
        )
    }

    /// The name on the profile card: never the user name of a key or a made-up account number.
    func testTheCardShowsThePublicNameThenTheNameOfTheAccount() {
        XCTAssertEqual(ShownAccountName.first(profile: "Ana", stored: "Bia", account: "Carla"), "Ana")
        XCTAssertEqual(ShownAccountName.first(profile: nil, stored: "Bia", account: "Carla"), "Bia")
        XCTAssertEqual(ShownAccountName.first(profile: "", stored: nil, account: "Carla"), "Carla")
        XCTAssertNil(ShownAccountName.first(profile: " ", stored: "", account: nil))
    }
}
