import SwiftUI
import Combine
import AnpFuelCore

/// Signed-out access: Sign in with Apple, the account key, verified sign-up and key recovery.
/// Passwordless e-mail login has retired; an e-mail code only proves the address in a journey.
/// It closes itself after a sign-in, so the page that asked for it is back on the screen.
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
                        AuthProgress(viewModel: viewModel, access: access)
                    }
                } else if access.asksName(on: viewModel) {
                    CardPage {
                        PublicNameForm(viewModel: viewModel, access: access, initialName: access.suggestedName, onSaved: { dismiss() })
                    }
                } else {
                    ScrollView {
                        FormCard {
                            AccountAccessHeading()
                            if GoogleSignInControl.isConfigured, case .loggedOut = viewModel.authFlowState {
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
                            if GoogleSignInControl.isConfigured {
                                Text(String(localized: "android.auth_google_existing_key_hint"))
                                    .font(.bodyMedium)
                                    .foregroundStyle(AbastevoTheme.muted(scheme))
                            }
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
                            AuthProgress(viewModel: viewModel, access: access)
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
        // A key shows once. Starting the pages again leaves none of them over it, such as the form for the lost key.
        .id(shownKey != nil)
        .onAppear { viewModel.beginSignIn() }
        .onDisappear { access.clearError() }
        .onChange(of: viewModel.signIns) { _, _ in
            if access.shownKey(host: viewModel) == nil, !access.asksName(on: viewModel) { dismiss() }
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
                AuthProgress(viewModel: viewModel, access: access)
                Button(String(localized: "android.auth_key_login"), action: signIn)
                    .buttonStyle(.abastevoWideFilled)
                    .disabled(key.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                NavigationLink {
                    AccountCodeJourneyView(viewModel: viewModel, access: access, journey: .recovery)
                } label: {
                    IconLabel(title: String(localized: "android.auth_lost_key"), icon: "lock_reset")
                }
                .buttonStyle(.abastevoWideOutlined)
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
        .onChange(of: key) { _, _ in access.clearError() }
        // A failed connection leaves the secure field untouched until this page closes.
        .onDisappear {
            key = ""
            access.clearError()
        }
    }

    private func signIn() {
        guard !key.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else { return }
        viewModel.loginWithAccountKey(key)
    }
}

private struct AuthProgress: View {
    @ObservedObject var viewModel: AppStateViewModel
    @ObservedObject var access: AccountAccessModel

    var body: some View {
        if viewModel.isAuthWorking {
            DownloadBar(fraction: nil)
            Text(String(localized: "android.auth_working")).font(.bodySmall)
        }
        AccountAccessErrorSection(error: access.error) { access.clearError() }
        if let message = viewModel.authStatusMessage {
            AccountAccessProblem(text: message) { viewModel.authStatusMessage = nil }
        }
    }
}

public struct AccountManagementSheetView: View {
    @Environment(\.dismiss) private var dismiss
    @ObservedObject var viewModel: AppStateViewModel
    @ObservedObject private var access: AccountAccessModel
    @State private var confirmDelete = false
    @State private var endsCoins = false
    @State private var asksSignOut = false
    @State private var keyBackup: AuthKeyBackup?

    init(viewModel: AppStateViewModel) {
        self.viewModel = viewModel
        _access = ObservedObject(wrappedValue: viewModel.accountAccess)
    }

    /// A Google account names itself before anything else of the account shows, also on a later opening.
    private var asksName: Bool { access.asksName(on: viewModel) }

    private var deletionNotes: [String] {
        var notes = [String(localized: "android.auth_delete_copy"), String(localized: "account.deletion_notice")]
        if endsCoins { notes.append(String(localized: "android.coins_delete_note")) }
        return notes + [String(localized: "premium.delete_warning")]
    }

    public var body: some View {
        NavigationStack {
            CardPage(spacing: 16) {
                if viewModel.currentAccountIdOrNil == nil {
                    AccountGuestCard { viewModel.activeSheet = .auth }
                } else if asksName {
                    PublicNameForm(viewModel: viewModel, access: access, initialName: access.suggestedName, onSaved: {})
                } else {
                    AccountEntries(viewModel: viewModel)
                    AccountProfileSection(viewModel: viewModel, access: viewModel.accountAccess)
                    if let keyBackup { AccountKeyCard(access: viewModel.accountAccess, backup: keyBackup) }
                }
                if let alias = viewModel.signedInAlias, !asksName {
                    AccountExportSection(viewModel: viewModel, alias: alias)
                }
                if let message = viewModel.authStatusMessage {
                    NoticeRow(text: message, actionLabel: String(localized: "android.action_dismiss")) {
                        viewModel.authStatusMessage = nil
                    }
                }
                if viewModel.currentAccountIdOrNil != nil, !asksName {
                    RowsCard {
                        ToolRow(icon: "logout", title: String(localized: "android.auth_logout")) { asksSignOut = true }
                        RowDivider()
                        ToolRow(
                            icon: "delete_outline", title: String(localized: "android.auth_delete_account"),
                            subtitle: String(localized: "android.auth_delete_copy"), isDestructive: true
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
                endsCoins = await viewModel.coins.hasWalletToErase()
            }
            .alert(String(localized: "android.auth_delete_title"), isPresented: $confirmDelete) {
                Button(String(localized: "android.auth_delete_confirm"), role: .destructive) {
                    viewModel.deleteAccountAndPurge()
                }
                Button(String(localized: "android.action_back"), role: .cancel) {}
            } message: {
                Text(deletionNotes.joined(separator: "\n\n"))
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
                    if let removed = removedShiftVehicle { pendingShift(removed) }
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
            .environment(\.groupTitleFont, .titleMedium)
            .rootPageTitle(String(localized: "android.driver_hub_title"))
            .lightsTab(.profile)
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

    /// The vehicle was removed while its shift was open. The shift must close before another starts.
    private var removedShiftVehicle: String? {
        guard let shift = viewModel.driverVisibleShifts.first(where: { $0.isActive }),
              !viewModel.snapshot.vehicles.contains(where: { $0.id == shift.vehicleId }) else { return nil }
        return shift.vehicleId
    }

    private func pendingShift(_ vehicleId: String) -> some View {
        SettingsGroup(title: String(localized: "android.driver_hub_pending_shift")) {
            row("schedule", String(localized: "android.driver_hub_review_shift"),
                String(localized: "android.driver_hub_review_shift_body")) {
                DriverWorkView(viewModel: viewModel, vehicleId: vehicleId)
            }
        }
    }

    private func vehiclePicker(_ vehicles: [VehicleRecord]) -> some View {
        SettingsGroup(title: chosenVehicleId == nil
            ? String(localized: "android.driver_hub_choose_vehicle") : String(localized: "android.driver_hub_current_vehicle")) {
            ForEach(Array(vehicles.enumerated()), id: \.element.id) { index, vehicle in
                if index > 0 { RowDivider().padding(.horizontal, 16) }
                DriverVehicleRow(
                    viewModel: viewModel, vehicle: vehicle, title: DriverVehicleRow.title(of: index, in: vehicles),
                    isSelected: vehicle.id == chosenVehicleId
                ) { chosenVehicleId = vehicle.id }
            }
        }
    }

    private func expenses(_ vehicle: VehicleRecord) -> some View {
        SettingsGroup(title: String(localized: "android.driver_hub_register_group")) {
            row("local_gas_station", String(localized: "android.driver_hub_quick_refuel"),
                String(localized: "android.driver_hub_quick_refuel_body"), tint: AbastevoTheme.primary(scheme)) {
                LedgerEntryEditorView(viewModel: viewModel, ledger: viewModel.ledger, existing: nil, vehicleId: vehicle.id)
            }
            RowDivider().padding(.horizontal, 16)
            row("ev_station", String(localized: "android.driver_hub_quick_charge"),
                String(localized: "android.driver_hub_quick_charge_body"), tint: AbastevoTheme.primary(scheme)) {
                LedgerEntryEditorView(
                    viewModel: viewModel, ledger: viewModel.ledger, existing: nil, vehicleId: vehicle.id, kind: .charge
                )
            }
        }
    }

    /// Reports and finished shifts stay reachable after the last vehicle is removed.
    private func work(_ vehicle: VehicleRecord?) -> some View {
        SettingsGroup(title: String(localized: "android.driver_hub_work_group")) {
            if let vehicle {
                vehicleWork(vehicle)
            } else if !viewModel.driverVisibleShifts.allSatisfy(\.isActive) {
                row("schedule", String(localized: "driver.finished_shifts"), nil) {
                    CardPage { FinishedShifts(shifts: viewModel.driverVisibleShifts.filter { !$0.isActive }) }
                        .pageTitle(String(localized: "driver.finished_shifts"))
                }
                RowDivider().padding(.horizontal, 16)
            }
            row("bar_chart", String(localized: "driver.server.title"), nil) { DriverServerReportsView(viewModel: viewModel) }
            RowDivider().padding(.horizontal, 16)
            row("sync", String(localized: "driver.sync.title"), nil) { DriverAccountingView(viewModel: viewModel) }
        }
    }

    @ViewBuilder
    private func vehicleWork(_ vehicle: VehicleRecord) -> some View {
        row("schedule", String(localized: "android.driver_hub_open_work"),
            String(localized: "android.driver_hub_open_work_body")) {
            DriverWorkView(viewModel: viewModel, vehicleId: vehicle.id)
        }
        RowDivider().padding(.horizontal, 16)
        row("receipt_long", String(localized: "android.driver_hub_open_entries"),
            String(localized: "android.driver_hub_open_entries_body")) {
            VehicleEntriesPage(viewModel: viewModel, vehicle: vehicle)
        }
        RowDivider().padding(.horizontal, 16)
        row("bar_chart", String(localized: "android.driver_hub_open_export"),
            String(localized: "android.driver_hub_open_export_body")) {
            LedgerMonthView(viewModel: viewModel, ledger: viewModel.ledger, vehicleId: vehicle.id)
        }
        RowDivider().padding(.horizontal, 16)
    }

    private func row<Destination: View>(
        _ icon: String, _ title: String, _ subtitle: String?, tint: Color? = nil,
        @ViewBuilder destination: @escaping () -> Destination
    ) -> some View {
        NavigationLink(destination: destination) { ToolRowLabel(icon: icon, title: title, subtitle: subtitle, iconTint: tint) }
            .buttonStyle(.plain)
    }
}

/// What the account can use now, with the way out when something is missing.
private struct DriverAccessCard: View {
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var viewModel: AppStateViewModel
    @ObservedObject var store: PremiumStoreModel

    var body: some View {
        let verified = access == .verified
        VStack(alignment: .leading, spacing: 10) {
            switch access {
            case .signedOut:
                content("person", String(localized: "android.driver_hub_status_signed_out_title"),
                        String(localized: "android.driver_hub_status_signed_out_body"))
                action(String(localized: "android.driver_hub_sign_in")) { viewModel.activeSheet = .auth }
            case .verified:
                content("check_circle", String(localized: "android.driver_hub_status_verified_title"),
                        String(localized: "android.driver_hub_status_verified_body"))
            case .lapsed:
                content("lock", String(localized: "android.driver_hub_status_lapsed_title"),
                        String(localized: "android.driver_hub_status_lapsed_body"))
                action(String(localized: "android.driver_hub_open_premium")) { viewModel.activeSheet = .premium }
            case .checking:
                ProgressView().frame(maxWidth: .infinity)
            case .offline:
                content("cloud_off", String(localized: "android.driver_hub_status_offline_title"),
                        String(localized: "android.driver_hub_status_offline_body"))
                retry
            case .unavailable:
                content("error_outline", String(localized: "android.driver_hub_status_unavailable_title"),
                        String(localized: "android.driver_hub_status_unavailable_body"))
                retry
            }
        }
        .foregroundStyle(verified ? AbastevoTheme.primary(scheme) : AbastevoTheme.onAccentContainer(scheme))
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(16)
        .background(verified ? AbastevoTheme.cardBackground(scheme) : AbastevoTheme.accentContainer(scheme))
        .abastevoCardOutline(AbastevoTheme.cardBorder(scheme))
    }

    private var access: DriverHubAccess {
        .resolve(signedIn: viewModel.currentAccountIdOrNil != nil, isActive: store.status?.isPremiumActive, check: check)
    }

    /// How the last check of the Premium store ended.
    private var check: DriverHubAccess.Check {
        switch store.phase {
        case .loading: return .running
        case .message(_, next: .signIn): return .refused
        case .message(_, next: .reload): return .unanswered
        default: return viewModel.isOfflineSimulation ? .unanswered : .idle
        }
    }

    private var retry: some View {
        action(String(localized: "android.driver_hub_retry")) { Task { await store.refresh() } }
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

/// One vehicle of the hub's picker: photo, name, capacity and the radio button at the end.
private struct DriverVehicleRow: View {
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var viewModel: AppStateViewModel
    let vehicle: VehicleRecord
    let title: String
    let isSelected: Bool
    let select: () -> Void

    var body: some View {
        Button(action: select) {
            HStack(spacing: 12) {
                VehicleThumbnail(viewModel: viewModel, vehicleId: vehicle.id, size: 40).accessibilityHidden(true)
                VStack(alignment: .leading, spacing: 0) {
                    Text(title).font(.titleMedium).foregroundStyle(AbastevoTheme.primary(scheme))
                    Text(VehicleCapacityText.line(vehicle)).font(.bodySmall).foregroundStyle(AbastevoTheme.muted(scheme))
                }
                .multilineTextAlignment(.leading)
                .frame(maxWidth: .infinity, alignment: .leading)
                AbIcon(isSelected ? "radio_button_checked" : "radio_button_unchecked")
                    .foregroundStyle(isSelected ? AbastevoTheme.primary(scheme) : AbastevoTheme.muted(scheme))
            }
            .padding(.horizontal, 16)
            .padding(.vertical, 12)
            .frame(minHeight: 64)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(isSelected ? .isSelected : [])
    }

    /// Vehicles with the same name show their position.
    static func title(of index: Int, in vehicles: [VehicleRecord]) -> String {
        let vehicle = vehicles[index]
        let isRepeated = vehicles.contains {
            $0.id != vehicle.id && $0.name.compare(vehicle.name, options: .caseInsensitive) == .orderedSame
        }
        guard isRepeated else { return vehicle.name }
        return "\(vehicle.name) · \(index + 1)/\(vehicles.count)"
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
