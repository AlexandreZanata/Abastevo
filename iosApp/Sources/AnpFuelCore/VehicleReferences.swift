import Foundation
#if canImport(FoundationNetworking)
import FoundationNetworking
#endif

/// A public reference and when this device last confirmed it with the server; nil for the copy shipped with the app.
public struct DatedReference<Value: Equatable & Sendable>: Equatable, Sendable {
    public let value: Value
    public let checkedAt: Date?
}

/// Status, entity tag and body of one public answer.
struct ReferenceAnswer: Sendable {
    let status: Int
    let etag: String?
    let body: Data
}

/// Anonymous read of one public road costs document, kept on disk with its ETag (Android `VehicleReferenceHttpClient`).
/// Nothing about the person or the vehicle travels: the whole document is read and the choice happens on the device.
///
/// `edition` orders the copy shipped with the app against the downloaded one, so an app update never shows data older
/// than what it carries.
public actor VehicleReferenceClient<Value: Equatable & Sendable> {
    typealias Fetch = @Sendable (_ request: URLRequest, _ budget: Int) async throws -> ReferenceAnswer

    private struct Entry {
        let value: Value
        let body: Data
        let etag: String?
        let checkedAt: Date?
    }

    private let url: URL?
    private let file: URL
    private let budget: Int
    private let parse: @Sendable (Data) throws -> Value
    private let bundled: @Sendable () -> Data?
    private let edition: @Sendable (Value) -> String
    private let now: @Sendable () -> Date
    private let fetch: Fetch
    private var current: Entry?
    private var reading: Task<DatedReference<Value>?, Never>?

    init(
        url: URL?, file: URL, budget: Int, parse: @escaping @Sendable (Data) throws -> Value,
        bundled: @escaping @Sendable () -> Data? = { nil }, edition: @escaping @Sendable (Value) -> String = { _ in "" },
        now: @escaping @Sendable () -> Date = { Date() }, fetch: @escaping Fetch
    ) {
        self.url = url
        self.file = file
        self.budget = budget
        self.parse = parse
        self.bundled = bundled
        self.edition = edition
        self.now = now
        self.fetch = fetch
    }

    /// Never touches the network. Nil before the first successful read.
    public func local() -> DatedReference<Value>? { entry().map(Self.dated) }

    /// Nil when the local copy is recent enough or the server could not answer.
    public func refresh() async -> DatedReference<Value>? {
        // Two screens asking at the same time share one read.
        if let reading { return await reading.value }
        let task = Task { await self.read() }
        reading = task
        let result = await task.value
        reading = nil
        return result
    }

    private func read() async -> DatedReference<Value>? {
        let known = entry()
        if let checked = known?.checkedAt {
            let age = now().timeIntervalSince(checked)
            if age >= 0, age < VehicleReferenceRules.maximumAge { return nil }
        }
        guard let url else { return nil }
        var request = URLRequest(url: url, cachePolicy: .reloadIgnoringLocalCacheData)
        request.setValue("application/json", forHTTPHeaderField: "Accept")
        if let etag = known?.etag { request.setValue(etag, forHTTPHeaderField: "If-None-Match") }
        guard let answer = try? await fetch(request, budget) else { return nil }
        if answer.status == 304, let known, known.etag != nil {
            return keep(Entry(value: known.value, body: known.body, etag: known.etag, checkedAt: now()))
        }
        // An unreadable answer never replaces a good copy.
        guard answer.status == 200, answer.body.count <= budget, let value = try? parse(answer.body) else { return nil }
        return keep(Entry(value: value, body: answer.body, etag: answer.etag.flatMap(VehicleReferenceRules.storable), checkedAt: now()))
    }

    private static func dated(_ entry: Entry) -> DatedReference<Value> {
        DatedReference(value: entry.value, checkedAt: entry.checkedAt)
    }

    private func entry() -> Entry? {
        if let current { return current }
        let cached = readCache()
        let shipped = bundled().flatMap { body in
            (try? parse(body)).map { Entry(value: $0, body: body, etag: nil, checkedAt: nil) }
        }
        if let cached, let shipped {
            current = edition(shipped.value) > edition(cached.value) ? shipped : cached
        } else {
            current = cached ?? shipped
        }
        return current
    }

    private func keep(_ entry: Entry) -> DatedReference<Value> {
        current = entry
        // A full disk only costs the offline copy.
        let checked = entry.checkedAt ?? now()
        try? VehicleReferenceRules.write(body: entry.body, etag: entry.etag, checkedAt: checked, to: file)
        return Self.dated(entry)
    }

    private func readCache() -> Entry? {
        guard let stored = VehicleReferenceRules.read(file, budget: budget), let value = try? parse(stored.body) else { return nil }
        return Entry(value: value, body: stored.body, etag: stored.etag, checkedAt: stored.checkedAt)
    }
}

