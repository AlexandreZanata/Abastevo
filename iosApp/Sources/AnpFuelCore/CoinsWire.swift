import Foundation

/// Strict decoding of the answers of Abastevo Coins (contracts/openapi/v1.yaml).
/// A field or an enum value of a newer server is accepted: the field is ignored
/// and the value becomes unknown. A missing or contradictory one refuses the
/// whole answer. No error carries a value of the answer.
enum CoinsWire {
    static let ledgerLimit = 20
    static let missionLimit = 50
    static let maxBytes = 128 * 1024

    static func wallet(_ data: Data) throws -> CoinsWallet {
        try read(data) { row in
            let limits = try row.child("limits")
            let first = try row.child("first_exchange")
            return CoinsWallet(
                enabled: try row.flag("enabled"),
                currentTermsVersion: try row.text("current_terms_version"),
                membership: try membership(row.child("membership")),
                balance: try row.count("balance"),
                pendingCoins: try row.count("pending_coins"),
                limits: CoinsLimits(
                    dayVisits: try limits.count("day_visits"), dayLimit: try limits.count("day_limit"),
                    dayResetsAt: try limits.date("day_resets_at"), weekCoins: try limits.count("week_coins"),
                    weekLimit: try limits.count("week_limit"), weekResetsAt: try limits.date("week_resets_at")
                ),
                firstExchange: CoinsFirstExchange(
                    ready: try first.flag("ready"), accountReadyAt: try first.date("account_ready_at"),
                    visits: try first.count("visits"), visitsNeeded: try first.count("visits_needed"),
                    days: try first.count("days"), daysNeeded: try first.count("days_needed")
                ),
                offers: try row.rows("offers", limit: 8, offer),
                premiumUntil: try row.optionalDate("premium_until"),
                visits: try row.rows("visits", limit: 20, visit),
                ownStationIds: Set(try row.texts("own_station_ids", limit: 100))
            )
        }
    }

    private static func offer(_ row: CoinsFields) throws -> CoinsOffer {
        let coins = try row.count("coins")
        let days = try row.count("days")
        guard coins > 0, days > 0 else { throw CoinsMalformed("offers") }
        return CoinsOffer(id: try row.text("id"), coins: coins, premiumDays: days, available: try row.flag("available"),
                          reason: CoinsExchangeReason(wire: try row.text("reason")))
    }

    private static func visit(_ row: CoinsFields) throws -> CoinVisit {
        let received = try row.date("received_at")
        let release = try row.optionalDate("release_at")
        if let release, release < received { throw CoinsMalformed("release_at") }
        return CoinVisit(
            id: try row.text("id"), stationId: try row.optionalText("station_id"), stationName: try row.optionalText("station_name"),
            receivedAt: received, state: CoinVisitState(wire: try row.text("state")), coins: try row.count("coins"),
            reason: try row.optionalText("reason").map(CoinVisitReason.init(wire:)), inReview: try row.flag("in_review"), releaseAt: release
        )
    }

    static func membership(_ data: Data) throws -> CoinsMembership { try read(data, membership) }

    private static func membership(_ row: CoinsFields) throws -> CoinsMembership {
        CoinsMembership(joined: try row.flag("joined"), showGuardian: try row.flag("show_guardian"),
                        suspended: try row.flag("suspended"), suspendedUntil: try row.optionalDate("suspended_until"))
    }

    /// The sequences fall from below `before`; anything else would repeat or skip a row.
    static func ledger(_ data: Data, before: Int64?) throws -> CoinsLedgerPage {
        try read(data) { row in
            let entries = try row.rows("items", limit: ledgerLimit, entry)
            let next = try row.optionalLong("next_before")
            var newer = before ?? .max
            for entry in entries {
                guard entry.sequence >= 1, entry.sequence < newer else { throw CoinsMalformed("sequence") }
                newer = entry.sequence
            }
            guard next == nil || next == entries.last?.sequence else { throw CoinsMalformed("next_before") }
            return CoinsLedgerPage(entries: entries, nextBefore: next)
        }
    }

    private static func entry(_ row: CoinsFields) throws -> CoinsLedgerEntry {
        let kind = CoinsLedgerKind(wire: try row.text("kind"))
        let coins = try row.int("coins")
        switch kind {
        case .earn: guard coins > 0 else { throw CoinsMalformed("coins") }
        case .redeem, .reversal: guard coins < 0 else { throw CoinsMalformed("coins") }
        case .unknown: break
        }
        return CoinsLedgerEntry(sequence: try row.long("sequence"), kind: kind, coins: coins, balanceAfter: try row.count("balance_after"),
                                visitId: try row.optionalText("visit_id"), premiumUntil: try row.optionalDate("premium_until"), at: try row.date("at"))
    }

    /// Only the result of exactly this exchange counts as its success.
    static func redemption(_ data: Data, offer: String, operation: String) throws -> CoinsRedemption {
        try read(data) { row in
            guard try row.text("operation_id") == operation, try row.child("offer").text("id") == offer else { throw CoinsMalformed("operation") }
            let until = try row.date("premium_until")
            guard until > (try row.date("redeemed_at")) else { throw CoinsMalformed("premium_until") }
            return CoinsRedemption(balance: try row.count("balance"), premiumUntil: until)
        }
    }

