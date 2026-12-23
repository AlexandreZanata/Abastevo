import SwiftUI
import Combine
import AnpFuelCore

/// Signed-out access: Sign in with Apple, the account key, verified sign-up and key recovery.
/// Passwordless e-mail login has retired; an e-mail code only proves the address in a journey.
public struct AuthSheetView: View {
    @Environment(\.dismiss) private var dismiss
    @ObservedObject var viewModel: AppStateViewModel
    @ObservedObject private var access: AccountAccessModel
    @Environment(\.colorScheme) private var scheme

    public init(viewModel: AppStateViewModel) {
        self.viewModel = viewModel
        _access = ObservedObject(wrappedValue: viewModel.accountAccess)
    }

    public var body: some View {
        let shownKey = access.shownKey(host: viewModel)
        NavigationStack {
            Group {
                if let issued = shownKey {
                    CardPage {
                        IssuedKeySection(access: access, issued: issued, isWorking: viewModel.isAuthWorking) {
                            access.continueAfterIssuedKey { dismiss() }
                        }
                        AccountAccessErrorSection(error: access.error) { access.clearError() }
                        AuthProgress(viewModel: viewModel)
                    }
                } else {
                    ScrollView {
                        FormCard {
                            AccountAccessHeading()
                            if case .loggedOut = viewModel.authFlowState {
                                GoogleSignInControl(viewModel: viewModel, access: access, mode: .login)
                            }
                            AppleSignInSection(viewModel: viewModel)
                            NavigationLink {
                                AccountCodeJourneyView(viewModel: viewModel, access: access, journey: .signUp)
                            } label: {
                                IconLabel(title: String(localized: "android.auth_create_with_email"), icon: "mail_outline")
                            }
                            .buttonStyle(.abastevoWideFilled)
                            RowDivider().padding(.vertical, 4)
                            Text(String(localized: "android.auth_google_existing_key_hint"))
                                .font(.bodyMedium)
                                .foregroundStyle(AbastevoTheme.muted(scheme))
                            NavigationLink {
                                AccountKeyLoginView(viewModel: viewModel, access: access)
                            } label: {
                                IconLabel(title: String(localized: "android.auth_key_login"), icon: "key_outlined")
                            }
                            .buttonStyle(.abastevoWideOutlined)
                            NavigationLink {
                                AccountCodeJourneyView(viewModel: viewModel, access: access, journey: .recovery)
                            } label: {
                                IconLabel(title: String(localized: "android.auth_lost_key"), icon: "lock_reset")
                            }
                            .buttonStyle(.abastevoWideOutlined)
                            AuthProgress(viewModel: viewModel)
                        }
                        .frame(maxWidth: 520)
                        .frame(maxWidth: .infinity)
                        .padding(16)
                    }
                }
            }
            .disabled(viewModel.isAuthWorking)
            .rootPageTitle(String(localized: "android.auth_title"))
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    PageBackButton { dismiss() }
                        .disabled(viewModel.isAuthWorking)
                }
            }
        }
        // A new key stays on screen until Continue; a swipe must not hide its only display.
        .interactiveDismissDisabled(shownKey != nil || viewModel.isAuthWorking)
    }
}

/// Sign-in with the saved account key.
private struct AccountKeyLoginView: View {
    @Environment(\.colorScheme) private var scheme
    @Environment(\.dismiss) private var dismiss
    @ObservedObject var viewModel: AppStateViewModel
    @ObservedObject var access: AccountAccessModel
    @State private var key = ""

    var body: some View {
        ScrollView {
            FormCard {
                Text(String(localized: "android.auth_login_heading"))
                    .font(.headlineSmall)
                    .accessibilityAddTraits(.isHeader)
                Text(String(localized: "android.auth_key_login_copy"))
                    .font(.bodyMedium)
                    .foregroundStyle(AbastevoTheme.muted(scheme))
                FormField(String(localized: "android.auth_key_label"), text: $key, isSecure: true)
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
                    .submitLabel(.go)
                    .onSubmit(signIn)
                Button(String(localized: "android.auth_key_login"), action: signIn)
                    .buttonStyle(.abastevoWideFilled)
                    .disabled(key.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                NavigationLink {
                    AccountCodeJourneyView(viewModel: viewModel, access: access, journey: .recovery)
                } label: {
                    IconLabel(title: String(localized: "android.auth_lost_key"), icon: "lock_reset")
                }
                .buttonStyle(.abastevoWideOutlined)
                AuthProgress(viewModel: viewModel)
                if !viewModel.isAuthWorking {
                    Button(String(localized: "android.action_back")) { dismiss() }.buttonStyle(.abastevoWideOutlined)
                }
            }
            .frame(maxWidth: 520)
            .frame(maxWidth: .infinity)
            .padding(.horizontal, 16)
            .padding(.vertical, 12)
        }
        .scrollDismissesKeyboard(.interactively)
        .disabled(viewModel.isAuthWorking)
        .pageTitle(String(localized: "android.auth_title"))
    }

    private func signIn() {
        guard !key.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else { return }
        viewModel.loginWithAccountKey(key)
    }
}

private struct AuthProgress: View {
    @ObservedObject var viewModel: AppStateViewModel

