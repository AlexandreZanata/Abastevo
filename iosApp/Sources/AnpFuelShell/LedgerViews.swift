import SwiftUI
import AnpFuelCore

/// Vehicles, private ledger, monthly indicators and ledger cloud sync (B-BR-IOS-VEHICLE).
/// Android references: `VehicleViewModel`, `LedgerEntriesViewModel`,
/// `MonthlyIndicatorsViewModel` and `LedgerSyncViewModel`.
public struct VehiclesAndLedgerSheetView: View {
    @Environment(\.dismiss) private var dismiss
    @ObservedObject var viewModel: AppStateViewModel

    public var body: some View {
        LedgerHomeView(viewModel: viewModel, ledger: viewModel.ledger) {
            dismiss()
        }
    }
}

enum LedgerFormat {
    static func money(_ centavos: Int64?) -> String {
        guard let centavos else { return "—" }
        return AbastevoTheme.formatCentavos(centavos)
    }

    static func quantity(_ milli: Int64, unit: LedgerUnit?) -> String {
        let value = LedgerUnits.formatScaled(milli, fractionDigits: 3, locale: .current)
        guard let unit else { return value }
        return String(localized: "ledger.quantity_value", defaultValue: "\(value) \(unit.shortLabel)")
    }

    static func kilometres(_ metres: Int64?) -> String {
        guard let metres else { return String(localized: "ledger.odometer_absent") }
        let value = LedgerUnits.formatScaled(metres, fractionDigits: 3, locale: .current)
        return String(localized: "ledger.distance_kilometres", defaultValue: "\(value) km")
    }

    static func kwh(_ wh: Int64?) -> String {
        guard let wh else { return String(localized: "ledger.charge_energy_absent") }
        let value = LedgerUnits.formatScaled(wh, fractionDigits: 3, locale: .current)
        return String(localized: "ledger.energy_kwh", defaultValue: "\(value) kWh")
    }

    static func monthLabel(year: Int, month: Int) -> String {
        let calendar = Calendar(identifier: .gregorian)
        guard let date = calendar.date(from: DateComponents(year: year, month: month, day: 1)) else { return "—" }
        var style = Date.FormatStyle().month(.wide).year()
        style.calendar = calendar
        return date.formatted(style)
    }

    static func dateTime(millis: Int64, timeZone: TimeZone) -> String {
        let date = Date(timeIntervalSince1970: TimeInterval(millis) / 1_000)
        var style = Date.FormatStyle(date: .abbreviated, time: .shortened)
        style.timeZone = timeZone
        return date.formatted(style)
    }

    /// One-line summary of a record (also used for conflict versions).
    static func summary(_ record: LedgerEntryRecord, vehicles: [VehicleRecord]) -> String {
        let vehicle = vehicles.first(where: { $0.id == record.vehicleId })?.name
            ?? String(localized: "ledger.vehicle_absent")
        let timeZone = TimeZone(identifier: record.timezone) ?? .gmt
        var parts = [vehicle, dateTime(millis: record.occurredAtMillis, timeZone: timeZone)]
        switch record.kind {
        case .refuel:
            parts.append(record.fuel?.localizedLabel ?? String(localized: "ledger.review_fuel"))
            parts.append(quantity(record.quantityMilli, unit: record.fuel?.unit))
            parts.append(record.fill.localizedLabel)
            parts.append(money(record.totalCentavos))
        case .expense:
            parts.append(record.category?.localizedLabel ?? "")
            parts.append(money(record.totalCentavos))
        case .charge:
            parts.append(kwh(record.energyWh))
            parts.append(money(record.totalCentavos))
            if let start = record.socStartPercent, let end = record.socEndPercent {
                parts.append(String(localized: "ledger.charge_range", defaultValue: "\((Double(start) / 100).formatted(.percent)) → \((Double(end) / 100).formatted(.percent))"))
            }
        case .odometer:
            break
        }
        parts.append(kilometres(record.odometerMetres))
        if !record.note.isEmpty {
            parts.append(record.note)
        }
        return parts.joined(separator: " · ")
    }

    static func fuelEfficiency(_ rational: String) -> String? {
        guard let value = LedgerRational.displayText(rational, fractionDigits: 2, locale: .current) else { return nil }
        return String(localized: "ledger.efficiency_km_per_litre", defaultValue: "\(value) km/L")
    }

    static func costPerKilometre(_ centavos: String) -> String? {
        guard let cost = LedgerRational.decimal(centavos, fractionDigits: 6) else { return nil }
        var reais = cost / 100
        var rounded = Decimal()
        NSDecimalRound(&rounded, &reais, 3, .plain)
        let value = rounded.formatted(.currency(code: "BRL").precision(.fractionLength(0...3)))
        return String(localized: "ledger.cost_per_kilometre", defaultValue: "\(value)/km")
    }

    static func exactCostPerKilometre(_ centavos: String) -> String {
        guard !centavos.isEmpty else { return "" }
        return String(localized: "ledger.centavos_per_kilometre", defaultValue: "\(centavos) centavos/km")
    }

    static func energyPerKilometre(_ rational: String) -> String? {
        guard let value = LedgerRational.displayText(rational, fractionDigits: 1, locale: .current) else { return nil }
        return String(localized: "ledger.energy_wh_per_kilometre", defaultValue: "\(value) Wh/km")
    }

    static func percent(_ rational: String) -> String? {
        guard var value = LedgerRational.decimal(rational, fractionDigits: 6) else { return nil }
        var rounded = Decimal()
        NSDecimalRound(&rounded, &value, 1, .plain)
        return (rounded / 100).formatted(.percent.precision(.fractionLength(0...1)))
    }
}

/// Vehicle cards, as Android's Veículos. The records of one vehicle open from its card.
struct LedgerHomeView: View {
    @ObservedObject var viewModel: AppStateViewModel
    @ObservedObject var ledger: LedgerCoordinator
    let close: () -> Void

    private enum Page: Hashable {
        case add, edit(String), records(String), allRecords
    }

    @Environment(\.colorScheme) private var scheme
    @State private var page: Page?
    @State private var pendingVehicle: VehicleRecord?
    @State private var shiftBlocksDeletion = false
    @State private var showPremium = false
    @State private var premiumContext: VehicleEditorContext?

