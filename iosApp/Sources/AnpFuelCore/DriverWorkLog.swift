import Foundation

/// Why the driver page refused a value or an action (Android `DriverWorkViewModel` messages).
public enum DriverWorkError: String, Error, Equatable, CaseIterable, Sendable {
    case startOdometer, endOdometer, endBeforeStart, shiftActive, shiftChanged
    case gapsPending, gapMissing, gapMinutes, gapTooLong
    case earning, tips, fees, earningExists, payout, cost, personalShare
    case odometer, gps, paidDistance, personalDistance
    case goal, interval, days, baseline, intervalRequired, storage
}

/// Typed numbers of the driver page. The grouping sign of the person's region is ignored.
public enum DriverWorkInput {
    public static let maximumMetres: Int64 = 10_000_000_000

    public static func centavos(_ text: String, locale: Locale = .current) -> Int64? {
        LedgerUnits.parseScaled(
            plain(text, locale), fractionDigits: 2, maximum: PortableMoney.maxRecordCentavos, allowZero: true
        )
    }

    public static func metres(_ text: String, locale: Locale = .current) -> Int64? {
        LedgerUnits.parseScaled(plain(text, locale), fractionDigits: 3, maximum: maximumMetres, allowZero: true)
    }

    private static func plain(_ text: String, _ locale: Locale) -> String {
        let grouping = locale.decimalSeparator == "." ? "," : "."
        return text.replacingOccurrences(of: grouping, with: "").filter { !$0.isWhitespace }
    }
}

/// What one platform paid on one day. Tips and fees only detail the net value.
public struct DriverWorkEarning: Codable, Equatable, Identifiable, Sendable {
    public let id: String
    public let vehicleId: String
    public let platform: DriverPlatform
    /// `yyyy-MM-dd` in the driver's own time zone. One platform has one earning a day.
    public let day: String
    public let netCentavos: Int64
    public let tipsCentavos: Int64?
    public let feesCentavos: Int64?
    public let savedAtMillis: Int64
}

/// Money moved by a platform to the driver. It is never added to the earnings.
public struct DriverWorkPayout: Codable, Equatable, Identifiable, Sendable {
    public let id: String
    public let vehicleId: String
    public let amountCentavos: Int64
    public let savedAtMillis: Int64
}

public enum DriverVehicleOwnership: String, Codable, CaseIterable, Sendable {
    case owned = "OWNED"
    case leased = "LEASED"
    case financed = "FINANCED"
}

public struct DriverVehicleCost: Codable, Equatable, Sendable {
    public let ownership: DriverVehicleOwnership
    public let monthlyCentavos: Int64?
    public let personalPercent: Int

    /// The share of the month that belongs to work.
    public var workCentavos: Int64 {
        guard let monthlyCentavos else { return 0 }
        return monthlyCentavos * Int64(100 - personalPercent) / 100
    }
}

public struct DriverReconciliation: Codable, Equatable, Sendable {
    public let vehicleId: String
    public let day: String
    public let basis: DriverShiftDistanceBasis
    public let odometerMetres: Int64
    public let gpsMetres: Int64?
    public let paidMetres: Int64
    public let personalMetres: Int64?

    /// Known only when paid and personal fit in the total.
    public var emptyMetres: Int64? {
        guard let personalMetres, paidMetres <= odometerMetres, personalMetres <= odometerMetres - paidMetres else { return nil }
        return odometerMetres - paidMetres - personalMetres
    }

    public var isComplete: Bool { emptyMetres != nil }
}

public struct DriverGoal: Codable, Equatable, Identifiable, Sendable {
    public enum Period: String, Codable, CaseIterable, Sendable {
        case daily = "DAILY"
        case weekly = "WEEKLY"
    }

    public let vehicleId: String
    public let period: Period
    public let targetCentavos: Int64

    public var id: String { vehicleId + period.rawValue }
}

public struct DriverMaintenancePlan: Codable, Equatable, Identifiable, Sendable {
    public enum Kind: String, Codable, CaseIterable, Sendable {
        case oil = "OIL"
        case tires = "TIRES"
        case brakes = "BRAKES"
        case filters = "FILTERS"
        case other = "OTHER"
    }

