import Foundation

public enum VehicleConsumptionError: Error, Equatable, Sendable {
    case missingValue
    case outOfRange
    case incompleteOfficialModel
}

/// City and highway km/l of one fuel, in tenths. A value nobody published or typed is nil.
public struct RoadEfficiency: Codable, Equatable, Sendable {
    public static let tenthsRange = 5...1_500

    public let cityTenths: Int?
    public let highwayTenths: Int?

    public init(cityTenths: Int?, highwayTenths: Int?) throws {
        guard cityTenths != nil || highwayTenths != nil else { throw VehicleConsumptionError.missingValue }
        for value in [cityTenths, highwayTenths].compactMap({ $0 }) where !Self.tenthsRange.contains(value) {
            throw VehicleConsumptionError.outOfRange
        }
        self.cityTenths = cityTenths
        self.highwayTenths = highwayTenths
    }

    /// Nil when neither road has a value.
    public static func of(_ cityTenths: Int?, _ highwayTenths: Int?) throws -> RoadEfficiency? {
        guard cityTenths != nil || highwayTenths != nil else { return nil }
        return try RoadEfficiency(cityTenths: cityTenths, highwayTenths: highwayTenths)
    }

    public init(from decoder: Decoder) throws {
        let row = try decoder.container(keyedBy: CodingKeys.self)
        try self.init(
            cityTenths: row.decodeIfPresent(Int.self, forKey: .cityTenths),
            highwayTenths: row.decodeIfPresent(Int.self, forKey: .highwayTenths)
        )
    }
}

/// The exact row of the Inmetro table the person picked.
public struct OfficialModel: Codable, Equatable, Sendable {
    public let id: String
    public let label: String
    public let edition: String

    public init(id: String, label: String, edition: String) throws {
        for text in [id, label, edition] where text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
            throw VehicleConsumptionError.incompleteOfficialModel
        }
        self.id = id
        self.label = label
        self.edition = edition
    }

    public init(from decoder: Decoder) throws {
        let row = try decoder.container(keyedBy: CodingKeys.self)
        try self.init(
            id: row.decode(String.self, forKey: .id), label: row.decode(String.self, forKey: .label),
            edition: row.decode(String.self, forKey: .edition)
        )
    }
}

/// B-BR-ROAD-07: what one registered car uses. `official` is set only while every value the table publishes is still
/// the published one; a typed value makes the consumption the person's own. It never leaves the device.
public struct VehicleConsumption: Codable, Equatable, Sendable {
    public static let kwhTenthsRange = 10...3_000

    public let ethanol: RoadEfficiency?
    public let gasoline: RoadEfficiency?
    public let diesel: RoadEfficiency?
    public let kwhPer100KmTenths: Int?
    public let official: OfficialModel?

    public init(
        ethanol: RoadEfficiency? = nil, gasoline: RoadEfficiency? = nil, diesel: RoadEfficiency? = nil,
        kwhPer100KmTenths: Int? = nil, official: OfficialModel? = nil
    ) throws {
        guard ethanol != nil || gasoline != nil || diesel != nil || kwhPer100KmTenths != nil else {
            throw VehicleConsumptionError.missingValue
        }
        if let kwhPer100KmTenths, !Self.kwhTenthsRange.contains(kwhPer100KmTenths) { throw VehicleConsumptionError.outOfRange }
        self.init(checkedEthanol: ethanol, gasoline: gasoline, diesel: diesel, kwh: kwhPer100KmTenths, official: official)
    }

    private init(checkedEthanol: RoadEfficiency?, gasoline: RoadEfficiency?, diesel: RoadEfficiency?, kwh: Int?, official: OfficialModel?) {
        ethanol = checkedEthanol
        self.gasoline = gasoline
        self.diesel = diesel
        kwhPer100KmTenths = kwh
        self.official = official
    }

    public init(from decoder: Decoder) throws {
        let row = try decoder.container(keyedBy: CodingKeys.self)
        try self.init(
            ethanol: row.decodeIfPresent(RoadEfficiency.self, forKey: .ethanol),
            gasoline: row.decodeIfPresent(RoadEfficiency.self, forKey: .gasoline),
            diesel: row.decodeIfPresent(RoadEfficiency.self, forKey: .diesel),
            kwhPer100KmTenths: row.decodeIfPresent(Int.self, forKey: .kwhPer100KmTenths),
            official: row.decodeIfPresent(OfficialModel.self, forKey: .official)
        )
    }

