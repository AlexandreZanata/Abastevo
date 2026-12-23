import Foundation

/// Editable ledger entry text, turned into an exact record (Android `LedgerEntriesViewModel.buildDraft`).
///
/// The user must choose a registered vehicle. Refuels need fuel propulsion and a
/// ledger fuel; charges need electric propulsion. Decimal inputs accept a comma or
/// a period and never round: extra non-zero digits refuse the save. Blank optional
/// fields stay absent, never zero-filled. Saving through the form completes the
/// review of a migrated record.
/// Zero postfix unwrap operators anywhere in this file.
public enum LedgerFormError: String, Error, Equatable, Sendable {
    case vehicleRequired = "vehicle-required"
    case kindUnsupported = "kind-unsupported"
    case refuelUnavailable = "refuel-unavailable"
    case chargeUnavailable = "charge-unavailable"
    case fuelRequired = "fuel-required"
    case dateInvalid = "date-invalid"
    case quantityInvalid = "quantity-invalid"
    case totalInvalid = "total-invalid"
    case unitPriceInvalid = "unit-price-invalid"
    case energyInvalid = "energy-invalid"
    case socInvalid = "soc-invalid"
    case feesInvalid = "fees-invalid"
    case odometerInvalid = "odometer-invalid"
    case noteInvalid = "note-invalid"
    case rateInvalid = "rate-invalid"
    case tariffInvalid = "tariff-invalid"
    case stationInvalid = "station-invalid"
    case recordInvalid = "record-invalid"
    /// The write failed. The form keeps what was typed.
    case notSaved = "not-saved"

    public var localizedMessage: String {
        switch self {
        case .vehicleRequired: return String(localized: "ledger.form.chooseVehicle", bundle: CoreLocalization.bundle)
        case .kindUnsupported: return String(localized: "ledger.form.kindUnsupported", bundle: CoreLocalization.bundle)
        case .refuelUnavailable: return String(localized: "android.ledger_entry_fuel_unavailable", bundle: CoreLocalization.bundle)
        case .chargeUnavailable: return String(localized: "android.ledger_entry_charge_unavailable", bundle: CoreLocalization.bundle)
        case .fuelRequired: return String(localized: "ledger.form.chooseFuel", bundle: CoreLocalization.bundle)
        case .dateInvalid: return String(localized: "android.ledger_entry_validation_date", bundle: CoreLocalization.bundle)
        case .quantityInvalid: return String(localized: "android.ledger_entry_validation_quantity", bundle: CoreLocalization.bundle)
        case .totalInvalid: return String(localized: "android.ledger_entry_validation_total", bundle: CoreLocalization.bundle)
        case .unitPriceInvalid: return String(localized: "android.ledger_entry_validation_unit_price", bundle: CoreLocalization.bundle)
        case .energyInvalid: return String(localized: "android.ledger_entry_validation_quantity", bundle: CoreLocalization.bundle)
        case .socInvalid: return String(localized: "android.ledger_entry_validation_soc", bundle: CoreLocalization.bundle)
        case .feesInvalid: return String(localized: "android.ledger_entry_validation_fees", bundle: CoreLocalization.bundle)
        case .odometerInvalid: return String(localized: "android.ledger_entry_validation_odometer", bundle: CoreLocalization.bundle)
        case .noteInvalid: return String(localized: "ledger.form.invalidNote", bundle: CoreLocalization.bundle)
        case .rateInvalid: return String(localized: "android.ledger_entry_validation_rate", bundle: CoreLocalization.bundle)
        case .tariffInvalid: return String(localized: "android.ledger_entry_validation_tariff", bundle: CoreLocalization.bundle)
        case .stationInvalid: return String(localized: "android.ledger_entry_validation_station", bundle: CoreLocalization.bundle)
        case .recordInvalid: return String(localized: "ledger.form.invalidRecord", bundle: CoreLocalization.bundle)
        case .notSaved: return String(localized: "ledger.form.notSaved", bundle: CoreLocalization.bundle)
        }
    }
}

