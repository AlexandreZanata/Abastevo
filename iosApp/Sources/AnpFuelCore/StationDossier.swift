import Foundation

/// A survey CNPJ is a legacy reference, not a canonical Directory or contribution ID.
public enum StationDossierIdentity: Equatable, Hashable, Sendable {
    case canonical(String)
    case legacyCNPJ(String)

    public static func from(_ station: StationRecord) -> Self? {
        if CommunityWire.isUuid(station.id) { return .canonical(station.id.lowercased()) }
        guard let cnpj = BrazilianCNPJ.normalized(station.cnpj) else { return nil }
        return .legacyCNPJ(cnpj)
    }

    var path: String? {
        switch self {
        case .canonical(let id):
            guard CommunityWire.isUuid(id) else { return nil }
            return "/v1/stations/" + id.lowercased()
        case .legacyCNPJ(let cnpj):
            guard BrazilianCNPJ.normalized(cnpj) == cnpj else { return nil }
            return "/v1/stations/by-cnpj/" + cnpj
        }
    }

    func admits(id: String, cnpj: String?) -> Bool {
        switch self {
        case .canonical(let expected): return id.caseInsensitiveCompare(expected) == .orderedSame
        case .legacyCNPJ(let expected): return cnpj == expected
        }
    }
}

public enum StationDossierAddressSource: String, Codable, Sendable {
    case anp, rfb, osm, cnefe, municipality

    public var isApproximate: Bool { self != .anp }
}

public struct StationRegistryAnchor: Decodable, Sendable {
    public let source: String
    public let displayName: String
    public let municipalityCode: String?
    public let state: String?
    public let finishedAt: String?

    public var finishedDate: Date? { finishedAt.flatMap(AbastevoHttpClient.readIsoDate) }
}

/// Directory-owned identity and admitted provenance, without inferring authorization or ownership.
public struct StationDossier: Sendable {
    public let station: StationRecord
    public let legalName: String?
    public let addressSource: StationDossierAddressSource?
    public let locationQuality: String
    public let revisionId: String?
    public let officialAnchor: StationRegistryAnchor?
    public let state: BrazilianState?

    public var secondaryLegalName: String? { Self.secondaryLegalName(legalName, displayName: station.name) }

    /// The legal name when it says something the displayed name does not.
    static func secondaryLegalName(_ legalName: String?, displayName: String) -> String? {
        guard let legalName, !legalName.isEmpty else { return nil }
        let normalized: (String) -> String = { value in
            value.split(whereSeparator: \.isWhitespace).joined(separator: " ")
        }
        return normalized(legalName).caseInsensitiveCompare(normalized(displayName)) == .orderedSame ? nil : legalName
    }
}

private struct StationDossierWire: Decodable {
    struct Point: Decodable {
        let lat: Double
        let lon: Double
    }

    struct Address: Decodable {
        private struct Key: CodingKey {
            let stringValue: String
            let intValue: Int? = nil

            init?(intValue: Int) { return nil }
            init?(stringValue: String) { self.stringValue = stringValue }
        }

        let fields: [String: String]

        init(from decoder: Decoder) throws {
            let values = try decoder.container(keyedBy: Key.self)
            var fields: [String: String] = [:]
            for key in values.allKeys {
                if let value = try? values.decode(String.self, forKey: key) {
                    fields[key.stringValue] = value
                }
            }
            self.fields = fields
        }
    }

    let stationId: String
    let displayName: String
    let legalName: String?
    let addressSource: String?
    let address: Address?
    let cnpjNormalized: String?
    let municipalityCode: String?
    let state: String?
    let locationQuality: String
    let coordinates: Point?
    let currentRevisionId: String?
    let official: StationRegistryAnchor?
}

public enum StationDossierAddress {
    private static let placeholders = [
        "NULL", "N/A", "NAO INFORMADO", "NÃO INFORMADO", "SEM ENDERECO", "SEM ENDEREÇO", "SN", "S/N",
    ]
    private static let coordinatePair = #"^[-+]?[0-9]{1,3}(?:[.,][0-9]+)?\s*[,;/]\s*[-+]?[0-9]{1,3}(?:[.,][0-9]+)?$"#
    private static let coordinateLabels = #"\b(?:lat(?:itude)?|lon(?:gitude)?|lng|gps|geo)\b"#
    private static let municipalityCode = #"^[0-9]{7}(?:\s*/\s*[a-z]{2})?$"#

