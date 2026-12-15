import SwiftUI
import Combine
#if os(iOS)
import UIKit
#endif
import AnpFuelCore

/// Profile Tab + Auth + Account Management + Vehicles & Ledger + Driver Hub
/// + Enterprise Suite + Arcade Games + Training Consent + Settings/Help/Privacy.
public struct ProfileRootView: View {
    @ObservedObject var viewModel: AppStateViewModel
    @Environment(\.colorScheme) private var scheme

    private var signedIn: Bool { viewModel.currentAccountIdOrNil != nil }

    public var body: some View {
        NavigationStack(path: $viewModel.profilePath) {
            ScrollView {
                VStack(alignment: .leading, spacing: 16) {
                    if let alias = viewModel.signedInAlias { memberCard(alias) } else { guestCard }
                    VStack(alignment: .leading, spacing: 8) {
                        Text(String(localized: "android.premium_section_title"))
                            .font(.titleSmall)
                            .foregroundStyle(AbastevoTheme.goldAccent(scheme))
                            .accessibilityAddTraits(.isHeader)
                        PremiumEntryButton(guest: !signedIn) { viewModel.activeSheet = .premium }
                    }
                    RowsCard {
                        ToolRow(
                            icon: "directions_car", title: String(localized: "android.driver_hub_title"),
                            subtitle: String(localized: "android.driver_hub_profile_subtitle")
                        ) { viewModel.activeSheet = .driverHub }
                    }
                    Button { viewModel.activeSheet = signedIn ? .qualityReportHistory : .qualityReports } label: {
                        Text(String(localized: "android.quality_reports_own")).frame(maxWidth: .infinity)
                    }
                    .buttonStyle(.abastevoOutlined)
                    appearance
                    tools
                    GoldEntryCard(
                        title: String(localized: "android.contributors_entry_title"),
                        subtitle: String(localized: "android.contributors_entry_subtitle")
                    ) {
                        viewModel.activeSheet = .contributors
                    } icon: {
                        AbIcon("person_outlined")
                    }
                }
                .padding(.horizontal, 16)
                .padding(.vertical, 12)
            }
            .abastevoScreen()
        }
    }

    private var guestCard: some View {
        EnergiaCard {
            Text(String(localized: "android.profile_guest_title"))
                .font(.titleMedium)
                .accessibilityAddTraits(.isHeader)
            Text(String(localized: "android.profile_guest_subtitle"))
                .font(.bodyMedium)
                .foregroundStyle(AbastevoTheme.muted(scheme))
            Button { viewModel.activeSheet = .auth } label: {
                Text(String(localized: "android.profile_action_sign_in")).frame(maxWidth: .infinity)
            }
            .buttonStyle(.abastevoFilled)
        }
    }

