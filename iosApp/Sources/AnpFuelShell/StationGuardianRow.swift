import AnpFuelCore
import SwiftUI

/// B-BR-COIN-24: the public guardian on the page of the station (Android `StationGuardianRow.kt`). Read once for each
/// page and only while the program is on; without a guardian the page keeps its look.
@MainActor
struct StationGuardianRow: View {
    private struct Scope: Equatable {
        let stationId: String
        let environment: ApiEnvironment
        let isOn: Bool
        let attempt: Int
    }

    @Environment(\.colorScheme) private var scheme
    @ObservedObject var host: AppStateViewModel
    let stationId: String
    let attempt: Int
    @State private var guardian: StationGuardian?

    private var scope: Scope {
        Scope(
            stationId: stationId, environment: host.snapshot.apiEnvironment, isOn: host.coins.community.tab != nil, attempt: attempt
        )
    }

    var body: some View {
        // A view of no size still runs the read.
        VStack(spacing: 0) {
            if let guardian { row(guardian) }
        }
        .task(id: scope) {
            guard scope.isOn else {
                guardian = nil
                return
            }
            let answer = await host.coins.services.missions.guardian(stationId: stationId)
            if !Task.isCancelled { guardian = answer }
        }
    }

    private func row(_ guardian: StationGuardian) -> some View {
        NavigationLink {
            CommunityDriverProfileView(host: host, selected: guardian.driver)
        } label: {
            CoinsCard {
                HStack(spacing: 12) {
                    DriverPortrait(driver: guardian.driver, environment: host.snapshot.apiEnvironment, side: 44)
                        .padding(.trailing, 8)
                        .padding(.bottom, 6)
                        .overlay(alignment: .bottomTrailing) { CoinsBadge(icon: "shield", size: 20) }
                    VStack(alignment: .leading, spacing: 0) {
                        Text(String(localized: "android.coins_station_guardian")).font(.coinsSupport).foregroundStyle(AbastevoTheme.muted(scheme))
                        DriverRowName(name: guardian.driver.shownName)
                        Text(CoinsText.guardianDays(guardian.days)).font(.coinsSupport).foregroundStyle(AbastevoTheme.muted(scheme))
                    }
                    .multilineTextAlignment(.leading)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    CoinsChevron()
                }
                .padding(14)
            }
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityElement(children: .combine)
        .accessibilityHint(String(localized: "android.drivers_public"))
        .accessibilityIdentifier("station.guardian")
    }
}