    var body: some View {
        let vehicles = viewModel.snapshot.vehicles
        let admission = ledger.admissionForNewVehicle()
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 12) {
                    Button { viewModel.activeSheet = .driverHub } label: {
                        Text(String(localized: "android.driver_hub_title")).frame(maxWidth: .infinity)
                    }
                    .buttonStyle(.abastevoOutlined)
                    if vehicles.isEmpty {
                        EmptyStateCard(
                            icon: "directions_car",
                            message: String(localized: "android.vehicle_empty_message"),
                            hint: String(localized: "android.vehicle_empty_hint"),
                            actionLabel: String(localized: "android.vehicle_add")
                        ) { page = .add }
                    } else {
                        ForEach(vehicles) { vehicle in
                            VehicleCard(
                                viewModel: viewModel, vehicle: vehicle,
                                edit: { page = .edit(vehicle.id) }, openRecords: { page = .records(vehicle.id) },
                                openCharging: { viewModel.activeSheet = .evExplore },
                                delete: {
                                    if viewModel.snapshot.hasOpenShift(vehicleId: vehicle.id) {
                                        shiftBlocksDeletion = true
                                    } else {
                                        pendingVehicle = vehicle
                                    }
                                }
                            )
                        }
                        if admission != .accept { addingBlocked(admission) }
                    }
                    RowsCard {
                        ToolRow(
                            icon: "receipt_long", title: String(localized: "ledger.cloud_export"), subtitle: syncSubtitle
                        ) { page = .allRecords }
                    }
                }
                .padding(.horizontal, 16)
                .padding(.vertical, 12)
                .padding(.bottom, 72)
            }
            .abastevoScreen()
            .overlay(alignment: .bottomTrailing) {
                if !vehicles.isEmpty, admission == .accept {
                    Button { page = .add } label: {
                        AbIcon("add")
                            .foregroundStyle(AbastevoTheme.onPrimary(scheme))
                            .padding(16)
                            .background(AbastevoTheme.primary(scheme), in: RoundedRectangle(cornerRadius: 16, style: .continuous))
                            .shadow(color: .black.opacity(0.25), radius: 5, y: 3)
                    }
                    .buttonStyle(.plain)
                    .padding(16)
                    .accessibilityLabel(String(localized: "android.vehicle_add"))
                }
            }
            .rootPageTitle(String(localized: "android.nav_vehicles"))
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    PageBackButton(action: close)
                }
            }
            .onAppear { ledger.refresh() }
            .task { await ledger.refreshPremiumProof() }
            .navigationDestination(item: $page) { destination($0) }
            .pageCover(isPresented: $showPremium, onDismiss: {
                Task {
                    guard let context = premiumContext, context == viewModel.vehicleEditorContext else { return }
                    await ledger.refreshPremiumProof()
                    if context == viewModel.vehicleEditorContext, ledger.admissionForNewVehicle() == .accept {
                        page = .add
                    }
                }
            }) {
                PremiumStoreSheetView(model: viewModel.premiumStore)
            }
            .alert(
                String(localized: "android.vehicle_delete_confirm"),
                isPresented: Binding(get: { pendingVehicle != nil }, set: { if !$0 { pendingVehicle = nil } }),
                presenting: pendingVehicle
            ) { vehicle in
                Button(String(localized: "android.vehicle_delete"), role: .destructive) { viewModel.removeVehicles([vehicle.id]) }
                Button(String(localized: "android.action_cancel"), role: .cancel) {}
            } message: { _ in
                Text(String(localized: "ledger.vehicle_delete_retention"))
            }
            .alert(String(localized: "android.vehicle_delete_shift_title"), isPresented: $shiftBlocksDeletion) {
                Button(String(localized: "android.driver_hub_title")) { viewModel.activeSheet = .driverHub }
                Button(String(localized: "android.action_back"), role: .cancel) {}
            } message: {
                Text(String(localized: "android.vehicle_delete_shift_body"))
            }
        }
    }

    @ViewBuilder
    private func destination(_ page: Page) -> some View {
        switch page {
        case .add:
            VehicleEditorView(viewModel: viewModel, existing: nil)
        case .edit(let id):
            if let vehicle = viewModel.snapshot.vehicles.first(where: { $0.id == id }) {
                VehicleEditorView(viewModel: viewModel, existing: vehicle)
            }
        case .records(let id):
            if let vehicle = viewModel.snapshot.vehicles.first(where: { $0.id == id }) {
                VehicleRecordsView(viewModel: viewModel, ledger: ledger, vehicle: vehicle)
            }
        case .allRecords:
            AllLedgerRecordsView(viewModel: viewModel, ledger: ledger, syncSubtitle: syncSubtitle)
        }
    }

    private var syncSubtitle: String {
        guard viewModel.currentAccountIdOrNil != nil else {
            return String(localized: "ledger.status.local_sign_in")
        }
        guard let state = ledger.syncState else { return String(localized: "ledger.status.local_only") }
        if !state.enabled { return String(localized: "ledger.status.sync_disabled") }
        if !state.conflicts.isEmpty { return String(localized: "ledger.status.conflicts_awaiting") }
        if state.paidUploadsPaused { return String(localized: "ledger.status.uploads_paused") }
        if state.pendingCount > 0 { return String(localized: "ledger.status.pending_count", defaultValue: "Pending uploads: \(state.pendingCount.formatted())") }
        return String(localized: "ledger.status.sync_enabled")
    }

    private func addingBlocked(_ admission: VehicleAdmissionOutcome) -> some View {
        VStack(alignment: .leading, spacing: 8) {
            Text(LedgerCoordinator.admissionMessage(admission))
                .font(.bodyMedium)
                .foregroundStyle(AbastevoTheme.muted(scheme))
            if admission == .premiumRequired { StorePricePreview(host: viewModel, all: false) }
            if admission != .capacityExceeded {
                FlowRow {
                    if viewModel.currentAccountIdOrNil == nil {
                        Button(String(localized: "ledger.sign_in_free")) { viewModel.activeSheet = .auth }
                            .buttonStyle(.abastevoOutlined)
                    } else {
                        Button(String(localized: "ledger.explore_premium")) {
                            premiumContext = viewModel.vehicleEditorContext
                            showPremium = true
                        }
                        .buttonStyle(.abastevoOutlined)
                    }
                    Button(String(localized: "android.premium_refresh_status")) {
                        Task { await ledger.refreshPremiumProof() }
                    }
                    .buttonStyle(.abastevoText)
                }
            }
        }
    }
}

/// Photo, name and what the car runs on. Records, charging and removal are icons on the card.
private struct VehicleCard: View {
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var viewModel: AppStateViewModel
    let vehicle: VehicleRecord
    let edit: () -> Void
    let openRecords: () -> Void
    let openCharging: () -> Void
    let delete: () -> Void

    var body: some View {
        HStack(spacing: 12) {
            VehicleThumbnail(viewModel: viewModel, vehicleId: vehicle.id).accessibilityHidden(true)
            VStack(alignment: .leading, spacing: 4) {
                HStack(spacing: 0) {
                    Text(vehicle.name)
                        .font(.titleMedium)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .accessibilityAddTraits(.isButton)
                        .accessibilityHint(String(localized: "android.vehicle_edit"))
                        .accessibilityAction(.default, edit)
                    icon("list", String(localized: "android.ledger_entries_title"), openRecords)
                    if vehicle.propulsion.supportsElectric {
                        icon("ev_station", String(localized: "android.charging_explore_title"), openCharging)
                    }
                    icon("delete", String(localized: "android.vehicle_delete"), delete)
                }
                ForEach(details, id: \.self) { line in
                    Text(line).font(.bodyMedium).foregroundStyle(AbastevoTheme.muted(scheme))
                }
                Text(vehicle.propulsion.localizedLabel).font(.bodySmall).foregroundStyle(AbastevoTheme.muted(scheme))
            }
        }
        .padding(16)
        .frame(minHeight: 112)
        .background(AbastevoTheme.cardBackground(scheme))
        .abastevoCardOutline(AbastevoTheme.cardBorder(scheme))
        .contentShape(Rectangle())
        .onTapGesture(perform: edit)
    }