    public let id: String
    public let vehicleId: String
    public let kind: Kind
    public let intervalMetres: Int64?
    public let intervalDays: Int?
    public fileprivate(set) var nextDueMetres: Int64?
    public fileprivate(set) var nextDueDay: String?
    public fileprivate(set) var lastServiceMetres: Int64?
    public fileprivate(set) var lastServiceDay: String
}

/// The driver's private numbers on this phone: shift clocks, earnings, transfers, costs, goals and
/// services. Text is checked here, so the page only shows the refusal (Android `DriverLocalStore`).
public struct DriverWorkLog: Codable, Equatable, Sendable {
    static let maximumRows = 5_000

    public private(set) var clocks: [String: DriverShiftClock] = [:]
    public private(set) var earnings: [DriverWorkEarning] = []
    public private(set) var payouts: [DriverWorkPayout] = []
    public private(set) var costs: [String: DriverVehicleCost] = [:]
    public private(set) var reconciliations: [DriverReconciliation] = []
    public private(set) var goals: [DriverGoal] = []
    public private(set) var maintenance: [DriverMaintenancePlan] = []

    public init() {}

    public mutating func setClock(_ clock: DriverShiftClock?, shiftId: String) {
        clocks[shiftId] = clock
    }

    public mutating func addEarning(
        vehicleId: String, platform: DriverPlatform, net: String, tips: String, fees: String,
        now: Date, timeZone: TimeZone = .current, locale: Locale = .current
    ) throws {
        guard let amount = DriverWorkInput.centavos(net, locale: locale) else { throw DriverWorkError.earning }
        let tipsAmount = try Self.optional(tips, .tips) { DriverWorkInput.centavos($0, locale: locale) }
        let feesAmount = try Self.optional(fees, .fees) { DriverWorkInput.centavos($0, locale: locale) }
        let day = Self.day(now, timeZone)
        guard !earnings.contains(where: { $0.vehicleId == vehicleId && $0.platform == platform && $0.day == day }) else {
            throw DriverWorkError.earningExists
        }
        guard earnings.count < Self.maximumRows else { throw DriverWorkError.storage }
        earnings.append(DriverWorkEarning(
            id: LedgerIds.newId(), vehicleId: vehicleId, platform: platform, day: day, netCentavos: amount,
            tipsCentavos: tipsAmount, feesCentavos: feesAmount, savedAtMillis: Self.millis(now)
        ))
    }

    public mutating func addPayout(vehicleId: String, amount: String, now: Date, locale: Locale = .current) throws {
        guard let value = DriverWorkInput.centavos(amount, locale: locale) else { throw DriverWorkError.payout }
        guard payouts.count < Self.maximumRows else { throw DriverWorkError.storage }
        payouts.append(DriverWorkPayout(
            id: LedgerIds.newId(), vehicleId: vehicleId, amountCentavos: value, savedAtMillis: Self.millis(now)
        ))
    }

    public mutating func setCost(
        vehicleId: String, ownership: DriverVehicleOwnership, monthly: String, personalPercent: String, locale: Locale = .current
    ) throws {
        let amount = try Self.optional(monthly, .cost) { DriverWorkInput.centavos($0, locale: locale) }
        guard let share = LedgerUnits.parsePercent(personalPercent) else { throw DriverWorkError.personalShare }
        costs[vehicleId] = DriverVehicleCost(ownership: ownership, monthlyCentavos: amount, personalPercent: share)
    }

    /// One reconciliation a day: saving again corrects the day.
    public mutating func reconcile(
        vehicleId: String, basis: DriverShiftDistanceBasis, odometer: String, gps: String, paid: String, personal: String,
        now: Date, timeZone: TimeZone = .current, locale: Locale = .current
    ) throws {
        guard let total = DriverWorkInput.metres(odometer, locale: locale) else { throw DriverWorkError.odometer }
        let gpsMetres = try Self.optional(gps, .gps) { DriverWorkInput.metres($0, locale: locale) }
        guard let paidMetres = DriverWorkInput.metres(paid, locale: locale) else { throw DriverWorkError.paidDistance }
        let personalMetres = try Self.optional(personal, .personalDistance) { DriverWorkInput.metres($0, locale: locale) }
        let day = Self.day(now, timeZone)
        reconciliations.removeAll { $0.vehicleId == vehicleId && $0.day == day }
        reconciliations.append(DriverReconciliation(
            vehicleId: vehicleId, day: day, basis: basis, odometerMetres: total, gpsMetres: gpsMetres,
            paidMetres: paidMetres, personalMetres: personalMetres
        ))
    }

