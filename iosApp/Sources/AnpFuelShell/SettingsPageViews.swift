import SwiftUI
import AnpFuelCore
#if canImport(UIKit)
import UIKit
#endif

public struct SettingsSheetView: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(\.colorScheme) private var scheme
    @Environment(\.openURL) private var openURL
    @Environment(\.scenePhase) private var phase
    @ObservedObject var viewModel: AppStateViewModel

    @State private var clearTemporaryFiles = false
    @State private var access = NotificationAccess.ready

    /// Reads the shipped version from Info.plist so the label never drifts from the build.
    private func bundleValue(_ key: String) -> String {
        Bundle.main.object(forInfoDictionaryKey: key) as? String ?? "—"
    }

    public var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 24) {
                    SurveySettingsSections(app: viewModel, survey: viewModel.anpSurvey) {
                        WeatherAlertCard(host: viewModel, title: String(localized: "android.settings_notifications_section"))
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
                    #if DEBUG
                    network
                    #endif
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
            .rootPageTitle(String(localized: "android.settings_title"))
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    PageBackButton { dismiss() }
                }
            }
        }
    }

    private var notifications: some View {
        SettingsGroup {
            if access == .settings {
                SettingsRow(
                    icon: "notifications_outlined", title: String(localized: "android.settings_open_notification_settings"),
                    subtitle: String(localized: "android.notification_permission_denied_hint")
                ) { openURL.notificationSettings() }
                SettingsDivider()
            }
            SettingsRow(icon: "notifications_active_outlined", title: String(localized: "alerts.title")) {
                viewModel.activeSheet = .advancedAlerts
            }
            SettingsDivider()
            AnpPriceAlertToggle(app: viewModel)
        }
        // The person may allow or block the notifications in the system settings and come back.
        .task(id: phase) {
            if phase == .active { access = await NotificationAccess.current() }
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

    #if DEBUG
    /// Developer controls. Android has none, and a driver must never leave the official server by mistake.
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
    #endif
}

/// Android's flag grid. iOS owns the app language, so a flag opens the app's page in Settings.
private struct LanguageFlagGrid: View {
    @Environment(\.colorScheme) private var scheme
    @Environment(\.openURL) private var openURL

    private struct Language: Identifiable {
        let id: String
        let artwork: String
        let name: String
    }

    private var languages: [Language] {
        [
            Language(id: "pt", artwork: "ic_flag_br", name: String(localized: "android.a11y_language_portuguese")),
            Language(id: "en", artwork: "ic_flag_us", name: String(localized: "android.a11y_language_english")),
            Language(id: "es", artwork: "ic_flag_es", name: String(localized: "android.a11y_language_spanish")),
            Language(id: "fr", artwork: "ic_flag_fr", name: String(localized: "android.a11y_language_french")),
            Language(id: "zh", artwork: "ic_flag_cn", name: String(localized: "android.a11y_language_chinese")),
            Language(id: "ru", artwork: "ic_flag_ru", name: String(localized: "android.a11y_language_russian")),
            Language(id: "de", artwork: "ic_flag_de", name: String(localized: "android.a11y_language_german")),
            Language(id: "ja", artwork: "ic_flag_jp", name: String(localized: "android.a11y_language_japanese")),
        ]
    }

    var body: some View {
        let current = Bundle.main.preferredLocalizations.first ?? "en"
        VStack(alignment: .leading, spacing: 8) {
            LazyVGrid(columns: Array(repeating: GridItem(.flexible(), spacing: 8, alignment: .top), count: 4), spacing: 8) {
                ForEach(languages) { cell($0, selected: current.hasPrefix($0.id)) }
            }
            Text(String(localized: "settings.language.system_hint"))
                .font(.bodySmall)
                .foregroundStyle(AbastevoTheme.muted(scheme))
        }
        .padding(12)
    }

    private func cell(_ language: Language, selected: Bool) -> some View {
        Button {
            #if os(iOS)
            if let url = URL(string: UIApplication.openSettingsURLString) { openURL(url) }
            #endif
        } label: {
            VStack(spacing: 4) {
                Image(decorative: language.artwork)
                    .resizable()
                    .scaledToFit()
                    .aspectRatio(4 / 3, contentMode: .fit)
                    .padding(.horizontal, 4)
                Text(language.name)
                    .font(.labelSmall)
                    .lineLimit(2)
                    .minimumScaleFactor(0.7)
                    .multilineTextAlignment(.center)
                    .foregroundStyle(AbastevoTheme.muted(scheme))
            }
            .padding(.horizontal, 4)
            .padding(.vertical, 6)
            .frame(maxWidth: .infinity)
            .overlay {
                RoundedRectangle(cornerRadius: 8, style: .continuous)
                    .strokeBorder(selected ? AbastevoTheme.primary(scheme) : AbastevoTheme.divider(scheme), lineWidth: selected ? 2 : 1)
            }
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(language.name)
        .accessibilityAddTraits(selected ? .isSelected : [])
        .accessibilityHint(String(localized: "settings.language.system_hint"))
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
                    IconLabel(
                        title: busy ? String(localized: "android.banner_syncing") : String(localized: "android.onboarding_action_sync_now"),
                        icon: "sync"
                    )
                }
                .buttonStyle(.abastevoWideFilled)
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
                let stations = app.snapshot.surveyPreferences.syncStations
                failed = !app.saveSelection(next)
                if app.snapshot.surveyPreferences.syncStations != stations { app.anpSurvey.reloadLocal() }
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
        .alert(String(localized: "android.settings_clear_cache"), isPresented: $confirmClearAll) {
            Button(String(localized: "android.action_back"), role: .cancel) {}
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
