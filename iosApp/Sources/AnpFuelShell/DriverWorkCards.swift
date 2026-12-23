import AnpFuelCore
import SwiftUI

// MARK: - Earnings and transfers

struct WorkMoneyCards: View {
    @ObservedObject var model: DriverWorkModel
    let vehicleId: String

    @State private var platform: DriverPlatform = .uber
    @State private var net = ""
    @State private var tips = ""
    @State private var fees = ""
    @State private var payout = ""

    var body: some View {
        WorkCard(title: String(localized: "driver.work.earnings"), description: String(localized: "driver.work.earnings_hint")) {
            ChipPicker(
                title: String(localized: "driver.sync.platform"), values: DriverPlatform.allCases, selection: $platform,
                label: DriverWorkText.platform
            )
            FormField(String(localized: "driver.work.net"), text: $net).decimalKeyboard()
            FormField(String(localized: "driver.work.tips"), text: $tips).decimalKeyboard()
            FormField(String(localized: "driver.work.fees"), text: $fees).decimalKeyboard()
            Button(String(localized: "driver.work.save_earning"), action: saveEarning)
                .buttonStyle(.abastevoWideFilled)
                .disabled(net.isBlank)
        }
        WorkCard(title: String(localized: "driver.work.payout"), description: String(localized: "driver.work.payout_hint")) {
            FormField(String(localized: "driver.work.payout_amount"), text: $payout).decimalKeyboard()
            Button(String(localized: "driver.work.save_payout"), action: savePayout)
                .buttonStyle(.abastevoWideFilled)
                .disabled(payout.isBlank)
        }
    }

    private func saveEarning() {
        let saved = model.change {
            try $0.addEarning(vehicleId: vehicleId, platform: platform, net: net, tips: tips, fees: fees, now: Date())
        }
        guard saved else { return }
        IosHaptics.success()
        net = ""
        tips = ""
        fees = ""
    }

    private func savePayout() {
        guard model.change({ try $0.addPayout(vehicleId: vehicleId, amount: payout, now: Date()) }) else { return }
        IosHaptics.success()
        payout = ""
    }
}

// MARK: - Results

struct WorkResultCards: View {
    @ObservedObject var model: DriverWorkModel
    let vehicleId: String
    let shifts: [DriverShiftRecord]

    var body: some View {
        let summary = model.log.summary(vehicleId: vehicleId)
        let distances = Int64(shifts.filter { $0.distanceMetres != nil }.count)
        WorkHeading(text: String(localized: "driver.work.results"))
        WorkCard(title: String(localized: "driver.work.summary")) {
            Text(line(.earned, summary.earnedCentavos))
            Text(line(.paidOut, summary.payoutCentavos))
            Text(String(format: String(localized: "driver.work.distances"), distances))
            Text(String(localized: "driver.work.separate"))
        }
        WorkCard(title: String(localized: "driver.work.result")) {
            Text(line(.earned, summary.earnedCentavos))
            Text(line(.cost, summary.cost?.monthlyCentavos ?? 0))
            Text(line(.result, summary.resultCentavos))
            Text(String(
                format: String(localized: "driver.work.per_km"),
                summary.centavosPerKm.map(AbastevoTheme.formatCentavos) ?? String(localized: "driver.work.per_km_missing")
            ))
            Text(String(localized: "driver.work.result_hint"))
        }
        WorkDistanceCard(model: model, vehicleId: vehicleId, last: summary.reconciliation)
    }

    private func line(_ key: MoneyLine, _ centavos: Int64) -> String {
        String(format: key.format, AbastevoTheme.formatCentavos(centavos))
    }
}

private struct WorkDistanceCard: View {
    @ObservedObject var model: DriverWorkModel
    let vehicleId: String
    let last: DriverReconciliation?

    @State private var basis: DriverShiftDistanceBasis = .odometer
    @State private var odometer = ""
    @State private var gps = ""
    @State private var paid = ""
    @State private var personal = ""

