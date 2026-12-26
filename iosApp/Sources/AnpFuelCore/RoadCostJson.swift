import Foundation

/// Reads the contract of docs/product/road-costs.md. Swift port of Android `RoadCostJson.kt`. The list itself is
/// required; inside it, what is missing or unknown stays missing and never becomes a price.
/// Zero postfix unwrap operators anywhere in this file.
public enum RoadCostJson {
    public struct Refused: Error, Equatable {}

    typealias Row = [String: Any]

    private static let maxText = 1_024
    private static let maxCount: Int64 = 100_000_000

    public static func tolls(_ body: Data) throws -> TollCatalog {
        let root = try object(body)
        let tolls = try list(root, "tolls").compactMap { ($0 as? Row).flatMap(toll) }
        // B-BR-ROAD-01: Brazil always has tolls, so an empty list is a failure of the source.
        guard !tolls.isEmpty else { throw Refused() }
        return TollCatalog(generatedOn: day(root, "generated_on"), attribution: text(root, "attribution"), tolls: tolls)
    }

    public static func operators(_ body: Data) throws -> RoadOperatorDirectory {
        let root = try object(body)
        let emergency = (root["emergency"] as? [Any] ?? []).compactMap { value -> RoadEmergencyContact? in
            guard let row = value as? Row, let name = text(row, "name"), let number = phone(row, "number") else { return nil }
            return RoadEmergencyContact(name: name, number: number)
        }
        return RoadOperatorDirectory(
            generatedOn: day(root, "generated_on"),
            operators: try list(root, "operators").compactMap { ($0 as? Row).flatMap(roadOperator) },
            emergency: emergency,
            freeFlowDueDays: count(root, "free_flow_due_days").map { Int($0) }
        )
    }

    public static func cities(_ body: Data) throws -> [RoadCity] {
        try list(try object(body), "cities").compactMap { value in
            guard let row = value as? [Any], row.count >= 3, let ibge = row[0] as? String, isIbge(ibge),
                  let name = row[1] as? String, !isBlank(name), let uf = row[2] as? String, !isBlank(uf) else { return nil }
            return RoadCity(ibge: ibge, name: name, uf: uf)
        }
    }

    public static func trip(_ body: Data) throws -> RoadTrip {
        let root = try object(body)
        guard let distance = integer(root["distance_m"]), distance > 0 else { throw Refused() }
        return RoadTrip(
            from: try city(root["from"]), to: try city(root["to"]), distanceMeters: distance,
            durationSeconds: count(root, "duration_s") ?? 0, roads: texts(root, "roads"), ufs: texts(root, "ufs"),
            tolls: try list(root, "tolls").compactMap { ($0 as? Row).flatMap(toll) }
        )
    }

    /// Date of a payload, so two copies compare without a full parse; the key can be anywhere in it.
    public static func generatedOn(_ body: Data) -> String? {
        let key = Data("\"generated_on\"".utf8)
        var from = body.startIndex
        while let found = body.range(of: key, in: from..<body.endIndex) {
            var index = skipSpaces(body, from: found.upperBound)
            from = found.upperBound
            guard index < body.endIndex, body[index] == UInt8(ascii: ":") else { continue }
            index = skipSpaces(body, from: body.index(after: index))
            guard index < body.endIndex, body[index] == UInt8(ascii: "\""),
                  body.distance(from: index, to: body.endIndex) > 11 else { continue }
            let start = body.index(after: index)
            let end = body.index(start, offsetBy: 10)
            guard body[end] == UInt8(ascii: "\"") else { continue }
            return validDay(String(decoding: body[start..<end], as: UTF8.self))
        }
        return nil
    }

    static func isIbge(_ value: String) -> Bool {
        value.utf8.count == 7 && value.utf8.allSatisfy { (48...57).contains($0) }
    }

    // MARK: - Rows

    private static func toll(_ row: Row) -> Toll? {
        guard let latitude = coordinate(row["lat"], 90), let longitude = coordinate(row["lon"], 180),
              let id = text(row, "id") else { return nil }
        return Toll(
            id: id, name: text(row, "name") ?? "",
            kind: text(row, "kind") == TollKind.freeFlow.rawValue ? .freeFlow : .plaza,
            latitude: latitude, longitude: longitude, points: points(row["points"]),
            operatorName: text(row, "operator"), operatorId: text(row, "operator_id"), road: text(row, "road"),
            uf: text(row, "uf"),
            prices: TollPrices(car: count(row, "car"), moto: count(row, "moto"), axle: count(row, "axle")),
            weekendPrices: TollPrices(
                car: count(row, "car_weekend"), moto: count(row, "moto_weekend"), axle: count(row, "axle_weekend")
            ),
            priceSource: text(row, "price_source"), priceDate: day(row, "price_date"),
            priceStatus: status(text(row, "price_status")), byDistance: flag(row, "by_distance")
        )
    }

