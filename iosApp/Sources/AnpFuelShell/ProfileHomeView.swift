import SwiftUI
import AnpFuelCore

/// Profile tab, block by block as Android's `ProfileScreen`: person, Premium, activity, preferences, expert tools and
/// the people behind the project.
public struct ProfileRootView: View {
    @Environment(\.scenePhase) private var phase
    @ObservedObject var viewModel: AppStateViewModel
    private static let end = "profile.end"

    private var signedIn: Bool { viewModel.currentAccountIdOrNil != nil }

    public var body: some View {
        NavigationStack(path: $viewModel.profilePath) {
            ScrollViewReader { page in
                ScrollView {
                    VStack(alignment: .leading, spacing: 16) {
                        if signedIn {
                            ProfilePersonCard(
                                host: viewModel, header: viewModel.profileHeader, premium: viewModel.premiumStore,
                                access: viewModel.accountAccess
                            )
                        } else {
                            ProfileGuestCard { viewModel.activeSheet = .auth }
                        }
                        ProfilePremiumEntry(premium: viewModel.premiumStore, signedIn: signedIn) { viewModel.activeSheet = .premium }
                        ProfileActivity(host: viewModel)
                        ProfilePreferences(host: viewModel) {
                            withAnimation { page.scrollTo(Self.end, anchor: .bottom) }
                        }
                        ProfileExpertTools(host: viewModel, signedIn: signedIn)
                        ContributorsBanner { viewModel.activeSheet = .contributors }.id(Self.end)
                    }
                    .padding(.horizontal, 16)
                    .padding(.vertical, 14)
                }
            }
            .abastevoScreen()
        }
        .task(id: viewModel.currentAccountIdOrNil) { await refresh() }
        .onChange(of: phase) { _, value in
            if value == .active { Task { await refresh() } }
        }
        .onChange(of: viewModel.activeSheet == nil) { _, closed in
            if closed { Task { await refresh() } }
        }
    }

    private func refresh() async {
        await viewModel.profileHeader.open(on: viewModel)
        await viewModel.premiumStore.refreshIfStale()
        // Somebody without a public name still has the name of the account, which only the account profile tells.
        let access = viewModel.accountAccess
        if access.profile == nil, (viewModel.profileHeader.publicName ?? "").isEmpty { access.loadProfile() }
    }
}

// MARK: - Person

private struct ProfileGuestCard: View {
    @Environment(\.colorScheme) private var scheme
    let signIn: () -> Void

    var body: some View {
        MenuCard {
            VStack(alignment: .leading, spacing: 8) {
                Text(String(localized: "android.profile_guest_title"))
                    .font(.titleMedium)
                    .accessibilityAddTraits(.isHeader)
                Text(String(localized: "android.profile_guest_subtitle"))
                    .font(.bodyMedium)
                    .foregroundStyle(AbastevoTheme.muted(scheme))
                Button(String(localized: "android.profile_action_sign_in"), action: signIn)
                    .buttonStyle(.abastevoWideFilled)
                    .padding(.top, 4)
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(16)
        }
    }
}

/// Photo, name, status and the way to the account.
private struct ProfilePersonCard: View {
    @Environment(\.dynamicTypeSize) private var typeSize
    @ObservedObject var host: AppStateViewModel
    @ObservedObject var header: ProfileHeaderModel
    @ObservedObject var premium: PremiumStoreModel
    @ObservedObject var access: AccountAccessModel

    private var name: String {
        for candidate in [access.profile?.publicName, header.publicName, host.signedInAlias, access.profile?.name] {
            if let candidate, !candidate.isEmpty { return candidate }
        }
        return String(localized: "android.profile_default_driver_name")
    }

    private var isPremium: Bool { premium.status?.isPremiumActive == true }

