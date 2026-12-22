import Foundation
import XCTest
@testable import AnpFuelCore

extension EnterpriseTrackingOperationTests {
    typealias Batch = EnterpriseTrackingBatch

    private func batchRows() throws -> [Vector] {
        try vectors("track-batch-v1", digest: "9cbdd508ff2843dda9df0b3eb64a8f0aa4c30f82b4e30d281922a0aa38ccf4f6",
                    counts: ["OK": 11, "MALFORMED": 12, "PROTOCOL": 1])
    }

    private func batch(_ args: Fields) throws -> Batch {
        let fixes = try XCTUnwrap(args["fixes"]).components(separatedBy: ",").map { value -> Batch.Fix in
            let parts = value.components(separatedBy: ":")
            guard parts.count == 7 else { throw Fixture.invalid }
            func number(_ index: Int) throws -> Int64 { try XCTUnwrap(Int64(parts[index])) }
            return try Batch.Fix(offsetMillis: number(0), latE7: number(1), lonE7: number(2), accuracy: number(3),
                                 speed: parts[4] == "n" ? nil : number(4), bearing: parts[5] == "n" ? nil : number(5),
                                 flags: number(6))
        }
        let counters = try (args["dropped"] ?? "0:0:0:0").components(separatedBy: ":").map { try XCTUnwrap(Int64($0)) }
        guard counters.count == 4 else { throw Fixture.invalid }
        return try Batch(sessionId: XCTUnwrap(args["session"]), tripId: XCTUnwrap(args["trip"]),
                         sequence: XCTUnwrap(args["seq"].flatMap(Int64.init)), bootId: args["boot"],
                         baseElapsedMillis: args["elapsed"].flatMap(Int64.init), fixes: fixes,
                         dropped: Batch.Dropped(accuracy: counters[0], stale: counters[1], jump: counters[2], mock: counters[3]),
                         dependsOn: ["dep", "dep2"].compactMap { args[$0] })
    }

    func testSharedBatchBytesAndRefusals() throws {
        for row in try batchRows() {
            XCTAssertEqual(row.command, "BATCH")
            let envelope = try envelope(row.args)
            if row.expected != "OK" {
                XCTAssertThrowsError(try batch(row.args).seal(envelope: envelope), row.id)
                XCTAssertThrowsError(try Batch.read(row.bytes, envelope: envelope), row.id)
                if row.expected == "MALFORMED" {
                    var fields = try XCTUnwrap(EnterpriseCanonicalJson.parse(row.bytes).objectValue)
                    fields["payload_digest"] = .text("sha256:" + EnterpriseCanonicalJson.sha256Hex(row.bytes))
                    let sealed = try EnterpriseCanonicalJson.encode(.object(fields))
                    XCTAssertThrowsError(try Batch.read(sealed, envelope: envelope), row.id)
                }
                continue
            }
            let expected = try batch(row.args)
            let sealed = try expected.seal(envelope: envelope)
            XCTAssertEqual(sealed.canonical, row.bytes, row.id)
            let decoded = try Batch.read(row.bytes, envelope: envelope)
            XCTAssertEqual(decoded, expected, row.id)
            XCTAssertFalse(String(describing: decoded).contains(decoded.tripId))
            let fix = try XCTUnwrap(decoded.fixes.first)
            XCTAssertFalse(String(describing: fix).contains(String(fix.latE7)))
        }
    }

    func testForgedBatchValuesAndOverflowCannotBeReadOrResealed() throws {
        let row = try XCTUnwrap(batchRows().first)
        let expected = try batch(row.args)
        let envelope = try envelope(row.args)
        let fields = try XCTUnwrap(EnterpriseCanonicalJson.parse(row.bytes).objectValue)
        let payload = try XCTUnwrap(fields["payload"]?.objectValue)
        let badRow: EnterpriseJson = .array([.int(0), .int(Int64.max), .int(Int64.min), .int(1), .null, .null, .int(0)])
        let edits: [String: EnterpriseJson] = ["source": .text("OTHER"), "fixes": .array([badRow]),
                                              "seq": .int(2_147_483_648), "extra": .null,
                                              "base_elapsed_millis": .int(9_007_199_254_740_993), "boot_id": .int(1)]
        for (field, value) in edits {
            var forged = payload
            forged[field] = value
            let sealed = try EnterpriseOperationBuilder.seal(envelope: envelope, type: "gps.track.batch",
                                                             entityType: "tracking_session", entityId: expected.sessionId,
                                                             expectedRevision: nil, dependsOn: [], softReferences: [], payload: forged)
            XCTAssertThrowsError(try Batch.read(sealed.canonical, envelope: envelope), field)
        }
        let invalid = Batch.Fix(offsetMillis: 0, latE7: Int64.max, lonE7: Int64.min, accuracy: 1, speed: nil, bearing: nil, flags: 0)
        for fixes in [[], [invalid], expected.fixes + [invalid]] {
            let bad = Batch(sessionId: expected.sessionId, tripId: expected.tripId, sequence: 1, bootId: nil,
                            baseElapsedMillis: nil, fixes: fixes, dropped: expected.dropped, dependsOn: [])
            XCTAssertThrowsError(try bad.seal(envelope: envelope))
        }
    }
}