    private func memberCard(_ alias: String) -> some View {
        Button { viewModel.activeSheet = .accountManagement } label: {
            HStack(spacing: 12) {
                AbIcon("person_outlined").foregroundStyle(AbastevoTheme.primary(scheme))
                VStack(alignment: .leading, spacing: 2) {
                    Text(alias)
                        .font(.titleMedium)
                        .foregroundStyle(AbastevoTheme.primary(scheme))
                    Text(String(localized: "android.profile_signed_in_subtitle"))
                        .font(.bodySmall)
                        .foregroundStyle(AbastevoTheme.muted(scheme))
                }
                .multilineTextAlignment(.leading)
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            .padding(16)
            .background(AbastevoTheme.cardBackground(scheme))
            .abastevoCardOutline(AbastevoTheme.cardBorder(scheme))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityHint(String(localized: "android.profile_action_manage_account"))
    }

    private var appearance: some View {
        let dark = viewModel.snapshot.darkThemeEnabled ?? (scheme == .dark)
        return SettingsGroup(title: String(localized: "android.profile_appearance_section")) {
            SettingsSwitchRow(
                icon: dark ? "dark_mode" : "light_mode", title: String(localized: "android.profile_dark_theme_title"),
                subtitle: dark ? String(localized: "android.profile_dark_theme_on") : String(localized: "android.profile_dark_theme_off"),
                isOn: Binding(get: { dark }, set: { viewModel.setTheme(dark: $0) })
            )
            // The switch already says whether it is on.
            .accessibilityLabel(String(localized: "android.profile_dark_theme_title"))
        }
    }

    private var tools: some View {
        VStack(alignment: .leading, spacing: 16) {
            Text(String(localized: "android.profile_expert_tools_section"))
                .font(.titleSmall)
                .padding(.top, 8)
                .accessibilityAddTraits(.isHeader)
            RowsCard {
                tool("settings", String(localized: "android.profile_tool_settings_title"), String(localized: "android.profile_tool_settings_subtitle"), .settings)
                tool("directions_car", String(localized: "android.profile_tool_vehicles_title"), String(localized: "android.profile_tool_vehicles_subtitle"), .vehiclesLedger)
                tool("assignment_turned_in", String(localized: "android.profile_tool_contributions_title"), String(localized: "android.profile_tool_contributions_subtitle"), .myContributions)
                if viewModel.snapshot.surveyPreferences.showHistory {
                    tool("history", String(localized: "android.profile_tool_history_title"), String(localized: "android.profile_tool_history_subtitle"), .priceHistory)
                }
                tool("local_gas_station", String(localized: "android.profile_tool_stations_title"), String(localized: "android.profile_tool_stations_subtitle"), .stations)
                tool("calendar_month", String(localized: "android.profile_tool_week_picker_title"), String(localized: "android.profile_tool_week_picker_subtitle"), .weekPicker)
                if signedIn {
                    tool("person_outlined", String(localized: "android.profile_action_manage_account"), String(localized: "android.profile_signed_in_title"), .accountManagement)
                }
                tool("sports_esports", String(localized: "android.games_title"), String(localized: "android.games_profile_subtitle"), .arcadeGames)
                CompanyModeRow(enterprise: viewModel.enterprise, signedIn: signedIn) { viewModel.activeSheet = .enterpriseHub }
                RowDivider()
                tool("business", String(localized: "android.enterprise_invitation_entry"), String(localized: "android.enterprise_invitation_entry_hint"), .enterpriseHub)
                tool("help_outline", String(localized: "android.profile_tool_help_title"), String(localized: "android.profile_tool_help_subtitle"), .help)
                ToolRow(
                    icon: "lock", title: String(localized: "android.profile_tool_privacy_title"),
                    subtitle: String(localized: "android.profile_tool_privacy_subtitle")
                ) { viewModel.activeSheet = .privacy }
            }
        }
    }

    @ViewBuilder
    private func tool(_ icon: String, _ title: String, _ subtitle: String, _ destination: AppModalSheet) -> some View {
        ToolRow(icon: icon, title: title, subtitle: subtitle) { viewModel.activeSheet = destination }
        RowDivider()
    }
}

/// Company mode opens only for an account that already belongs to a company.
private struct CompanyModeRow: View {
    @ObservedObject var enterprise: EnterpriseCoordinator
    let signedIn: Bool
    let open: () -> Void

    var body: some View {
        let linked = signedIn && (enterprise.active != nil || !enterprise.contexts.isEmpty)
        ToolRow(
            icon: "business", title: String(localized: "android.enterprise_context_entry"),
            subtitle: linked ? String(localized: "android.enterprise_context_intro") : String(localized: "android.enterprise_context_entry_locked"),
            locked: !linked, action: open
        )
    }
}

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
                        IssuedKeySection(issued: issued, isWorking: viewModel.isAuthWorking) {
                            access.continueAfterIssuedKey { dismiss() }
                        }
                        AccountAccessErrorSection(error: access.error)
                        AuthProgress(viewModel: viewModel)
                    }
                } else {
                    ScrollView {
                        FormCard {
                            heading
                            if case .loggedOut = viewModel.authFlowState {
                                GoogleSignInControl(viewModel: viewModel, access: access, mode: .login)
                            }
                            AppleSignInSection(viewModel: viewModel)
                            NavigationLink {
                                AccountCodeJourneyView(viewModel: viewModel, access: access, journey: .signUp)
                            } label: {
                                actionLabel("mail_outline", String(localized: "android.auth_create_with_email"))
                            }
                            .buttonStyle(.abastevoWideFilled)
                            RowDivider().padding(.vertical, 4)
                            Text(String(localized: "android.auth_google_existing_key_hint"))
                                .font(.bodyMedium)
                                .foregroundStyle(AbastevoTheme.muted(scheme))
                            NavigationLink {
                                AccountKeyLoginView(viewModel: viewModel, access: access)
                            } label: {
                                actionLabel("vpn_key_outlined", String(localized: "android.auth_key_login"))
                            }
                            .buttonStyle(.abastevoWideOutlined)
                            NavigationLink {
                                AccountCodeJourneyView(viewModel: viewModel, access: access, journey: .recovery)
                            } label: {
                                actionLabel("lock_reset", String(localized: "android.auth_lost_key"))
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
            .pageTitle(String(localized: "android.auth_title"))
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

    private var heading: some View {
        VStack(spacing: 8) {
            HStack(spacing: 8) {
                AbastevoMark(size: 40)
                Image("abastevo_wordmark")
                    .renderingMode(scheme == .dark ? .template : .original)
                    .resizable()
                    .scaledToFit()
                    .foregroundStyle(.white)
                    .frame(width: 148)
                    .accessibilityLabel(String(localized: "android.auth_brand_wordmark"))
            }
            Text(String(localized: "android.auth_signup_heading"))
                .font(.headlineSmall)
                .accessibilityAddTraits(.isHeader)
            Text(String(localized: "android.auth_entry_benefits"))
                .font(.bodyMedium)
                .foregroundStyle(AbastevoTheme.muted(scheme))
        }
        .multilineTextAlignment(.center)
        .frame(maxWidth: .infinity)
        .padding(.vertical, 8)
    }

    private func actionLabel(_ icon: String, _ title: String) -> some View {
        HStack(spacing: 8) {
            AbIcon(icon, size: 20)
            Text(title)
        }
        .frame(maxWidth: .infinity)
    }
}

/// Sign-in with the saved account key.
private struct AccountKeyLoginView: View {
    @Environment(\.colorScheme) private var scheme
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
                SecureField(String(localized: "android.auth_key_label"), text: $key)
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
                Button { viewModel.loginWithAccountKey(key) } label: {
                    Text(String(localized: "android.auth_key_login")).frame(maxWidth: .infinity)
                }
                .buttonStyle(.abastevoFilled)
                .disabled(key.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                NavigationLink {
                    AccountCodeJourneyView(viewModel: viewModel, access: access, journey: .recovery)
                } label: {
                    Text(String(localized: "android.auth_lost_key")).frame(maxWidth: .infinity)
                }
                .buttonStyle(.abastevoOutlined)
                AuthProgress(viewModel: viewModel)
            }
            .padding(16)
        }
        .disabled(viewModel.isAuthWorking)
        .pageTitle(String(localized: "android.auth_key_login"))
    }
}

private struct AuthProgress: View {
    @ObservedObject var viewModel: AppStateViewModel

    var body: some View {
        if viewModel.isAuthWorking { ProgressView().frame(maxWidth: .infinity) }
        if let message = viewModel.authStatusMessage { Text(message).font(.bodyMedium) }
    }
}

public struct AccountManagementSheetView: View {
    @Environment(\.dismiss) private var dismiss
    @ObservedObject var viewModel: AppStateViewModel
    @State private var confirmDelete = false

    public var body: some View {
        NavigationStack {
            CardPage(spacing: 16) {
                if viewModel.currentAccountIdOrNil != nil {
                    PremiumEntryButton(compact: true) { viewModel.activeSheet = .premium }
                    RowsCard {
                        SettingsLink(
                            icon: "person_outlined", title: String(localized: "android.ledger_sync_title"),
                            subtitle: String(localized: "android.ledger_sync_explanation")
                        ) { LedgerSyncView(viewModel: viewModel, ledger: viewModel.ledger) }
                    }
                }
                RowsCard {
                    SettingsLink(
                        icon: "block", title: String(localized: "android.blocked_users_title"),
                        subtitle: String(localized: "android.blocked_users_entry_subtitle")
                    ) {
                        CommunityBlockedUsersView(model: viewModel.communitySafety) { viewModel.activeSheet = .auth }
                    }
                }
                if viewModel.currentAccountIdOrNil != nil {
                    AccountProfileSection(viewModel: viewModel, access: viewModel.accountAccess)
                }
                if let alias = viewModel.signedInAlias {
                    AccountExportSection(viewModel: viewModel, alias: alias)
                }
                if let message = viewModel.authStatusMessage { PageNotice(text: message) }
                if viewModel.currentAccountIdOrNil != nil {
                    RowsCard {
                        SettingsRow(icon: "lock", title: String(localized: "android.auth_logout")) {
                            viewModel.logout()
                            dismiss()
                        }
                        RowDivider()
                        SettingsRow(
                            icon: "delete_outline", title: String(localized: "android.auth_delete_account"),
                            subtitle: String(localized: "android.auth_delete_copy"), destructive: true
                        ) { confirmDelete = true }
                    }
                }
            }
            .disabled(viewModel.isAuthWorking)
            .pageTitle(String(localized: "android.account_screen_title"))
            .task {
                viewModel.accountAccess.loadProfile()
            }
            .alert(String(localized: "android.auth_delete_title"), isPresented: $confirmDelete) {
                Button(String(localized: "account.request_deletion_action"), role: .destructive) {
                    viewModel.deleteAccountAndPurge()
                }
                Button(String(localized: "android.action_cancel"), role: .cancel) {}
            } message: {
                Text([String(localized: "account.deletion_notice"), String(localized: "premium.delete_warning")].joined(separator: "\n\n"))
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
            .pageTitle(String(localized: "android.driver_hub_title"))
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
                            .foregroundStyle(Color.accentColor)
                        if let started = formattedDate(active.startedAtLabel) {
                            Text(String(localized: "driver.started", defaultValue: "Started \(started)")).foregroundStyle(.secondary)
                        }
                        DriverGpsControls(viewModel: viewModel, shiftId: active.id)
                        if availableGpsDistance(for: active) != nil {
                            LabeledContent(String(localized: "driver.distance_source")) {
                                Picker(String(localized: "driver.distance_source"), selection: $distanceBasis) {
                                    Text(String(localized: "driver.odometer_source")).tag(DriverShiftDistanceBasis.odometer)
                                    Text(String(localized: "driver.gps_source")).tag(DriverShiftDistanceBasis.gpsEstimate)
                                }
                            }
                        }
                        if distanceBasis == .odometer || availableGpsDistance(for: active) == nil {
                            TextField(String(localized: "driver.end_odometer"), text: $endKmText)
                        }
                        TextField(String(localized: "driver.gross_earnings"), text: $grossReaisText)
                        TextField(String(localized: "driver.fuel_cost"), text: $fuelReaisText)
                        TextField(String(localized: "driver.declared_duration"), text: $minutesText)
                        Button { finishShift(active) } label: {
                            Text(String(localized: "driver.end_shift")).frame(maxWidth: .infinity)
                        }
                        .buttonStyle(.abastevoFilled)
                    } else if viewModel.snapshot.vehicles.isEmpty {
                        Text(String(localized: "driver.vehicle_required")).foregroundStyle(.secondary)
                    } else {
                        LabeledContent(String(localized: "driver.vehicle")) {
                            Picker(String(localized: "driver.vehicle"), selection: $driverVehicleId) {
                                Text(String(localized: "driver.select_vehicle")).tag(nil as String?)
                                ForEach(viewModel.snapshot.vehicles) { vehicle in
                                    Text(vehicle.name).tag(Optional(vehicle.id))
                                }
                            }
                        }
                        TextField(String(localized: "driver.start_odometer"), text: $startKmText)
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

public struct ArcadeGamesSheetView: View {
    @Environment(\.dismiss) private var dismiss
    @ObservedObject var viewModel: AppStateViewModel

    @State private var gameKind: ArcadeGameKind = .fuelRun
    @State private var gameState = ArcadeState()
    @State private var tick = 0
    @State private var isPlaying = false

    private let timer = Timer.publish(every: 0.14, on: .main, in: .common).autoconnect()

    public var body: some View {
        NavigationStack {
            VStack(spacing: 16) {
                Picker(String(localized: "arcade.game"), selection: $gameKind) {
                    ForEach(ArcadeGameKind.allCases) { kind in
                        Text(kind.localizedTitle).tag(kind)
                    }
                }
                .pickerStyle(.segmented)
                .padding(.horizontal, 16)

                HStack {
                    Text(String(localized: "arcade.score", defaultValue: "Score: \(gameState.score.formatted())")).font(.titleMedium)
                    Spacer()
                    Text(String(localized: "arcade.fuel", defaultValue: "Fuel: \((gameState.fuelPercent / 100).formatted(.percent.precision(.fractionLength(0))))")).font(.titleSmall)
                        .foregroundStyle(gameState.fuelPercent < 25 ? .red : AbastevoTheme.accentLight)
                }
                .padding(.horizontal, 20)

                ZStack {
                    RoundedRectangle(cornerRadius: 16)
                        .fill(Color.secondary.opacity(0.12))
                        .frame(height: 240)

                    VStack {
                        HStack {
                            Text(gameKind == .fuelRun ? String(localized: "arcade.lane", defaultValue: "Lane \(1.formatted())") : String(localized: "arcade.high")).font(.bodySmall)
                            Spacer()
                            Text(gameKind == .fuelRun ? String(localized: "arcade.lane", defaultValue: "Lane \(2.formatted())") : String(localized: "arcade.middle")).font(.bodySmall)
                            Spacer()
                            Text(gameKind == .fuelRun ? String(localized: "arcade.lane", defaultValue: "Lane \(3.formatted())") : String(localized: "arcade.low")).font(.bodySmall)
                        }
                        .foregroundStyle(.secondary)
                        .padding(.horizontal, 24)

                        Spacer()
                        HStack {
                            ForEach(0..<3, id: \.self) { laneIdx in
                                VStack {
                                    if gameState.obstacleLane == laneIdx {
                                        Image(systemName: "exclamationmark.triangle.fill")
                                            .foregroundStyle(.orange)
                                            .offset(y: CGFloat(gameState.obstacleProgress * 110))
                                    }
                                    if gameState.pickupLane == laneIdx {
                                        Image(systemName: "fuelpump.fill")
                                            .foregroundStyle(Color.accentColor)
                                            .offset(y: CGFloat(gameState.pickupProgress * 110))
                                    }
                                    Spacer()
                                    if gameState.lane == laneIdx {
                                        Image(systemName: gameKind == .fuelRun ? "car.fill" : "airplane")
                                            .font(.title)
                                            .foregroundStyle(.primary)
                                    }
                                }
                                .frame(maxWidth: .infinity)
                            }
                        }
                        .padding(.horizontal, 20)
                        .padding(.bottom, 16)
                    }
                }
                .padding(.horizontal, 16)

                if gameState.isGameOver {
                    Text(String(localized: "arcade.game_over", defaultValue: "Game over! Final score: \(gameState.score.formatted())"))
                        .font(.titleMedium)
                        .foregroundStyle(.orange)
                }

                HStack(spacing: 16) {
                    Button(String(localized: "arcade.left")) {
                        gameState.lane = max(0, gameState.lane - 1)
                        gameState.altitude = min(0.9, gameState.altitude + 0.18)
                    }
                    .buttonStyle(.abastevoOutlined)

                    Button(isPlaying && !gameState.isGameOver ? String(localized: "arcade.pause") : String(localized: "arcade.play_restart")) {
                        if gameState.isGameOver {
                            gameState = ArcadeState()
                        }
                        isPlaying.toggle()
                    }
                    .buttonStyle(.abastevoFilled)

                    Button(String(localized: "arcade.right")) {
                        gameState.lane = min(2, gameState.lane + 1)
                        gameState.altitude = max(0.1, gameState.altitude - 0.15)
                    }
                    .buttonStyle(.abastevoOutlined)
                }

                Spacer()
            }
            .padding(.top, 12)
            .pageTitle(String(localized: "arcade.title"))
            .onReceive(timer) { _ in
                guard isPlaying && !gameState.isGameOver else { return }
                tick += 1
                gameState.step(kind: gameKind, tick: tick)
                if gameState.isGameOver {
                    if gameKind == .fuelRun && gameState.score > viewModel.snapshot.bestFuelRunScore {
                        viewModel.snapshot.bestFuelRunScore = gameState.score
                        viewModel.persist()
                    } else if gameKind == .fuelFlight && gameState.score > viewModel.snapshot.bestFuelFlightScore {
                        viewModel.snapshot.bestFuelFlightScore = gameState.score
                        viewModel.persist()
                    }
                }
            }
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    PageBackButton { dismiss() }
                }
            }
        }
    }
}

public struct SettingsSheetView: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(\.colorScheme) private var scheme
    @Environment(\.openURL) private var openURL
    @ObservedObject var viewModel: AppStateViewModel

    @State private var clearTemporaryFiles = false

    /// Reads the shipped version from Info.plist so the label never drifts from the build.
    private func bundleValue(_ key: String) -> String {
        Bundle.main.object(forInfoDictionaryKey: key) as? String ?? "—"
    }

    public var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 24) {
                    SurveySettingsSections(app: viewModel, survey: viewModel.anpSurvey) {
                        notifications
                        SettingsGroup(title: String(localized: "android.settings_language")) { LanguageFlagGrid() }
                    }
                    PublicCatalogSettingsSection(app: viewModel, catalog: viewModel.publicCatalog)
                    SurveyStorageSection(app: viewModel, survey: viewModel.anpSurvey) {
                        SettingsDivider()
                        SettingsRow(
                            icon: "delete_outline", title: String(localized: "settings.clear_cache_and_photos"),
                            subtitle: String(localized: "settings.disk_use", defaultValue: "Approximate disk usage: \((viewModel.estimatedStorageKb() * 1_024).formatted(.byteCount(style: .file))) (excluded from iCloud backups)"),
                            destructive: true
                        ) { clearTemporaryFiles = true }
                    }
                    SettingsGroup(title: String(localized: "android.settings_section_account_privacy")) {
                        SettingsRow(icon: "person_outlined", title: String(localized: "android.auth_account_row")) {
                            viewModel.activeSheet = viewModel.currentAccountIdOrNil == nil ? .auth : .accountManagement
                        }
                        SettingsDivider()
                        SettingsRow(
                            icon: "lock", title: String(localized: "android.settings_privacy_title"),
                            subtitle: String(localized: "android.settings_privacy_subtitle")
                        ) { viewModel.activeSheet = .privacy }
                        SettingsDivider()
                        SettingsRow(icon: "photo_camera_outlined", title: String(localized: "privacy.ocr_consent")) {
                            viewModel.activeSheet = .trainingConsent
                        }
                    }
                    about
                    network
                    Text(String(localized: "settings.build_version", defaultValue: "Abastevo iOS · Version \(bundleValue("CFBundleShortVersionString")) (build \(bundleValue("CFBundleVersion")))"))
                        .font(.bodySmall)
                        .foregroundStyle(AbastevoTheme.muted(scheme))
                        .frame(maxWidth: .infinity)
                }
                .padding(16)
            }
            .alert(String(localized: "settings.clear_cache_and_photos"), isPresented: $clearTemporaryFiles) {
                Button(String(localized: "android.action_cancel"), role: .cancel) {}
                Button(String(localized: "android.settings_clear_cache"), role: .destructive) {
                    viewModel.clearOfflineCache()
                }
            } message: {
                Text(String(localized: "settings.cache.scope"))
            }
            .pageTitle(String(localized: "android.settings_title"))
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    PageBackButton { dismiss() }
                }
            }
        }
    }

    private var notifications: some View {
        SettingsGroup(title: String(localized: "android.settings_notifications_section")) {
            SettingsRow(icon: "notifications_active_outlined", title: String(localized: "alerts.title")) {
                viewModel.activeSheet = .advancedAlerts
            }
            #if os(iOS)
            SettingsDivider()
            SettingsRow(icon: "notifications_outlined", title: String(localized: "android.settings_open_notification_settings")) {
                if let url = URL(string: UIApplication.openNotificationSettingsURLString) { openURL(url) }
            }
            #endif
        }
    }

    private var about: some View {
        SettingsGroup(title: String(localized: "android.settings_section_about")) {
            ShareLink(item: String(format: String(localized: "android.settings_share_app_message"), ForumPublicPost.publicHome)) {
                SettingsRowLabel(icon: "share", title: String(localized: "android.settings_share_app")) {
                    AbIcon("chevron_right").foregroundStyle(AbastevoTheme.primary(scheme))
                }
            }
            .buttonStyle(.plain)
            SettingsDivider()
            SettingsRow(
                icon: "open_in_new", title: String(localized: "android.settings_anp_attribution_link"),
                subtitle: String(localized: "android.prices_anp_attribution")
            ) {
                if let url = URL(string: OfficialAnpAverage.anpOfficialSourceUrl) { openURL(url) }
            }
            SettingsDivider()
            SettingsRow(icon: "help_outline", title: String(localized: "android.help_screen_title")) {
                viewModel.activeSheet = .help
            }
        }
    }

    private var network: some View {
        SettingsGroup(title: String(localized: "settings.network_server")) {
            Menu {
                Picker(String(localized: "settings.api_environment"), selection: Binding(
                    get: { viewModel.snapshot.apiEnvironment },
                    set: { viewModel.setApiEnvironment($0) }
                )) {
                    ForEach(ApiEnvironment.allCases, id: \.self) { env in
                        Text(env.localizedLabel).tag(env)
                    }
                }
            } label: {
                SettingsRowLabel(
                    icon: "storage_outlined", title: String(localized: "settings.api_environment"),
                    subtitle: viewModel.snapshot.apiEnvironment.localizedLabel
                ) {
                    AbIcon("chevron_right").foregroundStyle(AbastevoTheme.primary(scheme))
                }
            }
            .buttonStyle(.plain)
            .disabled(!viewModel.canSwitchApiEnvironment)
            if !viewModel.canSwitchApiEnvironment {
                note(String(localized: "settings.sign_out_to_switch"))
            }
            if let error = viewModel.apiEnvironmentError { note(error) }
            SettingsDivider()
            SettingsSwitchRow(
                icon: "cloud_off_outlined", title: String(localized: "settings.offline_simulation"),
                isOn: $viewModel.isOfflineSimulation
            )
        }
    }

    private func note(_ text: String) -> some View {
        Text(text)
            .font(.bodySmall)
            .foregroundStyle(AbastevoTheme.muted(scheme))
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(.leading, 54)
            .padding(.trailing, 16)
            .padding(.bottom, 12)
    }
}

