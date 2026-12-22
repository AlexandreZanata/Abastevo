import Foundation
import XCTest
@testable import AnpFuelCore

/// Same unmodified session contract as the Go and Kotlin consumers. No device or location is needed.
final class EnterpriseTrackingSessionTests: XCTestCase {
    private typealias S = EnterpriseTrackingSession
    private typealias Fields = [String: String]
    private let aliases = ["A": 1, "B": 2, "S": 11, "S2": 12, "T": 21, "T2": 22, "M": 31, "M2": 32]
    private let epoch: Int64 = 1_794_736_800_000
    private enum Fixture: Error { case invalid }

    private func id(_ alias: String) -> String {
        aliases[alias].map { String(format: "9b000000-0000-4000-8000-%012d", $0) } ?? alias
    }

    private func alias(_ value: String) throws -> String {
        try XCTUnwrap(aliases.keys.first { id($0) == value })
    }

    private func time(_ raw: String) throws -> String {
        if raw == "zero" { return "0001-01-01T00:00:00Z" }
        return EnterpriseValues.formatInstant(epochMillis: epoch + (try XCTUnwrap(Int64(raw))) * 60_000)
    }

    private func minutes(_ at: String?) throws -> String {
        guard let at else { return "?" }
        let millis = try XCTUnwrap(EnterpriseValues.parseInstantMillis(at))
        return String((millis - epoch) / 60_000)
    }

    private func fields(_ source: String) throws -> Fields {
        var result: Fields = [:]
        for pair in source.components(separatedBy: ";") {
            guard let i = pair.firstIndex(of: "="), i != pair.startIndex,
                  result.updateValue(String(pair[pair.index(after: i)...]), forKey: String(pair[..<i])) == nil
            else { throw Fixture.invalid }
        }
        return result
    }

    func testTimeOrderSurvivesSubMillisecondPrecisionAndScopeStaysPrivate() throws {
        let initial = try opened([:])
        let scope = initial.reference.organization
        let trip = try facts([:])
        let exact = try time("0")
        let instant = String(exact.dropLast()) + ".000000002Z"
        let recording = try initial.request(resume: false, scope: scope, trip: trip, author: initial.owner,
                                            origin: .tripScreen, permission: .precise, visible: true, at: instant)
        for earlier in [exact, String(exact.dropLast()) + ".000000001Z"] {
            XCTAssertThrowsError(try recording.event(.interrupt, scope: scope, trip: trip,
                                                      cause: .permissionRevoked, author: nil, at: earlier)) {
                XCTAssertEqual($0 as? S.Failure, .outOfOrder)
            }
        }
        let stopped = try recording.event(.interrupt, scope: scope, trip: trip, cause: .permissionRevoked,
                                          author: nil, at: instant)
        XCTAssertNil(try stopped.collecting(scope: scope, trip: trip))
        XCTAssertEqual(stopped.periods.first?.end, instant)
        XCTAssertEqual(initial.state, .notStarted)
        XCTAssertFalse(String(describing: recording).contains(scope))
        XCTAssertFalse(String(describing: recording.owner).contains(initial.owner.id))
    }