    var body: some View {
        if viewModel.isAuthWorking { DownloadBar(fraction: nil) }
        if let message = viewModel.authStatusMessage { Text(message).font(.bodyMedium) }
    }
}

public struct AccountManagementSheetView: View {
    @Environment(\.dismiss) private var dismiss
    @ObservedObject var viewModel: AppStateViewModel
    @State private var confirmDelete = false
    @State private var asksSignOut = false
    @State private var keyBackup: AuthKeyBackup?

    public var body: some View {
        NavigationStack {
            CardPage(spacing: 16) {
                if viewModel.currentAccountIdOrNil == nil {
                    AccountGuestCard { viewModel.activeSheet = .auth }
                } else {
                    AccountEntries(viewModel: viewModel)
                    AccountProfileSection(viewModel: viewModel, access: viewModel.accountAccess)
                    if let keyBackup { AccountKeyCard(access: viewModel.accountAccess, backup: keyBackup) }
                }
                if let alias = viewModel.signedInAlias {
                    AccountExportSection(viewModel: viewModel, alias: alias)
                }
                if let message = viewModel.authStatusMessage { PageNotice(text: message) }
                if viewModel.currentAccountIdOrNil != nil {
                    RowsCard {
                        SettingsRow(icon: "logout", title: String(localized: "android.auth_logout")) { asksSignOut = true }
                        RowDivider()
                        SettingsRow(
                            icon: "delete_outline", title: String(localized: "android.auth_delete_account"),
                            subtitle: String(localized: "android.auth_delete_copy"), destructive: true
                        ) { confirmDelete = true }
                    }
                }
            }
            .disabled(viewModel.isAuthWorking)
            .companySignOut(isRequested: $asksSignOut, enterprise: viewModel.enterprise) {
                viewModel.logout()
                dismiss()
            }
            .rootPageTitle(String(localized: "android.account_screen_title"))
            .task(id: viewModel.currentAccountIdOrNil) {
                viewModel.accountAccess.loadProfile()
                keyBackup = viewModel.currentAccountIdOrNil == nil ? nil : viewModel.authFlow.currentKey()
            }
            .alert(String(localized: "android.auth_delete_title"), isPresented: $confirmDelete) {
                Button(String(localized: "android.auth_delete_confirm"), role: .destructive) {
                    viewModel.deleteAccountAndPurge()
                }
                Button(String(localized: "android.action_back"), role: .cancel) {}
            } message: {
                Text([String(localized: "android.auth_delete_copy"), String(localized: "account.deletion_notice"), String(localized: "premium.delete_warning")].joined(separator: "\n\n"))
            }
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    PageBackButton { dismiss() }
                }
            }
        }
    }
}