    private static func coordinates(_ value: String) -> Bool {
        if value.range(of: coordinatePair, options: .regularExpression) != nil { return true }
        let withoutLabels = value.replacingOccurrences(of: coordinateLabels, with: "", options: [.regularExpression, .caseInsensitive])
        return withoutLabels != value && withoutLabels.contains(where: \.isNumber)
            && !withoutLabels.contains(where: \.isLetter)
    }

    private static func validText(_ value: String) -> Bool {
        value.contains(where: \.isLetter)
            && value.rangeOfCharacter(from: .controlCharacters) == nil
            && !coordinates(value)
            && value.range(of: municipalityCode, options: [.regularExpression, .caseInsensitive]) == nil
            && !placeholders.contains(value.uppercased())
    }

    /// Use only textual allowlisted components. Do not use an IBGE number as a city name or a GPS point as an address.
    public static func line(_ fields: [String: String], state: BrazilianState?) -> String {
        func first(_ keys: [String], valid: (String) -> Bool = StationDossierAddress.validText) -> String? {
            keys.lazy.compactMap { fields[$0]?.trimmingCharacters(in: .whitespacesAndNewlines) }.first(where: valid)
        }
        let city = first(["municipio", "municipalityName", "municipality", "city"])
        let uf = fields["uf"].flatMap { BrazilianState(rawValue: $0.trimmingCharacters(in: .whitespaces).uppercased()) } ?? state
        let locality = city.map { name in uf.map { name + "/" + $0.rawValue } ?? name }
        let street = first(["street", "logradouro"])
        let number = first(["number", "numero"]) { value in
            !value.isEmpty && value.rangeOfCharacter(from: .controlCharacters) == nil
                && !coordinates(value) && value.caseInsensitiveCompare("null") != .orderedSame
        }
        let streetLine = street.map { value in [value, number].compactMap { $0 }.joined(separator: ", ") }
            ?? first(["raw", "endereco"])
        guard let streetLine else { return locality ?? "" }
        let district = first(["district", "bairro"])
        let area = [district, locality].compactMap { $0 }.joined(separator: ", ")
        return area.isEmpty ? streetLine : streetLine + " – " + area
    }
}

public enum StationDossierCommunityAvailability: String, Decodable, Sendable {
    case available = "AVAILABLE"
    case disputed = "DISPUTED"
    case unknown = "UNKNOWN"
}

public struct StationDossierCommunityPrice: Decodable, Sendable {
    public let source: String
    public let availability: StationDossierCommunityAvailability
    public let amountMilliBrl: Int64?
    public let currency: String
    public let confidence: String
    public let freshness: String
    public let independentSupporters: Int64
    public let confirmationCount: Int64
    public let representativeObservationId: String?
    public let lastObservationReceivedAt: String?
    public let expiresAt: String?
    public let algorithmVersion: String
    public let projectionVersion: Int64

    public var receivedDate: Date? { lastObservationReceivedAt.flatMap(AbastevoHttpClient.readIsoDate) }
    public var expiryDate: Date? { expiresAt.flatMap(AbastevoHttpClient.readIsoDate) }

    public func amount(at now: Date) -> Int64? {
        guard availability == .available, freshness == "FRESH" || freshness == "AGING",
              let amountMilliBrl, let expiry = expiryDate,
              now < expiry else { return nil }
        return amountMilliBrl
    }

    func isAdmitted() -> Bool {
        guard source == "COMMUNITY", currency == "BRL",
              independentSupporters >= 0, confirmationCount >= 0,
              !algorithmVersion.isEmpty, projectionVersion > 0,
              representativeObservationId.map(CommunityWire.isUuid) ?? true,
              lastObservationReceivedAt.map({ AbastevoHttpClient.readIsoDate($0) != nil }) ?? true,
              expiresAt.map({ AbastevoHttpClient.readIsoDate($0) != nil }) ?? true else {
            return false
        }
        if availability == .available {
            guard let amountMilliBrl else { return false }
            return (PortableMoney.minMilli...PortableMoney.maxMilli).contains(amountMilliBrl)
        }
        return amountMilliBrl == nil
    }
}

public struct StationDossierPrices: Sendable {
    public let official: [OfficialStationPrice]
    public let community: [FuelProduct: StationDossierCommunityPrice]
}

