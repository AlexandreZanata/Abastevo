import Foundation

/// Fuel of a planned route (B-BR-ROAD-05). Swift port of Android `EstimateRouteFuelUseCase.kt`: only when a vehicle
/// has a consumption and its city has a published price; nothing is assumed.
/// Zero postfix unwrap operators anywhere in this file.

/// Where the consumption came from: the person's own measure, or the car's city or highway value.
public enum RouteFuelBasis: Equatable, Sendable {
    case measured, city, highway
}

/// Tenths of a kilometre per litre of the car on its own fuel, as in the Inmetro table.
public struct RouteFuelTable: Equatable, Sendable {
    public let cityTenths: Int?
    public let highwayTenths: Int?

    public init(cityTenths: Int?, highwayTenths: Int?) {
        self.cityTenths = cityTenths
        self.highwayTenths = highwayTenths
    }
}

/// One saved vehicle, in the order of the garage. An electric car has no `product`.
public struct RouteFuelCar: Equatable, Sendable {
    public let id: String
    public let name: String
    public let product: FuelProduct?
    public let measured: LedgerEstimatedEfficiency?
    public let table: RouteFuelTable?

    public init(
        id: String, name: String, product: FuelProduct?, measured: LedgerEstimatedEfficiency? = nil,
        table: RouteFuelTable? = nil
    ) {
        self.id = id
        self.name = name
        self.product = product
        self.measured = measured
        self.table = table
    }
}

/// The published price of the car's fuel in the person's city.
public struct RouteFuelPrice: Equatable, Sendable {
    public let unitMilli: Int64
    public let municipality: String
    public let week: AnpSurveyWeekRef

    public init(unitMilli: Int64, municipality: String, week: AnpSurveyWeekRef) {
        self.unitMilli = unitMilli
        self.municipality = municipality
        self.week = week
    }
}

/// Fuel for a route with every fact it came from. Consumption is plain text with a point, such as "12.5".
public struct RouteFuelEstimate: Equatable, Sendable {
    public let vehicleName: String
    public let product: FuelProduct
    /// The value used for this route.
    public let kmPerLitre: String
    public let price: RouteFuelPrice
    public let centavos: Int64
    public let basis: RouteFuelBasis
    /// What the calculator starts from; a measured value is the same on both.
    public let cityKmPerLitre: String
    public let highwayKmPerLitre: String

    public init(
        vehicleName: String, product: FuelProduct, kmPerLitre: String, price: RouteFuelPrice, centavos: Int64,
        basis: RouteFuelBasis = .measured, cityKmPerLitre: String? = nil, highwayKmPerLitre: String? = nil
    ) {
        self.vehicleName = vehicleName
        self.product = product
        self.kmPerLitre = kmPerLitre
        self.price = price
        self.centavos = centavos
        self.basis = basis
        self.cityKmPerLitre = cityKmPerLitre ?? kmPerLitre
        self.highwayKmPerLitre = highwayKmPerLitre ?? kmPerLitre
    }
}

public enum RouteFuelRule {
    /// Up to here a route counts as city driving.
    public static let cityRouteMeters = 30_000.0

    private struct Consumption {
        let cityHundredths: Int64
        let highwayHundredths: Int64
        let cityBasis: RouteFuelBasis
        let highwayBasis: RouteFuelBasis
    }

    /// The first vehicle with a consumption answers; without its price the fuel stays unknown.
    public static func estimate(
        distanceMeters: Double, cars: [RouteFuelCar], price: (RouteFuelCar) -> RouteFuelPrice?
    ) -> RouteFuelEstimate? {
        guard distanceMeters.isFinite, distanceMeters > 0 else { return nil }
        for car in cars {
            guard let product = car.product, let consumption = consumption(of: car) else { continue }
            guard let quote = price(car), quote.unitMilli > 0 else { return nil }
            let inCity = distanceMeters <= cityRouteMeters
            let used = inCity ? consumption.cityHundredths : consumption.highwayHundredths
            guard let centavos = centavos(distanceMeters, quote.unitMilli, used) else { return nil }
            return RouteFuelEstimate(
                vehicleName: car.name, product: product, kmPerLitre: text(used), price: quote, centavos: centavos,
                basis: inCity ? consumption.cityBasis : consumption.highwayBasis,
                cityKmPerLitre: text(consumption.cityHundredths), highwayKmPerLitre: text(consumption.highwayHundredths)
            )
        }
        return nil
    }

    /// The same published price the vehicle card uses, for any fuel unit. `station` is the one the person prefers.
    public static func price(
        of product: FuelProduct, station: String?, city: Municipality, rows: AnpWeekRows
    ) -> RouteFuelPrice? {
        TankFillUseCase.officialUnitPrice(rows: rows, city: city, product: product, station: station)
            .map { RouteFuelPrice(unitMilli: $0.unitMilli, municipality: city.name, week: rows.week) }
    }

    private static func consumption(of car: RouteFuelCar) -> Consumption? {
        if let measured = car.measured {
            return Consumption(
                cityHundredths: measured.hundredths, highwayHundredths: measured.hundredths,
                cityBasis: .measured, highwayBasis: .measured
            )
        }
        guard let product = car.product, product != .cng, product != .lpgP13 else { return nil }
        let city = car.table?.cityTenths.flatMap { $0 > 0 ? Int64($0) * 10 : nil }
        let highway = car.table?.highwayTenths.flatMap { $0 > 0 ? Int64($0) * 10 : nil }
        // One published road answers for the other.
        guard let onCity = city ?? highway, let onHighway = highway ?? city else { return nil }
        return Consumption(
            cityHundredths: onCity, highwayHundredths: onHighway,
            cityBasis: city == nil ? .highway : .city, highwayBasis: highway == nil ? .city : .highway
        )
    }

    /// Metres × thousandths of a real per litre ÷ hundredths of a kilometre per litre, half up.
    private static func centavos(_ meters: Double, _ unitMilli: Int64, _ hundredths: Int64) -> Int64? {
        guard let distance = Decimal(string: "\(meters)", locale: Locale(identifier: "en_US_POSIX")) else { return nil }
        var exact = distance * Decimal(unitMilli) / Decimal(hundredths * 100)
        var rounded = Decimal()
        NSDecimalRound(&rounded, &exact, 0, .plain)
        return NSDecimalNumber(decimal: rounded).int64Value
    }

    /// As a person writes it: a measured 12.50 is 12.5.
    private static func text(_ hundredths: Int64) -> String {
        let whole = hundredths / 100
        let rest = hundredths % 100
        if rest == 0 { return "\(whole)" }
        return rest % 10 == 0 ? "\(whole).\(rest / 10)" : "\(whole).\(rest < 10 ? "0" : "")\(rest)"
    }
}

extension RouteFuelTable {
    /// The car's own consumption with the fuel it runs on.
    public init?(_ own: VehicleConsumption?, for product: FuelProduct) {
        let road: RoadEfficiency?
        switch product {
        case .ethanol: road = own?.ethanol
        case .gasolineRegular, .gasolinePremium, .gasolinePremiumGrade: road = own?.gasoline
        case .dieselS10, .dieselS500: road = own?.diesel
        case .cng, .lpgP13: road = nil
        }
        guard let road else { return nil }
        self.init(cityTenths: road.cityTenths, highwayTenths: road.highwayTenths)
    }
}