    var body: some View {
        WorkCard(title: String(localized: "driver.work.distance")) {
            ChipPicker(
                title: String(localized: "driver.work.basis"), values: DriverShiftDistanceBasis.allCases, selection: $basis,
                label: DriverWorkText.basis
            )
            FormField(String(localized: "driver.work.odometer"), text: $odometer).decimalKeyboard()
            FormField(String(localized: "driver.work.gps_km"), text: $gps).decimalKeyboard()
            FormField(String(localized: "driver.work.paid_km"), text: $paid).decimalKeyboard()
            FormField(String(localized: "driver.work.personal_km"), text: $personal).decimalKeyboard()
            Button(String(localized: "driver.work.save_distance"), action: save).buttonStyle(.abastevoWideFilled)
            if let last { Text(summary(last)) }
        }
    }

    private func save() {
        let saved = model.change {
            try $0.reconcile(
                vehicleId: vehicleId, basis: basis, odometer: odometer, gps: gps, paid: paid, personal: personal, now: Date()
            )
        }
        if saved { IosHaptics.success() }
    }

    /// Android shows unknown empty kilometres as zero; here they are a dash.
    private func summary(_ last: DriverReconciliation) -> String {
        let empty = last.emptyMetres.map { LedgerFormat.kilometres($0) } ?? "—"
        let state = last.isComplete ? String(localized: "driver.work.complete") : String(localized: "driver.work.incomplete")
        return String(
            format: String(localized: "driver.work.last_distance"), LedgerFormat.kilometres(last.odometerMetres),
            LedgerFormat.kilometres(last.paidMetres), empty, state
        )
    }
}

// MARK: - Planning

struct WorkPlanCards: View {
    @ObservedObject var model: DriverWorkModel
    let vehicleId: String

    var body: some View {
        WorkHeading(text: String(localized: "driver.work.planning"))
        WorkCostCard(model: model, vehicleId: vehicleId, saved: model.log.costs[vehicleId])
        WorkGoalCard(model: model, vehicleId: vehicleId)
        WorkMaintenanceCard(model: model, vehicleId: vehicleId)
    }
}

private struct WorkCostCard: View {
    @ObservedObject var model: DriverWorkModel
    let vehicleId: String

    @State private var ownership: DriverVehicleOwnership
    @State private var monthly: String
    @State private var personal: String

    /// The saved values come back to the form, so saving again never erases them.
    init(model: DriverWorkModel, vehicleId: String, saved: DriverVehicleCost?) {
        self.model = model
        self.vehicleId = vehicleId
        _ownership = State(initialValue: saved?.ownership ?? .owned)
        _monthly = State(initialValue: saved?.monthlyCentavos.map {
            LedgerUnits.formatScaled($0, fractionDigits: 2, locale: .current)
        } ?? "")
        _personal = State(initialValue: String(saved?.personalPercent ?? 0))
    }

    var body: some View {
        WorkCard(title: String(localized: "driver.work.cost")) {
            ChipPicker(
                title: String(localized: "driver.work.ownership"), values: DriverVehicleOwnership.allCases, selection: $ownership,
                label: DriverWorkText.ownership
            )
            FormField(String(localized: "driver.work.monthly"), text: $monthly).decimalKeyboard()
            FormField(String(localized: "driver.work.personal_share"), text: $personal).keyboardType(.numberPad)
            Text(String(localized: "driver.work.cost_hint"))
            Button(String(localized: "driver.work.save_cost"), action: save).buttonStyle(.abastevoWideFilled)
        }
    }

    private func save() {
        let saved = model.change {
            try $0.setCost(vehicleId: vehicleId, ownership: ownership, monthly: monthly, personalPercent: personal)
        }
        if saved { IosHaptics.success() }
    }
}

private struct WorkGoalCard: View {
    @ObservedObject var model: DriverWorkModel
    let vehicleId: String
    @State private var period: DriverGoal.Period = .daily
    @State private var target = ""

