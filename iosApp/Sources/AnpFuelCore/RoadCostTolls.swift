import Foundation

/// Toll prices of one trip (B-BR-ROAD-02 and 04). Swift port of Android `TollChargeRule.kt` and
/// `RouteTollSummary.kt`. Zero postfix unwrap operators anywhere in this file.

public enum TollBase: Sendable {
    case moto, car, axle
}

/// Toll classes (B-BR-ROAD-04). `halves` is the multiplier of `base` in halves.
public enum TollVehicleClass: String, CaseIterable, Identifiable, Sendable {
    case motorcycle = "MOTORCYCLE"
    case car = "CAR"
    case carTrailer3Axles = "CAR_TRAILER_3_AXLES"
    case carTrailer4Axles = "CAR_TRAILER_4_AXLES"
    case commercial2 = "COMMERCIAL_2"
    case commercial3 = "COMMERCIAL_3"
    case commercial4 = "COMMERCIAL_4"
    case commercial5 = "COMMERCIAL_5"
    case commercial6 = "COMMERCIAL_6"
    case commercial7 = "COMMERCIAL_7"
    case commercial8 = "COMMERCIAL_8"
    case commercial9 = "COMMERCIAL_9"

    public var id: String { rawValue }

    public var base: TollBase {
        switch self {
        case .motorcycle: return .moto
        case .car, .carTrailer3Axles, .carTrailer4Axles: return .car
        default: return .axle
        }
    }

    public var halves: Int64 {
        switch self {
        case .motorcycle, .car: return 2
        case .carTrailer3Axles: return 3
        case .carTrailer4Axles: return 4
        default: return Int64(axles) * 2
        }
    }

    public var axles: Int {
        switch self {
        case .motorcycle, .car, .commercial2: return 2
        case .carTrailer3Axles, .commercial3: return 3
        case .carTrailer4Axles, .commercial4: return 4
        case .commercial5: return 5
        case .commercial6: return 6
        case .commercial7: return 7
        case .commercial8: return 8
        case .commercial9: return 9
        }
    }
}

public enum TollChargeRule {
    /// Centavos one pass costs, or nil when no price was published for the class.
    public static func charge(_ toll: Toll, vehicleClass: TollVehicleClass, weekend: Bool) -> Int64? {
        guard toll.priceStatus != .unknown,
              let base = weekendBase(toll, vehicleClass, weekend) ?? toll.prices.price(of: vehicleClass.base) else { return nil }
        return (base * vehicleClass.halves + 1) / 2
    }

    public static func usesWeekendPrice(_ toll: Toll, vehicleClass: TollVehicleClass, weekend: Bool) -> Bool {
        weekendBase(toll, vehicleClass, weekend) != nil
    }

    /// Weekend prices apply on Saturday and Sunday; holidays are not published apart.
    public static func isWeekend(isoDay: String) -> Bool {
        guard let date = AnpCalendar.parseIsoDay(isoDay) else { return false }
        let weekday = AnpCalendar.utc.component(.weekday, from: date)
        return weekday == 1 || weekday == 7
    }

    private static func weekendBase(_ toll: Toll, _ vehicleClass: TollVehicleClass, _ weekend: Bool) -> Int64? {
        weekend ? toll.weekendPrices.price(of: vehicleClass.base) : nil
    }
}

/// One charge of a trip. `centavos` is nil when the price is unknown or depends on the distance.
public struct TollCharge: Equatable, Sendable {
    public let toll: Toll
    public let centavos: Int64?
    public let returning: Bool
    public let weekendPrice: Bool

    public init(toll: Toll, centavos: Int64?, returning: Bool = false, weekendPrice: Bool = false) {
        self.toll = toll
        self.centavos = centavos
        self.returning = returning
        self.weekendPrice = weekendPrice
    }
}

/// Tolls of a trip for one vehicle class; what has no price is counted, never added (B-BR-ROAD-02).
public struct RouteTollSummary: Equatable, Sendable {
    public let vehicleClass: TollVehicleClass
    public let charges: [TollCharge]

    public init(vehicleClass: TollVehicleClass, charges: [TollCharge]) {
        self.vehicleClass = vehicleClass
        self.charges = charges
    }

    public var totalCentavos: Int64 { charges.reduce(0) { $0 + ($1.centavos ?? 0) } }
    public var priced: Int { charges.filter { $0.centavos != nil }.count }
    public var byDistance: Int { charges.filter { $0.toll.byDistance }.count }
    public var unknown: Int { charges.count - priced - byDistance }
    public var unconfirmed: Int { charges.filter { $0.centavos != nil && $0.toll.priceStatus == .unconfirmed }.count }
    public var hasFreeFlow: Bool { charges.contains { $0.toll.kind == .freeFlow } }
    /// True when the total covers every toll of the trip.
    public var isComplete: Bool { priced == charges.count }

    /// `returning` is the way back matched on its own, so one-way charges are not doubled.
    public static func of(
        _ outbound: [Toll], vehicleClass: TollVehicleClass, weekend: Bool = false, returning: [Toll] = [],
        returningWeekend: Bool? = nil
    ) -> RouteTollSummary {
        let back = returningWeekend ?? weekend
        return RouteTollSummary(
            vehicleClass: vehicleClass,
            charges: outbound.map { charge($0, vehicleClass, weekend, returning: false) }
                + returning.map { charge($0, vehicleClass, back, returning: true) }
        )
    }

    private static func charge(
        _ toll: Toll, _ vehicleClass: TollVehicleClass, _ weekend: Bool, returning: Bool
    ) -> TollCharge {
        let centavos = toll.byDistance ? nil : TollChargeRule.charge(toll, vehicleClass: vehicleClass, weekend: weekend)
        return TollCharge(
            toll: toll, centavos: centavos, returning: returning,
            weekendPrice: centavos != nil && TollChargeRule.usesWeekendPrice(toll, vehicleClass: vehicleClass, weekend: weekend)
        )
    }
}
