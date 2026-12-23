import AnpFuelCore
import SwiftUI
#if os(iOS)
import UIKit
#endif

/// The switch of the INMET alerts, shown in the notifications and in the settings (Android `WeatherAlertCard`).
@MainActor
struct WeatherAlertCard: View {
    @Environment(\.scenePhase) private var phase
    @ObservedObject var host: AppStateViewModel
    @ObservedObject var model: WeatherAlertModel
    var title: String?
    @State private var access = NotificationAccess.ready

    init(host: AppStateViewModel, title: String? = nil) {
        self.host = host
        self.model = host.weatherAlerts
        self.title = title
    }

    var body: some View {
        SettingsGroup(title: title) {
            SettingsSwitchRow(
                icon: "thunderstorm_outlined", title: String(localized: "android.weather_switch_title"),
                subtitle: String(localized: "weather.switch_subtitle"),
                isOn: Binding(get: { model.isOn }, set: turn)
            )
            .accessibilityIdentifier("weather.alerts")
            if model.isOn { hint }
        }
        .task(id: phase) {
            if phase == .active { access = await NotificationAccess.current() }
        }
    }

    /// The tap that turns the alerts on is also the moment to ask for the permission.
    private func turn(_ on: Bool) {
        IosHaptics.lightTap()
        model.set(on, on: host)
        guard on else { return }
        Task {
            access = await NotificationAccess.current()
            if access == .request { access = await NotificationAccess.ask() }
        }
    }

    @ViewBuilder
    private var hint: some View {
        if host.selectedMunicipality == nil {
            hintText(String(localized: "android.weather_needs_city")).padding(.bottom, 16)
        } else if access != .ready {
            VStack(alignment: .leading, spacing: 12) {
                hintText(String(localized: "android.weather_needs_permission"))
                NotificationAccessButton(access: $access).padding(.horizontal, 16)
            }
            .padding(.bottom, 16)
        }
    }

    private func hintText(_ text: String) -> some View {
        Text(text).font(.bodyMedium).frame(maxWidth: .infinity, alignment: .leading).padding(.horizontal, 16)
    }
}

/// Asks for the permission, or opens the system settings after a refusal.
struct NotificationAccessButton: View {
    @Environment(\.openURL) private var openURL
    @Binding var access: NotificationAccess

    var body: some View {
        if access == .request {
            Button {
                Task { access = await NotificationAccess.ask() }
            } label: {
                Text(String(localized: "android.weekly_alert_allow")).multilineTextAlignment(.center)
            }
            .buttonStyle(.abastevoWideFilled)
        } else {
            Button { openURL.notificationSettings() } label: {
                Text(String(localized: "notifications.open_settings")).multilineTextAlignment(.center)
            }
                .buttonStyle(.abastevoWideOutlined)
        }
    }
}

extension OpenURLAction {
    @MainActor
    func notificationSettings() {
        #if os(iOS)
        if let url = URL(string: UIApplication.openNotificationSettingsURLString) { callAsFunction(url) }
        #endif
    }
}

/// INMET's own risks and instructions, never rewritten.
struct WeatherAlertDetail: View {
    @Environment(\.colorScheme) private var scheme
    @Environment(\.openURL) private var openURL
    let alert: WeatherAlert
    let city: Municipality

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(WeatherAlertText.title(alert)).font(.headlineSmall).accessibilityAddTraits(.isHeader)
            Text(verbatim: "\(city.name), \(city.state.rawValue)").font(.bodyLarge)
            Text(WeatherAlertText.period(alert)).font(.bodyMedium)
            if alert.isOver(now: Int64(Date().timeIntervalSince1970 * 1_000)) {
                Text(String(localized: "android.weather_ended")).font(.bodyMedium).bold()
            }
        }
        lines(String(localized: "android.weather_risks"), alert.risks)
        lines(String(localized: "android.weather_instructions"), alert.instructions)
        Text(String(localized: "android.weather_source"))
            .font(.bodySmall)
            .foregroundStyle(AbastevoTheme.muted(scheme))
        if let link = alert.sourceUrl {
            Button(String(localized: "android.weather_open")) { openURL(link) }
                .buttonStyle(.abastevoWideFilled)
        }
    }

    @ViewBuilder
    private func lines(_ title: String, _ texts: [String]) -> some View {
        if !texts.isEmpty {
            VStack(alignment: .leading, spacing: 4) {
                Text(title).font(.titleMedium).accessibilityAddTraits(.isHeader)
                ForEach(texts.indices, id: \.self) { index in
                    Text(texts[index]).font(.bodyMedium)
                }
            }
        }
    }
}
