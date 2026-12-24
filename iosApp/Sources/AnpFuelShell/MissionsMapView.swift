import AnpFuelCore
import MapKit
import SwiftUI

/// The stations that pay, over the map and in the sheet under it (Android `MissionsMapScreen.kt`). The list is the way
/// without the markers. After a price, the sheet tells what happens to its coins and leads to the next station.
@MainActor
struct MissionsMapView: View {
    /// The most of the screen that the sheet takes: enough map stays to see where the station is.
    private static let sheetShare = 0.52
    private static let sentSheetShare = 0.62
    private static let streets: CLLocationDistance = 1_600

    @Environment(\.dismiss) private var dismiss
    @Environment(\.dynamicTypeSize) private var typeSize
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var host: AppStateViewModel
    @ObservedObject private var tolls: MapTollsModel
    @State private var model: MissionsMapModel
    @State private var camera: MapCameraPosition
    @State private var layers: MapServiceChoice
    @State private var route: NavigationDestination?

    init(host: AppStateViewModel) {
        self.host = host
        let tolls = host.roadCosts.mapTolls
        _tolls = ObservedObject(wrappedValue: tolls)
        let model = MissionsMapModel(host.coins.services, stationId: host.coins.missionId)
        _model = State(initialValue: model)
        _camera = State(initialValue: Self.camera(on: model.focus) ?? .automatic)
        _layers = State(initialValue: host.mapSession.filters?.services ?? MapServiceChoice())
    }

