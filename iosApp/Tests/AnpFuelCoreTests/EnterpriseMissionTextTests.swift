import Foundation
import XCTest
@testable import AnpFuelCore

final class EnterpriseMissionTextTests: XCTestCase {
    /// B-BR-017: a plan text refuses the CPF shapes that the server refuses and keeps every other number.
    func testPlanTextFollowsTheSharedShapeExamples() throws {
        #if SWIFT_PACKAGE
        let repo = (0..<4).reduce(URL(fileURLWithPath: #filePath)) { url, _ in url.deletingLastPathComponent() }
        let url = repo.appendingPathComponent("contracts/testdata/privacy/cpf-shape-v1.psv")
        #else
        let url = try XCTUnwrap(Bundle(for: Self.self).url(forResource: "cpf-shape-v1", withExtension: "psv"))
        #endif
        let rows = try String(contentsOf: url, encoding: .utf8).split(separator: "\n").dropFirst()
        XCTAssertGreaterThanOrEqual(rows.count, 25)
        for row in rows {
            let cells = row.split(separator: "|", omittingEmptySubsequences: false).map(String.init)
            XCTAssertEqual(EnterpriseMissionWire.validPlanText(cells[0]), cells[0] == cells[1], cells[2])
        }
    }
}