    /// A status this version does not know is shown as not confirmed, never as official.
    private static func status(_ value: String?) -> TollPriceStatus {
        guard let value else { return .unknown }
        return TollPriceStatus(rawValue: value) ?? .unconfirmed
    }

    private static func points(_ value: Any?) -> [TollPoint] {
        (value as? [Any] ?? []).compactMap { item in
            guard let row = item as? [Any], row.count >= 2, let latitude = coordinate(row[0], 90),
                  let longitude = coordinate(row[1], 180) else { return nil }
            let bearing = (row.count > 2 ? number(row[2]) : nil)
                .flatMap { $0.doubleValue.isFinite ? $0.intValue : nil }
                .flatMap { (0...360).contains($0) ? $0 : nil }
            return TollPoint(latitude: latitude, longitude: longitude, bearing: bearing)
        }
    }

    private static func roadOperator(_ row: Row) -> RoadOperator? {
        guard let id = text(row, "id"), let name = text(row, "name") else { return nil }
        return RoadOperator(
            id: id, name: name, phone: phone(row, "phone"), whatsapp: phone(row, "whatsapp"), site: link(row, "site"),
            freeFlow: flag(row, "free_flow"), paymentUrl: link(row, "payment_url"), sourceUrl: link(row, "source_url"),
            checkedOn: day(row, "checked_on")
        )
    }

    private static func city(_ value: Any?) throws -> RoadCity {
        guard let row = value as? Row, let ibge = row["ibge"] as? String, let name = row["name"] as? String,
              let uf = row["uf"] as? String else { throw Refused() }
        return RoadCity(ibge: ibge, name: name, uf: uf)
    }

    // MARK: - Fields

    private static func object(_ body: Data) throws -> Row {
        guard let root = (try? JSONSerialization.jsonObject(with: body)) as? Row else { throw Refused() }
        return root
    }

    private static func list(_ row: Row, _ key: String) throws -> [Any] {
        guard let rows = row[key] as? [Any] else { throw Refused() }
        return rows
    }

    private static func text(_ row: Row, _ key: String) -> String? {
        guard let value = (row[key] as? String)?.trimmingCharacters(in: .whitespacesAndNewlines),
              !value.isEmpty, value.utf16.count <= maxText else { return nil }
        return value
    }

    private static func texts(_ row: Row, _ key: String) -> [String] {
        (row[key] as? [Any] ?? []).compactMap { $0 as? String }.filter { !isBlank($0) }
    }

    /// JSON `true` also arrives as a number object; it is never a value here.
    private static func number(_ value: Any?) -> NSNumber? {
        guard let number = value as? NSNumber else { return nil }
        let type = String(cString: number.objCType)
        return type == "c" || type == "B" ? nil : number
    }

    private static func integer(_ value: Any?) -> Int64? {
        guard let number = number(value) else { return nil }
        let type = String(cString: number.objCType)
        return type == "d" || type == "f" ? nil : number.int64Value
    }

    private static func count(_ row: Row, _ key: String) -> Int64? {
        integer(row[key]).flatMap { (0...maxCount).contains($0) ? $0 : nil }
    }

    private static func coordinate(_ value: Any?, _ limit: Double) -> Double? {
        number(value).map(\.doubleValue).flatMap { (-limit...limit).contains($0) ? $0 : nil }
    }

    private static func flag(_ row: Row, _ key: String) -> Bool { row[key] as? Bool ?? false }

    private static func phone(_ row: Row, _ key: String) -> String? {
        text(row, key).flatMap { value in
            let dialable = Set("0123456789+*# ()-")
            return (3...24).contains(value.count) && value.allSatisfy(dialable.contains) ? value : nil
        }
    }

    private static func link(_ row: Row, _ key: String) -> String? {
        text(row, key).flatMap { $0.hasPrefix("https://") ? $0 : nil }
    }

    private static func day(_ row: Row, _ key: String) -> String? { text(row, key).flatMap(validDay) }

    private static func validDay(_ value: String) -> String? { AnpCalendar.parseIsoDay(value) == nil ? nil : value }

    private static func isBlank(_ value: String) -> Bool {
        value.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
    }

    private static func skipSpaces(_ body: Data, from start: Data.Index) -> Data.Index {
        var index = start
        while index < body.endIndex, [0x20, 0x09, 0x0A, 0x0D].contains(body[index]) { index = body.index(after: index) }
        return index
    }
}
