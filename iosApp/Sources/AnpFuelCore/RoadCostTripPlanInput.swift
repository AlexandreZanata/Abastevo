import Foundation

/// What the person typed in the trip calculator. Swift port of Android `TripPlanInput.kt`.
/// Zero postfix unwrap operators anywhere in this file.
public enum TripField: String, CaseIterable, Sendable {
    case cityConsumption = "city_consumption"
    case highwayConsumption = "highway_consumption"
    case cityShare = "city_share"
    case price, margin, tank, parking, food, lodging, other, people
}

/// The typed plan as numbers the rules accept.
public struct TripPlanValues: Equatable, Sendable {
    public let consumption: TripConsumption
    public let priceMilli: Int64
    public let citySharePercent: Int
    public let marginPercent: Int
    public let tankMilliUnits: Int64?
    public let extras: TripExtras
    public let people: Int
}

public enum TripPlanReading: Equatable, Sendable {
    case valid(TripPlanValues)
    case invalid(Set<TripField>)
}

public enum TripPlanInput {
    static let maxTankMilli: Int64 = 2_000_000

    /// Empty optional fields mean "nothing to add"; a value that cannot be read is pointed out, never replaced.
    public static func read(_ plan: TripPlan) -> TripPlanReading {
        var reader = Reader()
        let share = reader.number(.cityShare, plan.cityShare, decimals: 0, scale: 0, 0...100, blank: 0)
        let tenths = 1...Int64(TripConsumption.maxTenths)
        // A trip driven only on one kind of road does not need the other consumption.
        let city = isBlank(plan.cityConsumption) && share == 0
            ? nil : reader.number(.cityConsumption, plan.cityConsumption, decimals: 2, scale: 1, tenths, blank: nil)
        let highway = isBlank(plan.highwayConsumption) && share == 100
            ? nil : reader.number(.highwayConsumption, plan.highwayConsumption, decimals: 2, scale: 1, tenths, blank: nil)
        let price = reader.number(.price, plan.price, decimals: 3, scale: 3, 1...TripCostInput.maxPriceMilli, blank: nil)
        let margin = reader.number(
            .margin, plan.margin, decimals: 0, scale: 0, 0...Int64(TripCostInput.maxMarginPercent), blank: 0
        )
        let tank = isBlank(plan.tank)
            ? nil : reader.number(.tank, plan.tank, decimals: 3, scale: 3, 1_000...maxTankMilli, blank: nil)
        let people = reader.number(.people, plan.people, decimals: 0, scale: 0, 1...Int64(TripCostInput.maxPeople), blank: 1)
        let parking = reader.money(.parking, plan.parking)
        let food = reader.money(.food, plan.food)
        let lodging = reader.money(.lodging, plan.lodging)
        let other = reader.money(.other, plan.other)
        guard reader.invalid.isEmpty, let price, let known = highway ?? city,
              let consumption = try? TripConsumption(
                energy: plan.energy, cityTenths: Int(city ?? known), highwayTenths: Int(known)
              ),
              let extras = try? TripExtras(parking: parking, food: food, lodging: lodging, other: other) else {
            return .invalid(reader.invalid)
        }
        return .valid(TripPlanValues(
            consumption: consumption, priceMilli: price, citySharePercent: Int(share ?? 0),
            marginPercent: Int(margin ?? 0), tankMilliUnits: tank, extras: extras, people: Int(people ?? 1)
        ))
    }

    private struct Reader {
        var invalid: Set<TripField> = []

        /// `scale` moves the decimal point, so "12,4" with scale 1 is 124.
        mutating func number(
            _ field: TripField, _ text: String, decimals: Int, scale: Int, _ range: ClosedRange<Int64>, blank: Int64?
        ) -> Int64? {
            if TripPlanInput.isBlank(text) {
                if blank == nil { invalid.insert(field) }
                return blank
            }
            guard let typed = TripPlanInput.parseDecimal(text, maxDecimals: decimals) else {
                invalid.insert(field)
                return nil
            }
            var exact = typed * pow(Decimal(10), scale)
            var rounded = Decimal()
            NSDecimalRound(&rounded, &exact, 0, .plain)
            guard rounded >= Decimal(range.lowerBound), rounded <= Decimal(range.upperBound) else {
                invalid.insert(field)
                return nil
            }
            return NSDecimalNumber(decimal: rounded).int64Value
        }

        mutating func money(_ field: TripField, _ text: String) -> Int64 {
            number(field, text, decimals: 2, scale: 2, 0...TripExtras.maxCentavos, blank: 0) ?? 0
        }
    }

    /// Reads "1.234,56", "1234.56" and "12,4"; more decimals than the field has are refused.
    public static func parseDecimal(_ text: String, maxDecimals: Int) -> Decimal? {
        let clean = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !clean.isEmpty, clean.count <= 16, clean.allSatisfy({ isDigit($0) || $0 == "," || $0 == "." }) else { return nil }
        let decimalAt = clean.lastIndex(where: { $0 == "," || $0 == "." })
        let grouped = clean.contains(",") && clean.contains(".")
        let whole = decimalAt.map { String(clean[..<$0]) } ?? clean
        let fraction = decimalAt.map { String(clean[clean.index(after: $0)...]) } ?? ""
        let digits = grouped ? whole.filter(isDigit) : whole
        guard !digits.isEmpty, digits.allSatisfy(isDigit), fraction.count <= maxDecimals,
              decimalAt == nil || !fraction.isEmpty else { return nil }
        return Decimal(string: fraction.isEmpty ? digits : digits + "." + fraction, locale: Locale(identifier: "en_US_POSIX"))
    }

    /// The energy a vehicle fuel stands for, or nil when a trip is not driven on it.
    public static func energy(of product: FuelProduct) -> TripEnergy? {
        switch product {
        case .ethanol: return .ethanol
        case .gasolineRegular, .gasolinePremium, .gasolinePremiumGrade: return .gasoline
        case .dieselS10, .dieselS500: return .diesel
        case .cng: return .cng
        case .lpgP13: return nil
        }
    }

    static func isBlank(_ text: String) -> Bool { text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty }

    private static func isDigit(_ character: Character) -> Bool { character >= "0" && character <= "9" }
}

extension TripEnergy {
    /// Unit symbols are the same in every language of the app.
    public var unit: String {
        switch self {
        case .cng: return "m³"
        case .electric: return "kWh"
        case .gasoline, .ethanol, .diesel: return "L"
        }
    }
}

/// Finds cities by the start of the name first, ignoring accents and case.
public struct RoadCitySearch: Sendable {
    public static let limit = 50
    private let rows: [(city: RoadCity, name: String)]

    public init(_ cities: [RoadCity]) {
        rows = cities.map { ($0, Self.plain($0.name)) }
    }

    public func find(_ query: String, limit: Int = RoadCitySearch.limit) -> [RoadCity] {
        let wanted = Self.plain(query)
        if wanted.isEmpty { return rows.prefix(limit).map(\.city) }
        let matches = rows.filter { $0.name.contains(wanted) }
        let first = matches.filter { $0.name.hasPrefix(wanted) }
        let later = matches.filter { !$0.name.hasPrefix(wanted) }
        return (first + later).prefix(limit).map(\.city)
    }

    private static func plain(_ text: String) -> String {
        text.trimmingCharacters(in: .whitespacesAndNewlines)
            .folding(options: [.diacriticInsensitive, .caseInsensitive], locale: Locale(identifier: "en_US_POSIX"))
    }
}