    private func icon(_ name: String, _ label: String, _ action: @escaping () -> Void) -> some View {
        Button(action: action) {
            AbIcon(name).frame(width: 44, height: 44).contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(label)
    }

    private var details: [String] {
        var lines: [String] = []
        if vehicle.propulsion.supportsFuel {
            let litres = LedgerUnits.formatScaled(vehicle.tankCapacityMilliLiters, fractionDigits: 3, locale: .current)
            lines.append("\(vehicle.primaryFuel.localizedName) (\(litres) L)")
        }
        if vehicle.propulsion.supportsElectric {
            lines.append("\(LedgerUnits.formatScaled(vehicle.batteryCapacityWh, fractionDigits: 3, locale: .current)) kWh")
        }
        return lines
    }
}

/// One vehicle's records, as Android's Lançamentos: quick actions, efficiency, month and one card per entry.
private struct VehicleRecordsView: View {
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var viewModel: AppStateViewModel
    @ObservedObject var ledger: LedgerCoordinator
    let vehicle: VehicleRecord

    private enum Page: Hashable {
        case add(LedgerEntryKind, opensSegment: Bool = false), edit(String), month
    }

    private struct EstimateID: Hashable {
        let scope: LedgerEstimateScope
        let vehicleId: String
    }

    @State private var page: Page?
    @State private var pendingDelete: LedgerEntryRecord?
    @State private var confirmsNewSegment = false

    private var entries: [LedgerEntryRecord] {
        viewModel.snapshot.ledgerEntries.filter { $0.vehicleId == vehicle.id }.newestFirst
    }

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 12) {
                HStack(spacing: 12) {
                    if vehicle.propulsion.supportsFuel {
                        quickAction("local_gas_station", String(localized: "android.ledger_entry_add_refuel"), .refuel)
                    }
                    if vehicle.propulsion.supportsElectric {
                        quickAction("ev_station", String(localized: "android.ledger_entry_add_charge"), .charge)
                    }
                    quickAction("receipt_long", String(localized: "android.ledger_entry_add_expense"), .expense)
                }
                if let scope = ledger.estimateScope {
                    FormCard {
                        LedgerEstimateEditor(ledger: ledger, vehicleId: vehicle.id, scope: scope)
                            .id(EstimateID(scope: scope, vehicleId: vehicle.id))
                    }
                }
                RowsCard {
                    ToolRow(icon: "calendar_month", title: String(localized: "android.monthly_open")) { page = .month }
                    AbastevoTheme.divider(scheme).frame(height: 1).padding(.horizontal, 16)
                    ToolRow(icon: "restart_alt", title: String(localized: "android.ledger_entry_reset"), isDestructive: true) {
                        confirmsNewSegment = true
                    }
                }
                Text(String(localized: "android.ledger_entries_title"))
                    .font(.titleMedium)
                    .padding(.top, 8)
                    .accessibilityAddTraits(.isHeader)
                if entries.isEmpty {
                    EmptyStateCard(message: String(localized: "android.ledger_entries_empty"))
                }
                ForEach(entries) { entry in card(entry) }
            }
            .padding(.horizontal, 16)
            .padding(.vertical, 8)
        }
        .abastevoScreen()
        .pageTitle(vehicle.name)
        .navigationDestination(item: $page) { destination($0) }
        .ledgerEntryDeletion($pendingDelete, ledger: ledger)
        .alert(String(localized: "android.ledger_entry_reset_title"), isPresented: $confirmsNewSegment) {
            // The segment belongs to a reading, so it starts with the next record.
            Button(String(localized: "android.quality_reports_confirm")) {
                page = .add(vehicle.propulsion.supportsFuel ? .refuel : .charge, opensSegment: true)
            }
            Button(String(localized: "android.action_cancel"), role: .cancel) {}
        } message: {
            Text(String(localized: "android.ledger_entry_reset_message"))
        }
    }

    @ViewBuilder
    private func destination(_ page: Page) -> some View {
        switch page {
        case .add(let kind, let opensSegment):
            LedgerEntryEditorView(viewModel: viewModel, ledger: ledger, existing: nil, vehicleId: vehicle.id, kind: kind, opensSegment: opensSegment)
        case .edit(let id):
            if let entry = entries.first(where: { $0.id == id }) {
                LedgerEntryEditorView(viewModel: viewModel, ledger: ledger, existing: entry)
            }
        case .month:
            LedgerMonthView(viewModel: viewModel, ledger: ledger, vehicleId: vehicle.id)
        }
    }

    private func quickAction(_ icon: String, _ title: String, _ kind: LedgerEntryKind) -> some View {
        Button { page = .add(kind) } label: {
            VStack(alignment: .leading, spacing: 10) {
                HStack {
                    AbIcon(icon)
                    Spacer()
                    AbIcon("add", size: 20)
                }
                Text(title).font(.titleSmall).lineLimit(1).minimumScaleFactor(0.8)
            }
            .foregroundStyle(AbastevoTheme.primary(scheme))
            .padding(16)
            .frame(maxWidth: .infinity, minHeight: 96, alignment: .leading)
            .background(AbastevoTheme.cardBackground(scheme), in: RoundedRectangle(cornerRadius: 20, style: .continuous))
        }
        .buttonStyle(.plain)
    }

    private func card(_ entry: LedgerEntryRecord) -> some View {
        FormCard {
            HStack(spacing: 12) {
                TonalBadge(icon: entry.kind.icon)
                LedgerEntryRow(entry: entry, vehicles: [vehicle], status: ledger.status(of: entry))
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
            HStack(spacing: 4) {
                if entry.kind != .odometer {
                    action("edit", String(localized: "android.ledger_entry_edit")) { page = .edit(entry.id) }
                }
                action("delete", String(localized: "android.vehicle_delete")) { pendingDelete = entry }
            }
        }
    }

    private func action(_ icon: String, _ label: String, _ run: @escaping () -> Void) -> some View {
        Button(action: run) {
            AbIcon(icon).frame(width: 44, height: 44).contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(label)
    }
}

/// Every vehicle's records with cloud copy and export, which have no page of their own on Android.
private struct AllLedgerRecordsView: View {
    @ObservedObject var viewModel: AppStateViewModel
    @ObservedObject var ledger: LedgerCoordinator
    let syncSubtitle: String

    @State private var pendingDelete: LedgerEntryRecord?

    var body: some View {
        let vehicles = viewModel.snapshot.vehicles
        let entries = viewModel.snapshot.ledgerEntries.newestFirst
        let unused = vehicles.isEmpty && entries.isEmpty
        CardPage {
            RowsCard {
                SettingsLink(icon: "bar_chart", title: String(localized: "ledger.server.analysis")) {
                    LedgerServerAnalysisView(viewModel: viewModel, ledger: ledger)
                }
                RowDivider()
                SettingsLink(icon: "sync", title: String(localized: "android.ledger_sync_title"), subtitle: syncSubtitle) {
                    LedgerSyncView(viewModel: viewModel, ledger: ledger)
                }
            }
            ShareLink(item: ledger.exportCsv()) { Text(String(localized: "android.monthly_export")) }
            if !unused {
                LedgerIndicatorsSection(viewModel: viewModel, ledger: ledger)
                GroupTitle(text: String(localized: "ledger.entries_count", defaultValue: "Entries (\(entries.count.formatted()))"))
                if vehicles.isEmpty {
                    Text(String(localized: "ledger.no_vehicle_for_entries")).foregroundStyle(.secondary)
                } else {
                    NavigationLink(String(localized: "android.ledger_entry_add_title")) {
                        LedgerEntryEditorView(viewModel: viewModel, ledger: ledger, existing: nil)
                    }
                    .buttonStyle(.abastevoWideFilled)
                }
                if entries.isEmpty {
                    EmptyStateCard(message: String(localized: "ledger.no_entries"))
                }
                ForEach(entries) { entry in
                    FormCard {
                        HStack(spacing: 12) {
                            TonalBadge(icon: entry.kind.icon)
                            LedgerEntryRow(entry: entry, vehicles: vehicles, status: ledger.status(of: entry))
                                .frame(maxWidth: .infinity, alignment: .leading)
                        }
                        HStack(spacing: 4) {
                            if entry.kind != .odometer {
                                NavigationLink {
                                    LedgerEntryEditorView(viewModel: viewModel, ledger: ledger, existing: entry)
                                } label: {
                                    AbIcon("edit").frame(width: 44, height: 44).contentShape(Rectangle())
                                }
                                .accessibilityLabel(String(localized: "android.ledger_entry_edit"))
                            }
                            Button { pendingDelete = entry } label: {
                                AbIcon("delete").frame(width: 44, height: 44).contentShape(Rectangle())
                            }
                            .accessibilityLabel(String(localized: "android.vehicle_delete"))
                        }
                        .buttonStyle(.plain)
                    }
                }
            }
        }
        .pageTitle(String(localized: "ledger.cloud_export"))
        .ledgerEntryDeletion($pendingDelete, ledger: ledger)
    }
}

private extension [LedgerEntryRecord] {
    var newestFirst: [LedgerEntryRecord] {
        sorted { lhs, rhs in
            lhs.occurredAtMillis != rhs.occurredAtMillis ? lhs.occurredAtMillis > rhs.occurredAtMillis : lhs.id > rhs.id
        }
    }
}

private extension LedgerEntryKind {
    var icon: String {
        switch self {
        case .refuel: return "local_gas_station"
        case .charge: return "ev_station"
        case .expense: return "receipt_long"
        case .odometer: return "update"
        }
    }
}

private extension View {
    @MainActor
    func ledgerEntryDeletion(_ entry: Binding<LedgerEntryRecord?>, ledger: LedgerCoordinator) -> some View {
        alert(
            String(localized: "android.ledger_entry_delete_confirm"),
            isPresented: Binding(get: { entry.wrappedValue != nil }, set: { if !$0 { entry.wrappedValue = nil } }),
            presenting: entry.wrappedValue
        ) { record in
            Button(String(localized: "android.vehicle_delete"), role: .destructive) { ledger.delete(record) }
            Button(String(localized: "android.action_cancel"), role: .cancel) {}
        } message: { _ in
            Text(String(localized: "ledger.delete_sync_message"))
        }
    }
}

struct LedgerEntryRow: View {
    let entry: LedgerEntryRecord
    let vehicles: [VehicleRecord]
    let status: LedgerRecordSyncStatus

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            HStack {
                Text(entry.kind.localizedLabel).font(.titleSmall)
                Spacer()
                if entry.kind != .odometer {
                    Text(LedgerFormat.money(entry.totalCentavos)).font(.titleSmall)
                }
            }
            Text(LedgerFormat.summary(entry, vehicles: vehicles))
                .font(.bodySmall)
                .foregroundStyle(.secondary)
            Text(entry.kind == .odometer ? String(localized: "ledger.odometer_legacy_local") : LedgerCoordinator.statusLabel(status))
                .font(.bodySmall)
                .foregroundStyle(statusColor)
        }
        .accessibilityElement(children: .combine)
    }

    private var statusColor: Color {
        switch status {
        case .conflict, .refused: return AbastevoTheme.errorRed
        case .reviewRequired, .paused: return AbastevoTheme.warningLight
        case .synced: return AbastevoTheme.accentLight
        default: return .secondary
        }
    }
}