public enum StationDossierCodec {
    public static func identity(_ data: Data, expected: StationDossierIdentity) throws -> StationDossier {
        let row = try AbastevoHttpClient.publicDecoder().decode(StationDossierWire.self, from: data)
        let name = row.displayName.trimmingCharacters(in: .whitespacesAndNewlines)
        guard CommunityWire.isUuid(row.stationId), !name.isEmpty,
              expected.admits(id: row.stationId, cnpj: row.cnpjNormalized),
              row.currentRevisionId.map(CommunityWire.isUuid) ?? true else {
            throw HttpClientError.invalidJson
        }
        if let point = row.coordinates, !(-90...90).contains(point.lat) || !(-180...180).contains(point.lon) {
            throw HttpClientError.invalidJson
        }
        let candidateTier = CoordinatePinTier(rawValue: row.locationQuality)
        let point = candidateTier?.allowsMapPin == true ? row.coordinates : nil

        let state = row.state.flatMap(BrazilianState.init(rawValue:))
        let record = StationRecord(
            id: row.stationId.lowercased(), cnpj: row.cnpjNormalized ?? "", name: name, brand: "",
            address: StationDossierAddress.line(row.address?.fields ?? [:], state: state), neighborhood: "",
            municipalityCode: row.municipalityCode ?? "",
            latitude: point?.lat ?? 0, longitude: point?.lon ?? 0,
            pinTier: point == nil ? .cityCentroid : candidateTier ?? .cityCentroid,
            officialPricesMilli: [:], officialDateLabel: "", communityObservations: []
        )
        let anchor = row.official.flatMap { $0.source.isEmpty ? nil : $0 }
        return StationDossier(
            station: record, legalName: row.legalName?.trimmingCharacters(in: .whitespacesAndNewlines),
            addressSource: row.addressSource.flatMap(StationDossierAddressSource.init(rawValue:)),
            locationQuality: row.locationQuality, revisionId: row.currentRevisionId,
            officialAnchor: anchor, state: state
        )
    }

    public static func prices(_ data: Data, stationId: String) throws -> StationDossierPrices {
        struct Group: Decodable {
            struct Condition: Decodable { let kind: String }
            let stationId: String
            let fuelProduct: String
            let unit: String
            let condition: Condition
            let community: StationDossierCommunityPrice?
        }
        struct Page: Decodable { let items: [Group] }

        let page = try AbastevoHttpClient.publicDecoder().decode(Page.self, from: data)
        let official = try AbastevoHttpClient.decodeOfficialPrices(data, stationId: stationId)
        var community: [FuelProduct: StationDossierCommunityPrice] = [:]
        for group in page.items {
            guard group.stationId == stationId,
                  let product = FuelProduct.fromWireCode(group.fuelProduct), product.unitWire == group.unit,
                  group.condition.kind == "STANDARD" else {
                throw HttpClientError.invalidJson
            }
            guard let projection = group.community else { continue }
            guard projection.isAdmitted(), community[product] == nil else { throw HttpClientError.invalidJson }
            community[product] = projection
        }
        guard official.allSatisfy({ (PortableMoney.minMilli...PortableMoney.maxMilli).contains($0.amountMilli) }) else {
            throw HttpClientError.invalidJson
        }
        return StationDossierPrices(official: official, community: community)
    }

    static func searchQuery(
        in municipality: Municipality, query: String, cursor: String?, pageSize: Int
    ) throws -> [URLQueryItem] {
        guard query == normalizedSearch(query), !query.isEmpty, (1...100).contains(pageSize),
              cursor.map({ !$0.isEmpty && $0.utf8.count <= 4_096 }) ?? true else {
            throw HttpClientError.invalidRequest
        }
        var items = [
            URLQueryItem(name: "state", value: municipality.state.rawValue),
            URLQueryItem(name: "municipality_code", value: municipality.ibgeCode),
            URLQueryItem(name: "limit", value: String(pageSize)),
            URLQueryItem(name: "q", value: query),
        ]
        if let cursor { items.append(URLQueryItem(name: "cursor", value: cursor)) }
        return items
    }

    public static func normalizedSearch(_ raw: String) -> String {
        let clean = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        guard clean.unicodeScalars.count >= 2 else { return "" }
        return String(String.UnicodeScalarView(clean.unicodeScalars.prefix(100)))
            .trimmingCharacters(in: .whitespacesAndNewlines)
    }
}

extension AbastevoHttpClient {
    public func fetchStationDossier(_ identity: StationDossierIdentity) async throws -> StationDossier {
        guard let path = identity.path else { throw HttpClientError.invalidRequest }
        let data = try await publicRead(path: path, preserveHttpErrors: true)
        return try StationDossierCodec.identity(data, expected: identity)
    }

