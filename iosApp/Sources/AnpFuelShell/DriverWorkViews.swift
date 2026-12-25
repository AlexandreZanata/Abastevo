import AnpFuelCore
import SwiftUI

/// Shift, earnings, costs, goals and services of one vehicle, in Android's order.
@MainActor
struct DriverWorkView: View {
    @Environment(\.dismiss) private var dismiss
    @ObservedObject var viewModel: AppStateViewModel
    @ObservedObject private var model: DriverWorkModel
    private let vehicleId: String
    @State private var closedRemoved = false

    init(viewModel: AppStateViewModel, vehicleId: String) {
        self.viewModel = viewModel
        self.vehicleId = vehicleId
        _model = ObservedObject(wrappedValue: viewModel.driverWork)
    }

    var body: some View {
        let removed = !viewModel.snapshot.vehicles.contains { $0.id == vehicleId }
        let shift = model.activeShift
        let blocked = shift.map { $0.vehicleId != vehicleId } ?? removed
        CardPage(spacing: 20) {
            if let message = notice(blocked: blocked, removed: removed) { WorkMessage(text: message, close: closeAction) }
            if blocked {
                blockedPage(removed: removed)
            } else if model.isLoaded {
                ShiftCard(viewModel: viewModel, model: model, vehicleId: vehicleId, isRemoved: removed) { closedRemoved = removed }
                if !removed {
                    WorkMoneyCards(model: model, vehicleId: vehicleId)
                    WorkResultCards(model: model, vehicleId: vehicleId, shifts: finishedShifts)
                    WorkPlanCards(model: model, vehicleId: vehicleId)
                    MotorOilCard(viewModel: viewModel)
                    FinishedShifts(shifts: finishedShifts)
                }
            } else if model.loadFailed {
                unreadablePage
            } else {
                ProgressView().frame(maxWidth: .infinity).accessibilityLabel(String(localized: "android.a11y_loading"))
            }
        }
        .id(ownerKey)
        .pageTitle(String(localized: "android.driver_hub_open_work"))
        .task(id: ownerKey) {
            model.open()
            viewModel.loadDriverGps(shiftId: model.activeShift?.id)
        }
    }

    /// Another account or server has other numbers.
    private var ownerKey: String {
        (viewModel.currentAccountIdOrNil ?? "") + viewModel.snapshot.apiEnvironment.origin
    }

    private var finishedShifts: [DriverShiftRecord] {
        viewModel.driverVisibleShifts.filter { !$0.isActive && $0.vehicleId == vehicleId }
    }

    private func notice(blocked: Bool, removed: Bool) -> String? {
        if let message = model.message { return message }
        return blocked && !removed ? String(localized: "driver.work.other_vehicle") : nil
    }

    private var closeAction: (() -> Void)? {
        model.message == nil ? nil : { model.clearMessage() }
    }

    @ViewBuilder
    private func blockedPage(removed: Bool) -> some View {
        if removed {
            Text(closedRemoved
                ? String(localized: "android.driver_removed_closed") : String(localized: "android.driver_removed_unavailable"))
                .font(.titleMedium)
                .accessibilityAddTraits(.isHeader)
        }
        Button(String(localized: "android.driver_removed_return")) { dismiss() }
            .buttonStyle(.abastevoWideFilled)
    }

    /// The message may be closed, so the page keeps the ways to go on.
    @ViewBuilder
    private var unreadablePage: some View {
        Button(String(localized: "android.action_retry")) {
            model.clearMessage()
            model.open()
        }
        .buttonStyle(.abastevoWideFilled)
        Button(String(localized: "android.driver_removed_return")) { dismiss() }
            .buttonStyle(.abastevoWideOutlined)
    }
}

/// Refusals on the error container, with the way to dismiss them.
private struct WorkMessage: View {
    @Environment(\.colorScheme) private var scheme
    let text: String
    let close: (() -> Void)?

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Text(text)
            if let close {
                Button(String(localized: "driver.work.close"), action: close).buttonStyle(.abastevoOutlined)
            }
        }
        .foregroundStyle(AbastevoTheme.onErrorContainer(scheme))
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(16)
        .background(AbastevoTheme.errorContainer(scheme))
        .abastevoCardOutline(AbastevoTheme.errorContainer(scheme))
        .onAppear { announce(text) }
        .onChange(of: text) { _, next in announce(next) }
    }

    private func announce(_ message: String) {
        #if canImport(UIKit)
        UIAccessibility.post(notification: .announcement, argument: message)
        #endif
    }
}

