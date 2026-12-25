import Foundation

/// The billing period of a plan, as the store states it. The server's plan identifier is never shown.
public enum PremiumPlanPeriod: Equatable, Sendable {
    public enum Unit: Sendable { case day, week, month, year }

    case week, month, year, other
    case months(Int)

    public init(_ unit: Unit, _ count: Int) {
        switch (unit, count) {
        case (.week, 1), (.day, 7): self = .week
        case (.month, 1): self = .month
        case (.year, 1): self = .year
        case (.month, 2...): self = .months(count)
        default: self = .other
        }
    }

    /// Keeps the order of the catalog. A free first month only describes the plans next to each other that have it.
    public static func offerGroups<Plan>(_ plans: [Plan], isTrial: (Plan) -> Bool) -> [[Plan]] {
        var groups: [[Plan]] = []
        for plan in plans {
            if let first = groups.last?.first, isTrial(first) == isTrial(plan) {
                groups[groups.count - 1].append(plan)
            } else {
                groups.append([plan])
            }
        }
        return groups
    }
}

/// What Premium adds in this app, in the order of its lists. The bundle grants other capabilities that no screen
/// uses (B-BR-STORE-13).
public enum PremiumBenefit: CaseIterable, Sendable {
    case vehicles, radar, targets, reports, calculator

    /// What the server grants. One capability can open more than one benefit.
    public var capability: String {
        switch self {
        case .vehicles: return "vehicles.multiple"
        case .radar, .targets: return "alerts.advanced"
        case .reports, .calculator: return "professional.report"
        }
    }
}

extension PremiumStatusWire {
    /// The end of the paid access. A state without access must not suggest a usable date.
    public var shownAccessEnd: String? {
        guard ["ACTIVE", "CANCELED", "GRACE"].contains(state), !onlyAdEarned else { return nil }
        return validUntil
    }

    /// Bought or granted outside the App Store, where this app can neither change nor cancel it.
    public var isActiveElsewhere: Bool {
        hasPaidSource && !tiers.isEmpty && !tiers.contains { $0.source == "app_store" }
    }

    public var adEarnedUntil: String? { tiers.first { $0.source == "ads" }?.validUntil }

    public var explainsKeptRecords: Bool { state != "ACTIVE" && retainedDataAccess }

    public var listedBenefits: [PremiumBenefit] { PremiumBenefit.allCases.filter { capabilities.contains($0.capability) } }
}
