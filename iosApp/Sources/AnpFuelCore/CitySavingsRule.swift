import Foundation

/// What a reference tank costs less at the lowest surveyed price than at the city average.
public struct CitySaving: Equatable, Sendable {
    public let product: FuelProduct
    public let lowestMilli: Int64
    public let averageMilli: Int64
    public let litres: Int
    public let amountMilli: Int64
}

public enum EthanolParityPosition: Equatable, Sendable { case below, even, above }

/// Average ethanol price over average regular gasoline price, in tenths of a percent.
public struct EthanolParity: Equatable, Sendable {
    public let ratioTenths: Int
    public let position: EthanolParityPosition

    /// Never rounds 69.6% up or 70.4% down to the 70% the sentence compares with.
    public var wholePercent: Int {
        switch position {
        case .below: return min((ratioTenths + 5) / 10, 69)
        case .even: return 70
        case .above: return max((ratioTenths + 5) / 10, 71)
        }
    }
}

/// B-BR-HOME-SAVINGS-01, as Android's `CitySavingsRule`: a thin, incomplete or flat sample shows nothing.
public enum CitySavingsRule {
    public static let referenceLitres = 50
    public static let minimumStations = 5
    private static let parityReferenceTenths = 700
    private static let leadingFuels: [FuelProduct] = [.gasolineRegular, .ethanol, .dieselS10, .dieselS500]

    public static func saving(_ averages: [AnpMunicipalityAverage]) -> CitySaving? {
        for fuel in leadingFuels {
            if let row = averages.first(where: { $0.product == fuel }), let found = saving(for: row) { return found }
        }
        return nil
    }

    public static func ethanolParity(_ averages: [AnpMunicipalityAverage]) -> EthanolParity? {
        guard let ethanol = sampledAverage(averages, .ethanol),
              let gasoline = sampledAverage(averages, .gasolineRegular) else { return nil }
        // Half up, in integers: (1000 × ethanol ÷ gasoline) + ½.
        let (scaled, overflow) = ethanol.multipliedReportingOverflow(by: 2_000)
        guard !overflow, gasoline <= Int64.max / 2, scaled <= Int64.max - gasoline else { return nil }
        guard let tenths = Int(exactly: (scaled + gasoline) / (2 * gasoline)) else { return nil }
        let position: EthanolParityPosition = tenths < parityReferenceTenths ? .below : tenths > parityReferenceTenths ? .above : .even
        return EthanolParity(ratioTenths: tenths, position: position)
    }

    private static func saving(for row: AnpMunicipalityAverage) -> CitySaving? {
        guard hasMinimumSample(row), let lowest = row.minimumMilli, lowest > 0,
              let average = row.averageMilli, average > lowest else { return nil }
        let (amount, overflow) = (average - lowest).multipliedReportingOverflow(by: Int64(referenceLitres))
        guard !overflow else { return nil }
        return CitySaving(
            product: row.product, lowestMilli: lowest, averageMilli: average, litres: referenceLitres, amountMilli: amount
        )
    }

    private static func sampledAverage(_ averages: [AnpMunicipalityAverage], _ fuel: FuelProduct) -> Int64? {
        guard let row = averages.first(where: { $0.product == fuel }), hasMinimumSample(row),
              let average = row.averageMilli, average > 0 else { return nil }
        return average
    }

    private static func hasMinimumSample(_ row: AnpMunicipalityAverage) -> Bool { (row.stationCount ?? 0) >= minimumStations }
}