enum VehicleReferenceRules {
    static let maximumAge: TimeInterval = 60 * 60
    private static let maximumEtag = 200
    private static let headerBytes = 256

    static func storable(_ etag: String) -> String? {
        !etag.isEmpty && etag.utf16.count <= maximumEtag
            && !etag.unicodeScalars.contains(where: CharacterSet.controlCharacters.contains) ? etag : nil
    }

    static func file(_ name: String, origin: String, directory: URL) -> URL {
        // Two servers never share a copy: the origin takes part in the file name.
        let host = String(origin.map { $0.isLetter || $0.isNumber ? $0 : "-" })
        return directory.appendingPathComponent("road-costs", isDirectory: true).appendingPathComponent("\(name)-\(host).cache")
    }

    /// One line with the time in milliseconds, one with the ETag, then the document exactly as it arrived.
    static func write(body: Data, etag: String?, checkedAt: Date, to file: URL) throws {
        let folder = file.deletingLastPathComponent()
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        var data = Data("\(Int64((checkedAt.timeIntervalSince1970 * 1_000).rounded()))\n\(etag ?? "")\n".utf8)
        data.append(body)
        try data.write(to: file, options: .atomic)
        var url = folder
        var values = URLResourceValues()
        values.isExcludedFromBackup = true
        try? url.setResourceValues(values)
    }

    static func read(_ file: URL, budget: Int) -> (body: Data, etag: String?, checkedAt: Date)? {
        guard let size = try? file.resourceValues(forKeys: [.fileSizeKey]).fileSize, size <= budget + headerBytes,
              let data = try? Data(contentsOf: file), let first = data.firstIndex(of: 10),
              let second = data[data.index(after: first)...].firstIndex(of: 10),
              let millis = Int64(String(decoding: data[..<first], as: UTF8.self)) else { return nil }
        let etag = String(decoding: data[data.index(after: first)..<second], as: UTF8.self)
        return (Data(data[data.index(after: second)...]), etag.isEmpty ? nil : etag, Date(timeIntervalSince1970: Double(millis) / 1_000))
    }
}

/// B-BR-ROAD-07/10/11 public references, read anonymously and free for everyone (B-BR-ROAD-12).
/// Keep one instance per API origin: the clients share their reads.
public struct VehicleReferences: Sendable {
    public let fuelEconomy: VehicleReferenceClient<FuelEconomyCatalog>
    public let homeEnergy: VehicleReferenceClient<HomeEnergyReference>
    public let motorOils: VehicleReferenceClient<MotorOilReport>

    /// `shippedFuelEconomy` reads the copy of the Inmetro table inside the app, for a first run without network.
    public init(
        environment: ApiEnvironment, directory: URL = IosLocalStore.defaultDirectory(),
        shippedFuelEconomy: @escaping @Sendable () -> Data? = { VehicleReferences.shipped("vehicles") }
    ) {
        let http = AbastevoHttpClient(environment: environment).session
        let fetch: @Sendable (URLRequest, Int) async throws -> ReferenceAnswer = { request, budget in
            let (stream, response) = try await http.bytes(for: request, delegate: RedirectRefusal())
            guard let answer = response as? HTTPURLResponse else { throw HttpClientError.unavailable }
            let etag = answer.value(forHTTPHeaderField: "ETag")
            guard answer.statusCode == 200 else { return ReferenceAnswer(status: answer.statusCode, etag: etag, body: Data()) }
            var body = Data()
            for try await byte in stream {
                guard body.count < budget else { throw HttpClientError.oversizedResponse }
                body.append(byte)
            }
            return ReferenceAnswer(status: 200, etag: etag, body: body)
        }
        func file(_ name: String) -> URL { VehicleReferenceRules.file(name, origin: environment.origin, directory: directory) }
        fuelEconomy = VehicleReferenceClient(
            url: environment.join("/v1/road-costs/vehicles"), file: file("vehicles"), budget: 4 * 1_024 * 1_024,
            parse: { try VehicleReferenceJson.vehicles($0) }, bundled: shippedFuelEconomy, edition: { $0.edition }, fetch: fetch
        )
        homeEnergy = VehicleReferenceClient(
            url: environment.join("/v1/road-costs/energy"), file: file("energy"), budget: 512 * 1_024,
            parse: { try VehicleReferenceJson.energy($0) }, fetch: fetch
        )
        motorOils = VehicleReferenceClient(
            url: environment.join("/v1/road-costs/motor-oils"), file: file("motor-oils"), budget: 2 * 1_024 * 1_024,
            parse: { try VehicleReferenceJson.motorOils($0) }, fetch: fetch
        )
    }