    public func fetchStationDossierPrices(stationId: String) async throws -> StationDossierPrices {
        guard CommunityWire.isUuid(stationId) else { throw HttpClientError.invalidRequest }
        let id = stationId.lowercased()
        let data = try await publicRead(path: "/v1/stations/\(id)/prices", preserveHttpErrors: true)
        return try StationDossierCodec.prices(data, stationId: id)
    }

    public func searchStationDirectory(
        in municipality: Municipality, query: String, cursor: String? = nil, pageSize: Int = 20
    ) async throws -> StationDirectoryPage {
        let items = try StationDossierCodec.searchQuery(in: municipality, query: query, cursor: cursor, pageSize: pageSize)
        let data = try await publicRead(path: "/v1/stations", query: items, preserveHttpErrors: true)
        let page = try Self.decodeStations(data, in: municipality)
        guard page.stations.count <= pageSize,
              page.nextCursor.map({ !$0.isEmpty && $0.utf8.count <= 4_096 }) ?? true else {
            throw HttpClientError.invalidJson
        }
        return page
    }
}

public enum MapStationSource: String, Hashable, Sendable {
    case anp = "ANP"
    case community = "COMMUNITY"
}

/// Station dossier groups carry STANDARD prices only. Never mix sources, fuels or survey weeks.
public struct MapStationPrice: Sendable {
    public let amountMilli: Int64
    public let observedDay: String?
    public let week: AnpSurveyWeekRef?

    public static func official(
        _ rows: [OfficialStationPrice], product: FuelProduct, week: AnpSurveyWeekRef?
    ) -> Self? {
        rows.compactMap { row -> Self? in
            guard row.product == product,
                  (PortableMoney.minMilli...PortableMoney.maxMilli).contains(row.amountMilli),
                  let survey = AnpSurveyWeekRef(startIso: row.surveyStart, endIso: row.surveyEnd),
                  week == nil || survey == week, AnpCalendar.parseIsoDay(row.collectedOn) != nil,
                  (survey.startIso...survey.endIso).contains(row.collectedOn) else { return nil }
            return Self(amountMilli: row.amountMilli, observedDay: row.collectedOn, week: survey)
        }.max { ($0.observedDay ?? "") < ($1.observedDay ?? "") }
    }

    /// Downloaded records may lack a collection date. Keep it unknown even when the week is known.
    public static func downloaded(
        _ rows: [AnpStationWeekPrice], product: FuelProduct, week: AnpSurveyWeekRef
    ) -> Self? {
        rows.compactMap { row -> Self? in
            guard row.product == product, (PortableMoney.minMilli...PortableMoney.maxMilli).contains(row.priceMilli)
            else { return nil }
            if let date = row.collectedOnIso {
                guard AnpCalendar.parseIsoDay(date) != nil, (week.startIso...week.endIso).contains(date) else { return nil }
            }
            return Self(amountMilli: row.priceMilli, observedDay: row.collectedOnIso, week: week)
        }.max { ($0.observedDay ?? "") < ($1.observedDay ?? "") }
    }

    public static func community(_ price: StationDossierCommunityPrice?, now: Date) -> Self? {
        guard let price, price.isAdmitted(), let received = price.receivedDate, received <= now,
              let amount = price.amount(at: now) else { return nil }
        return Self(amountMilli: amount, observedDay: AnpCalendar.isoDay(received), week: nil)
    }

    public static func tankMilli(vehicle: VehicleRecord, product: FuelProduct, unitMilli: Int64) -> Int64? {
        guard product.unitWire == "L", vehicle.propulsion.supportsFuel else { return nil }
        let flexFuels: Set<FuelProduct> = [.ethanol, .gasolineRegular, .gasolinePremium, .gasolinePremiumGrade]
        guard vehicle.primaryFuel == product ||
            (vehicle.propulsion == .flex && flexFuels.contains(product) && flexFuels.contains(vehicle.primaryFuel))
        else { return nil }
        return try? PortableMoney.multiplyTankFill(unitMilli: unitMilli, capacityMilliLiters: vehicle.tankCapacityMilliLiters)
    }
}

/// B-BR-MAP-ROUTE-01. Only a public station marker may be used for the anonymous viewport query.
public enum MapStationRoute {
    private static let margin = 0.005

    /// Never reuse a fix across an owner or server transition, even when the same owner signs back in.
    public struct LocationRequest: Equatable, Sendable {
        private let scope: SavedMapScope
        private let generation: UUID

