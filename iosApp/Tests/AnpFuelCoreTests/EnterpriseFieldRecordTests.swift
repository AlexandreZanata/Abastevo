import XCTest
@testable import AnpFuelCore

/// Trip logbook, problem reports, standalone readings and the author's fueling changes: exact wire bytes,
/// local admission and the records a driver keeps on this device.
final class EnterpriseFieldRecordTests: XCTestCase {
    private let origin = "https://api.example.invalid"
    private let account = "7b0e2a54-0000-4000-8000-000000009501"
    private let organization = "7b0e2a54-0000-4000-8000-000000009502"
    private let membership = "7b0e2a54-0000-4000-8000-000000009503"
    private let enrollmentId = "7b0e2a54-0000-4000-8000-000000009504"
    private let employee = "7b0e2a54-0000-4000-8000-000000009505"
    private let asset = "7b0e2a54-0000-4000-8000-000000009721"
    private let noon: Int64 = 1_763_208_000_000 // 2025-11-15T12:00:00Z

    private var enrollment: EnterpriseEnrollment { .init(membershipId: membership, enrollmentId: enrollmentId, revision: 1) }

    private func home(_ owner: String? = nil) throws -> EnterprisePartition {
        try XCTUnwrap(EnterprisePartition(accountId: owner ?? account, origin: origin, organizationId: organization))
    }

