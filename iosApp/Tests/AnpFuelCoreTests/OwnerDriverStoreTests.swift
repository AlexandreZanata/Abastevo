import Foundation
import XCTest
@testable import AnpFuelCore

final class OwnerDriverStoreTests: XCTestCase {
    private let now: Int64 = 1_800_000_000_000
    private var directory: URL!

    override func setUp() {
        directory = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
    }

    override func tearDown() {
        try? FileManager.default.removeItem(at: directory)
    }

    private func scope(_ account: String, origin: String = "https://example.com") throws -> AccountDataExportScope {
        try XCTUnwrap(AccountDataExportScope(
            origin: origin, ownerScope: "account:\(account):key", sessionFamilyId: "11111111-1111-4111-8111-111111111111"
        ))
    }

    private func driver(photo: Bool, name: String? = "Example") throws -> CommunityDriver {
        let shown = name.map { "\"\($0)\"" } ?? "null"
        let body = #"{"public_alias":"abcd-1234-ef56","contributions":3,"has_photo":\#(photo),"public_name":\#(shown)}"#
        return try JSONDecoder().decode(CommunityDriver.self, from: Data(body.utf8))
    }

    func testTheHeaderOpensFromTheDeviceAndAsksAgainAfterHalfAnHour() throws {
        let store = OwnerDriverStore(directory: directory)
        let owner = try scope("one")
        XCTAssertNil(store.load(owner))
        XCTAssertEqual(OwnerDriverSnapshot.missing(nil, now: now), .profile)

        let saved = OwnerDriverSnapshot(driver: try driver(photo: true), photo: Data([1, 2]), readAt: now)
        store.save(saved, for: owner)
        XCTAssertEqual(OwnerDriverStore(directory: directory).load(owner), saved)
        XCTAssertNil(OwnerDriverSnapshot.missing(saved, now: now + 30 * 60_000))
        XCTAssertEqual(OwnerDriverSnapshot.missing(saved, now: now + 30 * 60_000 + 1), .profile)
        XCTAssertEqual(OwnerDriverSnapshot.missing(saved, now: now - 1), .profile)
    }

    func testAChangedNameAsksAgainAndKeepsThePhoto() throws {
        let saved = OwnerDriverSnapshot(driver: try driver(photo: true), photo: Data([1, 2]), readAt: now)
        XCTAssertEqual(OwnerDriverSnapshot.missing(saved.expired, now: now), .profile)
        XCTAssertEqual(saved.expired.photo, saved.photo)
        XCTAssertEqual(saved.expired.driver, saved.driver)
    }

    func testOnlyAMissingPhotoIsReadWhileTheProfileIsFresh() throws {
        let without = OwnerDriverSnapshot(driver: try driver(photo: true), photo: nil, readAt: now)
        XCTAssertEqual(OwnerDriverSnapshot.missing(without, now: now), .photo)
        let none = OwnerDriverSnapshot(driver: try driver(photo: false), photo: nil, readAt: now)
        XCTAssertNil(OwnerDriverSnapshot.missing(none, now: now))
    }

    func testAProfileWithoutPhotoNeverKeepsOldBytes() throws {
        XCTAssertNil(OwnerDriverSnapshot(driver: try driver(photo: false), photo: Data([1]), readAt: now).photo)
    }

    func testAnotherAccountOrServerNeverSeesThePhoto() throws {
        let store = OwnerDriverStore(directory: directory)
        store.save(OwnerDriverSnapshot(driver: try driver(photo: true, name: nil), photo: Data([1]), readAt: now), for: try scope("one"))
        XCTAssertNil(store.load(try scope("two")))
        XCTAssertNil(store.load(try scope("one", origin: "https://other.example.com")))
        store.save(OwnerDriverSnapshot(driver: try driver(photo: true), photo: Data([2]), readAt: now), for: try scope("two"))
        XCTAssertNil(store.load(try scope("one")), "one person at a time stays on the device")
        store.purge()
        XCTAssertNil(store.load(try scope("two")))
    }
}