struct LedgerEntryEditorView: View {
    @Environment(\.dismiss) private var dismiss
    @ObservedObject var viewModel: AppStateViewModel
    @ObservedObject var ledger: LedgerCoordinator
    let existing: LedgerEntryRecord?

    @State private var form: LedgerEntryForm
    @State private var occurredAt: Date
    @State private var ledgerVehicleId: String?
    @State private var errorText: String? = nil
    @State private var confirmDelete = false

    init(
        viewModel: AppStateViewModel, ledger: LedgerCoordinator, existing: LedgerEntryRecord?,
        vehicleId: String? = nil, kind: LedgerEntryKind = .refuel, opensSegment: Bool = false, tollCentavos: Int64? = nil
    ) {
        self._viewModel = ObservedObject(wrappedValue: viewModel)
        self._ledger = ObservedObject(wrappedValue: ledger)
        self.existing = existing
        let nowMillis = Int64(Date().timeIntervalSince1970 * 1000)
        var base = existing.map { LedgerEntryForm.editing($0) } ?? LedgerEntryForm(kind: kind, occurredAtMillis: nowMillis)
        if let tollCentavos, let toll = LedgerEntryForm.tollExpense(
            centavos: tollCentavos, vehicleId: vehicleId, occurredAtMillis: nowMillis
        ) {
            base = toll
        }
        if opensSegment { base.opensOdometerSegment = true }
        self._form = State(initialValue: base)
        self._occurredAt = State(initialValue: Date(timeIntervalSince1970: TimeInterval(base.occurredAtMillis) / 1000))
        self._ledgerVehicleId = State(initialValue: existing?.vehicleId ?? vehicleId)
    }

    private var selectedVehicle: VehicleRecord? {
        guard let ledgerVehicleId else { return nil }
        return viewModel.snapshot.vehicles.first { $0.id == ledgerVehicleId }
    }

