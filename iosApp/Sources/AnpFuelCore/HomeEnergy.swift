import Foundation

/// ANEEL residential tariff of one distributor before taxes. `kwhE4` is TUSD plus TE in ten-thousandths of a real per
/// kWh; dates are ISO days.
public struct EnergyDistributor: Equatable, Identifiable, Sendable {
    public let id: String
    public let name: String
    public let cnpj: String?
    public let kwhE4: Int
    public let validFrom: String?
    public let validTo: String?
    public let act: String?
}

/// Tariff flag of `month` (`YYYY-MM`) and what it adds per kWh, in ten-thousandths of a real.
public struct EnergyFlag: Equatable, Sendable {
    public let name: String
    public let month: String
    public let surchargeE4: Int
}

public struct HomeEnergyReference: Equatable, Sendable {
    public let flag: EnergyFlag
    public let distributors: [EnergyDistributor]
}

/// What the person picked or typed on this device.
public struct HomeEnergyChoice: Codable, Equatable, Sendable {
    public var distributorId: String?
    public var billE4: Int?

    public init(distributorId: String? = nil, billE4: Int? = nil) {
        self.distributorId = distributorId
        self.billE4 = billE4
    }
}

/// A price per kWh and where it came from.
public enum HomeEnergyPrice: Equatable, Sendable {
    /// Typed from the electricity bill, taxes included.
    case bill(e4: Int)
    /// ANEEL tariff plus flag, before taxes.
    case reference(e4: Int, distributor: EnergyDistributor, flag: EnergyFlag)

    public var e4: Int {
        switch self {
        case .bill(let e4), .reference(let e4, _, _): return e4
        }
    }
}

/// B-BR-ROAD-10: the cost of charging at home, from the bill or from the distributor the person picked.
public enum HomeChargingRule {
    static let billRange = 1...100_000
    private static let flagGraceDays = 4

    /// The typed value wins. Nil when the person chose nothing or the distributor is not in the table.
    public static func price(_ choice: HomeEnergyChoice, reference: HomeEnergyReference?) -> HomeEnergyPrice? {
        if let bill = choice.billE4 { return .bill(e4: bill) }
        guard let reference, let picked = reference.distributors.first(where: { $0.id == choice.distributorId }) else { return nil }
        return .reference(e4: picked.kwhE4 + reference.flag.surchargeE4, distributor: picked, flag: reference.flag)
    }

    /// ANEEL names the flag of a month before it starts; from the fifth day on, the one of an earlier month is late.
    public static func isLate(_ flag: EnergyFlag, today: String) -> Bool {
        guard let day = AnpCalendar.parseIsoDay(today) else { return false }
        return flag.month < String(AnpCalendar.isoDay(day.addingTimeInterval(TimeInterval(-flagGraceDays * 86_400))).prefix(7))
    }

    /// Wh x e4 / 1,000 (kWh) / 100 (centavos), half up. Nil for an energy or a price that cannot be charged.
    public static func costCentavos(energyWh: Int64, priceE4: Int) -> Int64? {
        guard energyWh >= 0, priceE4 > 0 else { return nil }
        let (product, overflow) = energyWh.multipliedReportingOverflow(by: Int64(priceE4))
        guard !overflow, product <= Int64.max - 50_000 else { return nil }
        return (product + 50_000) / 100_000
    }

    public static func costPer100KmCentavos(kwhPer100KmTenths: Int, priceE4: Int) -> Int64? {
        costCentavos(energyWh: Int64(kwhPer100KmTenths) * 100, priceE4: priceE4)
    }

    /// R$ per kWh as printed on the bill, up to R$ 10; nil when it cannot be read exactly.
    public static func parseBill(_ input: String) -> Int? {
        let clean = input.trimmingCharacters(in: .whitespacesAndNewlines)
        guard clean.range(of: "^[0-9]{1,2}([.,][0-9]{1,4})?$", options: .regularExpression) != nil else { return nil }
        let parts = clean.split(whereSeparator: { $0 == "." || $0 == "," })
        let decimals = parts.count > 1 ? String(parts[1]) : ""
        guard let whole = parts.first.flatMap({ Int($0) }),
              let fraction = Int(decimals.padding(toLength: 4, withPad: "0", startingAt: 0)) else { return nil }
        let e4 = whole * 10_000 + fraction
        return billRange.contains(e4) ? e4 : nil
    }
}

/// B-BR-ROAD-10 distributor picked and bill value typed on this device; never sent anywhere.
public final class HomeEnergyChoiceStore: @unchecked Sendable {
    private let file: URL
    private let lock = NSLock()

    public init(directory: URL = IosLocalStore.defaultDirectory()) {
        file = directory.appendingPathComponent("home-energy-v1.json")
    }

    public func load() -> HomeEnergyChoice {
        lock.lock()
        defer { lock.unlock() }
        guard let data = try? Data(contentsOf: file),
              var choice = try? JSONDecoder().decode(HomeEnergyChoice.self, from: data) else { return HomeEnergyChoice() }
        if let bill = choice.billE4, !HomeChargingRule.billRange.contains(bill) { choice.billE4 = nil }
        return choice
    }

    public func save(_ choice: HomeEnergyChoice) {
        lock.lock()
        defer { lock.unlock() }
        guard let data = try? JSONEncoder().encode(choice) else { return }
        try? FileManager.default.createDirectory(at: file.deletingLastPathComponent(), withIntermediateDirectories: true)
        try? data.write(to: file, options: .atomic)
        var url = file
        var values = URLResourceValues()
        values.isExcludedFromBackup = true
        try? url.setResourceValues(values)
    }
}
