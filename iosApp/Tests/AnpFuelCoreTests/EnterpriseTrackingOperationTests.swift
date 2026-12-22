import Foundation
import XCTest
@testable import AnpFuelCore

final class EnterpriseTrackingOperationTests: XCTestCase {
    typealias Fields = [String: String]
    typealias Operation = EnterpriseTrackingOperation
    enum Fixture: Error { case invalid }

    struct Vector {
        let id: String
        let command: String
        let args: Fields
        let expected: String
        let bytes: Data
    }

    func vectors(_ name: String, digest: String, counts: [String: Int]) throws -> [Vector] {
        #if SWIFT_PACKAGE
        let root = (0..<4).reduce(URL(fileURLWithPath: #filePath)) { url, _ in url.deletingLastPathComponent() }
        let url = root.appendingPathComponent("contracts/testdata/enterprise/tracking/" + name + ".psv")
        #else
        let url = try XCTUnwrap(Bundle(for: Self.self).url(forResource: name, withExtension: "psv"))
        #endif
        let data = try Data(contentsOf: url)
        XCTAssertEqual(EnterpriseCanonicalJson.sha256Hex(data), digest)
        var lines = try XCTUnwrap(String(data: data, encoding: .utf8)).components(separatedBy: "\n")
        XCTAssertEqual(lines.removeFirst(), "id|operation|args|expected|bytes_hex")
        if lines.last == "" { lines.removeLast() }
        var all = Set<String>()
        var actual: [String: Int] = [:]
        let rows = try lines.map { line -> Vector in
            let columns = line.components(separatedBy: "|")
            guard columns.count == 5, !columns[0].isEmpty, all.insert(columns[0]).inserted else { throw Fixture.invalid }
            var args = Fields()
            for field in columns[2].components(separatedBy: ";") {
                guard let i = field.firstIndex(of: "="), i != field.startIndex,
                      args.updateValue(String(field[field.index(after: i)...]), forKey: String(field[..<i])) == nil
                else { throw Fixture.invalid }
            }
            let hex = Array(columns[4].utf8)
            guard hex.count.isMultiple(of: 2) else { throw Fixture.invalid }
            let bytes = try stride(from: 0, to: hex.count, by: 2).map {
                try XCTUnwrap(UInt8(String(decoding: hex[$0...($0 + 1)], as: UTF8.self), radix: 16))
            }
            actual[columns[3], default: 0] += 1
            return Vector(id: columns[0], command: columns[1], args: args, expected: columns[3], bytes: Data(bytes))
        }
        XCTAssertEqual(actual, counts)
        return rows
    }

    func envelope(_ args: Fields) throws -> EnterpriseEnvelope {
        let prefix = "7b0e2a54-0000-4000-8000-0000000095"
        let partition = try XCTUnwrap(EnterprisePartition(accountId: prefix + "01", origin: "https://api.example.invalid",
                                                           organizationId: prefix + "02"))
        let declared = try EnterpriseTimeDeclaration(occurredAt: args["at"] ?? "2026-11-15T12:00:00.123Z",
                                                     entryZone: args["zone"] ?? "America/Cuiaba",
                                                     deviceOffsetSeconds: XCTUnwrap(Int64(args["offset"] ?? "-14400")))
        return try EnterpriseEnvelope(partition: partition, membershipId: prefix + "03", enrollmentId: prefix + "04",
                                      operationId: XCTUnwrap(args["op"]), declared: declared)
    }

    func sessionRows() throws -> [Vector] {
        try vectors("session-operations-v1", digest: "e0ab1391496c811440e107e2f89fc5035798b566d8b52dc67c78b985c1181416",
                    counts: ["OK": 25, "MALFORMED": 14, "PROTOCOL": 2])
    }

    func build(_ row: Vector, envelope: EnterpriseEnvelope) throws -> EnterpriseSealedOperation {
        var payload: [String: EnterpriseJson] = ["trip_id": .text(try XCTUnwrap(row.args["trip"]))]
        if let cause = row.args["cause"] {
            payload["cause"] = .text(cause)
        } else {
            payload["origin"] = .text(try XCTUnwrap(row.args["origin"]))
            payload["permission"] = .text(try XCTUnwrap(row.args["permission"]))
            payload["notification_visible"] = .bool(try XCTUnwrap(row.args["visible"].flatMap(Bool.init)))
        }
        return try Operation.seal(envelope: envelope, type: "gps.session." + row.command.lowercased(),
                                  sessionId: XCTUnwrap(row.args["session"]), dependsOn: ["dep", "dep2"].compactMap { row.args[$0] },
                                  payload: payload)
    }

    func testSharedOperationsRoundTripWithExactBytesAndStrictRefusals() throws {
        for row in try sessionRows() {
            let envelope = try envelope(row.args)
            guard row.expected == "OK" else {
                XCTAssertThrowsError(try build(row, envelope: envelope), row.id)
                XCTAssertThrowsError(try Operation.read(row.bytes, envelope: envelope), row.id)
                if row.expected == "MALFORMED" {
                    // Even an otherwise valid envelope with a fresh digest must refuse invalid payload fields.
                    var fields = try XCTUnwrap(EnterpriseCanonicalJson.parse(row.bytes).objectValue)
                    fields["payload_digest"] = .text("sha256:" + EnterpriseCanonicalJson.sha256Hex(row.bytes))
                    let sealed = try EnterpriseCanonicalJson.encode(.object(fields))
                    XCTAssertThrowsError(try Operation.read(sealed, envelope: envelope), row.id)
                }
                continue
            }
            let sealed = try build(row, envelope: envelope)
            XCTAssertEqual(sealed.canonical, row.bytes, row.id)
            let decoded = try Operation.read(row.bytes, envelope: envelope)
            XCTAssertEqual(decoded.sessionId, row.args["session"], row.id)
            XCTAssertEqual(decoded.tripId, row.args["trip"], row.id)
            XCTAssertEqual(decoded.dependsOn, ["dep", "dep2"].compactMap { row.args[$0] }.sorted(), row.id)
            XCTAssertEqual(decoded.type, sealed.type, row.id)
            XCTAssertEqual(decoded.operationId, envelope.operationId, row.id)
            XCTAssertEqual(decoded.declared, envelope.declared, row.id)
            XCTAssertFalse(String(describing: decoded).contains(decoded.tripId))
            switch decoded.command {
            case .action(let resume, let origin, let permission, let visible):
                XCTAssertEqual(resume, row.command == "RESUME", row.id)
                XCTAssertEqual(origin.rawValue, row.args["origin"], row.id)
                XCTAssertEqual(permission.rawValue, row.args["permission"], row.id)
                XCTAssertEqual(String(visible), row.args["visible"], row.id)
            case .event(let event, let cause):
                XCTAssertEqual(event.rawValue, row.command, row.id)
                XCTAssertEqual(cause.rawValue, row.args["cause"], row.id)
            }
        }
    }

    func testBoundEnvelopeAndUntrustedInput() throws {
        let row = try XCTUnwrap(sessionRows().first)
        let expected = try envelope(row.args)
        let other = EnterpriseEnvelope(partition: expected.partition, membershipId: expected.membershipId,
                                       enrollmentId: expected.membershipId, operationId: expected.operationId, declared: expected.declared)
        XCTAssertThrowsError(try Operation.read(row.bytes, envelope: other))
        XCTAssertThrowsError(try Operation.read(row.bytes + Data([32]), envelope: expected))
        var fields = try XCTUnwrap(EnterpriseCanonicalJson.parse(row.bytes).objectValue)
        fields["payload_digest"] = .text("sha256:" + String(repeating: "1", count: 64))
        XCTAssertThrowsError(try Operation.read(EnterpriseCanonicalJson.encode(.object(fields)), envelope: expected))
        let session = try XCTUnwrap(row.args["session"])
        let payload = try XCTUnwrap(fields["payload"]?.objectValue)
        let type = "gps.session.start"
        for edit in [["extra": EnterpriseJson.null], ["notification_visible": .int(1)], ["permission": .null]] {
            let changed = payload.merging(edit) { _, value in value }
            XCTAssertThrowsError(try Operation.seal(envelope: expected, type: type, sessionId: session,
                                                     dependsOn: [], payload: changed))
            let forged = try EnterpriseOperationBuilder.seal(envelope: expected, type: type, entityType: "tracking_session",
                                                             entityId: session, expectedRevision: nil, dependsOn: [],
                                                             softReferences: [], payload: changed)
            XCTAssertThrowsError(try Operation.read(forged.canonical, envelope: expected))
        }
        XCTAssertThrowsError(try Operation.seal(envelope: expected, type: type, sessionId: session,
                                                dependsOn: [expected.membershipId, expected.enrollmentId, session], payload: payload))
    }
}