public struct DriverHubSheetView: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var viewModel: AppStateViewModel

    @State private var chosenVehicleId: String?

    public var body: some View {
        let vehicles = viewModel.snapshot.vehicles
        let vehicle = vehicles.count == 1 ? vehicles.first : vehicles.first { $0.id == chosenVehicleId }
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 16) {
                    DriverAccessCard(viewModel: viewModel, store: viewModel.premiumStore)
                    if vehicles.isEmpty {
                        firstVehicle
                    } else if vehicles.count == 1, let vehicle {
                        VStack(alignment: .leading, spacing: 4) {
                            Text(String(localized: "android.driver_hub_current_vehicle"))
                                .font(.labelLarge)
                                .foregroundStyle(AbastevoTheme.muted(scheme))
                            Text(vehicle.name).font(.headlineSmall)
                        }
                        .accessibilityElement(children: .combine)
                    } else {
                        vehiclePicker(vehicles)
                    }
                    if let vehicle { expenses(vehicle) }
                    work(vehicle)
                    TripCalculatorHubGroup(viewModel: viewModel)
                    if !vehicles.isEmpty {
                        SettingsGroup(title: String(localized: "android.driver_hub_vehicle_group")) {
                            ToolRow(
                                icon: "directions_car", title: String(localized: "android.driver_hub_open_vehicles"),
                                subtitle: String(localized: "android.driver_hub_open_vehicles_body")
                            ) { viewModel.activeSheet = .vehiclesLedger }
                        }
                    }
                    VStack(alignment: .leading, spacing: 16) {
                        Text(String(localized: "android.driver_hub_retained_note"))
                        Text(String(localized: "android.driver_hub_no_reputation"))
                    }
                    .font(.bodySmall)
                    .foregroundStyle(AbastevoTheme.muted(scheme))
                }
                .padding(.horizontal, 16)
                .padding(.vertical, 12)
            }
            .rootPageTitle(String(localized: "android.driver_hub_title"))
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    PageBackButton { dismiss() }
                }
            }
        }
    }

    private var firstVehicle: some View {
        RowsCard {
            VStack(alignment: .leading, spacing: 8) {
                Text(String(localized: "android.driver_hub_first_vehicle_title")).font(.titleMedium)
                Text(String(localized: "android.driver_hub_first_vehicle_body")).font(.bodyMedium)
                Button { viewModel.activeSheet = .vehiclesLedger } label: {
                    Text(String(localized: "android.driver_hub_add_vehicle")).frame(maxWidth: .infinity)
                }
                .buttonStyle(.abastevoFilled)
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(16)
        }
    }

    private func vehiclePicker(_ vehicles: [VehicleRecord]) -> some View {
        SettingsGroup(title: chosenVehicleId == nil
            ? String(localized: "android.driver_hub_choose_vehicle") : String(localized: "android.driver_hub_current_vehicle")) {
            ForEach(vehicles) { vehicle in
                let selected = vehicle.id == chosenVehicleId
                if vehicle.id != vehicles.first?.id { RowDivider() }
                Button { chosenVehicleId = vehicle.id } label: {
                    ToolRowLabel(
                        icon: "directions_car", title: vehicle.name, subtitle: vehicle.propulsion.localizedLabel,
                        trailing: selected ? "radio_button_checked" : "radio_button_unchecked"
                    )
                }
                .buttonStyle(.plain)
                .accessibilityAddTraits(selected ? .isSelected : [])
            }
        }
    }

    private func expenses(_ vehicle: VehicleRecord) -> some View {
        SettingsGroup(title: String(localized: "android.driver_hub_register_group")) {
            row("local_gas_station", String(localized: "android.driver_hub_quick_refuel"),
                String(localized: "android.driver_hub_quick_refuel_body")) {
                LedgerEntryEditorView(viewModel: viewModel, ledger: viewModel.ledger, existing: nil, vehicleId: vehicle.id)
            }
            RowDivider()
            row("ev_station", String(localized: "android.driver_hub_quick_charge"),
                String(localized: "android.driver_hub_quick_charge_body")) {
                LedgerEntryEditorView(
                    viewModel: viewModel, ledger: viewModel.ledger, existing: nil, vehicleId: vehicle.id, kind: .charge
                )
            }
        }
    }

    /// Shifts and reports stay reachable after the last vehicle is removed.
    private func work(_ vehicle: VehicleRecord?) -> some View {
        SettingsGroup(title: String(localized: "android.driver_hub_work_group")) {
            row("schedule", String(localized: "android.driver_hub_open_work"),
                String(localized: "android.driver_hub_open_work_body")) {
                DriverShiftView(viewModel: viewModel, vehicleId: vehicle?.id)
            }
            RowDivider()
            ToolRow(
                icon: "receipt_long", title: String(localized: "android.driver_hub_open_entries"),
                subtitle: String(localized: "android.driver_hub_open_entries_body")
            ) { viewModel.activeSheet = .vehiclesLedger }
            RowDivider()
            if let vehicle {
                row("bar_chart", String(localized: "android.driver_hub_open_export"),
                    String(localized: "android.driver_hub_open_export_body")) {
                    LedgerMonthView(viewModel: viewModel, ledger: viewModel.ledger, vehicleId: vehicle.id)
                }
                RowDivider()
            }
            row("bar_chart", String(localized: "driver.server.title"), nil) { DriverServerReportsView(viewModel: viewModel) }
            RowDivider()
            row("sync", String(localized: "driver.sync.title"), nil) { DriverAccountingView(viewModel: viewModel) }
        }
    }

    private func row<Destination: View>(
        _ icon: String, _ title: String, _ subtitle: String?, @ViewBuilder destination: @escaping () -> Destination
    ) -> some View {
        NavigationLink(destination: destination) { ToolRowLabel(icon: icon, title: title, subtitle: subtitle) }
            .buttonStyle(.plain)
    }
}