/// Android's flag grid. iOS owns the app language, so a flag opens the app's page in Settings.
private struct LanguageFlagGrid: View {
    @Environment(\.colorScheme) private var scheme
    @Environment(\.openURL) private var openURL

    private static let flags: [(code: String, artwork: String)] = [
        ("pt", "ic_flag_br"), ("en", "ic_flag_us"), ("es", "ic_flag_es"), ("fr", "ic_flag_fr"),
        ("zh", "ic_flag_cn"), ("ru", "ic_flag_ru"), ("de", "ic_flag_de"), ("ja", "ic_flag_jp"),
    ]

    var body: some View {
        let current = Bundle.main.preferredLocalizations.first ?? "en"
        VStack(alignment: .leading, spacing: 10) {
            LazyVGrid(columns: Array(repeating: GridItem(.flexible(), spacing: 8), count: 4), spacing: 8) {
                ForEach(Self.flags, id: \.code) { flag in
                    cell(flag.artwork, name(flag.code), selected: current.hasPrefix(flag.code))
                }
            }
            Text(String(localized: "settings.language.system_hint"))
                .font(.bodySmall)
                .foregroundStyle(AbastevoTheme.muted(scheme))
                .padding(.horizontal, 4)
        }
        .padding(12)
    }

    private func name(_ code: String) -> String {
        (Locale.current.localizedString(forLanguageCode: code) ?? code).capitalized
    }

