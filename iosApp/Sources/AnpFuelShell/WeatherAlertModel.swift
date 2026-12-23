import AnpFuelCore
import SwiftUI
import UserNotifications
#if os(iOS)
import UIKit
#endif

/// Whether a notice may also ring on the phone.
enum NotificationAccess: Equatable {
    case ready, request, settings

    @MainActor
    static func current() async -> NotificationAccess {
        let status = await UNUserNotificationCenter.current().notificationSettings().authorizationStatus
        switch status {
        case .notDetermined: return .request
        case .denied: return .settings
        default: return .ready
        }
    }

    @MainActor
    static func ask() async -> NotificationAccess {
        _ = try? await UNUserNotificationCenter.current().requestAuthorization(options: [.alert, .sound])
        return await current()
    }
}

/// B-BR-NOTIF-10: the INMET alerts of the city the person chose. Off until a tap, free, without account or location.
@MainActor
final class WeatherAlertModel: ObservableObject {
    @Published private var choice: WeatherAlertChoice
    private let store = WeatherAlertChoiceStore()
    private var checking = false
    private var now: Int64 { Int64(Date().timeIntervalSince1970 * 1_000) }

    init() { choice = store.load() }

    var isOn: Bool { choice.isOn }

    private func update(_ edit: (inout WeatherAlertChoice) -> Void) {
        var next = choice
        edit(&next)
        guard next != choice else { return }
        choice = next
        store.save(next)
    }

    func set(_ on: Bool, on host: AppStateViewModel) {
        update { $0.set(on) }
        guard on else { return }
        Task { await check(on: host) }
    }

    func reserveRing(_ alert: WeatherAlert) -> Bool {
        var first = false
        update { first = $0.reserveRing(alert) }
        return first
    }

    /// Runs when the app opens and in its background refresh, at most once every three hours for a city.
    /// A failure keeps what the person has and waits for the next turn.
    func check(on host: AppStateViewModel) async {
        removeEnded()
        guard !checking, host.hasAcceptedTerms, !host.isOfflineSimulation, isStorageOpen,
              PersonalInboxModel.Context(host) != nil, let city = host.selectedMunicipality,
              choice.isDue(cityCode: city.ibgeCode, now: now), let client = try? host.socialReadClient() else { return }
        checking = true
        defer { checking = false }
        let alerts = try? await client.weatherAlerts(municipalityCode: city.ibgeCode)
        // The person may have turned the alerts off or changed the city during the read.
        guard !Task.isCancelled, isOn, host.selectedMunicipality == city else { return }
        update { $0.checked(cityCode: city.ibgeCode, now: now) }
        guard let alerts else { return }
        update { $0.follow(alerts) }
        let deliveries = host.personalInbox.record(on: host) { state, now in
            state.recordWeather(alerts, city: city, now: now)
        }
        for delivery in deliveries { await delivery.value }
    }

    private var isStorageOpen: Bool {
        #if os(iOS)
        return UIApplication.shared.isProtectedDataAvailable
        #else
        return true
        #endif
    }

    /// An alert that is over leaves the notification centre too.
    private func removeEnded() {
        var ended: [String] = []
        update { ended = $0.takeEnded(now: now) }
        guard !ended.isEmpty else { return }
        #if os(iOS)
        let ids = ended.map { PersonalInboxModel.deliveryIdentifier(PersonalInboxState.weatherNoticeId($0)) }
        UNUserNotificationCenter.current().removeDeliveredNotifications(withIdentifiers: ids)
        #endif
    }
}

/// The app's words around an INMET alert. The event, the risks and the instructions stay as INMET wrote them.
enum WeatherAlertText {
    static func severity(_ severity: WeatherSeverity) -> String {
        switch severity {
        case .potentialDanger: return String(localized: "android.weather_severity_potential")
        case .danger: return String(localized: "android.weather_severity_danger")
        case .greatDanger: return String(localized: "android.weather_severity_great")
        }
    }

    static func icon(_ severity: WeatherSeverity) -> String {
        switch severity {
        case .potentialDanger: return "warning_amber_outlined"
        case .danger: return "warning_outlined"
        case .greatDanger: return "report_outlined"
        }
    }

    static func title(_ alert: WeatherAlert) -> String {
        String(format: String(localized: "android.weather_notice_title"), severity(alert.severity), alert.event)
    }

    static func body(_ alert: WeatherAlert, city: Municipality) -> String {
        String(format: String(localized: "android.weather_notice_body"), city.name, city.state.rawValue, time(alert.endsAt))
    }

    static func period(_ alert: WeatherAlert) -> String {
        String(format: String(localized: "android.weather_period"), time(alert.startsAt), time(alert.endsAt))
    }

    private static func time(_ millis: Int64) -> String {
        Date(timeIntervalSince1970: Double(millis) / 1_000).formatted(date: .numeric, time: .shortened)
    }
}
