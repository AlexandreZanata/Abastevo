import Foundation

/// B-BR-EMP-504. Coordinates are signed E7 integers. Deltas can exceed the range of a signed 32-bit integer.
struct EnterpriseTrackingBatch: Equatable, Sendable, CustomStringConvertible {
    struct Fix: Equatable, Sendable, CustomStringConvertible {
        let offsetMillis: Int64
        let latE7: Int64
        let lonE7: Int64
        let accuracy: Int64
        let speed: Int64?
        let bearing: Int64?
        let flags: Int64
        var description: String { "EnterpriseTrackingBatch.Fix(redacted)" }

        fileprivate func validate(after previous: Int64) throws {
            guard (0...86_400_000).contains(offsetMillis), offsetMillis > previous,
                  latitude.contains(latE7), longitude.contains(lonE7), (0...10_000).contains(accuracy),
                  (0...100_000).contains(speed ?? 0), (0...359).contains(bearing ?? 0),
                  (0...3).contains(flags) else { throw EnterpriseOperationError.malformed }
        }
    }

    struct Dropped: Codable, Equatable, Sendable {
        let accuracy: Int64
        let stale: Int64
        let jump: Int64
        let mock: Int64

        var valid: Bool { [accuracy, stale, jump, mock].allSatisfy { (0...1_000_000).contains($0) } }
    }

    private static let latitude: ClosedRange<Int64> = -900_000_000...900_000_000
    private static let longitude: ClosedRange<Int64> = -1_800_000_000...1_800_000_000
    private static let type = "gps.track.batch"
    let sessionId: String
    let tripId: String
    let sequence: Int64
    let bootId: String?
    let baseElapsedMillis: Int64?
    let fixes: [Fix]
    let dropped: Dropped
    let dependsOn: [String]
    var description: String { "EnterpriseTrackingBatch(redacted)" }

    static func validBoot(_ boot: String) -> Bool {
        (1...64).contains(boot.utf8.count) && boot.utf8.allSatisfy {
            (65...90).contains($0) || (97...122).contains($0) || (48...57).contains($0) || $0 == 46 || $0 == 95 || $0 == 45
        }
    }

    private func validate() throws {
        guard EnterpriseValues.isId(tripId), (1...2_147_483_647).contains(sequence), dependsOn.count <= 2,
              (bootId == nil) == (baseElapsedMillis == nil), bootId.map(Self.validBoot) ?? true,
              (0...9_007_199_254_740_992).contains(baseElapsedMillis ?? 0), dropped.valid,
              (1...200).contains(fixes.count) else { throw EnterpriseOperationError.malformed }
        var previous: Int64 = -1
        for fix in fixes {
            try fix.validate(after: previous)
            previous = fix.offsetMillis
        }
    }

    func seal(envelope: EnterpriseEnvelope) throws -> EnterpriseSealedOperation {
        try validate()
        guard let first = fixes.first else { throw EnterpriseOperationError.malformed }
        var previous = first
        let rows = fixes.map { fix -> EnterpriseJson in
            defer { previous = fix }
            return .array([.int(fix.offsetMillis), .int(fix.latE7 - previous.latE7), .int(fix.lonE7 - previous.lonE7),
                           .int(fix.accuracy), fix.speed.map(EnterpriseJson.int) ?? .null,
                           fix.bearing.map(EnterpriseJson.int) ?? .null, .int(fix.flags)])
        }
        let payload: [String: EnterpriseJson] = [
            "trip_id": .text(tripId), "seq": .int(sequence), "source": .text("PHONE"),
            "boot_id": .optionalText(bootId), "base_elapsed_millis": baseElapsedMillis.map(EnterpriseJson.int) ?? .null,
            "base": .object(["lat_e7": .int(first.latE7), "lon_e7": .int(first.lonE7)]), "fixes": .array(rows),
            "dropped": .object(["accuracy": .int(dropped.accuracy), "stale": .int(dropped.stale),
                                "jump": .int(dropped.jump), "mock": .int(dropped.mock)]),
        ]
        let fields = EnterpriseTrackingWire.Fields(type: Self.type, sessionId: sessionId, dependsOn: dependsOn, payload: payload)
        return try EnterpriseTrackingWire.seal(fields, envelope: envelope)
    }

    private static func number(_ value: EnterpriseJson?) throws -> Int64 {
        guard let raw = value?.integerLexeme, let n = Int64(raw) else { throw EnterpriseOperationError.malformed }
        return n
    }

    private static func optionalNumber(_ value: EnterpriseJson?) throws -> Int64? {
        try value == .null ? nil : number(value)
    }

    private static func decode(_ rows: [EnterpriseJson], base: [String: EnterpriseJson]) throws -> [Fix] {
        var lat = try number(base["lat_e7"])
        var lon = try number(base["lon_e7"])
        guard (1...200).contains(rows.count), latitude.contains(lat), longitude.contains(lon) else {
            throw EnterpriseOperationError.malformed
        }
        return try rows.map { row -> Fix in
            guard let values = row.arrayValue, values.count == 7 else { throw EnterpriseOperationError.malformed }
            let dLat = try number(values[1])
            let dLon = try number(values[2])
            guard (-1_800_000_000...1_800_000_000).contains(dLat), (-3_600_000_000...3_600_000_000).contains(dLon) else {
                throw EnterpriseOperationError.malformed
            }
            lat += dLat
            lon += dLon
            guard latitude.contains(lat), longitude.contains(lon) else { throw EnterpriseOperationError.malformed }
            return try Fix(offsetMillis: number(values[0]), latE7: lat, lonE7: lon, accuracy: number(values[3]),
                           speed: optionalNumber(values[4]), bearing: optionalNumber(values[5]), flags: number(values[6]))
        }
    }

    static func read(_ data: Data, envelope: EnterpriseEnvelope) throws -> Self {
        let fields = try EnterpriseTrackingWire.read(data)
        let payload = fields.payload
        guard fields.type == type, Set(payload.keys) == ["trip_id", "seq", "source", "boot_id", "base_elapsed_millis",
                                                        "base", "fixes", "dropped"],
              let trip = payload["trip_id"]?.textValue, payload["source"] == .text("PHONE"),
              let boot = payload["boot_id"], boot.isNull || boot.textValue != nil,
              let base = payload["base"]?.objectValue, Set(base.keys) == ["lat_e7", "lon_e7"],
              let rows = payload["fixes"]?.arrayValue, let counts = payload["dropped"]?.objectValue,
              Set(counts.keys) == ["accuracy", "stale", "jump", "mock"] else { throw EnterpriseOperationError.malformed }
        let dropped = try Dropped(accuracy: number(counts["accuracy"]), stale: number(counts["stale"]),
                                  jump: number(counts["jump"]), mock: number(counts["mock"]))
        let batch = try Self(sessionId: fields.sessionId, tripId: trip, sequence: number(payload["seq"]), bootId: boot.textValue,
                             baseElapsedMillis: optionalNumber(payload["base_elapsed_millis"]), fixes: decode(rows, base: base),
                             dropped: dropped, dependsOn: fields.dependsOn)
        try batch.validate()
        guard try EnterpriseTrackingWire.seal(fields, envelope: envelope).canonical == data else {
            throw EnterpriseOperationError.malformed
        }
        return batch
    }
}
