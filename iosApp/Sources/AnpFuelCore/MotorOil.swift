import Foundation

public struct MotorOilYear: Equatable, Sendable {
    public let year: Int
    public let samples: Int
    public let nonconforming: Int
}

public struct MotorOilBrand: Equatable, Identifiable, Sendable {
    public let brand: String
    public let holder: String?
    public let samples: Int
    public let nonconforming: Int
    public let lastYear: Int?

    public var id: String { "\(brand)\u{0}\(holder ?? "")" }
}

/// One sample ANP found out of specification, as in its bulletin.
public struct NonconformingOil: Equatable, Sendable {
    public let brand: String
    public let holder: String?
    public let grade: String?
    public let level: String?
    public let batch: String?
    public let bulletin: String?
    public let year: Int?
    public let summary: String?
}

/// ANP's lubricant monitoring (PML): what was sampled, never what to buy.
public struct MotorOilReport: Equatable, Sendable {
    public let years: [MotorOilYear]
    public let brands: [MotorOilBrand]
    public let recentNonconforming: [NonconformingOil]

    public var period: ClosedRange<Int>? {
        guard let first = years.map(\.year).min(), let last = years.map(\.year).max() else { return nil }
        return first...last
    }
}

/// B-BR-ROAD-11: counts next to every rate, no rate below five samples and no ranking.
public enum MotorOilRule {
    public static let minimumSamplesForRate = 5

    /// Share of samples out of specification in tenths of a percent, or nil when the sample is too small.
    public static func nonconformingTenths(samples: Int, nonconforming: Int) -> Int? {
        samples < minimumSamplesForRate ? nil : (nonconforming * 1_000 + samples / 2) / samples
    }

    /// Always alphabetical: the order says nothing about quality.
    public static func find(_ report: MotorOilReport, query: String) -> [MotorOilBrand] {
        let typed = SearchKey.of(query)
        return report.brands
            .map { (name: SearchKey.of($0.brand), row: $0) }
            .filter { typed.isEmpty || $0.name.contains(typed) }
            .sorted { ($0.name, $0.row.holder ?? "") < ($1.name, $1.row.holder ?? "") }
            .map(\.row)
    }

    public static func failures(of brand: MotorOilBrand, in report: MotorOilReport) -> [NonconformingOil] {
        report.recentNonconforming.filter {
            $0.brand == brand.brand && (brand.holder == nil || $0.holder == nil || $0.holder == brand.holder)
        }
    }
}
