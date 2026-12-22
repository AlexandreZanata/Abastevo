import Foundation

/// B-BR-NOTIF-08/09. Stored with the protected, origin- and owner-scoped inbox.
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

    public init() {}
    public var enabled: Bool { monthly || mileage != nil || !watches.isEmpty }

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