        public init?(scope: SavedMapScope?, generation: UUID) {
            guard let scope else { return nil }
            self.scope = scope
            self.generation = generation
        }

        public func matches(scope: SavedMapScope?, generation: UUID) -> Bool {
            self.scope == scope && self.generation == generation
        }
    }

    /// Android RouteCurrentFix.kt applies this to the origin before directions start.
    public static func admitsOrigin(ageSeconds: TimeInterval, accuracyMeters: Double) -> Bool {
        ageSeconds.isFinite && accuracyMeters.isFinite && (0...15).contains(ageSeconds)
            && (0...100).contains(accuracyMeters)
    }

    public static func pin(for station: StationRecord) -> EvRoutePoint? {
        guard station.pinTier.allowsMapPin, !station.name.isEmpty,
              valid(latitude: station.latitude, longitude: station.longitude) else { return nil }
        return EvRoutePoint(latitude: station.latitude, longitude: station.longitude, label: station.name)
    }

    private static func valid(latitude: Double, longitude: Double) -> Bool {
        latitude.isFinite && longitude.isFinite && (-90...90).contains(latitude)
            && (-180...180).contains(longitude) && (latitude != 0 || longitude != 0)
    }

    static func query(station: StationRecord, source: MapStationSource) -> [URLQueryItem]? {
        guard let pin = pin(for: station), CommunityWire.isUuid(station.id) else { return nil }
        return [
            URLQueryItem(name: "limit", value: "100"), URLQueryItem(name: "source", value: source.rawValue),
            URLQueryItem(name: "min_lat", value: String(max(-90, pin.latitude - margin))),
            URLQueryItem(name: "max_lat", value: String(min(90, pin.latitude + margin))),
            URLQueryItem(name: "min_lon", value: String(max(-180, pin.longitude - margin))),
            URLQueryItem(name: "max_lon", value: String(min(180, pin.longitude + margin))),
        ]
    }

    private struct Page: Decodable {
        struct Generation: Decodable {
            let id: UUID
            let key: String
            let sourceRevision: String
            let status: String
            let activatedAt: String
        }
        struct Assertion: Decodable {
            struct Degrees: Decodable {
                let latitudeDeg: String
                let longitudeDeg: String
            }
            struct Capabilities: Decodable {
                let pinEligible: Bool
                let entranceKnown: Bool
            }
            let assertionId: UUID
            let stationUuid: UUID?
            let name: String
            let kind: String
            let source: String
            let services: [String]
            let locationQuality: String
            let displayPoint: String?
            let coordinates: Degrees?
            let entrance: Degrees?
            let capabilities: Capabilities
            let rights: [String: String]
            let clocks: [String: String]
        }
        let generation: Generation?
        let generatedAt: String
        let items: [Assertion]
        let complete: Bool

        enum CodingKeys: String, CodingKey { case generation, generatedAt, items, nextCursor }

        init(from decoder: Decoder) throws {
            let fields = try decoder.container(keyedBy: CodingKeys.self)
            generation = try fields.decode(Generation?.self, forKey: .generation)
            generatedAt = try fields.decode(String.self, forKey: .generatedAt)
            items = try fields.decode([Assertion].self, forKey: .items)
            complete = try fields.decodeNil(forKey: .nextCursor)
        }
    }

    static func entrance(_ data: Data, station: StationRecord, source: MapStationSource) throws -> EvRoutePoint? {
        guard let stationId = UUID(uuidString: station.id), let pin = pin(for: station) else { return nil }
        let page = try AbastevoHttpClient.publicDecoder().decode(Page.self, from: data)
        guard let generation = page.generation, generation.status == "ACTIVE", !generation.key.isEmpty,
              !generation.sourceRevision.isEmpty, AbastevoHttpClient.readIsoDate(generation.activatedAt) != nil,
              AbastevoHttpClient.readIsoDate(page.generatedAt) != nil, page.complete, page.items.count <= 100 else { return nil }
        var found: EvRoutePoint?
        for row in page.items where row.stationUuid == stationId && row.source == source.rawValue
            && row.services.contains("FUEL") && row.locationQuality == "reviewed" {
            guard row.kind == "FUEL_STATION" || row.kind == "COMBINED_SITE",
                  row.capabilities.pinEligible, row.rights["source"] == row.source,
                  row.clocks["observed_at"].flatMap(AbastevoHttpClient.readIsoDate) != nil else { return nil }
            guard row.entrance != nil || row.displayPoint == "entrance" else { continue }
            guard row.capabilities.entranceKnown || row.displayPoint == "entrance",
                  let degrees = row.entrance ?? row.coordinates,
                  let latitude = Double(degrees.latitudeDeg), let longitude = Double(degrees.longitudeDeg),
                  valid(latitude: latitude, longitude: longitude),
                  abs(latitude - pin.latitude) <= margin, abs(longitude - pin.longitude) <= margin else { return nil }
            let point = EvRoutePoint(latitude: latitude, longitude: longitude, label: pin.label)
            guard found == nil || found == point else { return nil }
            found = point
        }
        return found
    }
}

