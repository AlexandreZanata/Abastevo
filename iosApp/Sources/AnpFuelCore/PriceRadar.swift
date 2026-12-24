import Foundation

/// B-BR-NOTIF-11. What a driver asks for: a station of this city that sells this fuel up to this price.
public struct PriceRadar: Codable, Equatable, Identifiable, Sendable {
    public static let mostSaved = 5
    public static let surveyDays = 14
    public static let noticeStations = 3
    public static let detailStations = 10
    public static let repeatDays: Int64 = 30
    public static let periodHours: Int64 = 3
    /// The directory knows most sellers of cooking gas only by CNPJ, without a city or an address.
    public static let fuels = FuelProduct.allCases.filter { $0 != .lpgP13 }

    public let city: Municipality
    public let fuel: FuelProduct
    /// Thousandths of a real for the unit of the fuel.
    public let limitMilli: Int64

    public init?(city: Municipality, fuel: FuelProduct, amount: String) {
        guard let limit = Self.limit(amount) else { return nil }
        self.city = city
        self.fuel = fuel
        limitMilli = limit
    }

    /// An account has one radar for a city and fuel.
    public var id: String { "\(city.ibgeCode):\(fuel.rawValue)" }

    /// The limit as a driver types it, such as "5,99", to edit it again.
    public var typedLimit: String {
        let text = String(format: "%lld,%03lld", limitMilli / 1_000, limitMilli % 1_000)
        return text.hasSuffix("0") ? String(text.dropLast()) : text
    }

    /// The maximum price in thousandths of a real, up to R$ 1,000.
    public static func limit(_ typed: String) -> Int64? {
        guard let price = DetourSavings.thousandths(typed, wholeDigits: 4),
              (PortableMoney.minMilli...PortableMoney.maxMilli).contains(price) else { return nil }
        return price
    }

    /// The stations of a survey within the limit. None when the survey is old or the city already heard of it.
    public static func official(
        _ stations: [RadarStation], limit: Int64, today: String, surveyEnd: String, announced: String?
    ) -> [RadarStation] {
        guard surveyEnd > (announced ?? ""), let age = AnpCalendar.daysBetween(surveyEnd, today), age <= surveyDays else { return [] }
        return Array(cheapest(stations, limit: limit).prefix(detailStations))
    }

    /// The live community prices within the limit that were not told in the last 30 days, the cheapest first. A notice
    /// lists the first `detailStations` of them. `now` is in milliseconds.
    public static func community(
        _ rows: [CachedCommunityItem], limit: Int64, announced: [RadarAnnouncement], now: Int64
    ) -> [RadarStation] {
        let seconds = now / 1_000
        let told = announced.filter { $0.isRecent(now: now) }
        let news = rows.compactMap { row -> RadarStation? in
            let price = row.observation
            guard price.condition == .standard, price.observedEpochSeconds <= seconds, row.isLive(nowEpochSeconds: seconds),
                  let name = RadarStation.usableName(price.stationName),
                  !told.contains(where: {
                      $0.station == price.stationId && $0.fuel == price.product && $0.amountMilli == price.amountMilli
                  }) else { return nil }
            return RadarStation(
                id: price.stationId, name: name, amountMilli: price.amountMilli, seen: .reported(at: price.observedEpochSeconds)
            )
        }
        return cheapest(news, limit: limit)
    }

    private static func cheapest(_ stations: [RadarStation], limit: Int64) -> [RadarStation] {
        // Equal prices stay in the order of the server.
        stations.filter { $0.amountMilli > 0 && $0.amountMilli <= limit }.sorted { $0.amountMilli < $1.amountMilli }
    }
}

/// A station with its price, and when that price was seen. The two sources never share a notice.
public struct RadarStation: Codable, Equatable, Identifiable, Sendable {
    public enum Seen: Codable, Equatable, Sendable {
        /// The day of the ANP visit, `yyyy-MM-dd`.
        case collected(on: String)
        /// When a driver reported it, in epoch seconds.
        case reported(at: Int64)
    }

    public let id: String
    public let name: String
    public let amountMilli: Int64
    public let seen: Seen

    public init(id: String, name: String, amountMilli: Int64, seen: Seen) {
        self.id = id
        self.name = name
        self.amountMilli = amountMilli
        self.seen = seen
    }

    /// A notice names its stations, so a row without a readable name cannot be told.
    static func usableName(_ value: String?) -> String? {
        guard let name = value?.trimmingCharacters(in: .whitespacesAndNewlines), !name.isEmpty,
              name.unicodeScalars.count <= 200, name.rangeOfCharacter(from: .controlCharacters) == nil else { return nil }
        return name
    }
}

/// A community price that was already told, so that it does not ring again for 30 days.
public struct RadarAnnouncement: Codable, Equatable, Sendable {
    let station: String
    let fuel: FuelProduct
    let amountMilli: Int64
    let at: Int64

    func isRecent(now: Int64) -> Bool { now - at < PriceRadar.repeatDays * 86_400_000 }
}

/// The stations of one city within the limits of its radars. The notice that holds it names the source.
public struct RadarNotice: Codable, Equatable, Sendable {
    public struct Fuel: Codable, Equatable, Identifiable, Sendable {
        public var id: FuelProduct { fuel }
        public let fuel: FuelProduct
        public let limitMilli: Int64
        /// The cheapest first, at most `PriceRadar.detailStations`.
        public let stations: [RadarStation]
    }

    public let city: Municipality
    public let fuels: [Fuel]

    /// What the short text names, the cheapest first: three stations of one fuel, or one station of up to three fuels.
    public var headline: [(fuel: FuelProduct?, station: RadarStation)] {
        if fuels.count == 1 {
            return fuels[0].stations.prefix(PriceRadar.noticeStations).map { (nil, $0) }
        }
        let first = fuels.compactMap { row in row.stations.first.map { (fuel: Optional(row.fuel), station: $0) } }
        return Array(first.sorted { $0.station.amountMilli < $1.station.amountMilli }.prefix(PriceRadar.noticeStations))
    }

    /// The most recent community report, in epoch seconds. An ANP notice has none.
    public var latestReport: Int64? {
        fuels.flatMap(\.stations).compactMap { station -> Int64? in
            guard case .reported(let at) = station.seen else { return nil }
            return at
        }.max()
    }
}