    var body: some View {
        CardPage {
            if existing?.reviewRequired == true {
                PageNotice(text: String(localized: "ledger.migrated_review"))
            }
            PageSection(String(localized: "ledger.vehicle_and_type")) {
                CardPicker(String(localized: "ledger.vehicle"), selection: $ledgerVehicleId) {
                    Text(String(localized: "ledger.select_vehicle")).tag(nil as String?)
                    ForEach(viewModel.snapshot.vehicles) { vehicle in
                        Text(vehicle.name).tag(Optional(vehicle.id))
                    }
                }
                if existing == nil {
                    ChipPicker(
                        title: String(localized: "android.occurrence_filter_type"), values: LedgerEntryKind.recordable, selection: $form.kind
                    ) { $0.localizedLabel }
                } else {
                    LabeledContent(String(localized: "android.occurrence_filter_type"), value: form.kind.localizedLabel)
                }
                DatePicker(String(localized: "ledger.date_time"), selection: $occurredAt, displayedComponents: [.date, .hourAndMinute])
            }

            switch form.kind {
            case .refuel:
                refuelSection
            case .expense:
                expenseSection
            case .charge:
                chargeSection
            case .odometer:
                PageSection {
                    Text(String(localized: "ledger.odometer_legacy_read_only")).foregroundStyle(.secondary)
                }
            }

            PageSection(String(localized: "ledger.odometer_and_gaps")) {
                decimalField(String(localized: "ledger.odometer_optional"), text: $form.odometerKmText)
                Toggle(String(localized: "ledger.odometer_reset"), isOn: $form.opensOdometerSegment)
                Toggle(String(localized: "ledger.unrecorded_fill"), isOn: $form.missedFillBefore)
                Text(String(localized: "ledger.gaps_effect"))
                    .font(.bodySmall)
                    .foregroundStyle(.secondary)
            }

            PageSection(String(localized: "ledger.note")) {
                FormField(String(localized: "ledger.note_limit"), text: $form.note)
            }

            if let errorText {
                PageNotice(text: errorText, isError: true)
            }

            Button(existing == nil ? String(localized: "ledger.add_entry") : String(localized: "android.forum_edit_save"), action: save)
                .buttonStyle(.abastevoWideFilled)
                .disabled(ledgerVehicleId == nil)
            if existing != nil {
                Button(String(localized: "ledger.delete_entry"), role: .destructive) { confirmDelete = true }
            }
        }
        .pageTitle(existing == nil ? String(localized: "android.ledger_entry_add_title") : String(localized: "android.ledger_entry_edit_title"))
        .alert(String(localized: "android.ledger_entry_delete_confirm"), isPresented: $confirmDelete) {
            Button(String(localized: "android.vehicle_delete"), role: .destructive) {
                if let existing {
                    ledger.delete(existing)
                }
                dismiss()
            }
            Button(String(localized: "android.action_cancel"), role: .cancel) {}
        } message: {
            Text(String(localized: "ledger.delete_irreversible"))
        }
    }

    private var refuelSection: some View {
        PageSection(String(localized: "android.ledger_entry_add_refuel")) {
            CardPicker(String(localized: "android.history_fuel_product_label"), selection: $form.fuel) {
                Text(defaultFuelLabel).tag(nil as LedgerFuel?)
                ForEach(LedgerFuel.allCases, id: \.self) { fuel in
                    Text(fuel.localizedLabel).tag(Optional(fuel))
                }
            }
            decimalField(String(localized: "ledger.quantity", defaultValue: "Quantity (\(unitLabel), e.g. \((40.5).formatted(.number)))"), text: $form.quantityText)
            decimalField(String(localized: "ledger.paid_amount"), text: $form.totalText)
            decimalField(String(localized: "ledger.unit_price", defaultValue: "Price per \(unitLabel) (optional, e.g. \((5.899).formatted(.number)))"), text: $form.unitPriceText)
            ChipPicker(title: String(localized: "ledger.fill"), values: LedgerFill.allCases, selection: $form.fill) { $0.localizedLabel }
            Text(String(localized: "ledger.refuel_calculation"))
                .font(.bodySmall)
                .foregroundStyle(.secondary)
        }
    }

    private var expenseSection: some View {
        PageSection(String(localized: "android.ledger_entry_add_expense")) {
            decimalField(String(localized: "ledger.amount"), text: $form.totalText)
            ChipPicker(
                title: String(localized: "android.forum_topic_category_label"), values: LedgerExpenseCategory.allCases, selection: $form.category
            ) { $0.localizedLabel }
        }
    }

    private var chargeSection: some View {
        PageSection(String(localized: "android.ledger_entry_add_charge")) {
            decimalField(String(localized: "ledger.charge_energy_optional"), text: $form.energyKwhText)
            decimalField(String(localized: "ledger.charge_amount_optional"), text: $form.totalText)
            decimalField(String(localized: "ledger.charge_start_optional"), text: $form.socStartText)
            decimalField(String(localized: "ledger.charge_end_optional"), text: $form.socEndText)
            decimalField(String(localized: "ledger.charge_fees_optional"), text: $form.feesText)
            Text(String(localized: "ledger.charge_fees_separate"))
                .font(.bodySmall)
                .foregroundStyle(.secondary)
        }
    }

    private var unitLabel: String {
        let fuel = form.fuel ?? selectedVehicle.flatMap { LedgerFuel.from(vehicleFuel: $0.primaryFuel) }
        return fuel?.unit.shortLabel ?? "L"
    }

    private var defaultFuelLabel: String {
        guard let vehicle = selectedVehicle, let fuel = LedgerFuel.from(vehicleFuel: vehicle.primaryFuel) else {
            return String(localized: "ledger.vehicle_fuel")
        }
        return String(localized: "ledger.vehicle_fuel_specific", defaultValue: "Vehicle fuel (\(fuel.localizedLabel))")
    }

    @ViewBuilder
    private func decimalField(_ title: String, text: Binding<String>) -> some View {
        FormField(title, text: text)
            #if os(iOS)
            .keyboardType(.decimalPad)
            #endif
    }

    private func save() {
        var draft = form
        draft.vehicleId = ledgerVehicleId
        draft.occurredAtMillis = Int64(occurredAt.timeIntervalSince1970 * 1000)
        switch ledger.save(form: draft, editing: existing) {
        case .success:
            errorText = nil
            dismiss()
        case .failure(let error):
            errorText = error.localizedDescription
        }
    }
}

/// The expense form with the toll amount of a route filled in. The person reviews it and saves it.
struct TollExpenseView: View {
    @ObservedObject var viewModel: AppStateViewModel
    let vehicleId: String
    let centavos: Int64

    var body: some View {
        LedgerEntryEditorView(
            viewModel: viewModel, ledger: viewModel.ledger, existing: nil,
            vehicleId: vehicleId, kind: .expense, tollCentavos: centavos
        )
    }
}

/// One vehicle's month and the export of its records (Android `MonthlyIndicatorsScreen`).
struct LedgerMonthView: View {
    @ObservedObject var viewModel: AppStateViewModel
    @ObservedObject var ledger: LedgerCoordinator
    let vehicleId: String

    var body: some View {
        CardPage {
            LedgerIndicatorsSection(viewModel: viewModel, ledger: ledger, vehicleId: vehicleId)
            ShareLink(item: ledger.exportCsv()) { Text(String(localized: "android.monthly_export")) }
                .buttonStyle(.abastevoWideOutlined)
        }
        .pageTitle(String(localized: "android.monthly_title"))
    }
}

struct LedgerIndicatorsSection: View {
    @ObservedObject var viewModel: AppStateViewModel
    @ObservedObject var ledger: LedgerCoordinator
    /// Set when the page already belongs to one vehicle; its efficiency is then edited on that vehicle's records.
    var vehicleId: String?

    private struct EstimateEditorID: Hashable {
        let scope: LedgerEstimateScope
        let vehicleId: String
    }

    @State private var indicatorVehicleId: String?
    @State private var year = Calendar(identifier: .gregorian).component(.year, from: Date())
    @State private var month = Calendar(identifier: .gregorian).component(.month, from: Date())

