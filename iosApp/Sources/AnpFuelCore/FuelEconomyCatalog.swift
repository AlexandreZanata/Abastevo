import Foundation

public enum ModelPropulsion: String, Decodable, Sendable {
    case combustion = "COMBUSTION"
    case hybrid = "HYBRID"
    case pluginHybrid = "PLUGIN_HYBRID"
    case electric = "ELECTRIC"
}

public enum ModelFuel: String, Decodable, Sendable {
    case flex = "FLEX"
    case gasoline = "GASOLINE"
    case ethanol = "ETHANOL"
    case diesel = "DIESEL"
    case electric = "ELECTRIC"
}

/// One version of the Inmetro table. Consumption is in tenths of km/l and diesel uses the gasoline columns, as
/// published; `mjKm` is hundredths of MJ/km.
public struct FuelEconomyModel: Equatable, Identifiable, Sendable {
    public let id: String
    public var category = ""
    public let brand: String
    public let model: String
    public var version = ""
    public var engine = ""
    public var transmission = ""
    public let propulsion: ModelPropulsion
    public let fuel: ModelFuel
    public var ethanolCity: Int?
    public var ethanolHighway: Int?
    public var gasolineCity: Int?
    public var gasolineHighway: Int?
    public var mjKm: Int?
    public var rangeKm: Int?

    /// Inmetro leaves some versions blank or as a dash; the engine then tells the car apart.
    public var namedByEngine: Bool { !Self.hasText(version) }

    public var name: String {
        [brand, model, namedByEngine ? engine : version].filter(Self.hasText).joined(separator: " ")
    }

    /// Nil when the table publishes no usable value for this version.
    public func consumption(edition: String) throws -> VehicleConsumption? {
        let official = try OfficialModel(id: id, label: name, edition: edition)
        if propulsion == .electric {
            return try kwhPer100KmTenths().map { try VehicleConsumption(kwhPer100KmTenths: $0, official: official) }
        }
        let ethanol = try RoadEfficiency.of(ethanolCity, ethanolHighway)
        let petrol = try RoadEfficiency.of(gasolineCity, gasolineHighway)
        if ethanol == nil && petrol == nil { return nil }
        // A plug-in hybrid's MJ/km mixes fuel and battery, so its kWh stays for the person to type.
        guard fuel == .diesel else { return try VehicleConsumption(ethanol: ethanol, gasoline: petrol, official: official) }
        return try petrol.map { try VehicleConsumption(diesel: $0, official: official) }
    }

    /// 1 kWh is 3.6 MJ: hundredths of MJ/km x 10 / 36 x 10 gives tenths of kWh per 100 km, half up.
    private func kwhPer100KmTenths() throws -> Int? {
        guard let mjKm else { return nil }
        guard (0...1_000_000).contains(mjKm) else { throw VehicleConsumptionError.outOfRange }
        return (mjKm * 200 + 36) / 72
    }

    static func hasText(_ text: String) -> Bool { text.contains { $0.isLetter || $0.isNumber } }
}

public struct FuelEconomyCatalog: Equatable, Sendable {
    public let edition: String
    public let sourceUrl: URL?
    public let vehicles: [FuelEconomyModel]
}

/// Finds the exact version by its words. Nothing similar is ever suggested: a version appears only when every typed
/// word starts one of its words, and only when the registered car's propulsion and fuel allow it.
public struct FuelEconomySearch: Sendable {
    private struct Row: Sendable {
        let model: FuelEconomyModel
        let words: [String]
        let order: String
    }

    private static let minimumQueryLength = 2
    private let rows: [Row]

    public init(_ catalog: FuelEconomyCatalog) {
        let found: [Row] = catalog.vehicles.compactMap { model in
            guard let consumption = try? model.consumption(edition: catalog.edition) else { return nil }
            _ = consumption
            let text = "\(model.name) \(model.engine) \(model.transmission)"
            return Row(model: model, words: Self.words(text), order: SearchKey.of(text))
        }
        rows = found.sorted { ($0.order, $0.model.id) < ($1.order, $1.model.id) }
    }

    public func find(_ query: String, propulsion: Propulsion, fuel: FuelProduct?) -> [FuelEconomyModel] {
        let typed = Self.words(query)
        guard typed.reduce(0, { $0 + $1.count }) >= Self.minimumQueryLength else { return [] }
        return rows.filter { row in
            Self.fits(row.model, propulsion, fuel)
                && typed.allSatisfy { word in row.words.contains { $0.hasPrefix(word) } }
        }.map(\.model)
    }

    private static func fits(_ model: FuelEconomyModel, _ propulsion: Propulsion, _ fuel: FuelProduct?) -> Bool {
        let sameKind: Bool
        switch propulsion {
        case .electric: return model.propulsion == .electric
        case .plugInHybrid: sameKind = model.propulsion == .pluginHybrid
        // The table lists some mild hybrids as combustion.
        case .combustion, .flex, .hybrid, .mildHybrid:
            sameKind = model.propulsion == .combustion || model.propulsion == .hybrid
        }
        return sameKind && (model.fuel == .diesel) == (fuel == .dieselS10 || fuel == .dieselS500)
    }

    private static func words(_ text: String) -> [String] {
        SearchKey.of(text).unicodeScalars.split { scalar in
            !(("A"..."Z").contains(scalar) || ("0"..."9").contains(scalar) || scalar == ".")
        }.map { String($0) }
    }
}

/// Accent-insensitive comparison key, as Android's `MunicipalitySearchTextNormalizer`.
enum SearchKey {
    static func of(_ text: String) -> String {
        var kept = String.UnicodeScalarView()
        let plain = text.replacingOccurrences(of: "'", with: "").replacingOccurrences(of: "-", with: " ")
        for scalar in plain.decomposedStringWithCanonicalMapping.unicodeScalars
        where scalar.properties.generalCategory != .nonspacingMark {
            kept.append(scalar)
        }
        return String(kept).split(whereSeparator: \.isWhitespace).joined(separator: " ").uppercased()
    }
}