    private func cell(_ artwork: String, _ name: String, selected: Bool) -> some View {
        Button {
            #if os(iOS)
            if let url = URL(string: UIApplication.openSettingsURLString) { openURL(url) }
            #endif
        } label: {
            VStack(spacing: 6) {
                Image(decorative: artwork)
                    .resizable()
                    .scaledToFit()
                    .frame(height: 44)
                    .clipShape(RoundedRectangle(cornerRadius: 4))
                Text(name)
                    .font(.labelSmall)
                    .lineLimit(1)
                    .minimumScaleFactor(0.7)
                    .foregroundStyle(selected ? AbastevoTheme.primary(scheme) : AbastevoTheme.muted(scheme))
            }
            .padding(6)
            .frame(maxWidth: .infinity)
            .overlay {
                RoundedRectangle(cornerRadius: 12, style: .continuous)
                    .strokeBorder(selected ? AbastevoTheme.primary(scheme) : AbastevoTheme.divider(scheme), lineWidth: selected ? 2 : 1)
            }
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(name)
        .accessibilityAddTraits(selected ? .isSelected : [])
        .accessibilityHint(String(localized: "settings.language.system_hint"))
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
    @ObservedObject var viewModel: AppStateViewModel
    @Environment(\.dismiss) private var dismiss

    public var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 12) {
                    card(String(localized: "help.about")) {
                        Text(String(localized: "help.compare_prices"))
                        Text(String(localized: "help.device_ocr"))
                        Text(String(localized: "help.no_paid_ranking"))
                    }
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
                    card(String(localized: "help.contact_source")) {
                        Text(String(localized: "help.operator")).textSelection(.enabled)
                        AnpAttributionLink()
                    }
                }
                .padding(16)
            }
            .pageTitle(String(localized: "android.profile_tool_help_title"))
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
                Text(title).font(.titleMediumBold).accessibilityAddTraits(.isHeader)
                content()
            }
            .font(.bodyMedium)
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(16)
        }
    }
}