extension AbastevoHttpClient {
    /// No driver location, route, credentials, redirects, cookies or persistent cache.
    /// The short resource timeout also covers a server that sends a slow stream of bytes.
    public func reviewedEntrance(for station: StationRecord, source: MapStationSource) async throws -> EvRoutePoint? {
        guard let query = MapStationRoute.query(station: station, source: source),
              let base = environment.join("/v1/map/assertions"),
              var components = URLComponents(url: base, resolvingAgainstBaseURL: false) else { return nil }
        components.queryItems = query
        guard let url = components.url else { return nil }
        let config = URLSessionConfiguration.ephemeral
        config.timeoutIntervalForRequest = 1
        config.timeoutIntervalForResource = 1
        config.urlCredentialStorage = nil
        config.httpCookieStorage = nil
        config.httpShouldSetCookies = false
        config.urlCache = nil
        let session = URLSession(configuration: config, delegate: RedirectRefusal(), delegateQueue: nil)
        defer { session.invalidateAndCancel() }
        var request = URLRequest(url: url, timeoutInterval: 1)
        request.setValue("application/json", forHTTPHeaderField: "Accept")
        let (bytes, response) = try await session.bytes(for: request)
        let limit = 512 * 1024
        guard (response as? HTTPURLResponse)?.statusCode == 200,
              response.expectedContentLength <= Int64(limit) else { return nil }
        var data = Data()
        for try await byte in bytes {
            guard data.count < limit else { return nil }
            data.append(byte)
        }
        try Task.checkCancellation()
        return try MapStationRoute.entrance(data, station: station, source: source)
    }
}

/// UC-015. Keep geography out of price eligibility until the resolved price band is known.
public enum NearbySurveyRule {
    public static let radii = [3, 5, 10, 15]

    public struct PriceDistance: Equatable, Sendable {
        public let cnpj: String
        public let milli: Int64
        public let metres: Double

        public init(cnpj: String, milli: Int64, metres: Double) {
            self.cnpj = cnpj
            self.milli = milli
            self.metres = metres
        }
    }

    public static func prices(
        _ rows: [AnpStationWeekPrice], city: Municipality, product: FuelProduct
    ) -> [AnpStationWeekPrice] {
        rows.filter {
            $0.product == product && $0.matches(city) && (1...1_000_000).contains($0.priceMilli)
        }.sorted {
            $0.priceMilli == $1.priceMilli ? $0.cnpj < $1.cnpj : $0.priceMilli < $1.priceMilli
        }
    }

    public static func candidates(_ pricesInOrder: [AnpStationWeekPrice]) -> [AnpStationWeekPrice] {
        Array(pricesInOrder.prefix(8))
    }

    /// Android's station search: names, brand and address, from two characters on.
    public static func filtered(_ rows: [AnpStationWeekPrice], query: String) -> [AnpStationWeekPrice] {
        let term = query.trimmingCharacters(in: .whitespacesAndNewlines)
        guard term.count >= 2 else { return rows }
        return rows.filter { row in
            [row.tradeName, row.legalName, row.brand, row.address].contains { field in
                field?.range(of: term, options: [.caseInsensitive, .diacriticInsensitive]) != nil
            }
        }
    }

    public static func winner(_ candidates: [PriceDistance], radiusKm: Int) -> PriceDistance? {
        guard radii.contains(radiusKm), candidates.count <= 8,
              candidates.allSatisfy({ (1...1_000_000).contains($0.milli) && $0.metres.isFinite && $0.metres >= 0 }),
              let cheapest = candidates.map(\.milli).min() else { return nil }
        let upperMilli = ((cheapest * 102 + 500) / 1000) * 10
        return candidates.filter { $0.milli <= upperMilli && $0.metres <= Double(radiusKm * 1000) }.min {
            if $0.metres != $1.metres { return $0.metres < $1.metres }
            if $0.milli != $1.milli { return $0.milli < $1.milli }
            return $0.cnpj < $1.cnpj
        }
    }
}