    /// Ethanol and gasoline are both known for the city, or both for the highway.
    public var comparesEthanol: Bool {
        (ethanol?.cityTenths != nil && gasoline?.cityTenths != nil)
            || (ethanol?.highwayTenths != nil && gasoline?.highwayTenths != nil)
    }

    /// Drops the energy a car of this propulsion cannot use; nil when nothing is left.
    public func forPropulsion(_ propulsion: Propulsion) -> VehicleConsumption? {
        let burnsFuel = propulsion.supportsFuel
        let hasFuel = ethanol != nil || gasoline != nil || diesel != nil
        let losesFuel = !burnsFuel && hasFuel
        let losesPower = !propulsion.supportsElectric && kwhPer100KmTenths != nil
        if !losesFuel && !losesPower { return self }
        let kwh = propulsion.supportsElectric ? kwhPer100KmTenths : nil
        guard burnsFuel ? hasFuel : kwh != nil else { return nil }
        // The remaining values are no longer the table row that was picked.
        return VehicleConsumption(
            checkedEthanol: burnsFuel ? ethanol : nil, gasoline: burnsFuel ? gasoline : nil,
            diesel: burnsFuel ? diesel : nil, kwh: kwh, official: nil
        )
    }
}

/// Average pump prices of the two flex fuels in the same city and week, in thousandths of a real.
public struct ParityPrices: Equatable, Sendable {
    public let ethanolMilli: Int64
    public let gasolineMilli: Int64

    public init(ethanolMilli: Int64, gasolineMilli: Int64) {
        self.ethanolMilli = ethanolMilli
        self.gasolineMilli = gasolineMilli
    }
}

public enum OwnCarVerdict: Equatable, Sendable { case ethanol, even, gasoline }

/// Ethanol km/l over gasoline km/l on one kind of road, in tenths of a percent.
public struct OwnCarLeg: Equatable, Sendable {
    public let thresholdTenths: Int
    public let verdict: OwnCarVerdict
}

public struct OwnCarParity: Equatable, Sendable {
    public let ratioTenths: Int
    public let city: OwnCarLeg?
    public let highway: OwnCarLeg?

    /// Nil when the city and the highway point to different fuels.
    public var verdict: OwnCarVerdict? {
        let known = [city?.verdict, highway?.verdict].compactMap { $0 }
        guard let first = known.first, known.allSatisfy({ $0 == first }) else { return nil }
        return first
    }
}

/// B-BR-ROAD-07: with both consumptions of the car known, ethanol pays off when its price over the gasoline price is
/// below its km/l over the gasoline km/l. Nil means the 70% general reference still applies.
public enum OwnCarParityRule {
    public static func evaluate(_ prices: ParityPrices, consumption: VehicleConsumption?) -> OwnCarParity? {
        guard let ethanol = consumption?.ethanol, let gasoline = consumption?.gasoline,
              let ratio = tenths(prices.ethanolMilli, prices.gasolineMilli) else { return nil }
        let city = leg(ratio, ethanol.cityTenths, gasoline.cityTenths)
        let highway = leg(ratio, ethanol.highwayTenths, gasoline.highwayTenths)
        guard city != nil || highway != nil else { return nil }
        return OwnCarParity(ratioTenths: ratio, city: city, highway: highway)
    }

    private static func leg(_ ratio: Int, _ ethanol: Int?, _ gasoline: Int?) -> OwnCarLeg? {
        guard let ethanol, let gasoline, let threshold = tenths(Int64(ethanol), Int64(gasoline)) else { return nil }
        // Compare what the screen shows, so equal percentages never carry a winner.
        let verdict: OwnCarVerdict = ratio < threshold ? .ethanol : ratio > threshold ? .gasoline : .even
        return OwnCarLeg(thresholdTenths: threshold, verdict: verdict)
    }

    /// Part over whole in tenths of a percent, half up; nil for a value that is not positive.
    static func tenths(_ part: Int64, _ whole: Int64) -> Int? {
        guard part > 0, whole > 0, whole <= Int64.max / 2 else { return nil }
        let (scaled, overflow) = part.multipliedReportingOverflow(by: 2_000)
        guard !overflow, scaled <= Int64.max - whole else { return nil }
        return Int(exactly: (scaled + whole) / (2 * whole))
    }
}