    public mutating func setGoal(vehicleId: String, period: DriverGoal.Period, target: String, locale: Locale = .current) throws {
        guard let amount = DriverWorkInput.centavos(target, locale: locale) else { throw DriverWorkError.goal }
        goals.removeAll { $0.vehicleId == vehicleId && $0.period == period }
        goals.append(DriverGoal(vehicleId: vehicleId, period: period, targetCentavos: amount))
    }

    public mutating func addMaintenance(
        vehicleId: String, kind: DriverMaintenancePlan.Kind, intervalKm: String, intervalDays: String, baselineKm: String,
        now: Date, timeZone: TimeZone = .current, locale: Locale = .current
    ) throws {
        let distance = try Self.optional(intervalKm, .interval) { DriverWorkInput.metres($0, locale: locale) }
        let days = try Self.optional(intervalDays, .days) { text in Int(text).flatMap { (0...36_500).contains($0) ? $0 : nil } }
        let baseline = try Self.optional(baselineKm, .baseline) { DriverWorkInput.metres($0, locale: locale) }
        guard distance != nil || days != nil else { throw DriverWorkError.intervalRequired }
        guard maintenance.count < Self.maximumRows else { throw DriverWorkError.storage }
        maintenance.append(DriverMaintenancePlan(
            id: LedgerIds.newId(), vehicleId: vehicleId, kind: kind, intervalMetres: distance, intervalDays: days,
            nextDueMetres: baseline.flatMap { base in distance.map { base + $0 } },
            nextDueDay: days.map { Self.day(now, timeZone, adding: $0) },
            lastServiceMetres: baseline, lastServiceDay: Self.day(now, timeZone)
        ))
    }

    /// A blank odometer keeps the last one; the next service counts from today.
    public mutating func markService(
        planId: String, km: String, now: Date, timeZone: TimeZone = .current, locale: Locale = .current
    ) throws {
        guard let index = maintenance.firstIndex(where: { $0.id == planId }) else { throw DriverWorkError.storage }
        let typed = try Self.optional(km, .odometer) { DriverWorkInput.metres($0, locale: locale) }
        var plan = maintenance[index]
        if let reading = typed ?? plan.lastServiceMetres {
            plan.lastServiceMetres = reading
            if let interval = plan.intervalMetres { plan.nextDueMetres = reading + interval }
        }
        plan.lastServiceDay = Self.day(now, timeZone)
        if let days = plan.intervalDays { plan.nextDueDay = Self.day(now, timeZone, adding: days) }
        maintenance[index] = plan
    }

    // MARK: One vehicle

    public func summary(vehicleId: String) -> DriverWorkSummary {
        DriverWorkSummary(
            earnedCentavos: earnings.filter { $0.vehicleId == vehicleId }.reduce(0) { $0 + $1.netCentavos },
            payoutCentavos: payouts.filter { $0.vehicleId == vehicleId }.reduce(0) { $0 + $1.amountCentavos },
            cost: costs[vehicleId],
            reconciliation: reconciliations.filter { $0.vehicleId == vehicleId }.max { $0.day < $1.day }
        )
    }

    public func goals(vehicleId: String) -> [DriverGoal] {
        goals.filter { $0.vehicleId == vehicleId }.sorted { $0.period.rawValue < $1.period.rawValue }
    }

    public func maintenance(vehicleId: String) -> [DriverMaintenancePlan] {
        maintenance.filter { $0.vehicleId == vehicleId }.sorted { $0.kind.rawValue < $1.kind.rawValue }
    }

