import Foundation

/// B-BR-NOTIF-08/09/11. Stored with the protected, origin- and owner-scoped inbox.
public struct DriverReminders: Codable, Equatable, Sendable {
    public struct Mileage: Codable, Equatable, Sendable {
        public let ethanol: String
        public let gasoline: String

        public init?(_ ethanol: String, _ gasoline: String) {
            guard Self.read(ethanol) != nil, Self.read(gasoline) != nil else { return nil }
            self.ethanol = ethanol
            self.gasoline = gasoline
        }

        fileprivate static func read(_ input: String) -> Int64? {
            DetourSavings.thousandths(input, wholeDigits: 3)
        }
    }

    /// A failed comparison edit must not be mistaken for switching the reminder off.
    public struct Selection: Equatable, Sendable {
        public let monthly: Bool
        public let mileage: Mileage?

        public init?(monthly: Bool, compare: Bool, ethanol: String, gasoline: String) {
            self.monthly = monthly
            if compare {
                guard let values = Mileage(ethanol, gasoline) else { return nil }
                mileage = values
            } else {
                mileage = nil
            }
        }
    }

    public struct Sample: Sendable {
        let fuel: FuelProduct
        let stations: Int?
        let average: Int64?

        public init(_ fuel: FuelProduct, _ stations: Int?, _ average: Int64?) {
            self.fuel = fuel
            self.stations = stations
            self.average = average
        }
    }

    public struct Watch: Codable, Equatable, Sendable {
        public let station: String
        public let product: FuelProduct
        public let amount: String
        public var seen: String?

        public init?(station: String, product: FuelProduct, amount: String) {
            guard !station.isEmpty, product.unitWire == "L", Self.target(amount) != nil else { return nil }
            self.station = station
            self.product = product
            self.amount = amount
        }

        private static func target(_ input: String) -> Int64? {
            guard let price = DetourSavings.thousandths(input, wholeDigits: 4),
                  (PortableMoney.minMilli...PortableMoney.maxMilli).contains(price) else { return nil }
            return price
        }

        /// The caller must first decode the station-scoped STANDARD projection for this product.
        public func matches(amount price: Int64?, isFresh: Bool, received: Date?, expiry: Date?,
                            observation: String?, at now: Date) -> Bool {
            guard product.unitWire == "L", let target = Self.target(amount), let price, (1...target).contains(price),
                  isFresh, let received, received <= now, let expiry, now < expiry,
                  let observation, CommunityWire.isUuid(observation), observation != seen else { return false }
            return true
        }
    }

    public var monthly = false
    public var mileage: Mileage?
    public var watches: [String: Watch] = [:]
    public var monthSent: String?
    public var weekSent: String?
    public var lastLookupMillis: Int64?
    // Optional, because reminders saved by earlier versions have none of the price radar.
    private var savedRadars: [PriceRadar]?
    private var surveysTold: [String: String]?
    private var communityTold: [RadarAnnouncement]?
    private var radarsCheckedMillis: Int64?

    public init() {}
    public var enabled: Bool { monthly || mileage != nil || !watches.isEmpty || !radars.isEmpty }

    public func dueMonth(at now: Date, zone: TimeZone) -> (id: String, year: Int, month: Int)? {
        guard monthly else { return nil }
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = zone
        guard let prior = calendar.date(byAdding: .month, value: -1, to: now) else { return nil }
        let year = calendar.component(.year, from: prior)
        let month = calendar.component(.month, from: prior)
        let id = String(format: "%04d-%02d", year, month)
        guard id > (monthSent ?? "") else { return nil }
        return (id, year, month)
    }

    public func shouldCompare(end: String, daysAgo: Int, samples: [Sample]) -> Bool {
        func average(_ fuel: FuelProduct) -> Int64? {
            let rows = samples.filter { $0.fuel == fuel }
            guard rows.count == 1, let row = rows.first, (row.stations ?? 0) >= 5,
                  let price = row.average, (PortableMoney.minMilli...PortableMoney.maxMilli).contains(price) else { return nil }
            return price
        }
        guard (0..<7).contains(daysAgo), end > (weekSent ?? ""), let mileage,
              let ethanol = Mileage.read(mileage.ethanol), let gasoline = Mileage.read(mileage.gasoline),
              let e = average(.ethanol), let g = average(.gasolineRegular) else { return false }
        return e * gasoline < g * ethanol
    }
}