    var body: some View {
        MenuCard {
            // Very large text needs the whole width for the name.
            let layout = typeSize.isAccessibilitySize
                ? AnyLayout(VStackLayout(alignment: .leading, spacing: 16)) : AnyLayout(HStackLayout(spacing: 16))
            layout {
                NavigationLink {
                    CommunityDriverProfileView(host: host, selected: nil)
                } label: {
                    ProfilePhoto(photo: header.photo)
                }
                .buttonStyle(.plain)
                .accessibilityLabel(String(localized: "android.drivers_photo_entry"))
                .accessibilityIdentifier("profile.driver-photo")
                VStack(alignment: .leading, spacing: 4) {
                    ProfileNameLine(name: name, isPremium: isPremium)
                    ProfileStatusLine(isPremium: isPremium)
                    ProfileAccountLink { host.activeSheet = .accountManagement }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            .padding(16)
        }
    }
}

private struct ProfilePhoto: View {
    @Environment(\.colorScheme) private var scheme
    let photo: CGImage?

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: 16, style: .continuous)
        Group {
            if let photo {
                Image(decorative: photo, scale: 1).resizable().scaledToFill()
            } else {
                AbIcon("add_a_photo_outlined", size: 32)
                    .foregroundStyle(scheme == .dark ? Color(hex: 0xB8BCBA) : Color(hex: 0x6E7270))
            }
        }
        .frame(width: 84, height: 84)
        .background(scheme == .dark ? Color(hex: 0x2B2E30) : Color(hex: 0xEDEDEB))
        .clipShape(shape)
        .overlay(alignment: .bottomTrailing) {
            if photo != nil { camera.offset(x: 2, y: 2) }
        }
        .contentShape(shape)
    }

    private var camera: some View {
        AbIcon("photo_camera_outlined", size: 15)
            .foregroundStyle(.white)
            .frame(width: 28, height: 28)
            .background(Color(hex: 0x0C0F0E), in: Circle())
            .overlay { Circle().strokeBorder(AbastevoTheme.cardBackground(scheme), lineWidth: 2) }
    }
}

private struct ProfileNameLine: View {
    @Environment(\.colorScheme) private var scheme
    let name: String
    let isPremium: Bool

    var body: some View {
        HStack(spacing: 6) {
            Text(name)
                .font(.brandTitle)
                .foregroundStyle(AbastevoTheme.primary(scheme))
                .lineLimit(1)
                .truncationMode(.tail)
                .privacySensitive()
                .accessibilityAddTraits(.isHeader)
            if isPremium {
                Image(decorative: "ic_premium_crown_3d").resizable().scaledToFit().frame(width: 26, height: 26)
            }
        }
    }
}

private struct ProfileStatusLine: View {
    @Environment(\.colorScheme) private var scheme
    @Environment(\.dynamicTypeSize) private var typeSize
    let isPremium: Bool

    var body: some View {
        HStack(spacing: 6) {
            Circle().fill(Color(hex: 0x22C55E)).frame(width: 8, height: 8).accessibilityHidden(true)
            line.font(.bodySmall).lineLimit(typeSize.isAccessibilitySize ? nil : 1)
        }
        .accessibilityElement(children: .combine)
    }

    private var line: Text {
        let connected = Text(String(localized: "android.profile_status_connected"))
            .foregroundStyle(scheme == .dark ? Color(hex: 0x4ADE80) : Color(hex: 0x15803D))
        let dot = Text(verbatim: " · ").foregroundStyle(AbastevoTheme.muted(scheme))
        return connected + dot + plan
    }

    private var plan: Text {
        guard isPremium else {
            return Text(String(localized: "android.profile_plan_free")).foregroundStyle(AbastevoTheme.muted(scheme))
        }
        return Text(String(localized: "android.premium_section_title"))
            .bold()
            .foregroundStyle(scheme == .dark ? Color(hex: 0xFACC15) : Color(hex: 0x9A6B00))
    }
}

private struct ProfileAccountLink: View {
    @Environment(\.colorScheme) private var scheme
    let open: () -> Void

    var body: some View {
        Button(action: open) {
            HStack(spacing: 2) {
                Text(String(localized: "android.profile_action_manage_account")).font(.text(15, bold: true))
                AbIcon("chevron_right", size: 18)
            }
            .foregroundStyle(AbastevoTheme.primary(scheme))
            .padding(.top, 2)
            .frame(minHeight: 44)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        // The line takes Android's 32 points and its touch area keeps 44.
        .padding(.vertical, -6)
    }
}

// MARK: - Premium, activity and preferences

private struct ProfilePremiumEntry: View {
    @ObservedObject var premium: PremiumStoreModel
    let signedIn: Bool
    let open: () -> Void

    private var isPremium: Bool { signedIn && premium.status?.isPremiumActive == true }

    private var subtitle: String {
        if isPremium { return String(localized: "android.profile_premium_manage") }
        return signedIn ? String(localized: "android.profile_premium_explore") : String(localized: "android.premium_vehicle_benefit")
    }

    var body: some View {
        PremiumBanner(subtitle: subtitle, isPremium: isPremium, action: open)
            .accessibilityIdentifier("profile.premium")
    }
}

private struct ProfileActivity: View {
    let host: AppStateViewModel