    /// The same catalog Android ships, `data/src/main/assets/road-costs/NAME.seed`, copied into the app bundle.
    public static func shipped(_ name: String, bundle: Bundle = .main) -> Data? {
        bundle.url(forResource: name, withExtension: "seed").flatMap { try? Data(contentsOf: $0) }
    }
}

/// Decoders of the road costs contract (docs/product/road-costs.md). A document of another format is refused; an
/// unreadable row is left out, never repaired.
enum VehicleReferenceJson {
    static func vehicles(_ data: Data) throws -> FuelEconomyCatalog {
        let root = try Row.document(data, format: "abastevo.fuel-economy-v1")
        let edition = try root.text("edition")
        let vehicles = try root.rows("vehicles", limit: 20_000) { row -> FuelEconomyModel in
            guard let propulsion = ModelPropulsion(rawValue: try row.text("propulsion")),
                  let fuel = ModelFuel(rawValue: try row.text("fuel")) else { throw HttpClientError.invalidJson }
            let model = FuelEconomyModel(
                id: try row.text("id"), category: try row.textOrNil("category") ?? "", brand: try row.text("brand"),
                model: try row.text("model"), version: try row.textOrNil("version") ?? "",
                engine: try row.textOrNil("engine") ?? "", transmission: try row.textOrNil("transmission") ?? "",
                propulsion: propulsion, fuel: fuel, ethanolCity: try row.intOrNil("ethanol_city"),
                ethanolHighway: try row.intOrNil("ethanol_highway"), gasolineCity: try row.intOrNil("gasoline_city"),
                gasolineHighway: try row.intOrNil("gasoline_highway"), mjKm: try row.intOrNil("mj_km"),
                rangeKm: try row.intOrNil("range_km")
            )
            // An impossible value refuses the row instead of being offered.
            _ = try model.consumption(edition: edition)
            return model
        }
        guard !vehicles.isEmpty else { throw HttpClientError.invalidJson }
        var seen: Set<String> = []
        return FuelEconomyCatalog(
            edition: edition, sourceUrl: try root.httpsOrNil("source_url"), vehicles: vehicles.filter { seen.insert($0.id).inserted }
        )
    }

    static func energy(_ data: Data) throws -> HomeEnergyReference {
        let root = try Row.document(data, format: "abastevo.home-energy-v1")
        let flagRow = try root.object("flag")
        let month = try flagRow.text("month")
        guard isDay(month + "-01") else { throw HttpClientError.invalidJson }
        let flag = EnergyFlag(name: try flagRow.text("name"), month: month, surchargeE4: try flagRow.count("surcharge_e4", 0...100_000))
        let distributors = try root.rows("distributors", limit: 1_000) { row in
            EnergyDistributor(
                id: try row.text("id"), name: try row.text("name"), cnpj: try row.textOrNil("cnpj"),
                kwhE4: try row.count("kwh_e4", HomeChargingRule.billRange), validFrom: try row.dayOrNil("valid_from"),
                validTo: try row.dayOrNil("valid_to"), act: try row.textOrNil("act")
            )
        }
        guard !distributors.isEmpty else { throw HttpClientError.invalidJson }
        var seen: Set<String> = []
        let ordered = distributors.filter { seen.insert($0.id).inserted }
            .map { (key: SearchKey.of($0.name), row: $0) }
            .sorted { ($0.key, $0.row.id) < ($1.key, $1.row.id) }
        return HomeEnergyReference(flag: flag, distributors: ordered.map(\.row))
    }

