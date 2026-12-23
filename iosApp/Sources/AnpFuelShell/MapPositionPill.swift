import AnpFuelCore
import SwiftUI

/// Why the map does not show the person's position yet (Android `MapHost.kt`). It never blocks the map.
struct MapPositionPill: View {
    @Environment(\.colorScheme) private var scheme
    let notice: MapPositionNotice

    var body: some View {
        HStack(spacing: 10) {
            if notice == .waiting {
                ProgressView().controlSize(.small).tint(accent)
            } else {
                Text(verbatim: "!").foregroundStyle(accent).accessibilityHidden(true)
            }
            Text(message).lineLimit(2)
        }
        .font(.labelLarge)
        .foregroundStyle(AbastevoTheme.onPrimary(scheme))
        .padding(.horizontal, 14)
        .padding(.vertical, 10)
        .background(AbastevoTheme.primary(scheme), in: RoundedRectangle(cornerRadius: 20, style: .continuous))
        .shadow(color: .black.opacity(0.2), radius: 4, y: 2)
        .frame(maxWidth: 300, alignment: .trailing)
        .accessibilityElement(children: .combine)
        .accessibilityIdentifier("map.position")
        .onChange(of: notice, initial: true) { _, _ in
            UIAccessibility.post(notification: .announcement, argument: message)
        }
    }

    /// The pill is dark on a light page and light on a dark one, so its accent is the one of the other theme.
    private var accent: Color { AbastevoTheme.accent(scheme == .dark ? .light : .dark) }

    private var message: String {
        switch notice {
        case .denied: return String(localized: "android.map_host_location_denied")
        case .servicesOff: return String(localized: "android.map_host_gps_off")
        case .waiting: return String(localized: "android.map_host_waiting_fix")
        case .unavailable: return String(localized: "map.station.location_missing")
        }
    }
}
