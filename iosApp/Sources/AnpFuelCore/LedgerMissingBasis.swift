import Foundation

/// B-BR-MEX-04: what keeps a monthly number from being calculated, in words that tell the
/// driver what to record (Android `MonthlyMissingBasis`). The reason codes stay in the CSV.
public enum LedgerMissingBasis: CaseIterable, Sendable {
    case review, records, fullTank, odometer, distance, fillGap, odometerReset, mixed, cng
    case chargeEnergy, batteryLevel, earlier, current, values

    public static func of(_ code: String) -> LedgerMissingBasis {
        if code.contains("odometer-unit-unverified") { return .review }
        if code.hasPrefix("baseline-incomplete") || code == "comparison-baseline-zero" { return .earlier }
        if code.hasPrefix("current-incomplete") { return .current }
        switch code {
        case "no-records": return .records
        case "full-anchors-required": return .fullTank
        case "odometer-missing": return .odometer
        case "distance-nonpositive": return .distance
        case "declared-fill-gap": return .fillGap
        case "odometer-segment-boundary": return .odometerReset
        case "phev-shared-distance", "unsupported-mixed-method", "incompatible-unit": return .mixed
        case "unsupported-gnv-method": return .cng
        case "energy-unmeasured", "partial-measurement": return .chargeEnergy
        case "soc-inconsistent": return .batteryLevel
        default: return .values
        }
    }

    public var localizedText: String {
        let bundle = CoreLocalization.bundle
        switch self {
        case .review: return String(localized: "android.monthly_review_required", bundle: bundle)
        case .records: return String(localized: "android.monthly_missing_records", bundle: bundle)
        case .fullTank: return String(localized: "android.monthly_missing_full_tank", bundle: bundle)
        case .odometer: return String(localized: "android.monthly_missing_odometer", bundle: bundle)
        case .distance: return String(localized: "android.monthly_missing_distance", bundle: bundle)
        case .fillGap: return String(localized: "android.monthly_missing_fill_gap", bundle: bundle)
        case .odometerReset: return String(localized: "android.monthly_missing_odometer_reset", bundle: bundle)
        case .mixed: return String(localized: "android.monthly_missing_mixed", bundle: bundle)
        case .cng: return String(localized: "android.monthly_missing_cng", bundle: bundle)
        case .chargeEnergy: return String(localized: "android.monthly_missing_charge_energy", bundle: bundle)
        case .batteryLevel: return String(localized: "android.monthly_missing_battery_level", bundle: bundle)
        case .earlier: return String(localized: "android.monthly_missing_earlier", bundle: bundle)
        case .current: return String(localized: "android.monthly_missing_current", bundle: bundle)
        case .values: return String(localized: "android.monthly_missing_values", bundle: bundle)
        }
    }
}