    var body: some View {
        NavigationStack {
            GeometryReader { proxy in
                map
                    .overlay(alignment: .bottomTrailing) { buttons }
                    .safeAreaInset(edge: .bottom, spacing: 0) {
                        sheet(limit: proxy.size.height * (model.sent == nil ? Self.sheetShare : Self.sentSheetShare))
                    }
            }
            .rootPageTitle(isNear ? String(localized: "android.coins_map_title") : String(localized: "android.coins_missions_title"))
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { PageBackButton { dismiss() } }
                // With a large text the invitation would cut the title; it stays in Comunidade.
                if model.program.isOn, model.program.hasWallet || !typeSize.stacksCoins {
                    ToolbarItem(placement: .primaryAction) {
                        CoinsPill(balance: model.program.shownBalance) { host.coins.openCoins(model.program) }
                    }
                }
            }
        }
        .lightsTab(.community)
        // The sent price has the whole screen.
        .preference(key: HidesTabBar.self, value: model.sent != nil)
        .inFront(host) { await model.load() }
        .onChange(of: host.coins.missionId) { _, id in model.open(id) }
        .onChange(of: model.focus?.stationId) { _, _ in show(model.focus) }
        .onChange(of: model.isClosed) { _, isClosed in if isClosed { dismiss() } }
        .fullScreenCover(item: $route) { destination in
            ActiveNavigationSheetView(viewModel: host, destination: destination).abastevoDefaults()
        }
    }

    private var isNear: Bool { model.board.heroIsNearest }

    // MARK: Map

    private static func camera(on mission: CommunityMission?) -> MapCameraPosition? {
        guard let mission, let latitude = mission.latitude, let longitude = mission.longitude else { return nil }
        return .region(MKCoordinateRegion(
            center: CLLocationCoordinate2D(latitude: latitude, longitude: longitude), latitudinalMeters: streets, longitudinalMeters: streets
        ))
    }

    /// Selecting a mission centres it once; a drag then leaves the camera to the person.
    private func show(_ mission: CommunityMission?) {
        guard let position = Self.camera(on: mission) else { return }
        withAnimation { camera = position }
    }

    /// The selected one last, so that it stays on top.
    private var marked: [CommunityMission] {
        let focus = model.focus
        return model.board.all.filter { $0.hasPin && $0.stationId != focus?.stationId } + [focus].compactMap { $0 }.filter(\.hasPin)
    }

    private var map: some View {
        Map(position: $camera) {
            if host.coins.location.canRead { UserAnnotation() }
            MapTollMarkers(tolls: tolls.state.pins, selected: tolls.state.selection?.id) {
                tolls.select($0)
            }
            ForEach(otherPlaces) { place in
                Annotation(place.title, coordinate: place.coordinate, anchor: .bottom) {
                    MapPin(kind: place.kind, isSelected: false).allowsHitTesting(false).accessibilityHidden(true)
                }
            }
            .annotationTitles(.hidden)
            ForEach(marked) { mission in
                if let latitude = mission.latitude, let longitude = mission.longitude {
                    Annotation(
                        CoinsText.station(mission), coordinate: CLLocationCoordinate2D(latitude: latitude, longitude: longitude), anchor: .bottom
                    ) { marker(mission) }
                }
            }
            .annotationTitles(.hidden)
        }
        .tollLayer(tolls, isActive: route == nil && host.activeSheet == .missionsMap)
        .onMapCameraChange(frequency: .onEnd) { context in tolls.show(context.region) }
    }

    private func marker(_ mission: CommunityMission) -> some View {
        let isSent = mission.stationId == model.sent?.stationId
        let isSelected = mission.stationId == model.focus?.stationId
        let news = isSent ? String(localized: "android.coins_sent_marker") : model.board.coins.map(CoinsText.worth)
        return Button { if !isSent { model.select(mission.stationId) } } label: {
            MissionMarker(coins: model.board.coins, isSent: isSent, isSelected: isSelected)
        }
        .buttonStyle(.plain)
        .accessibilityLabel([CoinsText.station(mission), news].compactMap { $0 }.joined(separator: ", "))
        .accessibilityAddTraits(isSelected ? .isSelected : [])
    }

    private struct Place: Identifiable {
        let id: String
        let title: String
        let kind: MapPinImage.Kind
        let coordinate: CLLocationCoordinate2D
    }

    /// The other places of the city, as on the Mapa tab. Here they only show where the missions are.
    private var otherPlaces: [Place] {
        let missions = Set(marked.map(\.stationId))
        var places: [Place] = []
        if layers.fuel {
            places += host.stations.prefix(200).compactMap { station in
                guard !missions.contains(station.id), let pin = MapStationRoute.pin(for: station) else { return nil }
                return Place(id: station.id, title: StationText.display(station.name), kind: .fuel,
                             coordinate: CLLocationCoordinate2D(latitude: pin.latitude, longitude: pin.longitude))
            }
        }
        if layers.charging, let focus = model.focus, let latitude = focus.latitude, let longitude = focus.longitude {
            places += ChargingRules.pins(
                host.evMapPoints, center: EvCoordinate(latitude: latitude, longitude: longitude), latitudeDelta: 0.3, longitudeDelta: 0.3, limit: 60
            ).map { point in
                Place(id: "ev:" + point.id, title: "", kind: .charging,
                      coordinate: CLLocationCoordinate2D(latitude: point.coordinate.latitude, longitude: point.coordinate.longitude))
            }
        }
        return places
    }

    private var buttons: some View {
        VStack(spacing: 10) {
            Menu {
                Toggle(String(localized: "android.map_filter_fuel"), isOn: layer(\.fuel))
                Toggle(String(localized: "android.map_filter_charging"), isOn: layer(\.charging))
                Toggle(String(localized: "android.road_tolls"), isOn: Binding(get: { tolls.state.isShown }, set: { tolls.setShown($0) }))
            } label: {
                AbIcon("layers")
                    .foregroundStyle(AbastevoTheme.primary(scheme))
                    .frame(minWidth: 56, minHeight: 56)
                    .background(AbastevoTheme.cardBackground(scheme), in: Circle())
                    .shadow(color: .black.opacity(0.2), radius: 5, y: 2)
            }
            .accessibilityLabel(String(localized: "android.map_filters"))
            if host.coins.location.canRead {
                MapRoundButton(icon: "my_location", label: String(localized: "android.map_recenter")) {
                    withAnimation { camera = .userLocation(fallback: Self.camera(on: model.focus) ?? .automatic) }
                }
            }
        }
        .padding(16)
    }

    /// The Mapa tab shares the choice.
    private func layer(_ service: WritableKeyPath<MapServiceChoice, Bool>) -> Binding<Bool> {
        Binding(get: { layers[keyPath: service] }, set: {
            layers[keyPath: service] = $0
            host.mapSession.choose(layers)
        })
    }

    // MARK: Sheet

    /// As tall as its content up to the limit; the actions after a price always stay in view.
    private func sheet(limit: CGFloat) -> some View {
        BoundedColumn(limit: limit, scrolling: 1) {
            Capsule()
                .fill(AbastevoTheme.divider(scheme))
                .frame(width: 32, height: 4)
                .padding(.top, 10)
                .padding(.bottom, 6)
                .accessibilityHidden(true)
            ScrollView {
                VStack(alignment: .leading, spacing: 12) { sheetContent }
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(.horizontal, 16)
                    .padding(.bottom, 14)
            }
            .scrollBounceBehavior(.basedOnSize)
            if model.sent != nil { SentMissionActions(next: model.selected, route: openRoute, done: { dismiss() }) }
        }
        .foregroundStyle(AbastevoTheme.primary(scheme))
        .mapPanel(scheme, shadow: 16)
    }

    @ViewBuilder
    private var sheetContent: some View {
        if let sent = model.sent {
            SentMissionNews(sent: sent, model: model) { host.activeSheet = .coinsJoin }
        } else if let mission = model.selected {
            MissionSheet(
                mission: mission, model: model, contribute: { host.coins.informPrice(at: mission.stationId) }, route: { openRoute(mission) }
            )
        } else {
            empty
        }
    }

    private func openRoute(_ mission: CommunityMission) {
        guard let latitude = mission.latitude, let longitude = mission.longitude else { return }
        route = NavigationDestination(title: CoinsText.station(mission), latitude: latitude, longitude: longitude, allowsWaze: true)
    }

    @ViewBuilder
    private var empty: some View {
        if model.isLoading {
            ProgressView().padding(16).frame(maxWidth: .infinity)
        } else {
            Text(model.failure.map(CoinsText.failure) ?? String(localized: "android.coins_map_empty"))
                .font(.coinsRowTitle)
                .multilineTextAlignment(.center)
                .frame(maxWidth: .infinity)
                .padding(.vertical, 8)
            if model.failure != nil {
                Button(String(localized: "android.feed_retry")) { Task { await model.load() } }.buttonStyle(.abastevoWideOutlined)
            } else {
                Button { host.activeSheet = .capturePrice } label: {
                    IconLabel(title: String(localized: "android.community_hero_cta"), icon: "photo_camera")
                }
                .buttonStyle(.abastevoWideFilled)
            }
        }
    }
}