    var body: some View {
        PageSection(String(localized: "android.monthly_title")) {
            if viewModel.snapshot.vehicles.isEmpty {
                Text(String(localized: "ledger.no_vehicle_for_metrics")).foregroundStyle(.secondary)
            } else {
                if vehicleId == nil {
                    CardPicker(String(localized: "ledger.vehicle"), selection: $indicatorVehicleId) {
                        Text(String(localized: "ledger.select_vehicle")).tag(nil as String?)
                        ForEach(viewModel.snapshot.vehicles) { vehicle in
                            Text(vehicle.name).tag(Optional(vehicle.id))
                        }
                    }
                }
                HStack {
                    Button {
                        shiftMonth(-1)
                    } label: {
                        AbIcon("arrow_back").frame(width: 48, height: 48).contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel(String(localized: "android.monthly_previous"))
                    Spacer()
                    Text(LedgerFormat.monthLabel(year: year, month: month)).font(.titleMedium)
                    Spacer()
                    Button {
                        shiftMonth(1)
                    } label: {
                        AbIcon("arrow_forward").frame(width: 48, height: 48).contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel(String(localized: "android.monthly_next"))
                }
                GarageMonthlyExport(app: viewModel, store: viewModel.premiumStore, year: year, month: month)
                    .id([year, month])
                if let scope = ledger.estimateScope,
                   let vehicle = viewModel.snapshot.vehicles.first(where: { $0.id == vehicleId ?? indicatorVehicleId }) {
                    if vehicleId == nil {
                        LedgerEstimateEditor(ledger: ledger, vehicleId: vehicle.id, scope: scope)
                            .id(EstimateEditorID(scope: scope, vehicleId: vehicle.id))
                    }
                    switch ledger.indicators(vehicle: vehicle, year: year, month: month) {
                    case .success(let result):
                        LedgerIndicatorsContent(result: result)
                        if let estimate = ledger.estimatedEfficiency(for: vehicle.id, in: scope)?.fallback(for: result) {
                            let value = estimate.formatted(locale: .current)
                            Text(String(localized: "android.monthly_estimated", defaultValue: "Estimated efficiency: \(value) km/L"))
                                .font(.bodyMedium)
                        }
                        LedgerMonthlyExportLink(report: result)
                    case .failure(let error):
                        Text(LedgerCoordinator.reasonLabel(error.rawValue)).foregroundStyle(.secondary)
                    }
                }
            }
        }
        .onChange(of: ledger.estimateScope) { _, _ in indicatorVehicleId = nil }
    }

    private func shiftMonth(_ delta: Int) {
        var nextMonth = month + delta
        var nextYear = year
        if nextMonth < 1 {
            nextMonth = 12
            nextYear -= 1
        } else if nextMonth > 12 {
            nextMonth = 1
            nextYear += 1
        }
        guard (2000...2100).contains(nextYear) else { return }
        month = nextMonth
        year = nextYear
    }
}

struct LedgerIndicatorsContent: View {
    let result: LedgerMonthlyIndicators

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            Text(String(localized: "ledger.metrics.records_count", defaultValue: "Entries this month: \(result.recordCount.formatted())")).font(.bodySmall).foregroundStyle(.secondary)
            LabeledContent(String(localized: "ledger.metrics.fuel_purchases"), value: LedgerFormat.money(result.purchaseCentavos))
            LabeledContent(String(localized: "android.ledger_sync_expense"), value: LedgerFormat.money(result.expenseCentavos))
            ForEach(LedgerExpenseCategory.allCases.filter { result.byCategory[$0] != nil }, id: \.self) { category in
                LabeledContent(category.localizedLabel, value: LedgerFormat.money(result.byCategory[category]))
                    .font(.bodySmall)
                    .padding(.leading, 6)
            }
            if result.chargeCostCentavos > 0 || result.chargeEnergyWh > 0 || result.chargeFeesCentavos > 0 {
                LabeledContent(String(localized: "android.ledger_sync_charge"), value: LedgerFormat.money(result.chargeCostCentavos))
                LabeledContent(String(localized: "ledger.metrics.energy_bought"), value: LedgerFormat.kwh(result.chargeEnergyWh))
                LabeledContent(String(localized: "ledger.metrics.charge_fees"), value: LedgerFormat.money(result.chargeFeesCentavos))
            }
            Divider()
            metric(
                title: String(localized: "ledger.metrics.measured"),
                value: result.measured.unknown.isEmpty
                    ? LedgerFormat.fuelEfficiency(result.measured.kmPerUnit)
                    : nil,
                exact: result.measured.kmPerUnit,
                reason: result.measured.unknown
            )
            metric(
                title: String(localized: "ledger.metrics.fuel_cost"),
                value: result.cost.unknown.isEmpty
                    ? LedgerFormat.costPerKilometre(result.cost.centavosPerKm)
                    : nil,
                exact: LedgerFormat.exactCostPerKilometre(result.cost.centavosPerKm),
                reason: result.cost.unknown
            )
            metric(
                title: String(localized: "ledger.metrics.combined_cost"),
                value: result.combined.unknown.isEmpty
                    ? LedgerFormat.costPerKilometre(result.combined.centavosPerKm)
                    : nil,
                exact: LedgerFormat.exactCostPerKilometre(result.combined.centavosPerKm),
                reason: result.combined.unknown
            )
            metric(
                title: String(localized: "ledger.metrics.energy_measured"),
                value: result.energyMeasured.unknown.isEmpty
                    ? LedgerFormat.energyPerKilometre(result.energyMeasured.whPerKm)
                    : nil,
                exact: result.energyMeasured.whPerKm,
                reason: result.energyMeasured.unknown
            )
            metric(
                title: String(localized: "ledger.metrics.energy_reference"),
                value: result.energyReference.unknown.isEmpty
                    ? LedgerFormat.energyPerKilometre(result.energyReference.whPerKm)
                    : nil,
                exact: result.energyReference.whPerKm,
                reason: result.energyReference.unknown
            )
            metric(
                title: String(localized: "ledger.metrics.efficiency_change"),
                value: result.comparison.unknown.isEmpty
                    ? LedgerFormat.percent(result.comparison.changePercent)
                    : nil,
                exact: result.comparison.changePercent,
                reason: result.comparison.unknown
            )
            Text(String(localized: "ledger.metrics.basis", defaultValue: "Eligible distance: \(LedgerFormat.kilometres(result.windowNote.distanceMetres)) · calculation v\(String(LedgerBounds.calculationVersion)). Based on purchases rather than fuel inventory. Missing entries affect the result."))
                .font(.bodySmall)
                .foregroundStyle(.secondary)
        }
    }

    @ViewBuilder
    private func metric(title: String, value: String?, exact: String, reason: String) -> some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(title).font(.labelMedium)
            if let value {
                Text(value).font(.bodyMedium)
                if !exact.isEmpty {
                    Text(String(localized: "ledger.metrics.exact", defaultValue: "Exact: \(exact)")).font(.caption2.monospaced()).foregroundStyle(.secondary)
                }
            } else {
                Text(String(localized: "ledger.metrics.unavailable", defaultValue: "Unavailable: \(LedgerCoordinator.reasonLabel(reason))"))
                    .font(.bodySmall)
                    .foregroundStyle(.secondary)
            }
        }
        .accessibilityElement(children: .combine)
    }
}