    func testEverySharedSessionVector() throws {
        #if SWIFT_PACKAGE
        let root = (0..<4).reduce(URL(fileURLWithPath: #filePath)) { url, _ in url.deletingLastPathComponent() }
        let url = root.appendingPathComponent("contracts/testdata/enterprise/tracking/session-v1.psv")
        #else
        let url = try XCTUnwrap(Bundle(for: Self.self).url(forResource: "session-v1", withExtension: "psv"))
        #endif
        let data = try Data(contentsOf: url)
        XCTAssertEqual(EnterpriseCanonicalJson.sha256Hex(data), "4ddac666121fe1183e067dd65589a57c3f97a82e230e3091454ce9b889f9d39e")
        var lines = try XCTUnwrap(String(data: data, encoding: .utf8)).components(separatedBy: "\n")
        XCTAssertEqual(lines.removeFirst(), "id|operation|args|expected")
        if lines.last == "" { lines.removeLast() }
        XCTAssertEqual(lines.count, 359)
        var ids = Set<String>()
        var counts: [String: Int] = [:]
        var errors = Set<String>()
        for line in lines {
            let row = line.components(separatedBy: "|")
            guard row.count == 4, !row[0].isEmpty, ids.insert(row[0]).inserted else { throw Fixture.invalid }
            let input = try fields(row[2])
            let expected = try fields(row[3])
            counts[row[1], default: 0] += 1
            do {
                let actual = try execute(row[1], input)
                XCTAssertEqual(actual, expected, row[0])
            } catch let error as S.Failure {
                XCTAssertEqual(["error": error.rawValue], expected, row[0])
                errors.insert(error.rawValue)
            }
        }
        XCTAssertEqual(errors, Set(S.Failure.allCases.map(\.rawValue)))
        XCTAssertEqual(counts, ["ENUM": 64, "OPEN": 55, "START": 53, "RESUME": 30, "SUSPEND": 23,
                                "INTERRUPT": 28, "REDUCE": 13, "END": 23, "FOLLOW": 22, "COLLECT": 22, "QUALITY": 26])
    }

    private func vocabulary(_ data: Fields) throws -> Fields {
        guard Set(data.keys) == ["kind", "value_hex"], let hex = data["value_hex"], hex.count.isMultiple(of: 2),
              hex.utf8.allSatisfy({ (48...57).contains($0) || (97...102).contains($0) }) else { throw Fixture.invalid }
        let bytes = Array(hex.utf8)
        let decoded = try stride(from: 0, to: bytes.count, by: 2).map {
            try XCTUnwrap(UInt8(String(decoding: bytes[$0...($0 + 1)], as: UTF8.self), radix: 16))
        }
        let value = try XCTUnwrap(String(bytes: decoded, encoding: .utf8))
        var result = ["value": value]
        let valid: Bool
        switch data["kind"] {
        case "STATE":
            let state = S.State(rawValue: value)
            valid = state != nil
            result["terminal"] = String(state?.terminal == true)
        case "PERMISSION": valid = S.Permission(rawValue: value) != nil
        case "POLICY": valid = EnterpriseTrackingPolicy.Mode(rawValue: value) != nil
        case "ORIGIN": valid = S.Origin(rawValue: value) != nil
        case "CAUSE": valid = S.Cause(rawValue: value) != nil
        case "ACTOR": valid = S.Actor(rawValue: value) != nil
        case "QUALITY": valid = S.Quality(rawValue: value) != nil
        default: throw Fixture.invalid
        }
        if !valid { throw S.Failure.invalid }
        return result
    }

    private func reference(_ key: String, default name: String, _ args: Fields) throws -> S.Reference? {
        guard !omitted(key, args) else { return nil }
        return try S.Reference(organization: id(args[key + "_org"] ?? args["org"] ?? "A"), id: id(args[key] ?? name))
    }

    private func omitted(_ key: String, _ args: Fields) -> Bool {
        args["omit"]?.components(separatedBy: ",").contains(key) == true
    }

    private func facts(_ args: Fields, fallback: String = "IN_PROGRESS") throws -> S.Trip {
        try S.Trip(reference: reference("trip", default: "T", args), driver: reference("driver", default: "M", args),
                   state: omitted("state", args) ? nil : S.TripState(rawValue: args["trip_state"] ?? fallback))
    }

    private func opened(_ args: Fields) throws -> S {
        let existing: S?
        switch args["existing"] ?? "none" {
        case "none": existing = nil
        case "open": existing = try opened(["session": "S2"])
        case "foreign": existing = try opened(["session": "S2", "org": "B"])
        case "other_trip": existing = try opened(["session": "S2", "trip": "T2"])
        case "ended": existing = try perform("END", ["cause": "MEMBERSHIP_ENDED", "at": "0"], on: opened(["session": "S2"]))
        default: throw Fixture.invalid
        }
        return try S.open(
            scope: id(args["scope"] ?? args["org"] ?? "A"), session: reference("session", default: "S", args),
            trip: facts(args), author: reference("author", default: "M", args),
            origin: omitted("origin", args) ? nil : S.Origin(rawValue: args["origin"] ?? "TRIP_SCREEN"),
            policy: omitted("policy", args) ? nil : EnterpriseTrackingPolicy.Mode(rawValue: args["policy"] ?? "EXPECTED"),
            at: omitted("at", args) ? nil : time(args["at"] ?? "0"), existing: existing
        )
    }

    private func perform(_ command: String, _ args: Fields, on session: S) throws -> S {
        let before = session
        defer { XCTAssertEqual(session, before) }
        let scope = id(args["scope"] ?? "A")
        let at = try omitted("at", args) ? nil : time(args["at"] ?? "100")
        if command == "FOLLOW" { return try session.follow(scope: scope, trip: facts(args), at: at) }
        if command == "START" || command == "RESUME" {
            return try session.request(
                resume: command == "RESUME", scope: scope, trip: facts(args), author: reference("author", default: "M", args),
                origin: omitted("origin", args) ? nil : S.Origin(rawValue: args["origin"] ?? "TRIP_SCREEN"),
                permission: omitted("permission", args) ? nil : S.Permission(rawValue: args["permission"] ?? "PRECISE"),
                visible: XCTUnwrap(Bool(args["notification"] ?? "true")), at: at
            )
        }
        let event = try XCTUnwrap(S.Event(rawValue: command))
        let defaults = ["SUSPEND": "TRIP_PAUSED", "INTERRUPT": "PROCESS_STOPPED", "REDUCE": "PRECISION_REDUCED", "END": "TRIP_COMPLETED"]
        let name = try XCTUnwrap(args["cause"] ?? defaults[command])
        let state = ["SUSPEND:TRIP_PAUSED": "PAUSED", "END:TRIP_COMPLETED": "COMPLETED", "END:TRIP_CANCELLED": "CANCELLED"]
        return try session.event(event, scope: scope, trip: facts(args, fallback: state[command + ":" + name] ?? "IN_PROGRESS"),
                                 cause: omitted("cause", args) ? nil : S.Cause(rawValue: name),
                                 author: reference("author", default: "M", args), at: at)
    }

    private func execute(_ command: String, _ args: Fields) throws -> Fields {
        if command == "ENUM" { return try vocabulary(args) }
        if command == "QUALITY" {
            guard Set(args.keys).isSubset(of: ["expected", "gap", "fixes", "coarse"]) else { throw Fixture.invalid }
            let summary = try S.classify(expected: XCTUnwrap(Int64(args["expected"] ?? "20400")),
                                         gap: XCTUnwrap(Int64(args["gap"] ?? "1020")),
                                         fixes: XCTUnwrap(Int64(args["fixes"] ?? "2160")),
                                         coarse: XCTUnwrap(Bool(args["coarse"] ?? "false")))
            return ["quality": summary.quality.rawValue, "coverage": summary.coverage.map(String.init) ?? "?"]
        }
        let common: Set<String> = ["scope", "trip", "trip_org", "driver", "driver_org", "trip_state", "omit"]
        let author: Set<String> = ["author", "author_org", "at"]
        let allowed: Set<String>
        switch command {
        case "OPEN": allowed = common.union(author).union(["org", "session", "session_org", "existing", "origin", "policy"])
        case "START", "RESUME": allowed = common.union(author).union(["prior", "origin", "permission", "notification"])
        case "FOLLOW": allowed = common.union(["prior", "at"])
        case "COLLECT": allowed = common.union(["prior"])
        default: allowed = common.union(author).union(["prior", "cause"])
        }
        guard Set(args.keys).isSubset(of: allowed) else { throw Fixture.invalid }
        if command == "OPEN" { return try output(opened(args)) }
        var session = try opened([:])
        for (index, raw) in (args["prior"]?.components(separatedBy: ",") ?? []).enumerated() {
            let parts = raw.components(separatedBy: ":")
            guard (1...2).contains(parts.count) else { throw Fixture.invalid }
            var earlier = ["at": String((index + 1) * 10)]
            if parts.count == 2 {
                switch parts[0] {
                case "START", "RESUME":
                    if parts[1] == "BLOCKED" { earlier["notification"] = "false" }
                    else { earlier["permission"] = parts[1] }
                case "FOLLOW": earlier["trip_state"] = parts[1]
                case "SUSPEND", "INTERRUPT", "END": earlier["cause"] = parts[1]
                default: throw Fixture.invalid
                }
            }
            do { session = try perform(parts[0], earlier, on: session) }
            catch { throw Fixture.invalid }
        }
        if command == "COLLECT" {
            let precision = try session.collecting(scope: id(args["scope"] ?? "A"), trip: facts(args))
            return ["collecting": String(precision != nil), "precision": precision?.rawValue ?? "?"]
        }
        return try output(perform(command, args, on: session))
    }

    private func output(_ session: S) throws -> Fields {
        let history = try session.history.map { entry in
            let fields = [entry.state.rawValue, entry.cause?.rawValue ?? "?", entry.actor.rawValue, entry.permission?.rawValue ?? "?"]
            return try fields.joined(separator: ":") + "@" + minutes(entry.at)
        }
        let periods = try session.periods.map { try [minutes($0.start), minutes($0.end), $0.precision.rawValue].joined(separator: "~") }
        return try ["org": alias(session.reference.organization), "id": alias(session.reference.id),
                    "trip": alias(session.trip.id), "owner": alias(session.owner.id), "policy": session.policy.rawValue,
                    "state": session.state.rawValue, "cause": session.history.last?.cause?.rawValue ?? "?",
                    "precision": session.precision?.rawValue ?? "?", "coarse": String(session.coarse),
                    "history": history.joined(separator: ","), "periods": periods.isEmpty ? "?" : periods.joined(separator: ",")]
    }
}