public struct LedgerEntryForm: Equatable, Sendable {
    public var vehicleId: String?
    public var kind: LedgerEntryKind
    public var occurredAtMillis: Int64
    public var fuel: LedgerFuel?
    public var quantityText: String
    public var totalText: String
    public var unitPriceText: String
    public var fill: LedgerFill
    public var category: LedgerExpenseCategory
    public var energyKwhText: String
    public var socStartText: String
    public var socEndText: String
    public var feesText: String
    /// Price of one kWh. It only simulates the total and is never saved.
    public var rateText = ""
    public var tariffIdText = ""
    public var tariffRevisionText = ""
    public var chargeContext: LedgerChargeContext?
    public var stationText = ""
    public var odometerKmText: String
    public var note: String
    public var opensOdometerSegment: Bool
    public var missedFillBefore: Bool

    public init(
        vehicleId: String? = nil,
        kind: LedgerEntryKind = .refuel,
        occurredAtMillis: Int64,
        fuel: LedgerFuel? = nil,
        quantityText: String = "",
        totalText: String = "",
        unitPriceText: String = "",
        fill: LedgerFill = .full,
        category: LedgerExpenseCategory = .other,
        energyKwhText: String = "",
        socStartText: String = "",
        socEndText: String = "",
        feesText: String = "",
        odometerKmText: String = "",
        note: String = "",
        opensOdometerSegment: Bool = false,
        missedFillBefore: Bool = false
    ) {
        self.vehicleId = vehicleId
        self.kind = kind
        self.occurredAtMillis = occurredAtMillis
        self.fuel = fuel
        self.quantityText = quantityText
        self.totalText = totalText
        self.unitPriceText = unitPriceText
        self.fill = fill
        self.category = category
        self.energyKwhText = energyKwhText
        self.socStartText = socStartText
        self.socEndText = socEndText
        self.feesText = feesText
        self.odometerKmText = odometerKmText
        self.note = note
        self.opensOdometerSegment = opensOdometerSegment
        self.missedFillBefore = missedFillBefore
    }

    /// The largest toll amount another page may fill in, R$ 100,000.
    public static let maximumTollCentavos: Int64 = 10_000_000

    /// A toll expense with the amount of a route; nothing is saved before the person confirms.
    public static func tollExpense(
        centavos: Int64, vehicleId: String?, occurredAtMillis: Int64, separator: String = ","
    ) -> LedgerEntryForm? {
        guard (1...maximumTollCentavos).contains(centavos) else { return nil }
        return LedgerEntryForm(
            vehicleId: vehicleId,
            kind: .expense,
            occurredAtMillis: occurredAtMillis,
            totalText: LedgerUnits.formatScaled(centavos, fractionDigits: 2, separator: separator),
            category: .tolls
        )
    }

    /// Prefilled text for an existing record: exact values, without grouping signs. See `LedgerUnits.inputSeparator`.
    public static func editing(_ record: LedgerEntryRecord, separator: String = ",") -> LedgerEntryForm {
        func money(_ value: Int64?) -> String {
            value.map { LedgerUnits.formatScaled($0, fractionDigits: 2, separator: separator) } ?? ""
        }
        func milli(_ value: Int64?) -> String {
            value.map { LedgerUnits.formatScaled($0, fractionDigits: 3, separator: separator) } ?? ""
        }
        var form = LedgerEntryForm(
            vehicleId: record.vehicleId,
            kind: record.kind,
            occurredAtMillis: record.occurredAtMillis,
            fuel: record.fuel,
            quantityText: record.kind == .refuel && record.quantityMilli > 0 ? milli(record.quantityMilli) : "",
            totalText: money(record.totalCentavos),
            unitPriceText: milli(record.unitPriceMilli),
            fill: record.fill,
            category: record.category ?? .other,
            energyKwhText: milli(record.energyWh),
            socStartText: record.socStartPercent.map { String($0) } ?? "",
            socEndText: record.socEndPercent.map { String($0) } ?? "",
            feesText: money(record.feesCentavos),
            odometerKmText: milli(record.odometerMetres),
            note: record.note,
            opensOdometerSegment: record.opensOdometerSegment,
            missedFillBefore: record.missedFillBefore
        )
        form.tariffIdText = record.tariffId ?? ""
        form.tariffRevisionText = record.tariffRevision ?? ""
        form.chargeContext = record.chargeContext
        form.stationText = record.stationId ?? ""
        return form
    }