/// Black pill with the coin and, while the person can earn it, its amount; larger when selected, a green check after the
/// price was sent.
struct MissionMarker: View {
    let coins: Int?
    let isSent: Bool
    let isSelected: Bool

    private var label: String? { isSent ? String(localized: "android.coins_sent_marker") : coins.map { "+" + $0.formatted() } }

    var body: some View {
        VStack(spacing: -5) {
            HStack(spacing: isSent ? 6 : 4) {
                if isSent {
                    AbIcon("check", size: 16).frame(width: 30, height: 30).background(AbastevoTheme.accentLight, in: Circle())
                } else {
                    CoinImage(size: isSelected ? 32 : 26)
                }
                if let label { Text(label) }
            }
            .font(.display(isSelected ? 17 : 14, .bold))
            .lineLimit(1)
            .fixedSize()
            .foregroundStyle(.white)
            .padding(.leading, isSelected ? 5 : 4)
            .padding(.trailing, label == nil ? (isSelected ? 5 : 4) : isSelected ? 13 : 10)
            .frame(height: isSelected ? 42 : 34)
            .background(AbastevoTheme.ink, in: Capsule())
            .overlay { Capsule().strokeBorder(.white, lineWidth: 2) }
            .zIndex(1)
            Rectangle()
                .fill(AbastevoTheme.ink)
                .frame(width: 10, height: 10)
                .overlay { Rectangle().strokeBorder(.white, lineWidth: 1) }
                .rotationEffect(.degrees(45))
        }
        .shadow(color: .black.opacity(0.25), radius: 4, y: 2)
        // A marker is part of the drawing of the map: it grows with the text only a little.
        .dynamicTypeSize(...DynamicTypeSize.xxxLarge)
        .frame(minWidth: 44, minHeight: 48, alignment: .bottom)
        .contentShape(Rectangle())
    }
}

// MARK: - Sheets

/// The chosen mission with its two actions, then the other missions.
@MainActor
private struct MissionSheet: View {
    @Environment(\.dynamicTypeSize) private var typeSize
    @Environment(\.colorScheme) private var scheme
    let mission: CommunityMission
    let model: MissionsMapModel
    let contribute: () -> Void
    let route: () -> Void