/// What the account can use now, with the way out when something is missing.
private struct DriverAccessCard: View {
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var viewModel: AppStateViewModel
    @ObservedObject var store: PremiumStoreModel

    var body: some View {
        let verified = viewModel.currentAccountIdOrNil != nil && store.status?.isPremiumActive == true
        VStack(alignment: .leading, spacing: 10) {
            if viewModel.currentAccountIdOrNil == nil {
                content("lock", String(localized: "android.driver_hub_status_signed_out_title"),
                        String(localized: "android.driver_hub_status_signed_out_body"))
                action(String(localized: "android.driver_hub_sign_in")) { viewModel.activeSheet = .auth }
            } else if let status = store.status {
                if status.isPremiumActive {
                    content("check_circle", String(localized: "android.driver_hub_status_verified_title"),
                            String(localized: "android.driver_hub_status_verified_body"))
                } else {
                    content("lock", String(localized: "android.driver_hub_status_lapsed_title"),
                            String(localized: "android.driver_hub_status_lapsed_body"))
                    action(String(localized: "android.driver_hub_open_premium")) { viewModel.activeSheet = .premium }
                }
            } else if store.phase == .loading {
                ProgressView().frame(maxWidth: .infinity)
            } else {
                content("error_outline", String(localized: "android.driver_hub_status_unavailable_title"),
                        String(localized: "android.driver_hub_status_unavailable_body"))
                action(String(localized: "android.forum_retry")) { Task { await store.refresh() } }
            }
        }
        .foregroundStyle(verified ? AbastevoTheme.primary(scheme) : AbastevoTheme.onAccentContainer(scheme))
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(16)
        .background(verified ? AbastevoTheme.cardBackground(scheme) : AbastevoTheme.accentContainer(scheme))
        .abastevoCardOutline(AbastevoTheme.cardBorder(scheme))
    }

    @ViewBuilder
    private func content(_ icon: String, _ title: String, _ text: String) -> some View {
        HStack(spacing: 8) {
            AbIcon(icon)
            Text(title).font(.titleMedium)
        }
        .accessibilityElement(children: .combine)
        Text(text).font(.bodyMedium)
    }

    private func action(_ title: String, run: @escaping () -> Void) -> some View {
        Button(action: run) { Text(title).frame(maxWidth: .infinity) }.buttonStyle(.abastevoFilled)
    }
}

/// The running shift and the finished ones.
private struct DriverShiftView: View {
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var viewModel: AppStateViewModel
    let vehicleId: String?

    @State private var driverVehicleId: String?
    @State private var startKmText = ""
    @State private var endKmText = ""
    @State private var distanceBasis: DriverShiftDistanceBasis = .odometer
    @State private var grossReaisText = ""
    @State private var fuelReaisText = ""
    @State private var minutesText = ""
    @State private var shiftError: String?