    private static func optional<Value>(_ text: String, _ error: DriverWorkError, _ parse: (String) -> Value?) throws -> Value? {
        let trimmed = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return nil }
        guard let value = parse(trimmed) else { throw error }
        return value
    }

    private static func millis(_ date: Date) -> Int64 { Int64(date.timeIntervalSince1970 * 1_000) }

    static func day(_ date: Date, _ timeZone: TimeZone, adding days: Int = 0) -> String {
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = timeZone
        let moved = calendar.date(byAdding: .day, value: days, to: date) ?? date
        let parts = calendar.dateComponents([.year, .month, .day], from: moved)
        return String(format: "%04d-%02d-%02d", parts.year ?? 0, parts.month ?? 0, parts.day ?? 0)
    }
}

/// Recorded money of one vehicle. The cost is an estimate, and transfers never enter the result.
public struct DriverWorkSummary: Equatable, Sendable {
    public let earnedCentavos: Int64
    public let payoutCentavos: Int64
    public let cost: DriverVehicleCost?
    public let reconciliation: DriverReconciliation?

    public var resultCentavos: Int64 { earnedCentavos - (cost?.workCentavos ?? 0) }

    /// Result by whole kilometre of the last reconciled day; unknown without one.
    public var centavosPerKm: Int64? {
        guard let metres = reconciliation?.odometerMetres, metres >= 1_000 else { return nil }
        return resultCentavos / (metres / 1_000)
    }
}

/// One file per owner and server, protected by the phone's lock and left out of the backup.
public final class DriverWorkStore: @unchecked Sendable {
    private static let maximumBytes = 8 * 1024 * 1024
    private let directory: URL
    private let lock = NSLock()

    public init(directory: URL? = nil) {
        self.directory = (directory ?? IosLocalStore.defaultDirectory())
            .appendingPathComponent("driver-work-v1", isDirectory: true)
    }

    public func load(scope: DriverGpsScope) throws -> DriverWorkLog {
        lock.lock()
        defer { lock.unlock() }
        let file = path(scope)
        do {
            guard let size = try file.resourceValues(forKeys: [.fileSizeKey]).fileSize, size <= Self.maximumBytes else {
                throw DriverWorkError.storage
            }
            return try JSONDecoder().decode(DriverWorkLog.self, from: Data(contentsOf: file))
        } catch let error as CocoaError where error.code == .fileNoSuchFile || error.code == .fileReadNoSuchFile {
            return DriverWorkLog()
        } catch {
            throw DriverWorkError.storage
        }
    }

    public func save(_ log: DriverWorkLog, scope: DriverGpsScope) throws {
        lock.lock()
        defer { lock.unlock() }
        do {
            let file = path(scope)
            try FileManager.default.createDirectory(at: file.deletingLastPathComponent(), withIntermediateDirectories: true)
            var folder = directory
            var exclusion = URLResourceValues()
            exclusion.isExcludedFromBackup = true
            try folder.setResourceValues(exclusion)
            try LocalScopeOriginTag.write(origin: scope.origin, in: file.deletingLastPathComponent())
            let bytes = try JSONEncoder().encode(log)
            #if os(iOS)
            // A checkpoint may run right after the phone locks, so the file stays open until the next restart.
            try bytes.write(to: file, options: [.atomic, .completeFileProtectionUntilFirstUserAuthentication])
            #else
            try bytes.write(to: file, options: .atomic)
            #endif
        } catch {
            throw DriverWorkError.storage
        }
    }

    /// One owner's numbers at one server (logout or account deletion). The guest keeps theirs.
    public func purge(scope: DriverGpsScope) throws {
        lock.lock()
        defer { lock.unlock() }
        do {
            try FileManager.default.removeItem(at: folder(scope))
        } catch let error as CocoaError where error.code == .fileNoSuchFile {
            return
        } catch {
            throw DriverWorkError.storage
        }
    }

    /// Every owner's numbers at one server, the guest's included (change of server).
    public func purge(origin: String) throws {
        lock.lock()
        defer { lock.unlock() }
        do {
            try LocalScopeOriginTag.purge(
                origin: origin, in: directory, alsoRemoving: [folder(DriverGpsScope(accountId: nil, origin: origin))]
            )
        } catch {
            throw DriverWorkError.storage
        }
    }

    private func folder(_ scope: DriverGpsScope) -> URL {
        directory.appendingPathComponent(scope.storageKey, isDirectory: true)
    }

    private func path(_ scope: DriverGpsScope) -> URL { folder(scope).appendingPathComponent("work.json") }
}