    static func motorOils(_ data: Data) throws -> MotorOilReport {
        let root = try Row.document(data, format: "abastevo.motor-oils-v1")
        let years = try root.rows("years", limit: 100) { row -> MotorOilYear in
            let sample = try row.sample()
            return MotorOilYear(year: try row.count("year", 1990...2100), samples: sample.total, nonconforming: sample.bad)
        }
        let brands = try root.rows("brands", limit: 5_000) { row -> MotorOilBrand in
            let sample = try row.sample()
            return MotorOilBrand(
                brand: try row.text("brand"), holder: try row.textOrNil("holder"), samples: sample.total,
                nonconforming: sample.bad, lastYear: try row.intOrNil("last_year")
            )
        }
        let failures = try root.rows("recent_nonconforming", limit: 5_000) { row in
            NonconformingOil(
                brand: try row.text("brand"), holder: try row.textOrNil("holder"), grade: try row.textOrNil("grade"),
                level: try row.textOrNil("level"), batch: try row.textOrNil("batch"), bulletin: try row.textOrNil("bulletin"),
                year: try row.intOrNil("year"), summary: try row.textOrNil("summary", limit: 2_000)
            )
        }
        guard !years.isEmpty, !brands.isEmpty else { throw HttpClientError.invalidJson }
        return MotorOilReport(years: years.sorted { $0.year > $1.year }, brands: brands, recentNonconforming: failures)
    }

    /// A real calendar day written as `YYYY-MM-DD`.
    static func isDay(_ text: String) -> Bool {
        guard text.range(of: "^[0-9]{4}-[0-9]{2}-[0-9]{2}$", options: .regularExpression) != nil else { return false }
        let parts = text.split(separator: "-").compactMap { Int($0) }
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = TimeZone(secondsFromGMT: 0) ?? calendar.timeZone
        let day = DateComponents(year: parts[0], month: parts[1], day: parts[2])
        guard let date = calendar.date(from: day) else { return false }
        return calendar.dateComponents([.year, .month, .day], from: date) == day
    }

    /// One JSON object read with the strictness of Android's decoder: a number written as text is not a number.
    struct Row {
        private let fields: [String: Any]

        static func document(_ data: Data, format: String) throws -> Row {
            guard let fields = try JSONSerialization.jsonObject(with: data) as? [String: Any],
                  fields["format"] as? String == format else { throw HttpClientError.invalidJson }
            return Row(fields: fields)
        }

        func object(_ key: String) throws -> Row {
            guard let value = fields[key] as? [String: Any] else { throw HttpClientError.invalidJson }
            return Row(fields: value)
        }

        func rows<Value>(_ key: String, limit: Int, read: (Row) throws -> Value) throws -> [Value] {
            guard let list = fields[key] as? [Any], list.count <= limit else { throw HttpClientError.invalidJson }
            return list.compactMap { item in (item as? [String: Any]).flatMap { try? read(Row(fields: $0)) } }
        }

        func text(_ key: String, limit: Int = 300) throws -> String {
            guard let value = try textOrNil(key, limit: limit) else { throw HttpClientError.invalidJson }
            return value
        }

        func textOrNil(_ key: String, limit: Int = 300) throws -> String? {
            guard let value = (fields[key] as? String)?.trimmingCharacters(in: .whitespacesAndNewlines), !value.isEmpty else {
                return nil
            }
            guard value.utf16.count <= limit else { throw HttpClientError.invalidJson }
            return value
        }

        func intOrNil(_ key: String) throws -> Int? {
            guard let value = fields[key], !(value is NSNull) else { return nil }
            guard let number = value as? NSNumber, !["c", "B", "d", "f"].contains(String(cString: number.objCType)),
                  let whole = Int(exactly: number.int64Value), (-1_000_000_000...1_000_000_000).contains(whole) else {
                throw HttpClientError.invalidJson
            }
            return whole
        }

        func count(_ key: String, _ range: ClosedRange<Int> = 0...1_000_000_000) throws -> Int {
            guard let value = try intOrNil(key), range.contains(value) else { throw HttpClientError.invalidJson }
            return value
        }

        func sample() throws -> (total: Int, bad: Int) {
            let total = try count("samples")
            return (total, try count("nonconforming", 0...total))
        }

        func dayOrNil(_ key: String) throws -> String? {
            guard let day = try textOrNil(key) else { return nil }
            guard VehicleReferenceJson.isDay(day) else { throw HttpClientError.invalidJson }
            return day
        }

        func httpsOrNil(_ key: String) throws -> URL? {
            guard let text = try textOrNil(key, limit: 500), let url = URL(string: text),
                  url.scheme?.lowercased() == "https", url.host?.isEmpty == false else { return nil }
            return url
        }
    }
}
