import Foundation

/// Cost of one trip (B-BR-ROAD-05). Swift port of Android `TripCost.kt`; every step is integer arithmetic.
/// Zero postfix unwrap operators anywhere in this file.

/// What moves the vehicle. The unit is the litre, the cubic metre for CNG and the kWh for electric cars.
public enum TripEnergy: String, CaseIterable, Identifiable, Sendable {
    case gasoline = "GASOLINE"
    case ethanol = "ETHANOL"
    case diesel = "DIESEL"
    case cng = "CNG"
    case electric = "ELECTRIC"

    public var id: String { rawValue }
}

public struct TripCostRangeError: Error, Equatable, Sendable {}

/// Tenths of a kilometre per unit of `energy`, as in the Inmetro table (124 is 12.4 km/l).
public struct TripConsumption: Equatable, Sendable {
    public static let maxTenths = 2_000
    public let energy: TripEnergy
    public let cityTenths: Int
    public let highwayTenths: Int

    public init(energy: TripEnergy, cityTenths: Int, highwayTenths: Int) throws {
        guard (1...Self.maxTenths).contains(cityTenths), (1...Self.maxTenths).contains(highwayTenths) else {
            throw TripCostRangeError()
        }
        self.energy = energy
        self.cityTenths = cityTenths
        self.highwayTenths = highwayTenths
    }
}

/// Costs the person typed, in centavos.
public struct TripExtras: Equatable, Sendable {
    public static let maxCentavos: Int64 = 100_000_000
    public static let none = TripExtras()
    public let parking: Int64
    public let food: Int64
    public let lodging: Int64
    public let other: Int64

    private init() {
        parking = 0
        food = 0
        lodging = 0
        other = 0
    }

    public init(parking: Int64 = 0, food: Int64 = 0, lodging: Int64 = 0, other: Int64 = 0) throws {
        guard [parking, food, lodging, other].allSatisfy({ (0...Self.maxCentavos).contains($0) }) else {
            throw TripCostRangeError()
        }
        self.parking = parking
        self.food = food
        self.lodging = lodging
        self.other = other
    }

    public var totalCentavos: Int64 { parking + food + lodging + other }
}

/// `returnMeters` is zero for a one-way trip. `priceMilli` is thousandths of a real per unit, the precision of
/// the pump. `tolls` is nil when nobody looked them up, which is not the same as a route without tolls.
public struct TripCostInput: Equatable, Sendable {
    public static let maxDistanceMeters: Int64 = 20_000_000
    public static let maxPriceMilli: Int64 = 100_000
    public static let maxMarginPercent = 100
    public static let maxPeople = 100

    public let distanceMeters: Int64
    public let returnMeters: Int64
    public let citySharePercent: Int
    public let consumption: TripConsumption
    public let priceMilli: Int64
    public let marginPercent: Int
    public let tolls: RouteTollSummary?
    public let extras: TripExtras
    public let people: Int
    /// Tank in millilitres, or battery in Wh.
    public let tankMilliUnits: Int64?

    public init(
        distanceMeters: Int64, returnMeters: Int64 = 0, citySharePercent: Int = 0, consumption: TripConsumption,
        priceMilli: Int64, marginPercent: Int = 0, tolls: RouteTollSummary? = nil, extras: TripExtras = .none,
        people: Int = 1, tankMilliUnits: Int64? = nil
    ) throws {
        guard (1...Self.maxDistanceMeters).contains(distanceMeters),
              (0...Self.maxDistanceMeters).contains(returnMeters),
              (0...100).contains(citySharePercent),
              (1...Self.maxPriceMilli).contains(priceMilli),
              (0...Self.maxMarginPercent).contains(marginPercent),
              (1...Self.maxPeople).contains(people),
              tankMilliUnits.map({ $0 > 0 }) ?? true else { throw TripCostRangeError() }
        self.distanceMeters = distanceMeters
        self.returnMeters = returnMeters
        self.citySharePercent = citySharePercent
        self.consumption = consumption
        self.priceMilli = priceMilli
        self.marginPercent = marginPercent
        self.tolls = tolls
        self.extras = extras
        self.people = people
        self.tankMilliUnits = tankMilliUnits
    }
}

public struct TripCostResult: Equatable, Sendable {
    public let distanceMeters: Int64
    /// Thousandths of a litre, cubic metre or kWh.
    public let energyMilliUnits: Int64
    public let energyCentavos: Int64
    public let tolls: RouteTollSummary?
    public let extrasCentavos: Int64
    public let people: Int
    /// Stops after leaving with a full tank; nil without a tank size.
    public let refuelStops: Int?

    public var tollCentavos: Int64 { tolls?.totalCentavos ?? 0 }
    public var totalCentavos: Int64 { energyCentavos + tollCentavos + extrasCentavos }
    public var centavosPerKm: Int64 { roundedDivision(totalCentavos * 1_000, distanceMeters) }
    public var centavosPerPerson: Int64 { roundedDivision(totalCentavos, Int64(people)) }
    public var energyShareBp: Int { shareBp(energyCentavos) }
    public var tollShareBp: Int { shareBp(tollCentavos) }
    public var extrasShareBp: Int { shareBp(extrasCentavos) }

    private func shareBp(_ part: Int64) -> Int {
        totalCentavos == 0 ? 0 : Int(roundedDivision(part * 10_000, totalCentavos))
    }
}

/// Total = energy + tolls + typed costs. Nothing is corrected behind the person's back.
public enum TripCostCalculator {
    public static func calculate(_ input: TripCostInput) -> TripCostResult {
        let distance = input.distanceMeters + input.returnMeters
        let city = roundedDivision(distance * Int64(input.citySharePercent), 100)
        let used = microUnits(city, input.consumption.cityTenths)
            + microUnits(distance - city, input.consumption.highwayTenths)
        let micro = roundedDivision(used * Int64(100 + input.marginPercent), 100)
        let milliUnits = roundedDivision(micro, 1_000)
        return TripCostResult(
            distanceMeters: distance,
            energyMilliUnits: milliUnits,
            energyCentavos: roundedDivision(micro * input.priceMilli, 10_000_000),
            tolls: input.tolls,
            extrasCentavos: input.extras.totalCentavos,
            people: input.people,
            refuelStops: input.tankMilliUnits.map { tank in max(0, Int((milliUnits + tank - 1) / tank - 1)) }
        )
    }

    private static func microUnits(_ meters: Int64, _ tenths: Int) -> Int64 { roundedDivision(meters * 10_000, Int64(tenths)) }
}

/// Half up, for values that are never negative.
private func roundedDivision(_ value: Int64, _ divisor: Int64) -> Int64 { (value + divisor / 2) / divisor }