/// One white card with a title and an optional line about it.
struct WorkCard<Content: View>: View {
    @Environment(\.colorScheme) private var scheme
    let title: String
    var description: String?
    @ViewBuilder let content: () -> Content

    var body: some View {
        FormCard {
            WorkHeading(text: title)
            if let description {
                Text(description).font(.bodyMedium).foregroundStyle(AbastevoTheme.muted(scheme))
            }
            content()
        }
    }
}

struct WorkHeading: View {
    let text: String

    var body: some View { Text(text).font(.titleMedium).accessibilityAddTraits(.isHeader) }
}

// MARK: - Shift

private struct ShiftCard: View {
    @ObservedObject var viewModel: AppStateViewModel
    @ObservedObject var model: DriverWorkModel
    let vehicleId: String
    let isRemoved: Bool
    let onClosed: () -> Void

    @State private var startKm = ""
    @State private var endKm = ""
    @State private var basis: DriverShiftDistanceBasis = .odometer

    var body: some View {
        let shift = model.activeShift
        let clock = shift.flatMap { model.clock(of: $0) }
        WorkCard(title: title, description: status(clock)) {
            if let shift, let clock {
                if !isRemoved { controls(clock) }
                closing(shift)
                ForEach(clock.gaps) { gap in GapReview(model: model, gap: gap) }
                if !isRemoved {
                    RowDivider()
                    DriverGpsControls(viewModel: viewModel, shiftId: shift.id, isShiftRunning: clock.state == .running)
                }
            } else {
                FormField(String(localized: "driver.start_odometer"), text: $startKm).decimalKeyboard().accessibilityIdentifier("driver_start_km")
                Button(String(localized: "driver.work.start")) {
                    if model.start(vehicleId: vehicleId, odometer: startKm) {
                        startKm = ""
                        viewModel.loadDriverGps(shiftId: model.activeShift?.id)
                    }
                }
                .buttonStyle(.abastevoWideFilled)
                .disabled(startKm.isBlank)
            }
        }
        .onChange(of: viewModel.driverGPS.stoppedMetres) { _, distance in
            if distance == nil { basis = .odometer }
        }
    }

    private var title: String {
        isRemoved ? String(localized: "android.driver_removed_heading") : String(localized: "driver.work.shift")
    }

    private func status(_ clock: DriverShiftClock?) -> String {
        if isRemoved { return String(localized: "android.driver_removed_body") }
        guard let clock else { return String(localized: "driver.work.none") }
        let minutes = Int64(clock.activeMinutes)
        return clock.state == .paused
            ? String(format: String(localized: "driver.work.paused"), minutes)
            : String(format: String(localized: "driver.work.running"), minutes)
    }

    @ViewBuilder
    private func controls(_ clock: DriverShiftClock) -> some View {
        if clock.state == .running {
            Button(String(localized: "driver.work.pause")) { model.pause() }.buttonStyle(.abastevoWideFilled)
        } else if clock.state == .paused {
            Button(String(localized: "driver.work.resume")) { model.resume() }.buttonStyle(.abastevoWideFilled)
        }
        RowDivider()
    }

    @ViewBuilder
    private func closing(_ shift: DriverShiftRecord) -> some View {
        let gps = viewModel.driverGPS
        let hasGps = gps.shiftId == shift.id && gps.stoppedMetres != nil
        WorkHeading(text: String(localized: "driver.work.closing"))
        Text(String(localized: "driver.work.closing_hint")).font(.bodyMedium)
        if hasGps {
            ChipPicker(
                title: String(localized: "driver.distance_source"), values: DriverShiftDistanceBasis.allCases, selection: $basis,
                label: DriverWorkText.basis
            )
        }
        if basis == .odometer || !hasGps {
            FormField(String(localized: "driver.work.end_km"), text: $endKm).decimalKeyboard().accessibilityIdentifier("driver_end_km")
        }
        Button(String(localized: "driver.end_shift")) {
            if model.end(odometer: endKm, basis: hasGps ? basis : .odometer) {
                endKm = ""
                basis = .odometer
                onClosed()
            }
        }
        .buttonStyle(.abastevoWideOutlined)
        .disabled(endKm.isBlank && (basis == .odometer || !hasGps))
    }
}