    var body: some View {
        MenuGroup(title: String(localized: "android.profile_activity_section")) {
            MenuRow(icon: "directions_car_outlined", title: String(localized: "android.driver_hub_title")) {
                host.activeSheet = .driverHub
            }
            RowDivider()
            MenuRow(icon: "lock_outlined", title: String(localized: "android.quality_reports_own")) {
                host.activeSheet = .qualityReportHistory
            }
        }
    }
}

private struct ProfilePreferences: View {
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var host: AppStateViewModel
    let showTools: () -> Void

    private var dark: Bool { host.snapshot.darkThemeEnabled ?? (scheme == .dark) }

    var body: some View {
        MenuGroup(title: String(localized: "android.profile_preferences_section")) {
            MenuSwitchRow(
                icon: dark ? "dark_mode_outlined" : "light_mode_outlined",
                title: String(localized: "android.profile_dark_theme_title"),
                isOn: Binding(get: { dark }, set: { host.setTheme(dark: $0) })
            )
            .accessibilityLabel(String(localized: "android.profile_dark_theme_title"))
            RowDivider()
            MenuRow(icon: "settings_outlined", title: String(localized: "android.profile_tool_settings_title")) {
                host.activeSheet = .settings
            }
            RowDivider()
            MenuRow(icon: "build_outlined", title: String(localized: "android.profile_expert_tools_section"), action: showTools)
        }
    }
}

// MARK: - Expert tools

private struct ProfileExpertTools: View {
    @Environment(\.colorScheme) private var scheme
    let host: AppStateViewModel
    let signedIn: Bool

    var body: some View {
        Text(String(localized: "android.profile_expert_tools_section"))
            .font(.titleSmall)
            .foregroundStyle(AbastevoTheme.muted(scheme))
            .padding(.top, 4)
            .accessibilityAddTraits(.isHeader)
        MenuCard {
            records
            data
            CompanyModeRow(enterprise: host.enterprise, signedIn: signedIn) { host.activeSheet = .enterpriseHub }
            RowDivider()
            support
        }
    }

    @ViewBuilder
    private var records: some View {
        tool("directions_car", String(localized: "android.profile_tool_vehicles_title"),
             String(localized: "android.profile_tool_vehicles_subtitle"), .vehiclesLedger)
        tool("assignment_turned_in", String(localized: "android.profile_tool_contributions_title"),
             String(localized: "android.profile_tool_contributions_subtitle"), .myContributions)
        tool("history", String(localized: "android.profile_tool_history_title"),
             String(localized: "android.profile_tool_history_subtitle"), .priceHistory)
    }

    @ViewBuilder
    private var data: some View {
        tool("local_gas_station", String(localized: "android.profile_tool_stations_title"),
             String(localized: "android.profile_tool_stations_subtitle"), .stations)
        tool("calendar_month", String(localized: "android.profile_tool_week_picker_title"),
             String(localized: "android.profile_tool_week_picker_subtitle"), .weekPicker)
        tool("sports_esports", String(localized: "android.games_title"),
             String(localized: "android.games_profile_subtitle"), .arcadeGames)
    }

    @ViewBuilder
    private var support: some View {
        tool("business", String(localized: "android.enterprise_invitation_entry"), String(localized: "android.enterprise_invitation_entry_hint"), .enterpriseHub)
        tool("help_outline", String(localized: "android.profile_tool_help_title"),
             String(localized: "android.profile_tool_help_subtitle"), .help)
        ToolRow(
            icon: "lock", title: String(localized: "android.profile_tool_privacy_title"),
            subtitle: String(localized: "android.profile_tool_privacy_subtitle")
        ) { host.activeSheet = .privacy }
    }

    @ViewBuilder
    private func tool(_ icon: String, _ title: String, _ subtitle: String, _ destination: AppModalSheet) -> some View {
        ToolRow(icon: icon, title: title, subtitle: subtitle) { host.activeSheet = destination }
        RowDivider()
    }
}

/// Company mode opens only for an account that already belongs to a company.
private struct CompanyModeRow: View {
    @ObservedObject var enterprise: EnterpriseCoordinator
    let signedIn: Bool
    let open: () -> Void

    var body: some View {
        let linked = signedIn && enterprise.entry.isOpen
        ToolRow(
            icon: "business", title: String(localized: "android.enterprise_context_entry"),
            subtitle: linked ? String(localized: "android.enterprise_context_intro") : String(localized: "android.enterprise_context_entry_locked"),
            locked: !linked, action: open
        )
        .onAppear { if signedIn { enterprise.checkEntry() } }
        .onChange(of: signedIn) { _, value in if value { enterprise.checkEntry() } }
    }
}