    private func fixture(_ name: String, folder: String, digest: String) throws -> [[String]] {
        #if SWIFT_PACKAGE
        var url = URL(fileURLWithPath: #filePath)
        for _ in 0..<4 { url.deleteLastPathComponent() }
        url = url.appendingPathComponent("contracts/testdata/enterprise/\(folder)/\(name).psv")
        #else
        let url = try XCTUnwrap(Bundle(for: Self.self).url(forResource: name, withExtension: "psv"))
        #endif
        let content = try Data(contentsOf: url)
        XCTAssertEqual(EnterpriseCanonicalJson.sha256Hex(content), digest)
        return try XCTUnwrap(String(data: content, encoding: .utf8)).split(whereSeparator: \.isNewline).dropFirst().map {
            $0.split(separator: "|", omittingEmptySubsequences: false).map(String.init)
        }
    }

    private func fields(_ raw: String) -> [String: String] {
        var fields: [String: String] = [:]
        for item in raw.split(separator: ";") {
            let pair = item.split(separator: "=", maxSplits: 1, omittingEmptySubsequences: false).map(String.init)
            if pair.count == 2 { fields[pair[0]] = pair[1] }
        }
        return fields
    }

    private func hex(_ raw: String) throws -> Data {
        let bytes = Array(raw)
        return try Data(stride(from: 0, to: bytes.count, by: 2).map { offset in
            try XCTUnwrap(UInt8(String(bytes[offset...offset + 1]), radix: 16))
        })
    }

    private func words(_ raw: String?) throws -> String? {
        guard let raw else { return nil }
        return try XCTUnwrap(String(data: hex(raw), encoding: .utf8))
    }

    /// The operation exactly as the bytes describe it. Refused vectors carry no digest, so it is added here:
    /// the strict reader must refuse their content and not a missing seal.
    private func sealed(_ data: Data) throws -> EnterpriseSealedOperation {
        let depth = EnterpriseCanonicalJson.maxOperationDepth
        var top = try XCTUnwrap(EnterpriseCanonicalJson.parse(data).objectValue)
        var digest = top["payload_digest"]?.textValue ?? ""
        if digest.isEmpty {
            digest = "sha256:" + EnterpriseCanonicalJson.sha256Hex(try EnterpriseCanonicalJson.encode(.object(top), maxDepth: depth))
            top["payload_digest"] = .text(digest)
        }
        return EnterpriseSealedOperation(
            operationId: try XCTUnwrap(top["operation_id"]?.textValue), type: try XCTUnwrap(top["type"]?.textValue),
            entityType: try XCTUnwrap(top["entity"]?["type"]?.textValue), entityId: try XCTUnwrap(top["entity"]?["id"]?.textValue),
            payloadDigest: digest, canonical: try EnterpriseCanonicalJson.encode(.object(top), maxDepth: depth)
        )
    }

    private func envelope(_ operation: String = EnterpriseValues.newId(), at occurredAt: String = "2025-11-15T12:30:00Z",
                          in partition: EnterprisePartition? = nil) throws -> EnterpriseEnvelope {
        EnterpriseEnvelope(
            partition: try partition ?? home(), membershipId: membership, enrollmentId: enrollmentId, operationId: operation,
            declared: EnterpriseTimeDeclaration(occurredAt: occurredAt, entryZone: "America/Cuiaba", deviceOffsetSeconds: -14_400)
        )
    }

    private func acknowledge(_ id: String, in snapshot: inout EnterprisePartitionSnapshot, _ result: EnterpriseSyncResult = .accepted,
                             code: String? = nil, at receivedAt: String = "2025-11-15T14:00:00Z") throws {
        let item = try XCTUnwrap(snapshot.queue.first { $0.id == id })
        EnterpriseQueue.apply([EnterpriseAcknowledgement(
            operationId: id, payloadDigest: item.operation.payloadDigest, result: result, code: code,
            entityRevision: result == .accepted ? 1 : nil, receivedAt: receivedAt,
            reviewItemId: result == .acceptedForReview ? EnterpriseValues.newId() : nil, warnings: []
        )], to: &snapshot, nowMillis: noon)
    }

    /// One open trip of this driver with its sealed start still in the queue.
    private func openTrip(_ tripId: String = EnterpriseValues.newId(), startedAt: Int64? = nil,
                          evidence: EnterpriseMeterEvidence = .missing(reason: "Fixture")) throws -> EnterprisePartitionSnapshot {
        var snapshot = EnterprisePartitionSnapshot(partition: try home(), membershipId: membership)
        snapshot.enrollment = enrollment
        try addTrip(tripId, to: &snapshot, startedAt: startedAt ?? noon, evidence: evidence)
        return snapshot
    }

    private func addTrip(_ tripId: String, to snapshot: inout EnterprisePartitionSnapshot, startedAt: Int64,
                         evidence: EnterpriseMeterEvidence = .missing(reason: "Fixture")) throws {
        let start = try EnterpriseOperationBuilder.startTrip(
            envelope: envelope(at: EnterpriseValues.formatInstant(epochMillis: startedAt)), tripId: tripId, assetId: asset,
            driverEmployeeId: employee, evidence: evidence, departureRunId: nil
        )
        try EnterpriseQueue.enqueue(EnterpriseQueueItem(operation: start, kind: .tripStart, summary: "", createdAtMillis: startedAt), into: &snapshot)
        snapshot.trips.append(EnterpriseTripRecord(
            id: tripId, assetId: asset, assetLabel: "Van", startOperationId: start.operationId, startedAtMillis: startedAt,
            startMeterId: nil, authorMembershipId: membership
        ))
    }

    private func finish(_ tripId: String, in snapshot: inout EnterprisePartitionSnapshot, at millis: Int64,
                        evidence: EnterpriseMeterEvidence = .missing(reason: "Fixture")) throws {
        let operation = try EnterpriseOperationBuilder.finishTrip(
            envelope: envelope(at: EnterpriseValues.formatInstant(epochMillis: millis)), tripId: tripId, evidence: evidence, startOperationId: nil
        )
        try EnterpriseQueue.enqueue(EnterpriseQueueItem(operation: operation, kind: .tripFinish, summary: "", createdAtMillis: millis), into: &snapshot)
        let index = try XCTUnwrap(snapshot.trips.firstIndex { $0.id == tripId })
        snapshot.trips[index].finishOperationId = operation.operationId
        snapshot.trips[index].finishedAtMillis = millis
    }

    private func toll(_ snapshot: EnterprisePartitionSnapshot, trip: String?, at millis: Int64, centavos: Int64 = 1250) throws -> EnterpriseQueueItem {
        let operation = try EnterpriseOperationBuilder.submitExpense(
            envelope: envelope(at: EnterpriseValues.formatInstant(epochMillis: millis)), expenseId: EnterpriseValues.newId(), assetId: asset,
            category: "TOLL", paidCentavos: centavos, companyCentavos: centavos, payer: .employee, linkedTripId: trip
        )
        return EnterpriseQueueItem(operation: operation, kind: .expense, summary: "", createdAtMillis: millis)
    }

    // MARK: - Trip events

    func testEverySharedTripEventVector() throws {
        var coverage: [String: Int] = [:]
        for row in try fixture("trip-operations-v3", folder: "trip", digest: "5f4acc4b31c82580c9484a29e13baef92950d5ccfa3023cb58ba39d7eb629f54")
        where row.count == 5 && row[1] == "EVENT" {
            let args = fields(row[2])
            let bytes = try hex(row[4])
            let top = try EnterpriseCanonicalJson.parse(bytes)
            let partition = try XCTUnwrap(EnterprisePartition(
                accountId: try XCTUnwrap(top["owner_account_id"]?.textValue), origin: try XCTUnwrap(top["api_origin"]?.textValue),
                organizationId: try XCTUnwrap(top["org_id"]?.textValue)
            ))
            let sender = EnterpriseEnvelope(
                partition: partition, membershipId: try XCTUnwrap(top["membership_id"]?.textValue),
                enrollmentId: try XCTUnwrap(top["enrollment_id"]?.textValue), operationId: try XCTUnwrap(args["op"]),
                declared: EnterpriseTimeDeclaration(
                    occurredAt: try XCTUnwrap(top["occurred_at"]?.textValue), entryZone: try XCTUnwrap(top["entry_zone"]?.textValue),
                    deviceOffsetSeconds: try XCTUnwrap(top["device_offset_seconds"]?.integerLexeme.flatMap(Int64.init))
                )
            )
            let text = try words(args["text"])
            func build() throws -> EnterpriseSealedOperation {
                try EnterpriseOperationBuilder.recordTripEvent(
                    envelope: sender, eventId: XCTUnwrap(args["event"]), tripId: XCTUnwrap(args["trip"]), type: XCTUnwrap(args["type"]),
                    text: text, startOperationId: args["dep"]
                )
            }
            coverage[row[3], default: 0] += 1
            if row[3] == "OK" {
                XCTAssertEqual(try build().canonical, bytes, row[0])
            } else {
                let refusal: EnterpriseOperationError = row[3] == "UNSUPPORTED" ? .unsupported : .malformed
                XCTAssertThrowsError(try build(), row[0]) { XCTAssertEqual($0 as? EnterpriseOperationError, refusal, row[0]) }
            }
        }
        XCTAssertEqual(coverage, ["OK": 7, "MALFORMED": 7, "UNSUPPORTED": 3])
    }

    func testTripEventsWaitForTheirStartAndFallWithARefusedOne() throws {
        let tripId = EnterpriseValues.newId()
        var snapshot = try openTrip(tripId)
        let startId = snapshot.trips[0].startOperationId
        let operation = try EnterpriseOperationBuilder.recordTripEvent(
            envelope: envelope(), eventId: EnterpriseValues.newId(), tripId: tripId, type: "STOP", text: nil, startOperationId: startId
        )
        func fact(_ id: String, _ event: String, at millis: Int64) -> EnterpriseTripEventFact {
            EnterpriseTripEventFact(operationId: id, eventId: event, type: .stop, text: nil, declaredAtMillis: millis)
        }
        XCTAssertThrowsError(try snapshot.trips[0].recordEvent(fact(operation.operationId, operation.entityId, at: noon - 1)))
        XCTAssertNil(snapshot.trips[0].events)
        try EnterpriseQueue.enqueue(EnterpriseQueueItem(operation: operation, kind: .tripEvent, summary: "", createdAtMillis: noon), into: &snapshot)
        try snapshot.trips[0].recordEvent(fact(operation.operationId, operation.entityId, at: noon + 1))
        XCTAssertThrowsError(try snapshot.trips[0].recordEvent(fact(operation.operationId, EnterpriseValues.newId(), at: noon + 2)))
        XCTAssertFalse(String(describing: snapshot.trips[0].events).contains(tripId))

        XCTAssertEqual(EnterpriseQueue.dueBatch(snapshot, nowMillis: noon).map(\.id), [startId])
        var accepted = snapshot
        try acknowledge(startId, in: &accepted)
        XCTAssertEqual(EnterpriseQueue.dueBatch(accepted, nowMillis: noon).map(\.id), [operation.operationId])
        try acknowledge(operation.operationId, in: &accepted)
        EnterpriseQueue.dismiss(id: operation.operationId, in: &accepted)
        XCTAssertEqual(accepted.queue.last?.dismissedFromQueue, true, "the timeline keeps its receipt")

        try acknowledge(startId, in: &snapshot, .rejected, code: "FORBIDDEN")
        XCTAssertEqual(snapshot.queue.last?.status, .rejected)

        let restored = try JSONDecoder().decode(EnterpriseTripRecord.self, from: JSONEncoder().encode(accepted.trips[0]))
        XCTAssertEqual(restored, accepted.trips[0])
        var older = try XCTUnwrap(JSONSerialization.jsonObject(with: JSONEncoder().encode(accepted.trips[0])) as? [String: Any])
        older.removeValue(forKey: "events")
        XCTAssertNil(try JSONDecoder().decode(EnterpriseTripRecord.self, from: JSONSerialization.data(withJSONObject: older)).events)
    }

    // MARK: - Problem reports

    func testIncidentReportsRoundTripAndRefuseEveryOtherShape() throws {
        let tripId = EnterpriseValues.newId()
        let reportId = EnterpriseValues.newId()
        let damage = try XCTUnwrap(EnterpriseIncidentDraft(kind: .damage, details: "Pneu dianteiro cortado", location: "Dianteiro esquerdo", blocksUse: true))
        let built = try EnterpriseIncidentOperations.build(envelope: envelope(), reportId: reportId, assetId: asset, tripId: tripId, draft: damage)
        let fact = try XCTUnwrap(EnterpriseIncidentOperations.fact(built, partition: home(), enrollment: enrollment))
        XCTAssertEqual(fact.report, damage)
        XCTAssertEqual(fact.tripId, tripId)
        XCTAssertEqual(fact.id, reportId)
        XCTAssertFalse(String(describing: fact).contains("Pneu"))
        XCTAssertFalse(String(reflecting: damage).contains("Pneu"))
        XCTAssertNil(EnterpriseIncidentOperations.fact(built, partition: try home(organization), enrollment: enrollment))
        XCTAssertNil(EnterpriseIncidentOperations.fact(built, partition: try home(), enrollment: .init(membershipId: membership, enrollmentId: account, revision: 1)))
        let payload = try XCTUnwrap(EnterpriseCanonicalJson.parse(built.canonical)["payload"]?.objectValue)
        XCTAssertEqual(payload["report_type"], .text("DAMAGE"))
        XCTAssertEqual(payload["incident_kind"], .null)
        for kind in EnterpriseIncidentKind.allCases where kind != .damage {
            let draft = try XCTUnwrap(EnterpriseIncidentDraft(kind: kind, details: "Fixture", location: nil, blocksUse: false))
            let operation = try EnterpriseIncidentOperations.build(envelope: envelope(), reportId: reportId, assetId: asset, tripId: nil, draft: draft)
            let read = try XCTUnwrap(EnterpriseIncidentOperations.fact(operation, partition: home(), enrollment: enrollment))
            XCTAssertEqual(read.report, draft)
            XCTAssertNil(read.tripId)
        }
        XCTAssertNil(EnterpriseIncidentDraft(kind: .other, details: "  ", location: nil, blocksUse: false))
        XCTAssertNil(EnterpriseIncidentDraft(kind: .other, details: String(repeating: "x", count: 1001), location: nil, blocksUse: false))
        XCTAssertNil(EnterpriseIncidentDraft(kind: .other, details: "x", location: "", blocksUse: false))
        XCTAssertNil(EnterpriseIncidentDraft(kind: .other, details: "x", location: String(repeating: "x", count: 141), blocksUse: false))

        func refused(_ change: (inout [String: EnterpriseJson]) -> Void, line: UInt = #line) throws {
            var changed = payload
            change(&changed)
            let operation = try EnterpriseOperationBuilder.seal(
                envelope: envelope(), type: EnterpriseIncidentOperations.type, entityType: EnterpriseIncidentOperations.entity, entityId: reportId,
                expectedRevision: nil, dependsOn: [], softReferences: [], payload: changed
            )
            XCTAssertNil(EnterpriseIncidentOperations.fact(operation, partition: try home(), enrollment: enrollment), line: line)
        }
        try refused { $0["incident_kind"] = .text("BREAKDOWN") }
        try refused { $0["incident_kind"] = .text("") }
        try refused { $0["report_type"] = .text("INCIDENT") }
        try refused { $0["report_type"] = .text("INCIDENT"); $0["incident_kind"] = .text("DAMAGE") }
        try refused { $0["amount"] = .text("100") }
        try refused { $0["blocks_use"] = .null }
        try refused { $0.removeValue(forKey: "blocks_use") }
        try refused { $0["description"] = .text("   ") }
        try refused { $0["trip_id"] = .text("trip") }
    }

    func testIncidentNeedsTheDriversOpenTripAndTravelsAlone() throws {
        let tripId = EnterpriseValues.newId()
        var snapshot = try openTrip(tripId)
        let startId = snapshot.trips[0].startOperationId
        let draft = try XCTUnwrap(EnterpriseIncidentDraft(kind: .breakdown, details: "Fixture", location: nil, blocksUse: true))
        func report(trip: String? = nil, asset chosen: String? = nil, at time: String = "2025-11-15T12:30:00Z") throws -> EnterpriseQueueItem {
            let operation = try EnterpriseIncidentOperations.build(
                envelope: envelope(at: time), reportId: EnterpriseValues.newId(), assetId: chosen ?? asset, tripId: trip ?? tripId, draft: draft
            )
            return EnterpriseQueueItem(operation: operation, kind: .incident, summary: "", createdAtMillis: noon)
        }
        let item = try report()
        XCTAssertThrowsError(try EnterpriseQueue.enqueue(item, into: &snapshot))
        XCTAssertThrowsError(try EnterpriseQueue.enqueue(item, into: &snapshot, employeeId: account))
        XCTAssertThrowsError(try EnterpriseQueue.enqueue(report(trip: account), into: &snapshot, employeeId: employee))
        XCTAssertThrowsError(try EnterpriseQueue.enqueue(report(asset: account), into: &snapshot, employeeId: employee))
        XCTAssertThrowsError(try EnterpriseQueue.enqueue(report(at: "2025-11-15T11:59:59.999Z"), into: &snapshot, employeeId: employee))
        for result in [EnterpriseSyncResult.rejected, .acceptedForReview] {
            var held = snapshot
            try acknowledge(startId, in: &held, result, code: "ASSET_BUSY")
            XCTAssertThrowsError(try EnterpriseQueue.enqueue(item, into: &held, employeeId: employee))
        }
        XCTAssertEqual(snapshot.queue.count, 1, "a refused report is not saved")

        try EnterpriseQueue.enqueue(item, into: &snapshot, employeeId: employee)
        let cost = try toll(snapshot, trip: nil, at: noon)
        try EnterpriseQueue.enqueue(cost, into: &snapshot)
        XCTAssertEqual(EnterpriseQueue.dueBatch(snapshot, nowMillis: noon).map(\.id), [startId])
        try acknowledge(startId, in: &snapshot)
        XCTAssertEqual(EnterpriseQueue.dueBatch(snapshot, nowMillis: noon).map(\.id), [item.id], "a refused report answers its whole request")
        XCTAssertTrue(snapshot.admitsIncidentPhoto(item.id))
        XCTAssertFalse(snapshot.admitsIncidentPhoto(cost.id))
        try acknowledge(item.id, in: &snapshot, .rejected, code: "FORBIDDEN")
        XCTAssertFalse(snapshot.admitsIncidentPhoto(item.id))
        EnterpriseQueue.dismiss(id: item.id, in: &snapshot)
        XCTAssertEqual(snapshot.incidents(tripId: tripId).map(\.id), [item.id], "the trip keeps its own report")
        XCTAssertEqual(snapshot.incidents(tripId: account), [])
        try finish(tripId, in: &snapshot, at: noon + 3_600_000)
        XCTAssertThrowsError(try EnterpriseQueue.enqueue(report(), into: &snapshot, employeeId: employee))
    }

    // MARK: - Standalone readings

    func testEverySharedMeterReadingVector() throws {
        let partition = try XCTUnwrap(EnterprisePartition(
            accountId: "9e5b0000-0000-4000-8000-000000009501", origin: origin, organizationId: "9e5b0000-0000-4000-8000-000000009502"
        ))
        let device = EnterpriseEnrollment(membershipId: "9e5b0000-0000-4000-8000-000000009503",
                                          enrollmentId: "9e5b0000-0000-4000-8000-000000009504", revision: 1)
        var coverage: [String: Int] = [:]
        for row in try fixture("meter-reading-record-v1", folder: "meter", digest: "681a470f080133a0b5d798da3f4ceddc5d4e03fceadcdf8541535c07ed9b5e4d") {
            XCTAssertEqual(row.count, 4)
            let args = fields(row[1])
            let bytes = try hex(row[3])
            let value = try XCTUnwrap(args["value"].flatMap(Int64.init))
            let kind = try XCTUnwrap(args["kind"].flatMap(EnterpriseMeterKind.init(rawValue:)))
            let built = try EnterpriseMeterReadingOperations.build(
                envelope: EnterpriseEnvelope(
                    partition: partition, membershipId: device.membershipId, enrollmentId: device.enrollmentId, operationId: XCTUnwrap(args["op"]),
                    declared: EnterpriseTimeDeclaration(occurredAt: args["at"] ?? "2026-11-15T12:00:00.123Z", entryZone: args["zone"] ?? "America/Cuiaba",
                                                        deviceOffsetSeconds: XCTUnwrap(Int64(args["offset"] ?? "-14400")))
                ),
                readingId: XCTUnwrap(args["reading"]), assetId: XCTUnwrap(args["asset"]), meterId: XCTUnwrap(args["meter"]),
                segmentId: XCTUnwrap(args["segment"]), kind: kind, value: value
            )
            coverage[row[2], default: 0] += 1
            let fact = EnterpriseMeterReadingOperations.fact(try sealed(bytes), partition: partition, enrollment: device)
            if row[2] == "OK" {
                XCTAssertEqual(built.canonical, bytes, row[0])
                XCTAssertEqual(fact?.value, value, row[0])
                XCTAssertEqual(fact?.kind, kind, row[0])
                XCTAssertEqual(fact?.id, args["reading"], row[0])
                XCTAssertNil(EnterpriseMeterReadingOperations.fact(built, partition: try home(), enrollment: device))
            } else {
                XCTAssertNil(fact, row[0])
            }
        }
        XCTAssertEqual(coverage, ["OK": 4, "MALFORMED": 6, "UNSUPPORTED": 2])
    }

    func testReadingsAreTypedExactlyAndOnlyHintWhenLower() throws {
        let odometer = EnterpriseReferenceMeter(id: account, kind: .odometer, modulus: 1_000_000_000, segmentId: organization, installedAt: "2025-11-01T08:00:00Z")
        let hours = EnterpriseReferenceMeter(id: employee, kind: .hourMeter, modulus: nil, segmentId: organization, installedAt: "2025-11-01T08:00:00Z")
        XCTAssertEqual(EnterpriseMeterReadingOperations.typed(" 123456,7 ", meter: odometer), 123_456_700)
        XCTAssertEqual(EnterpriseMeterReadingOperations.typed("1251.75", meter: hours), 4_506_300)
        for raw in ["123.456,7", "", "-1", "12,3456", "1000000"] {
            XCTAssertNil(EnterpriseMeterReadingOperations.typed(raw, meter: odometer), raw)
        }
        var snapshot = EnterprisePartitionSnapshot(partition: try home(), membershipId: membership)
        snapshot.enrollment = enrollment
        func save(_ value: Int64, at time: String, meter: EnterpriseReferenceMeter) throws -> String {
            let operation = try EnterpriseMeterReadingOperations.build(
                envelope: envelope(at: time), readingId: EnterpriseValues.newId(), assetId: asset, meterId: meter.id, segmentId: meter.segmentId,
                kind: meter.kind, value: value
            )
            try EnterpriseQueue.enqueue(EnterpriseQueueItem(operation: operation, kind: .meterReading, summary: "", createdAtMillis: noon), into: &snapshot)
            return operation.operationId
        }
        let older = try save(1_000_000, at: "2025-11-15T12:00:00Z", meter: odometer)
        let other = try save(3_600, at: "2025-11-15T12:10:00Z", meter: hours)
        let newest = try save(2_000_000, at: "2025-11-15T12:20:00Z", meter: odometer)
        XCTAssertEqual(snapshot.meterReadings(assetId: asset).map(\.id), [newest, other, older])
        XCTAssertEqual(snapshot.meterReadings(assetId: account), [])
        XCTAssertTrue(snapshot.isBelowLastReading("1999,9", assetId: asset, meter: odometer))
        XCTAssertFalse(snapshot.isBelowLastReading("2000", assetId: asset, meter: odometer))
        XCTAssertFalse(snapshot.isBelowLastReading("text", assetId: asset, meter: odometer))
        XCTAssertFalse(snapshot.isBelowLastReading("1", assetId: account, meter: odometer))
        try acknowledge(newest, in: &snapshot, .rejected, code: "FORBIDDEN")
        XCTAssertFalse(snapshot.isBelowLastReading("1500", assetId: asset, meter: odometer), "a refused reading is no reference")
        EnterpriseQueue.dismiss(id: newest, in: &snapshot)
        XCTAssertEqual(snapshot.meterReadings(assetId: asset).count, 3)
        XCTAssertThrowsError(try EnterpriseMeterReadingOperations.build(
            envelope: envelope(), readingId: account, assetId: asset, meterId: account, segmentId: organization, kind: .odometer, value: -1
        ))
    }

    // MARK: - Fueling corrections and cancellations

    func testEverySharedFuelingAuthorVector() throws {
        var coverage: [String: Int] = [:]
        for row in try fixture("fueling-author-v1", folder: "fueling", digest: "bd13ca72eeb0a13bf4098909776e231be3e646fe5a5f750a3218f94ac35a9d72") {
            XCTAssertEqual(row.count, 5)
            let args = fields(row[2])
            let bytes = try hex(row[4])
            let read = EnterpriseFuelingAuthorOperations.read(try sealed(bytes), partition: try home(), enrollment: enrollment)
            coverage[row[3], default: 0] += 1
            func build() throws -> EnterpriseSealedOperation {
                let sender = try envelope(XCTUnwrap(args["op"]), at: "2026-11-15T12:00:00.123Z")
                let fueling = try XCTUnwrap(args["fueling"])
                let revision = try XCTUnwrap(args["revision"].flatMap(Int64.init))
                if row[1] == "CANCEL" {
                    return try EnterpriseFuelingAuthorOperations.cancellation(
                        envelope: sender, fuelingId: fueling, revision: revision, reason: XCTUnwrap(words(args["reason"]))
                    )
                }
                return try EnterpriseFuelingAuthorOperations.correction(
                    envelope: sender, fuelingId: fueling, revision: revision, quantity: XCTUnwrap(args["quantity"]), paidTotal: XCTUnwrap(args["paid"]),
                    fill: XCTUnwrap(args["fill"]), receiptDocumentId: args["receipt"]
                )
            }
            if row[3] == "OK" {
                XCTAssertEqual(try build().canonical, bytes, row[0])
                XCTAssertEqual(read?.fuelingId, args["fueling"], row[0])
                XCTAssertEqual(read.map { String($0.expectedRevision) }, args["revision"], row[0])
                XCTAssertEqual(read?.isCancellation, row[1] == "CANCEL", row[0])
            } else {
                XCTAssertNil(read, row[0])
                if row[1] != "DECODE" {
                    XCTAssertThrowsError(try build(), row[0]) { XCTAssertEqual($0 as? EnterpriseOperationError, .malformed, row[0]) }
                }
            }
        }
        XCTAssertEqual(coverage, ["OK": 11, "MALFORMED": 31])
    }

    func testFuelingChangesFollowTheDecisionTheAuthorRead() throws {
        var snapshot = EnterprisePartitionSnapshot(partition: try home(), membershipId: membership)
        snapshot.enrollment = enrollment
        let fuelingId = EnterpriseValues.newId()
        let original = try EnterpriseFuelingOperations.build(
            envelope: envelope(), fuelingId: fuelingId, input: EnterpriseFuelingInput(
                assetId: asset, responsibleEmployeeId: employee, product: "DIESEL_S10", unit: "L", quantity: "50000", paidTotal: "32450",
                fill: "FULL", payer: "COMPANY", payment: "FUEL_CARD", missingReadingReason: "Fixture"
            )
        )
        try EnterpriseQueue.enqueue(EnterpriseQueueItem(operation: original, kind: .fueling, summary: "", createdAtMillis: noon), into: &snapshot)
        let fact = try XCTUnwrap(EnterpriseFuelingOperations.fact(original, partition: home()))
        func decision(_ state: String, revision: Int, product: String = "DIESEL_S10") throws -> EnterpriseFuelingAuthorReview {
            try EnterpriseFuelingAuthorReview.read([
                "fueling_id": fuelingId, "state": state, "revision": revision, "sequence": revision + 1,
                "reason": state == "RETURNED" ? "Fixture" : "", "recorded_at": "2025-11-15T16:00:00Z", "data_mode": "SYNTHETIC",
                "values": ["product": product, "unit": "L", "quantity": "48000", "paid_centavos": "31152", "fill": "PARTIAL"],
            ], fuelingId: fuelingId)
        }
        func correction(revision: Int64) throws -> EnterpriseQueueItem {
            let operation = try EnterpriseFuelingAuthorOperations.correction(
                envelope: envelope(), fuelingId: fuelingId, revision: revision, quantity: "48000", paidTotal: "31152", fill: "PARTIAL"
            )
            return EnterpriseQueueItem(operation: operation, kind: .fuelingChange, summary: "", createdAtMillis: noon)
        }
        let first = try correction(revision: 1)
        XCTAssertThrowsError(try EnterpriseQueue.enqueue(first, into: &snapshot, employeeId: employee), "the company has not received it yet")
        try acknowledge(original.operationId, in: &snapshot)
        XCTAssertThrowsError(try EnterpriseQueue.enqueue(first, into: &snapshot))
        XCTAssertThrowsError(try EnterpriseQueue.enqueue(first, into: &snapshot, employeeId: account))

        let returned = try decision("RETURNED", revision: 1)
        XCTAssertTrue(snapshot.fuelingChanges(fact).canCorrect(returned))
        XCTAssertTrue(snapshot.fuelingChanges(fact).canCancel(returned))
        XCTAssertFalse(snapshot.fuelingChanges(fact).canCorrect(try decision("RETURNED", revision: 1, product: "DIESEL_S500")))
        XCTAssertFalse(snapshot.fuelingChanges(fact).canCorrect(try decision("SUBMITTED", revision: 1)))
        XCTAssertTrue(snapshot.fuelingChanges(fact).canCancel(try decision("SUBMITTED", revision: 1)))
        for state in ["IN_REVIEW", "APPROVED", "CANCELLED"] {
            XCTAssertFalse(snapshot.fuelingChanges(fact).canCancel(try decision(state, revision: 1)), state)
        }
        XCTAssertFalse(snapshot.fuelingChanges(fact).canCancel(nil))

        try EnterpriseQueue.enqueue(first, into: &snapshot, employeeId: employee)
        XCTAssertTrue(snapshot.fuelingChanges(fact).hasWaiting)
        XCTAssertFalse(snapshot.fuelingChanges(fact).canCorrect(returned))
        XCTAssertEqual(snapshot.fuelingChanges(fact).quantityMilli, 50_000)
        XCTAssertThrowsError(try EnterpriseQueue.enqueue(correction(revision: 1), into: &snapshot, employeeId: employee), "one attempt at a time")
        try acknowledge(first.id, in: &snapshot)
        let corrected = snapshot.fuelingChanges(fact)
        XCTAssertEqual(corrected.quantityMilli, 48_000)
        XCTAssertEqual(corrected.paidCentavos, 31_152)
        XCTAssertNil(corrected.current(returned), "an accepted change replaces the decision it answered")
        let again = try decision("RETURNED", revision: 2)
        XCTAssertEqual(corrected.current(again), again)
        XCTAssertFalse(String(describing: corrected.rows.first?.change).contains("48000"))

        let operation = try EnterpriseFuelingAuthorOperations.cancellation(envelope: envelope(), fuelingId: fuelingId, revision: 2, reason: "")
        let cancel = EnterpriseQueueItem(operation: operation, kind: .fuelingChange, summary: "", createdAtMillis: noon)
        try EnterpriseQueue.enqueue(cancel, into: &snapshot, employeeId: employee)
        XCTAssertEqual(snapshot.fuelingChanges(fact).rows.map(\.id), [cancel.id, first.id])
        var refused = snapshot
        try acknowledge(cancel.id, in: &refused, .rejected, code: "REVISION_CONFLICT", at: "2025-11-15T15:00:00Z")
        XCTAssertTrue(refused.fuelingChanges(fact).canCancel(again), "a refusal leaves the author free to try again")
        EnterpriseQueue.dismiss(id: cancel.id, in: &refused)
        XCTAssertEqual(refused.fuelingChanges(fact).rows.count, 2)
        try acknowledge(cancel.id, in: &snapshot, at: "2025-11-15T15:00:00Z")
        XCTAssertTrue(snapshot.fuelingChanges(fact).isCancelled)
        XCTAssertNil(snapshot.fuelingChanges(fact).current(again))
        XCTAssertThrowsError(try EnterpriseQueue.enqueue(correction(revision: 3), into: &snapshot, employeeId: employee))
    }

    // MARK: - Late costs, timeline and closing check

    func testLateCostsMayNameTheLatestFinishedTripsOfTheSameDriverAndVehicle() throws {
        var snapshot = EnterprisePartitionSnapshot(partition: try home(), membershipId: membership)
        snapshot.enrollment = enrollment
        var finished: [String] = []
        for index in 0..<7 {
            let id = EnterpriseValues.newId()
            let started = noon + Int64(index) * 7_200_000
            try addTrip(id, to: &snapshot, startedAt: started)
            if index == 3 {
                try snapshot.trips[index].recordTransition(.cancel, operationId: EnterpriseValues.newId(), declaredAtMillis: started + 1)
            } else {
                try finish(id, in: &snapshot, at: started + 3_600_000)
                finished.append(id)
            }
        }
        let open = EnterpriseValues.newId()
        try addTrip(open, to: &snapshot, startedAt: noon + 100_000_000)
        let offered = snapshot.offeredCostTrips(assetId: asset, employeeId: employee).map(\.id)
        XCTAssertEqual(offered, [open] + finished.reversed().prefix(5))
        XCTAssertTrue(snapshot.offeredCostTrips(assetId: asset, employeeId: account).isEmpty)
        XCTAssertTrue(snapshot.offeredCostTrips(assetId: account, employeeId: employee).isEmpty)
        let oldest = try XCTUnwrap(finished.first)
        try EnterpriseQueue.enqueue(toll(snapshot, trip: oldest, at: noon), into: &snapshot, employeeId: employee)
        XCTAssertThrowsError(try EnterpriseQueue.enqueue(toll(snapshot, trip: snapshot.trips[3].id, at: noon), into: &snapshot, employeeId: employee),
                             "a cancelled trip takes no cost")
    }

    /// The vehicle left the driver's list, or its counter was replaced: the finish still offers the meter read at departure.
    func testFinishOffersTheDepartureMeterFirstAndEachMeterOnce() throws {
        let meter = "7b0e2a54-0000-4000-8000-000000009741"
        let replaced = "7b0e2a54-0000-4000-8000-000000009742"
        let current = "7b0e2a54-0000-4000-8000-000000009743"
        let hours = "7b0e2a54-0000-4000-8000-000000009744"
        let read = EnterpriseMeterEvidence.reading(meterId: meter, segmentId: replaced, kind: .odometer,
                                                   readingId: EnterpriseValues.newId(), value: 1_000, modulus: nil)
        var snapshot = try openTrip(evidence: read)
        let trip = try XCTUnwrap(snapshot.trips.first)
        XCTAssertEqual(snapshot.finishMeters(trip).map(\.choiceId), [meter + "/" + replaced], "the vehicle is no longer listed")

        func list(_ meters: [EnterpriseReferenceMeter]) {
            let listed = EnterpriseReferenceAsset(
                id: asset, revision: 1, kind: "VEHICLE", usageBasis: "DISTANCE", state: "ACTIVE", name: "Van", fleetNumber: "", plate: "",
                products: [], meters: meters, assignmentKind: "DRIVER", assignmentValidTo: nil
            )
            snapshot.reference = EnterpriseReferenceCache(
                membershipId: membership, enrollmentId: enrollmentId, revision: 1, cursor: "", confirmedAt: "2025-11-15T12:00:00Z",
                forbidden: false, assets: [listed], receivedAtMillis: noon
            )
        }
        let engine = EnterpriseReferenceMeter(id: hours, kind: .hourMeter, modulus: nil, segmentId: hours, installedAt: "2025-01-01T00:00:00Z")
        let departed = EnterpriseReferenceMeter(id: meter, kind: .odometer, modulus: 1_000_000, segmentId: replaced, installedAt: "2025-01-01T00:00:00Z")
        list([engine, departed])
        XCTAssertEqual(snapshot.finishMeters(trip), [departed, engine], "the listed copy keeps its rollover")
        list([engine, EnterpriseReferenceMeter(id: meter, kind: .odometer, modulus: nil, segmentId: current, installedAt: "2025-11-15T12:10:00Z")])
        XCTAssertEqual(snapshot.finishMeters(trip).map(\.choiceId), [meter + "/" + replaced, hours + "/" + hours, meter + "/" + current])

        // A departure without a reading offers the current meters alone.
        snapshot.queue.removeAll()
        XCTAssertEqual(snapshot.finishMeters(trip).map(\.choiceId), [hours + "/" + hours, meter + "/" + current])
    }

    func testTimelineAndClosingCheckShowEachRecordWithItsOwnState() throws {
        let tripId = EnterpriseValues.newId()
        let readingId = EnterpriseValues.newId()
        var snapshot = try openTrip(tripId, evidence: .reading(
            meterId: account, segmentId: organization, kind: .odometer, readingId: readingId, value: 1_000_000, modulus: nil
        ))
        let startId = snapshot.trips[0].startOperationId
        XCTAssertEqual(snapshot.closingItems(of: snapshot.trips[0]), [], "an open trip has nothing to close")
        let note = EnterpriseTripEventFact(operationId: EnterpriseValues.newId(), eventId: EnterpriseValues.newId(), type: .note, text: "Fixture",
                                           declaredAtMillis: noon + 1_200_000)
        try snapshot.trips[0].recordEvent(note)
        let pause = EnterpriseValues.newId()
        try snapshot.trips[0].recordTransition(.pause, operationId: pause, declaredAtMillis: noon + 600_000)
        let resume = EnterpriseValues.newId()
        try snapshot.trips[0].recordTransition(.resume, operationId: resume, declaredAtMillis: noon + 900_000)
        let draft = try XCTUnwrap(EnterpriseIncidentDraft(kind: .damage, details: "Fixture", location: nil, blocksUse: false))
        let problem = EnterpriseQueueItem(operation: try EnterpriseIncidentOperations.build(
            envelope: envelope(at: "2025-11-15T12:30:00Z"), reportId: EnterpriseValues.newId(), assetId: asset, tripId: tripId, draft: draft
        ), kind: .incident, summary: "", createdAtMillis: noon)
        try EnterpriseQueue.enqueue(problem, into: &snapshot, employeeId: employee)
        let named = try toll(snapshot, trip: tripId, at: noon + 90_000_000)
        try EnterpriseQueue.enqueue(named, into: &snapshot, employeeId: employee)
        let during = try toll(snapshot, trip: nil, at: noon + 1_800_000, centavos: 900)
        try EnterpriseQueue.enqueue(during, into: &snapshot)
        let outside = try toll(snapshot, trip: nil, at: noon - 1)
        try EnterpriseQueue.enqueue(outside, into: &snapshot)
        try finish(tripId, in: &snapshot, at: noon + 3_600_000)
        let trip = snapshot.trips[0]
        let finishId = try XCTUnwrap(trip.finishOperationId)

        XCTAssertEqual(snapshot.timeline(of: trip).map(\.id), [startId, pause, resume, note.operationId, problem.id, finishId])
        guard case .start(.reading(_, _, _, let shown, let value, _)?)? = snapshot.timeline(of: trip).first?.content else {
            return XCTFail("the start keeps its reading")
        }
        XCTAssertEqual(shown, readingId)
        XCTAssertEqual(value, 1_000_000)
        XCTAssertEqual(snapshot.readingPhotoTarget(startId), readingId)
        XCTAssertNil(snapshot.readingPhotoTarget(finishId), "a stated absence has no reading to document")
        XCTAssertNil(snapshot.readingPhotoTarget(named.id))

        var photo = EnterpriseAttachmentItem(
            documentId: EnterpriseValues.newId(), declarationId: EnterpriseValues.newId(), linkId: EnterpriseValues.newId(),
            sha256: String(repeating: "0", count: 64), bytes: 10, targetKind: "METER_READING", targetId: readingId, ownerOperationId: startId
        )
        XCTAssertEqual(snapshot.closingItems(of: trip).map(\.id), [startId, during.id, named.id, finishId])
        XCTAssertEqual(snapshot.closingItems(of: trip).map(\.paidCentavos), [nil, 900, 1250, nil])
        XCTAssertEqual(snapshot.closingItems(of: trip).first?.evidence, .missing)
        snapshot.attachments = [photo]
        XCTAssertEqual(snapshot.closingItems(of: trip).first?.evidence, .pending)
        photo.status = .delivered
        snapshot.attachments = [photo]
        XCTAssertEqual(snapshot.closingItems(of: trip).first?.evidence, .available)
        photo.status = .refused
        snapshot.attachments = [photo]
        XCTAssertEqual(snapshot.closingItems(of: trip).first?.evidence, .missing)

        try acknowledge(finishId, in: &snapshot)
        EnterpriseQueue.dismiss(id: finishId, in: &snapshot)
        XCTAssertEqual(snapshot.timeline(of: trip).count, 6, "a dismissed receipt stays in the trip")
        try acknowledge(startId, in: &snapshot, .rejected, code: "FORBIDDEN")
        XCTAssertNil(snapshot.readingPhotoTarget(startId))
    }
}