    /// `near` tells whether the request had a position: then, and only then, every station has a distance.
    static func missions(_ data: Data, near: Bool) throws -> MissionList {
        try read(data) { row in
            let today = CoinDay(try row.date("generated_at"))
            let missions = try row.rows("items", limit: missionLimit) { item in try mission(item, near: near, today: today) }
            let coins = try row.has("coins") ? row.count("coins") : nil
            guard coins != 0 else { throw CoinsMalformed("coins") }
            return MissionList(coins: coins, missions: missions)
        }
    }

    private static func mission(_ row: CoinsFields, near: Bool, today: CoinDay) throws -> CommunityMission {
        var pin: (latitude: Double, longitude: Double)?
        if try row.has("coordinates") {
            let point = try row.child("coordinates")
            let latitude = try point.decimal("lat")
            let longitude = try point.decimal("lon")
            guard abs(latitude) <= 90, abs(longitude) <= 180 else { throw CoinsMalformed("coordinates") }
            pin = (latitude, longitude)
        }
        let distance = try row.has("distance_m") ? row.decimal("distance_m") : nil
        guard (distance != nil) == near, (distance ?? 0) >= 0 else { throw CoinsMalformed("distance_m") }
        var last: CoinDay?
        if let text = try row.optionalText("last_price_day") {
            guard let day = CoinDay(iso: text), day <= today else { throw CoinsMalformed("last_price_day") }
            last = day
        }
        return CommunityMission(stationId: try row.text("station_id"), stationName: try row.text("station_name"),
                                latitude: pin?.latitude, longitude: pin?.longitude, distanceMeters: distance, lastPriceOn: last)
    }

    /// Nil for a city without an active station, which the server answers with zeros.
    static func goal(_ data: Data, city: Municipality) throws -> CityGoal? {
        try read(data) { row in
            guard try row.text("municipality_code") == city.ibgeCode, try row.text("state") == city.state.rawValue else { throw CoinsMalformed("city") }
            let stations = try row.count("stations")
            let updated = try row.count("updated")
            let goal = try row.count("goal")
            guard updated <= stations, goal <= stations, (goal == 0) == (stations == 0) else { throw CoinsMalformed("goal") }
            return stations == 0 ? nil : CityGoal(city: city, activeStations: stations, stationsWithPrice: updated, goal: goal)
        }
    }

    /// The place is the order of the answer.
    static func ranking(_ data: Data) throws -> MonthlyRanking {
        try read(data) { row in
            let rows = try row.rows("items", limit: DriverDirectoryRequest.limit) { item -> (visits: Int, driver: CommunityDriver) in
                let visits = try item.count("visits")
                guard visits >= 1 else { throw CoinsMalformed("visits") }
                return (visits, try driver(item, seen: visits))
            }
            guard zip(rows, rows.dropFirst()).allSatisfy({ $0.visits >= $1.visits }),
                  Set(rows.map(\.driver.alias)).count == rows.count else { throw CoinsMalformed("items") }
            let drivers = rows.enumerated().map { MonthlyDriver(place: $0.offset + 1, visits: $0.element.visits, driver: $0.element.driver) }
            return MonthlyRanking(month: try row.month(), drivers: drivers)
        }
    }

    static func guardian(_ data: Data) throws -> StationGuardian? {
        try read(data) { row in
            guard row.isPresent("guardian") else { throw CoinsMalformed("guardian") }
            guard try row.has("guardian") else { return nil }
            let guardian = try row.child("guardian")
            let days = try guardianDays(guardian)
            return StationGuardian(driver: try driver(guardian, seen: days), days: days)
        }
    }

    /// These reads do not say how many prices the driver sent, so `seen`, one price for each visit, is
    /// only a floor. The profile read has the number.
    private static func driver(_ row: CoinsFields, seen: Int) throws -> CommunityDriver {
        try CommunityDriver(alias: row.text("public_alias"), contributions: Int64(seen), hasPhoto: row.flag("has_photo"),
                            publicName: row.optionalText("public_name"))
    }

    static func standing(_ data: Data) throws -> OwnStanding {
        try read(data) { row in
            OwnStanding(
                month: try row.month(), inCity: try area(row.child("city")), inState: try area(row.child("state")),
                inBrazil: try area(row.child("brazil")),
                guardianOf: try row.rows("guardian_of", limit: 50) {
                    OwnGuardianship(stationId: try $0.text("station_id"), stationName: try $0.text("station_name"), days: try guardianDays($0))
                }
            )
        }
    }

    private static func area(_ row: CoinsFields) throws -> AreaStanding {
        let visits = try row.count("visits")
        let place = try row.has("place") ? row.count("place") : nil
        let above = try row.has("visits_above") ? row.count("visits_above") : nil
        if let place, place < 1 || visits == 0 { throw CoinsMalformed("place") }
        if let above {
            guard let place, place > 1, above >= visits else { throw CoinsMalformed("visits_above") }
        }
        return AreaStanding(place: place, visits: visits, visitsOfPlaceAbove: above)
    }

