import Foundation

/// What the page of the cost at home shows for one vehicle (B-BR-ROAD-10, Android `HomeChargingUiState`).
public struct HomeChargingState: Equatable, Sendable {
    public private(set) var loading = true
    public private(set) var reference: DatedReference<HomeEnergyReference>?
    public private(set) var choice: HomeEnergyChoice
    public private(set) var billInput: String

    public init(choice: HomeEnergyChoice, locale: Locale) {
        self.choice = choice
        billInput = choice.billE4.map { Self.format(billE4: $0, locale: locale) } ?? ""
    }

    public var price: HomeEnergyPrice? { HomeChargingRule.price(choice, reference: reference?.value) }
    public var distributor: EnergyDistributor? { reference?.value.distributors.first { $0.id == choice.distributorId } }
    public var billInvalid: Bool { !isBillBlank && HomeChargingRule.parseBill(billInput) == nil }
    private var isBillBlank: Bool { billInput.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty }

    /// nil when nothing could be read; what is already shown stays.
    public mutating func show(_ table: DatedReference<HomeEnergyReference>?) {
        loading = false
        if let table { reference = table }
    }

    public mutating func pick(_ distributorId: String) { choice.distributorId = distributorId }

    /// An unfinished number never erases the last good value.
    public mutating func type(_ input: String) {
        billInput = input
        let typed = HomeChargingRule.parseBill(input)
        if typed != nil || isBillBlank { choice.billE4 = typed }
    }

    public func distributors(matching query: String) -> [EnergyDistributor] {
        let typed = MunicipalityCatalog.normalizeSearch(query)
        let all = reference?.value.distributors ?? []
        return typed.isEmpty ? all : all.filter { MunicipalityCatalog.normalizeSearch($0.name).contains(typed) }
    }

    /// Two to four decimals, without grouping.
    private static func format(billE4: Int, locale: Locale) -> String {
        var decimals = String(billE4 % 10_000 + 10_000).dropFirst()
        while decimals.count > 2, decimals.last == "0" { decimals.removeLast() }
        return "\(billE4 / 10_000)\(locale.decimalSeparator ?? ".")\(decimals)"
    }
}

extension EnergyDistributor {
    /// `today` is an ISO day. The last day still counts.
    public func hasEnded(today: String) -> Bool { validTo.map { $0 < today } ?? false }
}

extension EnergyFlag {
    /// `2026-12` as `12/2026`.
    public var monthLabel: String { month.split(separator: "-").reversed().joined(separator: "/") }
}