/// Survey synchronization, preferences and retention, in Android's order.
@MainActor
private struct SurveySettingsSections<Middle: View>: View {
    @ObservedObject var app: AppStateViewModel
    @ObservedObject var survey: AnpSurveyModel
    @AppStorage("stations.nearby.radius.km") private var radius = 3
    @State private var failed = false
    @ViewBuilder let middle: () -> Middle

    init(app: AppStateViewModel, survey: AnpSurveyModel, @ViewBuilder middle: @escaping () -> Middle) {
        self.app = app
        self.survey = survey
        self.middle = middle
    }

    private var busy: Bool { survey.isSyncing || survey.isLoadingCatalog }

    var body: some View {
        SettingsGroup(title: String(localized: "android.settings_sync_section")) {
            VStack(alignment: .leading, spacing: 8) {
                Button { Task { await survey.manualSync() } } label: {
                    HStack(spacing: 8) {
                        AbIcon("sync", size: 20)
                        Text(busy ? String(localized: "android.banner_syncing") : String(localized: "android.onboarding_action_sync_now"))
                    }
                    .frame(maxWidth: .infinity)
                }
                .buttonStyle(.abastevoFilled)
                .disabled(busy || app.isOfflineSimulation)
                AnpSyncStatusView(anp: survey, showVerification: true)
            }
            .padding(16)
            SettingsDivider()
            SettingsRow(icon: "calendar_month", title: String(localized: "android.settings_change_survey_week")) {
                app.activeSheet = .weekPicker
            }
            .disabled(busy)
        }
        SettingsGroup(title: String(localized: "android.settings_preferences_section")) {
            SettingsSwitchRow(icon: "storefront_outlined", title: String(localized: "android.settings_sync_station_detail"), isOn: choice(\.syncStations))
            SettingsDivider()
            SettingsSwitchRow(icon: "download", title: String(localized: "android.settings_auto_download_latest_week"), isOn: choice(\.autoDownloadLatest))
            SettingsDivider()
            SettingsSwitchRow(icon: "wifi", title: String(localized: "android.settings_sync_wifi_only"), isOn: choice(\.wifiOnly))
            SettingsDivider()
            SettingsSwitchRow(icon: "show_chart", title: String(localized: "android.settings_show_price_history"), isOn: choice(\.showHistory))
            if failed {
                Text(String(localized: "anp.error.save")).font(.bodySmall).padding([.horizontal, .bottom], 16)
            }
        }
        .disabled(busy)
        middle()
        SettingsGroup(title: String(localized: "android.settings_section_search_data")) {
            SettingsChoice(
                title: String(localized: "android.settings_nearest_station_radius"), options: NearbySurveyRule.radii,
                label: { String(format: String(localized: "android.settings_nearest_station_radius_option"), $0) },
                selection: Binding(get: { NearbySurveyRule.radii.contains(radius) ? radius : 3 }, set: { radius = $0 })
            )
            SettingsDivider()
            SettingsChoice(
                title: String(localized: "android.settings_retention_weeks"), options: AnpPreferences.retentionOptions,
                label: { String(format: String(localized: "android.settings_retention_weeks_option"), $0) },
                selection: retention
            )
            .disabled(busy)
        }
    }