    private static func guardianDays(_ row: CoinsFields) throws -> Int {
        let days = try row.count("days")
        guard (3...31).contains(days) else { throw CoinsMalformed("days") }
        return days
    }

    // MARK: Reading

    private static let reader = CodingUserInfoKey(rawValue: "coins.reader")

    private struct Reader<Value>: @unchecked Sendable {
        let read: (CoinsFields) throws -> Value
    }

    private struct Answer<Value>: Decodable {
        let value: Value

        init(from decoder: Decoder) throws {
            guard let key = CoinsWire.reader, let reader = decoder.userInfo[key] as? Reader<Value> else { throw CoinsMalformed("reader") }
            value = try reader.read(CoinsFields(decoder.container(keyedBy: CoinsFields.Key.self)))
        }
    }

    private static func read<Value>(_ data: Data, _ body: @escaping (CoinsFields) throws -> Value) throws -> Value {
        guard data.count <= maxBytes, let key = reader else { throw CoinsMalformed("size") }
        let decoder = JSONDecoder()
        decoder.userInfo[key] = Reader(read: body)
        return try decoder.decode(Answer<Value>.self, from: data).value
    }
}

/// An answer that this version cannot trust. It names the field and never its value.
struct CoinsMalformed: Error, Equatable {
    let field: String
    init(_ field: String) { self.field = field }
}

/// One JSON object, read by the names of the contract.
struct CoinsFields {
    struct Key: CodingKey {
        let stringValue: String
        var intValue: Int? { nil }
        init(stringValue: String) { self.stringValue = stringValue }
        init?(intValue: Int) { nil }
    }

    /// Every real date of the program is inside; a zero date of the server is not.
    private static let dates = Date(timeIntervalSince1970: 1_577_836_800)...Date(timeIntervalSince1970: 4_102_444_800)

    private let values: KeyedDecodingContainer<Key>
    init(_ values: KeyedDecodingContainer<Key>) { self.values = values }

    func isPresent(_ name: String) -> Bool { values.contains(Key(stringValue: name)) }

    /// Present and not null.
    func has(_ name: String) throws -> Bool { try isPresent(name) && !values.decodeNil(forKey: Key(stringValue: name)) }

    func child(_ name: String) throws -> CoinsFields {
        CoinsFields(try values.nestedContainer(keyedBy: Key.self, forKey: Key(stringValue: name)))
    }

    func rows<Row>(_ name: String, limit: Int, _ read: (CoinsFields) throws -> Row) throws -> [Row] {
        var list = try values.nestedUnkeyedContainer(forKey: Key(stringValue: name))
        var rows: [Row] = []
        while !list.isAtEnd {
            guard rows.count < limit else { throw CoinsMalformed(name) }
            rows.append(try read(CoinsFields(list.nestedContainer(keyedBy: Key.self))))
        }
        return rows
    }

    func texts(_ name: String, limit: Int) throws -> [String] {
        let list = try values.decode([String].self, forKey: Key(stringValue: name))
        guard list.count <= limit else { throw CoinsMalformed(name) }
        return list
    }

    func flag(_ name: String) throws -> Bool { try values.decode(Bool.self, forKey: Key(stringValue: name)) }

    func text(_ name: String) throws -> String {
        guard let text = try optionalText(name) else { throw CoinsMalformed(name) }
        return text
    }

    /// Nil when the server left it out; an empty text says the same.
    func optionalText(_ name: String) throws -> String? {
        let text = try values.decodeIfPresent(String.self, forKey: Key(stringValue: name))
        return text?.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty == false ? text : nil
    }

    func long(_ name: String) throws -> Int64 { try values.decode(Int64.self, forKey: Key(stringValue: name)) }

    func optionalLong(_ name: String) throws -> Int64? { try values.decodeIfPresent(Int64.self, forKey: Key(stringValue: name)) }

    func int(_ name: String) throws -> Int { Int(try values.decode(Int32.self, forKey: Key(stringValue: name))) }

    func count(_ name: String) throws -> Int {
        let number = try int(name)
        guard number >= 0 else { throw CoinsMalformed(name) }
        return number
    }

    func decimal(_ name: String) throws -> Double {
        let number = try values.decode(Double.self, forKey: Key(stringValue: name))
        guard number.isFinite else { throw CoinsMalformed(name) }
        return number
    }

    func date(_ name: String) throws -> Date {
        guard let date = try optionalDate(name) else { throw CoinsMalformed(name) }
        return date
    }

    func optionalDate(_ name: String) throws -> Date? {
        guard let text = try values.decodeIfPresent(String.self, forKey: Key(stringValue: name)) else { return nil }
        guard let millis = LedgerTime.parse(text) else { throw CoinsMalformed(name) }
        let date = Date(timeIntervalSince1970: Double(millis) / 1000)
        guard Self.dates.contains(date) else { throw CoinsMalformed(name) }
        return date
    }

    func month() throws -> CoinMonth {
        guard let month = CoinMonth(iso: try text("month")) else { throw CoinsMalformed("month") }
        return month
    }
}