struct LedgerSyncView: View {
    @Environment(\.scenePhase) private var scenePhase
    @ObservedObject var viewModel: AppStateViewModel
    @ObservedObject var ledger: LedgerCoordinator

    @State private var confirmEnable = false
    @State private var confirmErase = false

    var body: some View {
        CardPage {
            if let scope = viewModel.accountDataExportScope {
                VehicleBackupSection(host: viewModel, scope: scope)
                    .id(scope.sessionFamilyId)
            }
            if viewModel.currentAccountIdOrNil == nil {
                PageSection {
                    Text(String(localized: "ledger.sync.signed_out"))
                    deviceSwitch
                    Button(String(localized: "android.profile_action_sign_in")) { viewModel.activeSheet = .auth }
                        .buttonStyle(.abastevoWideFilled)
                }
            } else if let state = ledger.syncState, state.scope == ledger.currentScope {
                statusSection(state)
                datasetSection(state)
                pullSection(state)
                if !state.conflicts.isEmpty {
                    PageSection(String(localized: "ledger.sync.conflicts_count", defaultValue: "Conflicts (\(state.conflicts.count.formatted()))")) {
                        ForEach(state.conflicts) { conflict in
                            NavigationLink(conflictTitle(conflict)) {
                                LedgerConflictView(viewModel: viewModel, ledger: ledger, conflictKey: conflict.key)
                            }
                            .disabled(ledger.isWorking || !ledger.canResolve(conflict.dataset))
                        }
                    }
                }
                let refused = state.commands.filter { $0.status == .refused }
                if !refused.isEmpty {
                    PageSection(String(localized: "ledger.sync.refused_count", defaultValue: "Refused by server (\(refused.count.formatted()))")) {
                        ForEach(refused) { command in
                            VStack(alignment: .leading, spacing: 2) {
                                Text(command.isDelete ? String(localized: "ledger.sync.deletion") : command.dataset.localizedLabel)
                                    .font(.bodyMedium)
                                Text(LedgerCoordinator.codeLabel(command.lastCode)).font(.bodySmall).foregroundStyle(.secondary)
                            }
                        }
                        Text(String(localized: "ledger.sync.refused_next_steps"))
                            .font(.bodySmall)
                            .foregroundStyle(.secondary)
                    }
                }
                exitSection
            }
            if let notice = ledger.notice {
                PageSection {
                    NoticeRow(text: notice, actionLabel: String(localized: "android.map_downloads_ok")) { ledger.dismissNotice() }
                }
            }
        }
        .pageTitle(String(localized: "android.ledger_sync_title"))
        .onAppear { ledger.refresh() }
        .onDisappear { ledger.cancelRestore() }
        .onChange(of: scenePhase) { _, phase in
            if phase == .background { ledger.cancelRestore() }
        }
        .onChange(of: viewModel.accountDataExportScope) { _, _ in
            ledger.cancelRestore()
            ledger.refresh()
        }
        .alert(String(localized: "ledger.sync.enable_prompt"), isPresented: $confirmEnable) {
            Button(String(localized: "android.map_activate")) { ledger.setSyncEnabled(true) }
            Button(String(localized: "android.action_cancel"), role: .cancel) {}
        } message: {
            Text(String(localized: "ledger.sync.enable_explanation", defaultValue: "Entries to upload to this account: \(ledger.uploadCountIfEnabled.formatted()). Photos and location are excluded. Premium (professional.write) is required. Deleting and exporting are still free."))
        }
        .alert(String(localized: "ledger.sync.erase_prompt"), isPresented: $confirmErase) {
            Button(String(localized: "ledger.sync.erase_action"), role: .destructive) { ledger.eraseCloudLedger() }
            Button(String(localized: "android.action_cancel"), role: .cancel) {}
        } message: {
            Text(String(localized: "ledger.sync.erase_explanation"))
        }
    }

    private var deviceSwitch: some View {
        Toggle(
            String(localized: "android.ledger_sync_device"),
            isOn: Binding(
                get: { ledger.participation.deviceEnabled },
                set: { ledger.setDeviceEnabled($0) }
            )
        )
        .disabled(ledger.isWorking)
    }

    private func datasetSection(_ state: LedgerSyncState) -> some View {
        PageSection {
            ForEach(LedgerDataset.allCases, id: \.self) { dataset in
                let pending = state.commands.filter { $0.dataset == dataset && $0.status == .pending }.count
                let conflicts = state.conflicts.filter { $0.dataset == dataset }.count
                VStack(alignment: .leading, spacing: 5) {
                    Toggle(
                        dataset.localizedLabel,
                        isOn: Binding(
                            get: { ledger.participation.datasets.contains(dataset) },
                            set: { ledger.setDatasetEnabled(dataset, enabled: $0) }
                        )
                    )
                    .disabled(ledger.isWorking)
                    Text(String(
                        format: String(localized: "android.ledger_sync_counts"), Int64(pending), Int64(conflicts)
                    ))
                    .font(.bodySmall)
                    .privacySensitive()
                    if let ack = state.latestAcknowledgement(for: dataset) {
                        Text(String(
                            format: String(localized: "android.ledger_sync_last_ack"),
                            ack.revision, LedgerFormat.dateTime(millis: ack.atMillis, timeZone: .current)
                        ))
                        .font(.bodySmall)
                        .privacySensitive()
                    } else {
                        Text(String(localized: "android.ledger_sync_no_ack")).font(.bodySmall)
                    }
                }
            }
        } footer: {
            Text(String(localized: "ledger.scope.local_choices"))
        }
    }

    private func statusSection(_ state: LedgerSyncState) -> some View {
        PageSection(String(localized: "ledger.sync.section")) {
            Toggle(
                String(localized: "android.ledger_sync_master"),
                isOn: Binding(
                    get: { state.enabled },
                    set: { value in
                        if value {
                            confirmEnable = true
                        } else {
                            ledger.setSyncEnabled(false)
                        }
                    }
                )
            )
            .disabled(ledger.isWorking)
            deviceSwitch
            if state.enabled, !state.consentedDatasets.isEmpty {
                Text(String(localized: "ledger.sync.consented_datasets", defaultValue: "Authorized datasets: \(state.consentedDatasets.map(\.localizedLabel).formatted(.list(type: .and)))"))
                    .font(.bodySmall)
            }
            Text(String(localized: "ledger.sync.counts", defaultValue: "Pending: \(state.pendingCount.formatted()) · Conflicts: \(state.conflicts.count.formatted()) · Refused: \(state.refusedCount.formatted())"))
                .font(.bodySmall)
            if state.paidUploadsPaused {
                Text(String(localized: "ledger.sync.paused_explanation"))
                    .font(.bodySmall)
                    .foregroundStyle(AbastevoTheme.warningLight)
                Button(String(localized: "ledger.explore_premium")) { viewModel.activeSheet = .premium }
            }
            if let last = state.lastSuccessAtMillis {
                Text(String(localized: "ledger.sync.last_upload", defaultValue: "Last confirmed upload: \(LedgerFormat.dateTime(millis: last, timeZone: .current))"))
                    .font(.bodySmall)
                    .foregroundStyle(.secondary)
            }
            Button(ledger.isSyncing ? String(localized: "ledger.sync.syncing") : String(localized: "android.onboarding_action_sync_now")) { ledger.syncNow() }
                .buttonStyle(.abastevoWideFilled)
                .disabled(ledger.participation.activeDatasets(in: state).isEmpty || ledger.isSyncing || ledger.isWorking)
            Text(String(localized: "ledger.sync.local_markers"))
                .font(.bodySmall)
                .foregroundStyle(.secondary)
        }
    }