    private var retention: Binding<Int> {
        let saved = choice(\.retentionWeeks)
        return Binding(get: { app.snapshot.surveyPreferences.stationRetention }, set: { saved.wrappedValue = $0 })
    }

    private func choice<Value>(_ key: WritableKeyPath<AnpPreferences, Value>) -> Binding<Value> {
        Binding(
            get: { app.snapshot.surveyPreferences[keyPath: key] },
            set: { value in
                guard !busy else { return }
                var next = app.snapshot
                var settings = next.surveyPreferences
                settings[keyPath: key] = value
                next.anpPreferences = settings
                failed = !app.saveSelection(next)
            }
        )
    }
}

/// What the imported surveys occupy and how to remove them.
@MainActor
private struct SurveyStorageSection<Extra: View>: View {
    @ObservedObject var app: AppStateViewModel
    @ObservedObject var survey: AnpSurveyModel
    @State private var cleanupFailed = false
    @State private var confirmClearAll = false
    @ViewBuilder let extra: () -> Extra

    init(app: AppStateViewModel, survey: AnpSurveyModel, @ViewBuilder extra: @escaping () -> Extra) {
        self.app = app
        self.survey = survey
        self.extra = extra
    }

    var body: some View {
        SettingsGroup(title: String(localized: "android.settings_storage_usage")) {
            SettingsStat(icon: "bar_chart", title: String(localized: "android.settings_storage_summary_rows"), value: rows(\.averageRowCount))
            SettingsDivider()
            SettingsStat(icon: "storefront_outlined", title: String(localized: "android.settings_storage_station_rows"), value: rows(\.stationRowCount))
            SettingsDivider()
            SettingsStat(icon: "calendar_month", title: String(localized: "android.settings_storage_week_count"), value: survey.manifests.count.formatted())
            SettingsDivider()
            SettingsRow(icon: "storage_outlined", title: String(localized: "android.settings_clear_station_cache")) {
                cleanupFailed = !survey.clearStationCache()
            }
            SettingsDivider()
            SettingsRow(icon: "delete_outline", title: String(localized: "android.settings_clear_all_cache"), destructive: true) {
                confirmClearAll = true
            }
            if cleanupFailed {
                Text(String(localized: "anp.error.save")).font(.bodySmall).padding([.horizontal, .bottom], 16)
            }
            extra()
        }
        .disabled(survey.isSyncing || survey.isLoadingCatalog)
        .alert(String(localized: "android.settings_clear_all_cache"), isPresented: $confirmClearAll) {
            Button(String(localized: "android.action_cancel"), role: .cancel) {}
            Button(String(localized: "android.settings_clear_cache_confirm_action"), role: .destructive) {
                cleanupFailed = !app.clearImportedSurveys()
            }
        } message: {
            Text(String(localized: "android.settings_clear_cache_confirm"))
        }
    }

    private func rows(_ key: KeyPath<AnpWeekManifest, Int>) -> String {
        survey.manifests.reduce(0) { $0 + $1[keyPath: key] }.formatted()
    }
}