    /// Energy times the typed price of one kWh, in centavos, rounded half up. A simulation: the total is typed apart.
    public var simulatedChargeCentavos: Int64? {
        guard kind == .charge, let energy = LedgerUnits.parseWh(fromKwh: energyKwhText.trimmed),
              let rate = LedgerUnits.parseRateMilli(rateText.trimmed) else { return nil }
        let product = energy.multipliedReportingOverflow(by: rate)
        guard !product.overflow, product.partialValue <= Int64.max - 5_000 else { return nil }
        return (product.partialValue + 5_000) / 10_000
    }

    /// A blank optional field is absent; text that does not parse is invalid.
    enum OptionalField<T> {
        case absent
        case value(T)
        case invalid

        var isInvalid: Bool {
            if case .invalid = self { return true }
            return false
        }

        var value: T? {
            if case .value(let wrapped) = self { return wrapped }
            return nil
        }
    }

    static func field<T>(_ text: String, _ parse: (String) -> T?) -> OptionalField<T> {
        let trimmed = text.trimmingCharacters(in: .whitespacesAndNewlines)
        if trimmed.isEmpty { return .absent }
        guard let parsed = parse(trimmed) else { return .invalid }
        return .value(parsed)
    }

    /// Builds the record to save. Everything `existing` holds is already in the form's fields.
    public func build(
        id: String,
        vehicles: [VehicleRecord],
        timezone: String
    ) -> Result<LedgerEntryRecord, LedgerFormError> {
        guard let vehicleId, let vehicle = vehicles.first(where: { $0.id == vehicleId }) else {
            return .failure(.vehicleRequired)
        }
        guard LedgerEntryKind.recordable.contains(kind) else { return .failure(.kindUnsupported) }
        let occurred = occurredAtMillis - (occurredAtMillis % 1000)
        guard occurred > 0, occurred <= LedgerBounds.maxEventMillis else { return .failure(.dateInvalid) }
        guard LedgerText.isValidNote(note) else { return .failure(.noteInvalid) }
        let maxOdometer = kind == .charge ? LedgerBounds.maxChargeOdometerMetres : LedgerBounds.maxDistanceMetres
        let odometerField = Self.field(odometerKmText) { LedgerUnits.parseKilometres($0, maximumMetres: maxOdometer) }
        if odometerField.isInvalid { return .failure(.odometerInvalid) }
        let odometer = odometerField.value
        if let refusal = Self.refusal(of: kind, for: vehicle.propulsion) { return .failure(refusal) }
        let record: LedgerEntryRecord
        switch kind {
        case .refuel:
            guard let chosen = fuel ?? LedgerFuel.from(vehicleFuel: vehicle.primaryFuel) else {
                return .failure(.fuelRequired)
            }
            guard let quantity = LedgerUnits.parseQuantityMilli(quantityText) else { return .failure(.quantityInvalid) }
            guard let total = LedgerUnits.parseCentavos(totalText) else { return .failure(.totalInvalid) }
            let priceField = Self.field(unitPriceText, LedgerUnits.parseUnitPriceMilli)
            if priceField.isInvalid { return .failure(.unitPriceInvalid) }
            let price = priceField.value
            let stationField = Self.field(stationText) { Self.canonicalId($0) }
            if stationField.isInvalid { return .failure(.stationInvalid) }
            record = LedgerEntryRecord(
                id: id, vehicleId: vehicle.id, kind: .refuel, occurredAtMillis: occurred, timezone: timezone,
                fuel: chosen, quantityMilli: quantity, totalCentavos: total, unitPriceMilli: price, fill: fill,
                stationId: stationField.value, odometerMetres: odometer, note: note,
                opensOdometerSegment: opensOdometerSegment, missedFillBefore: missedFillBefore
            )
        case .expense:
            guard let amount = LedgerUnits.parseCentavos(totalText) else { return .failure(.totalInvalid) }
            record = LedgerEntryRecord(
                id: id, vehicleId: vehicle.id, kind: .expense, occurredAtMillis: occurred, timezone: timezone,
                totalCentavos: amount, category: category, odometerMetres: odometer, note: note,
                opensOdometerSegment: opensOdometerSegment, missedFillBefore: missedFillBefore
            )
        case .charge:
            let energyField = Self.field(energyKwhText, LedgerUnits.parseWh(fromKwh:))
            if energyField.isInvalid { return .failure(.energyInvalid) }
            let totalField = Self.field(totalText, LedgerUnits.parseCentavos)
            if totalField.isInvalid { return .failure(.totalInvalid) }
            if Self.field(rateText, LedgerUnits.parseRateMilli).isInvalid { return .failure(.rateInvalid) }
            let tariffField = Self.field(tariffIdText) { Self.canonicalId($0) }
            let tariffRevision = tariffRevisionText.trimmed
            if tariffField.isInvalid || (tariffField.value == nil) != tariffRevision.isEmpty || tariffRevision.count > 128 {
                return .failure(.tariffInvalid)
            }
            let socStartField = Self.field(socStartText, LedgerUnits.parsePercent)
            let socEndField = Self.field(socEndText, LedgerUnits.parsePercent)
            if socStartField.isInvalid || socEndField.isInvalid { return .failure(.socInvalid) }
            let feesField = Self.field(feesText, LedgerUnits.parseCentavos)
            if feesField.isInvalid { return .failure(.feesInvalid) }
            let energy = energyField.value
            let total = totalField.value
            let socStart = socStartField.value
            let socEnd = socEndField.value
            let fees = feesField.value
            record = LedgerEntryRecord(
                id: id, vehicleId: vehicle.id, kind: .charge, occurredAtMillis: occurred, timezone: timezone,
                totalCentavos: total, energyWh: energy, socStartPercent: socStart, socEndPercent: socEnd,
                feesCentavos: fees, tariffId: tariffField.value, tariffRevision: tariffRevision.isEmpty ? nil : tariffRevision,
                odometerMetres: odometer, note: note,
                opensOdometerSegment: opensOdometerSegment, missedFillBefore: missedFillBefore,
                chargeContext: chargeContext
            )
        case .odometer:
            return .failure(.kindUnsupported)
        }
        guard LedgerRecordRules.issue(record) == nil else { return .failure(.recordInvalid) }
        return .success(record)
    }

    /// A typed identifier, in the lower case the server stores.
    private static func canonicalId(_ text: String) -> String? {
        let id = text.lowercased()
        return LedgerIds.isCanonical(id) ? id : nil
    }
}

private extension String {
    var trimmed: String { trimmingCharacters(in: .whitespacesAndNewlines) }
}

/// The owner says that a fill between two records was not registered (Android `LedgerGapIntent`).
public enum LedgerGap {
    /// The first record of the same vehicle after `record`; the gap is kept on it.
    public static func next(after record: LedgerEntryRecord, in records: [LedgerEntryRecord]) -> LedgerEntryRecord? {
        records
            .filter { $0.vehicleId == record.vehicleId && $0.id != record.id && $0.occurredAtMillis > record.occurredAtMillis }
            .min { ($0.occurredAtMillis, $0.id) < ($1.occurredAtMillis, $1.id) }
    }
}