    var body: some View {
        HStack(spacing: 12) {
            VStack(alignment: .leading, spacing: 0) {
                Text(CoinsText.station(mission)).font(.titleLarge).lineLimit(MissionHeroCard.nameLines).accessibilityAddTraits(.isHeader)
                Group {
                    Text(CoinsText.line(mission, model.today))
                    if !mission.hasPin { Text(String(localized: "android.coins_no_point")) }
                }
                .font(.coinsSupport)
                .foregroundStyle(AbastevoTheme.muted(scheme))
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            if let coins = model.board.coins, !typeSize.stacksCoins {
                HStack(spacing: 12) {
                    CoinImage(size: 44)
                    Text("+" + coins.formatted()).font(.display(24)).lineLimit(1).fixedSize()
                }
                .accessibilityElement(children: .ignore)
                .accessibilityLabel(CoinsText.worth(coins))
            }
        }
        if let coins = model.board.coins, typeSize.stacksCoins { WorthBelow(coins: coins) }
        actions
        if !model.next.isEmpty {
            CoinsCard {
                ForEach(Array(model.next.enumerated()), id: \.element.id) { index, other in
                    if index > 0 { RowDivider() }
                    MissionRow(mission: other, coins: model.board.coins, today: model.today) { model.select(other.stationId) }
                }
            }
        }
    }

    @ViewBuilder
    private var actions: some View {
        // Without a point on the map there is nowhere to lead to.
        if typeSize.stacksCoins || !mission.hasPin {
            inform
            if mission.hasPin { lead.buttonStyle(.abastevoWideOutlined) }
        } else {
            HStack(spacing: 10) {
                inform
                lead.buttonStyle(.abastevoOutlined).fixedSize()
            }
        }
    }

    private var inform: some View {
        Button(action: contribute) { IconLabel(title: String(localized: "android.community_hero_cta"), icon: "photo_camera") }
            .buttonStyle(.abastevoWideFilled)
            .accessibilityIdentifier("coins.map.contribute")
    }

    private var lead: some View {
        Button(action: route) { IconLabel(title: String(localized: "android.coins_route"), icon: "navigation", size: 18) }
    }
}

/// After a price: what happens to its coins, the day and the next mission.
@MainActor
private struct SentMissionNews: View {
    @Environment(\.dynamicTypeSize) private var typeSize
    let sent: SentStation
    let model: MissionsMapModel
    let join: () -> Void

    var body: some View {
        news
        if let day = model.day { MissionDayCard(day: day) }
        if let next = model.selected {
            CoinsSectionTitle(text: String(localized: "android.coins_next_mission"))
            CoinsCard(ownRow: true) {
                MissionRow(mission: next, coins: model.board.coins, today: model.today) { model.select(next.stationId) }
            }
        }
    }

    @ViewBuilder
    private var news: some View {
        let text = CoinsText.sent(sent.coins, isLong: true)
        let row = HStack(spacing: 14) {
            SentCoinsBadge(coins: sent.coins, size: typeSize.stacksCoins ? 56 : 84)
            CoinsRowTexts(title: text.title, detail: text.detail, font: .display(23))
            if sent.coins == .none(.notJoined) { CoinsChevron() }
        }
        .accessibilityElement(children: .combine)
        if sent.coins == .none(.notJoined) {
            Button(action: join) { row.contentShape(Rectangle()) }.buttonStyle(.plain)
        } else {
            row
        }
    }
}

private struct SentMissionActions: View {
    let next: CommunityMission?
    let route: (CommunityMission) -> Void
    let done: () -> Void

    var body: some View {
        VStack(spacing: 10) {
            if let next, next.hasPin {
                Button { route(next) } label: { IconLabel(title: String(localized: "android.coins_next_go"), icon: "navigation") }
                    .buttonStyle(.abastevoWideFilled)
            }
            Button(String(localized: "android.coins_done"), action: done).buttonStyle(.abastevoWideOutlined)
        }
        .padding(.horizontal, 16)
        .padding(.top, 4)
        .padding(.bottom, 12)
    }
}

private struct MissionDayCard: View {
    @Environment(\.colorScheme) private var scheme
    let day: MissionsMapModel.DayUse

    var body: some View {
        CoinsCard {
            VStack(spacing: 9) {
                HStack {
                    Text(String(localized: "android.coins_today")).font(.coinsRowTitle)
                    Spacer(minLength: 8)
                    Text(String(format: String(localized: "android.coins_day_use"), day.stations, day.limit))
                        .font(.coinsSupport)
                        .foregroundStyle(AbastevoTheme.muted(scheme))
                }
                HStack(spacing: 6) {
                    ForEach(0..<max(0, day.limit), id: \.self) { index in
                        Capsule().fill(index < day.stations ? AbastevoTheme.coinsProgress : AbastevoTheme.divider(scheme)).frame(height: 8)
                    }
                }
                .accessibilityHidden(true)
            }
            .padding(14)
        }
        .accessibilityElement(children: .combine)
    }
}