    var body: some View {
        WorkCard(title: String(localized: "driver.work.goals")) {
            ChipPicker(
                title: String(localized: "driver.work.period"), values: DriverGoal.Period.allCases, selection: $period,
                label: DriverWorkText.period
            )
            FormField(String(localized: "driver.work.target"), text: $target).decimalKeyboard()
            Button(String(localized: "driver.work.save_goal"), action: save).buttonStyle(.abastevoWideFilled)
            ForEach(model.log.goals(vehicleId: vehicleId)) { goal in
                Text(String(
                    format: String(localized: "driver.work.goal_value"), DriverWorkText.period(goal.period),
                    AbastevoTheme.formatCentavos(goal.targetCentavos)
                ))
            }
        }
    }

    private func save() {
        guard model.change({ try $0.setGoal(vehicleId: vehicleId, period: period, target: target) }) else { return }
        IosHaptics.success()
        target = ""
    }
}

private struct WorkMaintenanceCard: View {
    @ObservedObject var model: DriverWorkModel
    let vehicleId: String
    @State private var kind: DriverMaintenancePlan.Kind = .oil
    @State private var intervalKm = ""
    @State private var intervalDays = ""
    @State private var baseline = ""

    var body: some View {
        WorkCard(title: String(localized: "driver.work.maintenance")) {
            ChipPicker(
                title: String(localized: "driver.work.kind"), values: DriverMaintenancePlan.Kind.allCases, selection: $kind,
                label: DriverWorkText.service
            )
            FormField(String(localized: "driver.work.interval_km"), text: $intervalKm).decimalKeyboard()
            FormField(String(localized: "driver.work.interval_days"), text: $intervalDays).keyboardType(.numberPad)
            FormField(String(localized: "driver.work.baseline"), text: $baseline).decimalKeyboard()
            Button(String(localized: "driver.work.save_plan"), action: save).buttonStyle(.abastevoWideFilled)
            ForEach(model.log.maintenance(vehicleId: vehicleId)) { plan in MaintenanceRow(model: model, plan: plan) }
        }
    }

    private func save() {
        let saved = model.change {
            try $0.addMaintenance(
                vehicleId: vehicleId, kind: kind, intervalKm: intervalKm, intervalDays: intervalDays, baselineKm: baseline, now: Date()
            )
        }
        guard saved else { return }
        IosHaptics.success()
        intervalKm = ""
        intervalDays = ""
        baseline = ""
    }
}

/// Android marks only its first plan as done; here each plan has its own field and button.
private struct MaintenanceRow: View {
    @ObservedObject var model: DriverWorkModel
    let plan: DriverMaintenancePlan
    @State private var serviceKm = ""

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            RowDivider()
            Text(String(
                format: String(localized: "driver.work.next"), DriverWorkText.service(plan.kind),
                plan.nextDueMetres.map { LedgerFormat.kilometres($0) } ?? "—", dueDay ?? "—"
            ))
            FormField(String(localized: "driver.work.service_km"), text: $serviceKm).decimalKeyboard()
            Button(String(localized: "driver.work.mark_service")) {
                guard model.change({ try $0.markService(planId: plan.id, km: serviceKm, now: Date()) }) else { return }
                IosHaptics.success()
                serviceKm = ""
            }
            .buttonStyle(.abastevoWideOutlined)
        }
    }

    private var dueDay: String? {
        guard let parts = plan.nextDueDay?.split(separator: "-").compactMap({ Int($0) }), parts.count == 3,
              let date = Calendar(identifier: .gregorian).date(from: DateComponents(year: parts[0], month: parts[1], day: parts[2]))
        else { return nil }
        return date.formatted(date: .numeric, time: .omitted)
    }
}

private enum MoneyLine {
    case earned, paidOut, cost, result

    var format: String {
        switch self {
        case .earned: return String(localized: "driver.work.earned")
        case .paidOut: return String(localized: "driver.work.paid_out")
        case .cost: return String(localized: "driver.work.cost_value")
        case .result: return String(localized: "driver.work.result_value")
        }
    }
}
