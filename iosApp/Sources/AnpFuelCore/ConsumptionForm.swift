import Foundation

public enum ConsumptionField: String, CaseIterable, Identifiable, Sendable {
    case ethanolCity, ethanolHighway, gasolineCity, gasolineHighway, dieselCity, dieselHighway, kwh

    public enum Fuel: Equatable, Sendable { case ethanol, gasoline, diesel }
    public enum Road: Equatable, Sendable { case city, highway }

    public var id: String { rawValue }
    public var tenths: ClosedRange<Int> { self == .kwh ? VehicleConsumption.kwhTenthsRange : RoadEfficiency.tenthsRange }

    /// Nil for electric energy, which has one value for every road.
    public var fuel: Fuel? {
        switch self {
        case .ethanolCity, .ethanolHighway: return .ethanol
        case .gasolineCity, .gasolineHighway: return .gasoline
        case .dieselCity, .dieselHighway: return .diesel
        case .kwh: return nil
        }
    }

    public var road: Road? {
        switch self {
        case .ethanolCity, .gasolineCity, .dieselCity: return .city
        case .ethanolHighway, .gasolineHighway, .dieselHighway: return .highway
        case .kwh: return nil
        }
    }

    /// Only what the registered car can use is asked, grouped by fuel in the order of the form.
    public static func groups(propulsion: Propulsion, fuel: FuelProduct) -> [[ConsumptionField]] {
        guard propulsion.supportsFuel else { return [[.kwh]] }
        let diesel = fuel == .dieselS10 || fuel == .dieselS500
        let fuels: [[ConsumptionField]] = diesel
            ? [[.dieselCity, .dieselHighway]]
            : [[.ethanolCity, .ethanolHighway], [.gasolineCity, .gasolineHighway]]
        return propulsion.supportsElectric ? fuels + [[.kwh]] : fuels
    }

    public static func fields(propulsion: Propulsion, fuel: FuelProduct) -> [ConsumptionField] {
        groups(propulsion: propulsion, fuel: fuel).flatMap { $0 }
    }
}

/// Text of each consumption field (B-BR-ROAD-07) and the Inmetro version it came from, until a value is retyped.
public struct ConsumptionForm: Equatable, Sendable {
    public private(set) var inputs: [ConsumptionField: String] = [:]
    public private(set) var official: OfficialModel?

    public init() {}

    public init(_ consumption: VehicleConsumption?, locale: Locale) {
        guard let consumption else { return }
        let values: [(ConsumptionField, Int?)] = [
            (.ethanolCity, consumption.ethanol?.cityTenths), (.ethanolHighway, consumption.ethanol?.highwayTenths),
            (.gasolineCity, consumption.gasoline?.cityTenths), (.gasolineHighway, consumption.gasoline?.highwayTenths),
            (.dieselCity, consumption.diesel?.cityTenths), (.dieselHighway, consumption.diesel?.highwayTenths),
            (.kwh, consumption.kwhPer100KmTenths),
        ]
        for case let (field, tenths?) in values { inputs[field] = Self.format(tenths: tenths, locale: locale) }
        official = consumption.official
    }

    public var isEmpty: Bool { inputs.isEmpty }

    public mutating func type(_ field: ConsumptionField, _ text: String) {
        guard text != inputs[field] ?? "" else { return }
        // The table has no kWh for a plug-in hybrid, so typing it keeps the published km/l official.
        let keepsOfficial = field == .kwh && inputs.keys.contains { $0 != .kwh }
        inputs[field] = text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty ? nil : text
        if !keepsOfficial { official = nil }
    }

    /// Drops the values a new propulsion or fuel no longer uses.
    public mutating func keep(only fields: [ConsumptionField]) {
        let kept = inputs.filter { fields.contains($0.key) }
        guard kept.count != inputs.count else { return }
        inputs = kept
        official = nil
    }

    public var invalid: Set<ConsumptionField> {
        Set(inputs.filter { Self.parse($0.key, $0.value) == nil }.keys)
    }

    /// Nil when nothing was filled. An unreadable or impossible value throws instead of being dropped or rounded.
    public func build() throws -> VehicleConsumption? {
        if inputs.isEmpty { return nil }
        guard invalid.isEmpty else { throw VehicleConsumptionError.outOfRange }
        func value(_ field: ConsumptionField) -> Int? { inputs[field].flatMap { Self.parse(field, $0) } }
        return try VehicleConsumption(
            ethanol: .of(value(.ethanolCity), value(.ethanolHighway)),
            gasoline: .of(value(.gasolineCity), value(.gasolineHighway)),
            diesel: .of(value(.dieselCity), value(.dieselHighway)),
            kwhPer100KmTenths: value(.kwh), official: official
        )
    }

    /// Every published value of the exact version replaces what was typed; a plug-in hybrid keeps its typed kWh.
    public mutating func pick(_ model: FuelEconomyModel, edition: String, fields: [ConsumptionField], locale: Locale) {
        var published = ConsumptionForm(try? model.consumption(edition: edition), locale: locale)
        published.keep(only: fields)
        if fields.contains(.kwh), published.inputs[.kwh] == nil { published.inputs[.kwh] = inputs[.kwh] }
        self = published
    }

    /// One decimal place in the language of the screen, without grouping.
    public static func format(tenths: Int, locale: Locale) -> String {
        "\(tenths / 10)\(locale.decimalSeparator ?? ".")\(tenths % 10)"
    }

    private static func parse(_ field: ConsumptionField, _ text: String) -> Int? {
        let clean = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard clean.range(of: "^[0-9]{1,3}([.,][0-9])?$", options: .regularExpression) != nil else { return nil }
        let parts = clean.split(whereSeparator: { $0 == "." || $0 == "," })
        guard let whole = parts.first.flatMap({ Int($0) }) else { return nil }
        let tenths = whole * 10 + (parts.count > 1 ? Int(parts[1]) ?? 0 : 0)
        return field.tenths.contains(tenths) ? tenths : nil
    }
}

/// Search for the exact Inmetro version. `edition` is nil while no table is on the device.
public struct ModelSearchState: Equatable, Sendable {
    public static let maximumShown = 40

    public var loading = true
    public var query = ""
    public private(set) var edition: String?
    public private(set) var sourceUrl: URL?
    public private(set) var results: [FuelEconomyModel] = []
    public private(set) var matches = 0

    public init() {}

    public mutating func show(_ catalog: FuelEconomyCatalog) {
        loading = false
        edition = catalog.edition
        sourceUrl = catalog.sourceUrl
    }

    public mutating func show(_ found: [FuelEconomyModel]) {
        results = Array(found.prefix(Self.maximumShown))
        matches = found.count
    }
}