/// Time the app could not follow. The field starts with the whole gap when both clocks agree on it,
/// because iOS suspends the app while the driver uses another one.
private struct GapReview: View {
    @ObservedObject var model: DriverWorkModel
    let gap: DriverShiftClock.Gap
    @State private var minutes: String

    init(model: DriverWorkModel, gap: DriverShiftClock.Gap) {
        self.model = model
        self.gap = gap
        let known = gap.reason == .checkpointGap ? gap.wallMillis : nil
        _minutes = State(initialValue: known.map { String($0 / 60_000) } ?? "")
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text(String(format: String(localized: "driver.work.gap"), DriverWorkText.reason(gap.reason)))
            Text(String(format: String(localized: "driver.work.gap_times"), time(gap.previous), time(gap.next)))
            if gap.wallMillis == nil { Text(String(localized: "driver.work.gap_backwards")) }
            FormField(String(localized: "driver.work.gap_minutes"), text: $minutes).keyboardType(.numberPad)
            Button(String(localized: "driver.work.gap_confirm")) {
                if model.review(gap: gap, minutes: minutes) { minutes = "" }
            }
            .buttonStyle(.abastevoWideOutlined)
        }
    }

    private func time(_ clock: DriverClock) -> String {
        LedgerFormat.dateTime(millis: clock.utcMillis, timeZone: .current)
    }
}

// MARK: - Finished shifts

/// Only iOS lists the finished shifts on this page.
struct FinishedShifts: View {
    @Environment(\.colorScheme) private var scheme
    let shifts: [DriverShiftRecord]

    var body: some View {
        if !shifts.isEmpty {
            WorkHeading(text: String(localized: "driver.finished_shifts"))
            ForEach(shifts) { shift in
                FormCard(spacing: 4) { row(shift) }
            }
        }
    }

    @ViewBuilder
    private func row(_ shift: DriverShiftRecord) -> some View {
        Text(String(format: String(localized: "driver.work.recorded"), Int64(shift.activeMinutes))).font(.titleMedium)
        if let distance = distance(shift) { Text(distance) }
        if let ended = shift.endedAtLabel.flatMap(LedgerTime.parse) {
            let text = LedgerFormat.dateTime(millis: ended, timeZone: .current)
            Text(String(localized: "driver.ended", defaultValue: "Ended \(text)"))
        }
        // Shifts closed by older versions carry their money.
        if shift.grossEarningsCentavos > 0 || shift.fuelCostCentavos > 0, let balance = shift.netEarningsCentavos {
            Text(String(localized: "driver.saved_balance", defaultValue: "Recorded balance \(AbastevoTheme.formatCentavos(balance))"))
            Text(String(localized: "driver.gross_and_fuel", defaultValue: "Gross \(AbastevoTheme.formatCentavos(shift.grossEarningsCentavos)) · Fuel \(AbastevoTheme.formatCentavos(shift.fuelCostCentavos))"))
                .font(.bodySmall)
                .foregroundStyle(AbastevoTheme.muted(scheme))
        }
    }

    private func distance(_ shift: DriverShiftRecord) -> String? {
        guard let metres = shift.distanceMetres else { return nil }
        if shift.distanceBasis == .gpsEstimate {
            return DriverGpsEstimateText.label(metres: metres, incomplete: shift.isGpsEstimateIncomplete)
        }
        let distance = LedgerFormat.kilometres(metres)
        return String(localized: "driver.odometer_distance_value", defaultValue: "Odometer · \(distance)")
    }
}

// MARK: - Texts