    var body: some View {
        let activeShift = viewModel.driverVisibleShifts.first(where: { $0.isActive })
        let closedShifts = viewModel.driverVisibleShifts.filter { !$0.isActive }
        ScrollView {
            VStack(spacing: 16) {
                FormCard {
                    Text(String(localized: "driver.manual_shift")).font(.titleMedium).accessibilityAddTraits(.isHeader)
                    if let active = activeShift {
                        Text(String(localized: "driver.active_shift", defaultValue: "Shift in progress · Starting odometer \(active.startOdometerKm.formatted()) km"))
                            .font(.titleMedium)
                            .foregroundStyle(AbastevoTheme.accent(scheme))
                        if let started = formattedDate(active.startedAtLabel) {
                            Text(String(localized: "driver.started", defaultValue: "Started \(started)")).foregroundStyle(.secondary)
                        }
                        DriverGpsControls(viewModel: viewModel, shiftId: active.id)
                        if availableGpsDistance(for: active) != nil {
                            CardPicker(String(localized: "driver.distance_source"), selection: $distanceBasis) {
                                Text(String(localized: "driver.odometer_source")).tag(DriverShiftDistanceBasis.odometer)
                                Text(String(localized: "driver.gps_source")).tag(DriverShiftDistanceBasis.gpsEstimate)
                            }
                        }
                        if distanceBasis == .odometer || availableGpsDistance(for: active) == nil {
                            FormField(String(localized: "driver.end_odometer"), text: $endKmText)
                        }
                        FormField(String(localized: "driver.gross_earnings"), text: $grossReaisText)
                        FormField(String(localized: "driver.fuel_cost"), text: $fuelReaisText)
                        FormField(String(localized: "driver.declared_duration"), text: $minutesText)
                        Button { finishShift(active) } label: {
                            Text(String(localized: "driver.end_shift")).frame(maxWidth: .infinity)
                        }
                        .buttonStyle(.abastevoFilled)
                    } else if viewModel.snapshot.vehicles.isEmpty {
                        Text(String(localized: "driver.vehicle_required")).foregroundStyle(.secondary)
                    } else {
                        CardPicker(String(localized: "driver.vehicle"), selection: $driverVehicleId) {
                            Text(String(localized: "driver.select_vehicle")).tag(nil as String?)
                            ForEach(viewModel.snapshot.vehicles) { vehicle in
                                Text(vehicle.name).tag(Optional(vehicle.id))
                            }
                        }
                        FormField(String(localized: "driver.start_odometer"), text: $startKmText)
                        Button(action: startShift) { Text(String(localized: "driver.start_shift")).frame(maxWidth: .infinity) }
                            .buttonStyle(.abastevoFilled)
                            .disabled(driverVehicleId == nil)
                    }
                    if let shiftError {
                        Text(shiftError).font(.bodySmall).foregroundStyle(.red)
                    }
                }

                if !closedShifts.isEmpty {
                    GroupTitle(text: String(localized: "driver.finished_shifts"))
                        .frame(maxWidth: .infinity, alignment: .leading)
                    ForEach(closedShifts) { s in
                        FormCard {
                            VStack(alignment: .leading, spacing: 4) {
                                if let balance = s.netEarningsCentavos {
                                    Text(String(localized: "driver.saved_balance", defaultValue: "Recorded balance \(AbastevoTheme.formatCentavos(balance))")).font(.titleMedium)
                                } else {
                                    Text(String(localized: "driver.balance_unavailable")).font(.titleMedium)
                                }
                                if let metres = s.distanceMetres {
                                    if s.distanceBasis == .gpsEstimate {
                                        Text(DriverGpsEstimateText.label(metres: metres, incomplete: s.isGpsEstimateIncomplete))
                                    } else {
                                        let distance = LedgerFormat.kilometres(metres)
                                        Text(String(localized: "driver.odometer_distance_value", defaultValue: "Odometer · \(distance)"))
                                    }
                                }
                                if let ended = formattedDate(s.endedAtLabel) {
                                    Text(String(localized: "driver.ended", defaultValue: "Ended \(ended)"))
                                }
                                Text(String(localized: "driver.gross_and_fuel", defaultValue: "Gross \(AbastevoTheme.formatCentavos(s.grossEarningsCentavos)) · Fuel \(AbastevoTheme.formatCentavos(s.fuelCostCentavos))"))
                                    .font(.bodySmall)
                                    .foregroundStyle(.secondary)
                            }
                        }
                    }
                }
            }
            .padding(16)
        }
        .task(id: activeShift?.id) {
            distanceBasis = .odometer
            viewModel.loadDriverGps(shiftId: activeShift?.id)
        }
        .onChange(of: viewModel.driverGPS.stoppedMetres) { _, distance in
            if distance == nil { distanceBasis = .odometer }
        }
        .onAppear { if driverVehicleId == nil { driverVehicleId = vehicleId } }
        .pageTitle(String(localized: "android.driver_hub_open_work"))
    }

    private func startShift() {
        guard let vehicleId = driverVehicleId,
              let startKm = Int64(startKmText.trimmingCharacters(in: .whitespacesAndNewlines)) else {
            shiftError = String(localized: "driver.invalid_start")
            return
        }
        switch viewModel.startDriverShift(vehicleId: vehicleId, startOdometerKm: startKm) {
        case .success:
            startKmText = ""
            shiftError = nil
        case .failure(let error):
            shiftError = error.localizedDescription
        }
    }