/// The city price radar (B-BR-NOTIF-11).
extension DriverReminders {
    private static let mostCommunityTold = 200

    public var radars: [PriceRadar] { savedRadars ?? [] }

    /// Each city once, in the order in which the driver saved them.
    public var radarCities: [Municipality] {
        var seen: Set<String> = []
        return radars.map(\.city).filter { seen.insert($0.ibgeCode).inserted }
    }

    public func radars(in city: Municipality) -> [PriceRadar] {
        radars.filter { $0.city.ibgeCode == city.ibgeCode }
    }

    /// Takes the place of the radar being edited and of the one with the same city and fuel.
    /// False when the driver already has the most radars, and then nothing changes.
    public mutating func save(_ radar: PriceRadar, replacing edited: String? = nil) -> Bool {
        func leaves(_ other: PriceRadar) -> Bool { other.id == radar.id || other.id == edited }
        var next = radars.filter { !leaves($0) }
        guard next.count < PriceRadar.mostSaved else { return false }
        next.insert(radar, at: radars.firstIndex(where: leaves) ?? next.endIndex)
        savedRadars = next
        radarsCheckedMillis = nil
        return true
    }

    /// What was told stays known: the same radar made again must not ring twice for one survey.
    public mutating func removeRadar(id: String) {
        savedRadars = radars.filter { $0.id != id }
    }

    public func radarsDue(now: Int64) -> Bool {
        guard !radars.isEmpty else { return false }
        guard let last = radarsCheckedMillis, last <= now else { return true }
        return now - last >= PriceRadar.periodHours * 3_600_000
    }

    public mutating func radarsChecked(now: Int64) { radarsCheckedMillis = now }

    /// The ANP notice of a city, or nil. A fuel that did not load, or answers from two surveys, leave the city for the next run.
    public func officialRadar(
        in city: Municipality, surveys: [FuelProduct: RadarSurvey], today: String
    ) -> (notice: RadarNotice, week: AnpSurveyWeekRef)? {
        let radars = radars(in: city)
        let read = radars.compactMap { surveys[$0.fuel] }
        guard read.count == radars.count, let week = read.first?.week, read.allSatisfy({ $0.week == week }) else { return nil }
        let told = surveysTold?[city.ibgeCode]
        let notice = Self.notice(city, radars) { radar in
            PriceRadar.official(
                surveys[radar.fuel]?.stations ?? [], limit: radar.limitMilli, today: today, surveyEnd: week.endIso, announced: told
            )
        }
        return notice.map { ($0, week) }
    }

    /// The community notice of a city, or nil. A fuel that did not load does not hold the others.
    public func communityRadar(
        in city: Municipality, prices: [FuelProduct: [CachedCommunityItem]], now: Int64
    ) -> RadarNotice? {
        Self.notice(city, radars(in: city)) { radar in
            PriceRadar.community(prices[radar.fuel] ?? [], limit: radar.limitMilli, announced: communityTold ?? [], now: now)
        }
    }

    private static func notice(
        _ city: Municipality, _ radars: [PriceRadar], pick: (PriceRadar) -> [RadarStation]
    ) -> RadarNotice? {
        let fuels = radars.map { RadarNotice.Fuel(fuel: $0.fuel, limitMilli: $0.limitMilli, stations: pick($0)) }
            .filter { !$0.stations.isEmpty }
        return fuels.isEmpty ? nil : RadarNotice(city: city, fuels: fuels)
    }

    mutating func told(_ survey: AnpSurveyWeekRef, in city: Municipality) {
        surveysTold = (surveysTold ?? [:]).merging([city.ibgeCode: survey.endIso], uniquingKeysWith: max)
    }

    mutating func told(_ notice: RadarNotice, now: Int64) {
        let news = notice.fuels.flatMap { row in
            row.stations.map { RadarAnnouncement(station: $0.id, fuel: row.fuel, amountMilli: $0.amountMilli, at: now) }
        }
        communityTold = Array(((communityTold ?? []).filter { $0.isRecent(now: now) } + news).suffix(Self.mostCommunityTold))
    }
}
