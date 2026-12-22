import Foundation
import XCTest
@testable import AnpFuelCore

final class EnterpriseTrackingPolicyTests: XCTestCase {
    private let membership = "00000000-0000-4000-8000-000000000112"
    private let enrollment = "00000000-0000-4000-8000-000000000113"
    private let off = #"{"revision":0,"policy":"OFF","notice_version":null,"notice_in_force_at":null,"data_mode":"SYNTHETIC"}"#
    private let optional = #"{"revision":7,"policy":"OPTIONAL","notice_version":"alerta.1","notice_in_force_at":"2026-12-10T15:00:00.123456Z","data_mode":"SYNTHETIC"}"#

    private func parse(_ response: String) throws -> EnterpriseTrackingPolicy {
        try EnterpriseTrackingPolicy.parse(Data(response.utf8), readAtMillis: 1_800_000_000_000,
                                           membershipId: membership, enrollmentId: enrollment)
    }

    func testOffOptionalExpectedAndNoticeAreDisplayFacts() throws {
        let initial = try parse(off)
        XCTAssertEqual(initial.mode, .off)
        XCTAssertEqual(initial.revision, 0)
        XCTAssertNil(initial.noticeVersion)
        XCTAssertNil(initial.inForceAt)
        XCTAssertEqual(try parse(off.replacingOccurrences(of: ":0,", with: ":9,")).mode, .off)
        let rule = try parse(optional)
        XCTAssertEqual(rule.mode, .optional)
        XCTAssertEqual(rule.revision, 7)
        XCTAssertEqual(rule.noticeVersion, "alerta.1")
        XCTAssertEqual(rule.inForceAt, "2026-12-10T15:00:00.123456Z")
        XCTAssertEqual(rule.readAtMillis, 1_800_000_000_000)
        XCTAssertEqual(try parse(optional.replacingOccurrences(of: "OPTIONAL", with: "EXPECTED")).mode, .expected)
    }

    func testRejectsForeignAdditionalPrivateOrMalformedValues() throws {
        let variants = [
            ("OPTIONAL", "OFF"), ("OPTIONAL", "MANDATORY"), ("OPTIONAL", "optional"), ("SYNTHETIC", "REAL"),
            ("alerta.1", "-notice"), ("alerta.1", "A"), ("alerta.1", "a/1"), ("alerta.1", String(repeating: "a", count: 65)),
            ("\"alerta.1\"", "null"), ("123456Z", "1234560Z"), ("2026-12-10", "2026-02-30"),
            (":7,", ":0,"), (":7,", ":true,"), (":7,", ":7.0,"), (":7,", ":-1,"), (":7,", ":4611686018427387904,"),
            ("{", "{\"revision\":9,"), ("{", "{\"position\":null,"), ("\"data_mode\":", "\"unexpected\":")
        ]
        for (old, replacement) in variants {
            let altered = optional.replacingOccurrences(of: old, with: replacement)
            XCTAssertNotEqual(altered, optional)
            XCTAssertThrowsError(try parse(altered))
        }
        XCTAssertThrowsError(try parse(off.replacingOccurrences(of: "OFF", with: "OPTIONAL")))
        XCTAssertThrowsError(try parse(String(off.dropLast())))
        XCTAssertThrowsError(try EnterpriseTrackingPolicy.parse(Data(off.utf8), readAtMillis: 0,
                                                               membershipId: membership, enrollmentId: enrollment))
        XCTAssertThrowsError(try EnterpriseTrackingPolicy.parse(Data(off.utf8), readAtMillis: 1,
                                                               membershipId: EnterpriseValues.nilId, enrollmentId: enrollment))
    }

    func testCachedHintIsRecheckedAgainstMembershipEnrollmentAndNotice() throws {
        let rule = try parse(optional)
        let data = try JSONEncoder().encode(rule)
        let cache = try JSONDecoder().decode(EnterpriseTrackingPolicy.self, from: data)
        XCTAssertTrue(cache.matches(membershipId: membership, enrollmentId: enrollment))
        XCTAssertFalse(cache.matches(membershipId: enrollment, enrollmentId: enrollment))
        XCTAssertFalse(cache.matches(membershipId: membership, enrollmentId: membership))
        var damaged = try XCTUnwrap(JSONSerialization.jsonObject(with: data) as? [String: Any])
        damaged["noticeVersion"] = NSNull()
        let invalid = try JSONDecoder().decode(EnterpriseTrackingPolicy.self, from: JSONSerialization.data(withJSONObject: damaged))
        XCTAssertFalse(invalid.matches(membershipId: membership, enrollmentId: enrollment))
        XCTAssertFalse(String(describing: rule).contains(membership))
    }
}