    private func availableGpsDistance(for shift: DriverShiftRecord) -> Int64? {
        let gps = viewModel.driverGPS
        return gps.shiftId == shift.id ? gps.stoppedMetres : nil
    }

    private func finishShift(_ active: DriverShiftRecord) {
        let endKm = Int64(endKmText.trimmingCharacters(in: .whitespacesAndNewlines))
        guard distanceBasis != .odometer || endKm != nil,
              let minutes = Int(minutesText.trimmingCharacters(in: .whitespacesAndNewlines)),
              let gross = try? PortableMoney.parseBrlCentavos(grossReaisText),
              let fuel = try? PortableMoney.parseBrlCentavos(fuelReaisText) else {
            shiftError = String(localized: "driver.invalid_end")
            return
        }
        switch viewModel.finishActiveDriverShift(
            shiftId: active.id, endOdometerKm: endKm, grossCentavos: gross, fuelCentavos: fuel,
            minutes: minutes, distanceBasis: distanceBasis
        ) {
        case .success:
            endKmText = ""
            grossReaisText = ""
            fuelReaisText = ""
            minutesText = ""
            shiftError = nil
        case .failure(let error):
            shiftError = error.localizedDescription
        }
    }

    private func formattedDate(_ timestamp: String?) -> String? {
        guard let timestamp, let date = ISO8601DateFormatter().date(from: timestamp) else { return nil }
        return date.formatted(date: .abbreviated, time: .shortened)
    }
}

private struct AnpAttributionLink: View {
    var body: some View {
        if let url = URL(string: OfficialAnpAverage.anpOfficialSourceUrl) {
            Link(destination: url) {
                VStack(alignment: .leading, spacing: 6) {
                    Label(String(localized: "android.settings_anp_attribution_link"), systemImage: "arrow.up.right.square")
                    Text(String(localized: "android.prices_anp_attribution"))
                        .font(.bodySmall).foregroundStyle(.secondary)
                }
            }
        }
    }
}

public struct HelpSheetView: View {
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var viewModel: AppStateViewModel
    @Environment(\.dismiss) private var dismiss

    public var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 16) {
                    card(String(localized: "android.help_contribute_title")) {
                        Text(String(localized: "android.help_contribute_body"))
                    }
                    card(String(localized: "android.help_rules_title")) {
                        Text(String(localized: "android.help_rules_body"))
                    }
                    card(String(localized: "android.help_report_title")) {
                        Text(String(localized: "android.help_report_body"))
                    }
                    card(String(localized: "android.help_privacy_title")) {
                        Text(String(localized: "android.help_privacy_body"))
                        Button(String(localized: "profile.privacy_lgpd_terms")) { viewModel.activeSheet = .privacy }
                            .buttonStyle(.abastevoOutlined)
                    }
                    card(String(localized: "help.about")) {
                        Text(String(localized: "help.compare_prices"))
                        Text(String(localized: "help.device_ocr"))
                        Text(String(localized: "help.no_paid_ranking"))
                    }
                    card(String(localized: "help.contact_source")) {
                        Text(String(localized: "help.operator")).textSelection(.enabled)
                        if let contact = PublicWebLinks.privacyContact {
                            Link(String(localized: "help.privacy_contact"), destination: contact)
                                .accessibilityIdentifier("help.contact")
                        }
                        if let terms = PublicWebLinks.terms {
                            Link(String(localized: "premium.terms_eula"), destination: terms)
                                .accessibilityIdentifier("help.terms")
                        }
                        if let deletion = PublicWebLinks.deletionGuide {
                            Link(String(localized: "android.privacy_external_deletion"), destination: deletion)
                                .accessibilityIdentifier("help.deletion")
                        }
                        AnpAttributionLink()
                    }
                }
                .padding(16)
            }
            .rootPageTitle(String(localized: "android.profile_tool_help_title"))
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    PageBackButton { dismiss() }
                }
            }
        }
    }

    private func card<Content: View>(_ title: String, @ViewBuilder content: @escaping () -> Content) -> some View {
        RowsCard {
            VStack(alignment: .leading, spacing: 8) {
                Text(title).font(.titleLarge).accessibilityAddTraits(.isHeader)
                content().foregroundStyle(AbastevoTheme.muted(scheme))
            }
            .font(.bodyMedium)
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(24)
        }
    }
}