    private func pullSection(_ state: LedgerSyncState) -> some View {
        PageSection(String(localized: "ledger.sync.pull_section")) {
            Text(String(localized: "android.ledger_sync_explanation"))
                .font(.bodySmall)
            if !state.enabled {
                Text(String(localized: "ledger.restore.participation"))
                    .foregroundStyle(.secondary)
            } else if ledger.participation.activeDatasets(in: state).isEmpty || state.consentRevision == nil {
                Text(String(localized: "ledger.scope.restore_paused"))
                    .foregroundStyle(.secondary)
            } else if ledger.isPulling {
                ProgressView(String(localized: "ledger.sync.downloading"))
                Button(String(localized: "android.action_cancel"), role: .cancel) { ledger.cancelRestore() }
            } else if let preview = ledger.restorePreview, preview.owner == viewModel.accountDataExportScope {
                restoreSummary(preview)
                Button(String(localized: "android.ledger_sync_confirm")) { ledger.confirmRestore() }
                    .buttonStyle(.abastevoWideFilled)
                    .disabled(!preview.canConfirm || ledger.isWorking)
                Button(String(localized: "android.action_cancel"), role: .cancel) { ledger.cancelRestore() }
                ForEach(preview.items, id: \.id) { item in
                    Text(String(
                        format: String(localized: "android.ledger_sync_pull_item"),
                        item.dataset.localizedLabel, item.id, item.revision
                    ))
                    .font(.bodySmall)
                    .privacySensitive()
                }
            } else {
                Button(String(localized: "android.ledger_sync_preview")) { ledger.previewRestore() }
                    .disabled(ledger.isWorking)
            }
        }
    }

    @ViewBuilder
    private func restoreSummary(_ preview: LedgerRestorePreview) -> some View {
        Text(String(
            format: String(localized: "android.ledger_sync_diff"),
            Int64(preview.items.count), Int64(preview.localCount), Int64(preview.erased), Int64(preview.voided)
        ))
        .privacySensitive()
        if preview.unreadable > 0 {
            Text(String(format: String(localized: "ledger.restore.unreadable"), Int64(preview.unreadable)))
        }
        if preview.truncated {
            Text(String(localized: "android.ledger_sync_truncated"))
        } else if preview.items.isEmpty {
            Text(String(localized: "android.ledger_sync_empty"))
        }
    }

    private var exitSection: some View {
        PageSection(String(localized: "ledger.sync.your_data")) {
            ShareLink(item: ledger.exportCsv()) {
                Text(String(localized: "android.monthly_export"))
            }
            Button(String(localized: "ledger.sync.erase_ledger_action"), role: .destructive) { confirmErase = true }
                .disabled(ledger.isWorking)
        }
    }

    private func conflictTitle(_ conflict: LedgerConflict) -> String {
        let dataset = conflict.dataset.localizedLabel
        guard let record = LedgerWire.decodePayload(json: conflict.proposedPayloadJson, dataset: conflict.dataset) else {
            return dataset
        }
        let date = LedgerFormat.dateTime(
            millis: record.occurredAtMillis,
            timeZone: TimeZone(identifier: record.timezone) ?? .gmt
        )
        return dataset + " · " + date
    }
}

struct LedgerConflictView: View {
    @Environment(\.dismiss) private var dismiss
    @ObservedObject var viewModel: AppStateViewModel
    @ObservedObject var ledger: LedgerCoordinator
    let conflictKey: String

    var body: some View {
        CardPage {
            if let conflict = ledger.syncState?.conflicts.first(where: { $0.key == conflictKey }) {
                PageSection(String(localized: "ledger.conflict.base")) {
                    versionText(conflict.basePayloadJson, dataset: conflict.dataset, empty: String(localized: "ledger.conflict.no_base"))
                }
                PageSection(String(localized: "ledger.conflict.current")) {
                    switch conflict.current.state {
                    case .unknown:
                        Text(String(localized: "ledger.conflict.current_not_loaded")).foregroundStyle(.secondary)
                    case .missing:
                        Text(String(localized: "ledger.conflict.deleted_elsewhere"))
                    case .present:
                        if conflict.current.voided {
                            Text(String(localized: "ledger.conflict.voided"))
                        }
                        versionText(conflict.current.payloadJson, dataset: conflict.dataset, empty: String(localized: "ledger.conflict.unreadable"))
                        if let revision = conflict.current.revision {
                            Text(String(localized: "ledger.conflict.revision", defaultValue: "Revision \(revision.formatted())"))
                                .font(.bodySmall)
                                .foregroundStyle(.secondary)
                        }
                    }
                }
                PageSection(String(localized: "ledger.conflict.proposed")) {
                    versionText(conflict.proposedPayloadJson, dataset: conflict.dataset, empty: "")
                }
                PageSection(String(localized: "ledger.conflict.decision")) {
                    Button(String(localized: "android.ledger_sync_keep_mine")) {
                        ledger.resolveConflict(conflict, choice: .keepMine)
                        dismiss()
                    }
                    .disabled(!ledger.canResolve(conflict.dataset) || conflict.current.state != .present || conflict.current.voided)
                    Button(String(localized: "android.ledger_sync_take_server")) {
                        ledger.resolveConflict(conflict, choice: .takeServer)
                        dismiss()
                    }
                    .disabled(!ledger.canResolve(conflict.dataset) || conflict.current.state == .unknown)
                    Button(String(localized: "ledger.conflict.refresh")) { ledger.refreshConflictCurrent(conflict) }
                        .disabled(ledger.isWorking || !ledger.canResolve(conflict.dataset))
                    Button(String(localized: "ledger.conflict.decide_later")) { dismiss() }
                    Text(String(localized: "ledger.conflict.keep_explanation"))
                        .font(.bodySmall)
                        .foregroundStyle(.secondary)
                }
            } else {
                Text(String(localized: "ledger.conflict.resolved")).foregroundStyle(.secondary)
            }
        }
        .pageTitle(String(localized: "android.ledger_entry_state_conflict"))
    }

    @ViewBuilder
    private func versionText(_ payload: String?, dataset: LedgerDataset, empty: String) -> some View {
        if let payload, let record = LedgerWire.decodePayload(json: payload, dataset: dataset) {
            Text(LedgerFormat.summary(record, vehicles: viewModel.snapshot.vehicles)).font(.bodySmall)
        } else {
            Text(empty).foregroundStyle(.secondary)
        }
    }
}