enum DriverWorkText {
    /// The date of a `yyyy-MM-dd` day in the form of the person's region.
    static func day(_ text: String) -> String? {
        let parts = text.split(separator: "-").compactMap { Int($0) }
        guard parts.count == 3,
              let date = Calendar(identifier: .gregorian).date(from: DateComponents(year: parts[0], month: parts[1], day: parts[2]))
        else { return nil }
        return date.formatted(date: .numeric, time: .omitted)
    }

    static func platform(_ platform: DriverPlatform) -> String {
        switch platform {
        case .uber: return "Uber"
        case .ninetyNine: return "99"
        case .inDrive: return "inDrive"
        case .other: return String(localized: "driver.sync.other_platform")
        }
    }

    static func basis(_ basis: DriverShiftDistanceBasis) -> String {
        basis == .odometer ? String(localized: "driver.odometer_source") : String(localized: "driver.gps_source")
    }

    static func ownership(_ ownership: DriverVehicleOwnership) -> String {
        switch ownership {
        case .owned: return String(localized: "driver.work.owned")
        case .leased: return String(localized: "driver.work.leased")
        case .financed: return String(localized: "driver.work.financed")
        }
    }

    static func period(_ period: DriverGoal.Period) -> String {
        period == .daily ? String(localized: "driver.work.daily") : String(localized: "driver.work.weekly")
    }

    static func service(_ kind: DriverMaintenancePlan.Kind) -> String {
        switch kind {
        case .oil: return String(localized: "driver.work.oil")
        case .tires: return String(localized: "driver.work.tires")
        case .brakes: return String(localized: "driver.work.brakes")
        case .filters: return String(localized: "driver.work.filters")
        case .other: return String(localized: "driver.work.other_service")
        }
    }

    static func reason(_ reason: DriverShiftClock.Gap.Reason) -> String {
        switch reason {
        case .processRecovery: return String(localized: "driver.work.gap_restart")
        case .clockDiscontinuity: return String(localized: "driver.work.gap_clock")
        case .checkpointGap: return String(localized: "driver.work.gap_background")
        }
    }

    static func message(_ error: DriverWorkError) -> String {
        switch error {
        case .startOdometer: return String(localized: "driver.work.error.start_km")
        case .endOdometer: return String(localized: "driver.work.error.end_km")
        case .endBeforeStart: return String(localized: "driver.work.error.end_before_start")
        case .shiftActive: return String(localized: "driver.work.error.active")
        case .shiftChanged: return String(localized: "driver.work.error.changed")
        case .gapsPending: return String(localized: "driver.work.error.gaps")
        case .gapMissing, .gapMinutes: return String(localized: "driver.work.error.gap_minutes")
        case .gapTooLong: return String(localized: "driver.work.error.gap_length")
        case .storage: return String(localized: "driver.work.error.storage")
        default: return money(error)
        }
    }

    private static func money(_ error: DriverWorkError) -> String {
        switch error {
        case .tips: return String(localized: "driver.work.error.tips")
        case .fees: return String(localized: "driver.work.error.fees")
        case .earningExists: return String(localized: "driver.work.error.earning_exists")
        case .payout: return String(localized: "driver.work.error.payout")
        case .cost: return String(localized: "driver.work.error.cost")
        case .personalShare: return String(localized: "driver.work.error.personal_share")
        case .goal: return String(localized: "driver.work.error.goal")
        case .earning: return String(localized: "driver.work.error.earning")
        default: return distance(error)
        }
    }

    private static func distance(_ error: DriverWorkError) -> String {
        switch error {
        case .odometer: return String(localized: "driver.work.error.odometer")
        case .gps: return String(localized: "driver.work.error.gps")
        case .paidDistance: return String(localized: "driver.work.error.paid_km")
        case .personalDistance: return String(localized: "driver.work.error.personal_km")
        case .interval: return String(localized: "driver.work.error.interval")
        case .days: return String(localized: "driver.work.error.days")
        case .baseline: return String(localized: "driver.work.error.baseline")
        case .intervalRequired: return String(localized: "driver.work.error.interval_required")
        default: return String(localized: "driver.work.error.storage")
        }
    }
}

extension String {
    /// Android `isBlank`.
    var isBlank: Bool { allSatisfy(\.isWhitespace) }
}
