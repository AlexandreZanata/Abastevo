import SwiftUI
import AnpFuelCore

/// Step 1: the station where the driver is comes first with the camera button inside it. The other stations of the city
/// follow in one list, nearest first when the phone knows where it is.
@MainActor
struct ContributionStationPicker: View {
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var viewModel: AppStateViewModel
    @ObservedObject var flow: ContributionFlowModel
    let useLocation: () -> Void
    let openCamera: () -> Void
    let openGallery: () -> Void
    let scrollUp: () -> Void
    @StateObject private var search = StationCatalogSearchModel()
    @State private var showsAll = false

    private static let firstStations = 6

    private var typed: String { flow.query.trimmingCharacters(in: .whitespacesAndNewlines) }
    private var isTyping: Bool { !typed.isEmpty }
    private var cityCode: String? { viewModel.selectedMunicipality?.ibgeCode }

    var body: some View {
        let scope = search.activeScope(for: flow.query, on: viewModel)
        VStack(alignment: .leading, spacing: 12) {
            Text(flow.isBound ? String(localized: "android.capture_confirm_station") : String(localized: "android.capture_which_station"))
                .font(.display(24, .bold))
                .foregroundStyle(AbastevoTheme.primary(scheme))
                .accessibilityAddTraits(.isHeader)
            if !flow.isBound {
                ContributionSearchField(text: $flow.query).disabled(cityCode == nil)
            }
            if isTyping && !flow.isBound { results(scope) } else { chosen }
        }
        .task(id: scope) {
            if scope.query.isEmpty { search.cancel() } else {
                await search.load(scope, host: viewModel, reset: true, debounce: true)
            }
        }
        .onChange(of: cityCode) { _, _ in showsAll = false }
    }

    // MARK: Typed search

    @ViewBuilder
    private func results(_ scope: StationCatalogSearchModel.Scope) -> some View {
        let fresh = search.isCurrent(scope)
        let stations = listed(rows: fresh ? search.rows : [])
        if typed.count == 1 {
            note(String(localized: "android.capture_search_short"))
        } else if !fresh || search.isLoading {
            ProgressView().frame(maxWidth: .infinity)
        } else if let error = search.failure {
            failure(search.showsLoadedFallback ? String(localized: "station.directory.loaded_matches") : String(localized: "android.capture_search_failed")) {
                let restart = error == .httpStatus(400, "station.bad-cursor") || search.cursor == nil
                Task { await search.load(scope, host: viewModel, reset: restart) }
            }
        } else if stations.isEmpty {
            note(String(localized: "android.capture_search_empty"))
        }
        if typed.count > 1 {
            group(stations)
            if fresh, !search.isLoading, search.failure == nil, search.cursor != nil {
                more { Task { await search.load(scope, host: viewModel, reset: false) } }
            }
        }
    }

    // MARK: Station, help and the city

    @ViewBuilder
    private var chosen: some View {
        let choices = flow.target == nil ? flow.choices : []
        let above = Set(choices.map(\.stationId) + [flow.target?.id].compactMap { $0 })
        let others = flow.isBound ? [] : listed(rows: viewModel.stations).filter { !above.contains($0.id) }
        if let station = flow.target {
            ContributionStationSummary(
                viewModel: viewModel, station: station, distance: flow.distances[station.id],
                isNearest: flow.suggestedStationId == station.id,
                showsCity: flow.isBound || station.municipalityCode != cityCode, openCamera: openCamera
            )
            OtherWaysMenu(openGallery: openGallery, typePrices: { flow.typePrices() })
        } else {
            ContributionLocationHelp(assist: flow.assist, useLocation: useLocation)
            if !choices.isEmpty {
                sectionTitle(String(localized: "android.capture_around"))
                ContributionStationGroup(viewModel: viewModel, stations: choices.map(\.station), distances: flow.distances, showsCity: true) { select($0) }
            }
        }
        if !flow.isBound { city(others, hasStationAbove: !above.isEmpty) }
        if flow.target != nil && others.isEmpty && viewModel.stationReadState != .loading {
            Button(String(localized: "android.capture_change_station")) { flow.changeStation() }
                .buttonStyle(.abastevoWideOutlined)
                .accessibilityIdentifier("change-station")
            note(String(localized: "android.capture_photo_tip"))
        }
        if !flow.distances.isEmpty && flow.assist != .dismissed {
            Text(String(localized: "android.capture_gps_live")).font(.bodySmall).foregroundStyle(AbastevoTheme.muted(scheme))
        }
    }

    @ViewBuilder
    private func city(_ others: [StationRecord], hasStationAbove: Bool) -> some View {
        if !others.isEmpty {
            let name = StationText.display(viewModel.selectedMunicipality?.name ?? "")
            let title = hasStationAbove ? String(localized: "android.capture_other_stations") : String(localized: "android.capture_city_stations")
            sectionTitle(String(format: title, name))
        }
        if viewModel.stationReadState == .loading {
            ProgressView().frame(maxWidth: .infinity)
        } else if viewModel.stationReadState == .unavailable {
            failure(String(localized: "android.capture_search_failed")) { viewModel.reloadCityData() }
        } else if others.isEmpty && !hasStationAbove && flow.assist != .locating && cityCode != nil {
            note(String(localized: "android.capture_search_empty"))
        } else if let cached = viewModel.directoryCachedAt {
            note(viewModel.cachedLabel(cached))
        }
        group(showsAll ? others : Array(others.prefix(Self.firstStations)))
        if !showsAll && others.count > Self.firstStations {
            more { showsAll = true }
        } else if viewModel.isLoadingMoreStations {
            ProgressView().frame(maxWidth: .infinity)
        } else if viewModel.nextStationCursor != nil {
            if viewModel.stationPageUnavailable { note(String(localized: "explore.stations.next_failed")) }
            more {
                showsAll = true
                Task { await viewModel.loadMoreStations() }
            }
        }
    }

    /// The stations around the driver lead the list of their own city.
    private func listed(rows: [StationRecord]) -> [StationRecord] {
        let near = flow.around.map(\.station).filter { !isTyping || $0.name.localizedStandardContains(typed) }
        var seen: Set<String> = []
        return (near + rows).filter {
            CommunityWire.isUuid($0.id) && $0.municipalityCode == cityCode && seen.insert($0.id).inserted
        }
    }

    private func select(_ station: StationRecord) {
        flow.select(station)
        if flow.target?.id == station.id { scrollUp() }
    }

    @ViewBuilder
    private func group(_ stations: [StationRecord]) -> some View {
        if !stations.isEmpty {
            ContributionStationGroup(viewModel: viewModel, stations: stations, distances: flow.distances) { select($0) }
        }
    }

    private func more(_ action: @escaping () -> Void) -> some View {
        Button(String(localized: "android.capture_more_stations"), action: action).buttonStyle(.abastevoWideOutlined)
    }

    private func failure(_ message: String, retry: @escaping () -> Void) -> some View {
        VStack(alignment: .leading, spacing: 12) {
            Text(message).font(.bodyLarge).foregroundStyle(AbastevoTheme.error(scheme))
            Button(String(localized: "android.action_retry"), action: retry).buttonStyle(.abastevoWideOutlined)
        }
    }

    private func note(_ text: String) -> some View {
        Text(text).font(.bodyMedium).foregroundStyle(AbastevoTheme.muted(scheme))
    }

    private func sectionTitle(_ text: String) -> some View {
        Text(text)
            .font(.titleMediumBold)
            .foregroundStyle(AbastevoTheme.primary(scheme))
            .padding(.top, 4)
            .accessibilityAddTraits(.isHeader)
    }
}

/// White capsule with the magnifier and a clear button.
private struct ContributionSearchField: View {
    @Environment(\.colorScheme) private var scheme
    @Environment(\.isEnabled) private var isEnabled
    @Binding var text: String

    private var hint: String { String(localized: "android.capture_search_hint") }

    var body: some View {
        HStack(spacing: 12) {
            AbIcon("search").foregroundStyle(AbastevoTheme.primary(scheme))
            TextField(hint, text: $text, prompt: Text(hint).foregroundStyle(AbastevoTheme.muted(scheme)))
                .textFieldStyle(.plain)
                .font(.bodyLarge)
                .autocorrectionDisabled()
                .submitLabel(.search)
                .accessibilityIdentifier("station-query")
            if !text.isEmpty {
                Button { text = "" } label: {
                    AbIcon("close").frame(minWidth: 44, minHeight: 44).contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel(String(localized: "android.forum_filter_clear"))
            }
        }
        .foregroundStyle(AbastevoTheme.primary(scheme))
        .padding(.leading, 16)
        .padding(.trailing, text.isEmpty ? 16 : 4)
        .frame(minHeight: 56)
        .background(AbastevoTheme.cardBackground(scheme), in: Capsule())
        .overlay { Capsule().strokeBorder(AbastevoTheme.outline(scheme)) }
        .opacity(isEnabled ? 1 : 0.5)
    }
}

/// The ways that do not make evidence: a gallery photo read on this device, or typed prices.
private struct OtherWaysMenu: View {
    let openGallery: () -> Void
    let typePrices: () -> Void

    var body: some View {
        Menu {
            Button(action: openGallery) {
                Label(String(localized: "capture.gallery_local"), systemImage: "photo.on.rectangle")
            }
            Button(action: typePrices) {
                Label(String(localized: "capture.type_prices"), systemImage: "keyboard")
            }
        } label: {
            Text(String(localized: "capture.other_ways"))
                .font(.labelLarge)
                .frame(maxWidth: .infinity, minHeight: 44)
                .contentShape(Rectangle())
        }
        .buttonStyle(.borderless)
        .accessibilityIdentifier("other-ways")
    }
}

// MARK: - Chosen station

/// The chosen station: a strong outline, where it is and the one action of this step.
@MainActor
private struct ContributionStationSummary: View {
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var viewModel: AppStateViewModel
    let station: StationRecord
    let distance: Double?
    let isNearest: Bool
    let showsCity: Bool
    let openCamera: () -> Void
    @State private var showsDetails = false

    private var label: String {
        guard let distance else { return String(localized: "android.capture_station_ready") }
        let place = StationDistance.text(distance)
        return isNearest ? String(format: String(localized: "android.capture_nearest_distance"), place)
            : String(localized: "android.capture_station_ready") + " · " + place
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            VStack(alignment: .leading, spacing: 4) {
                HStack(spacing: 6) {
                    AbIcon(isNearest ? "my_location" : "check_circle", size: 18)
                    Text(label).font(.titleSmallBold).frame(maxWidth: .infinity, alignment: .leading)
                    Button { withAnimation(.snappy) { showsDetails.toggle() } } label: {
                        AbIcon("info_outlined", size: 20)
                            .foregroundStyle(AbastevoTheme.muted(scheme))
                            .frame(width: 44, height: 44)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel(String(localized: "android.capture_station_details"))
                    .padding(.trailing, -12)
                }
                .foregroundStyle(AbastevoTheme.accent(scheme))
                Text(StationText.display(station.name))
                    .font(.display(22, .bold))
                    .foregroundStyle(AbastevoTheme.primary(scheme))
                    .accessibilityAddTraits(.isHeader)
                Text(viewModel.contributionAddress(station, showsCity: showsCity))
                    .font(.bodyMedium)
                    .foregroundStyle(AbastevoTheme.muted(scheme))
            }
            if showsDetails { ContributionStationDetails(viewModel: viewModel, station: station) }
            Button(action: openCamera) {
                HStack(spacing: 10) {
                    AbIcon("photo_camera")
                    Text(String(localized: "android.capture_take_photo"))
                }
                .frame(maxWidth: .infinity, minHeight: 36)
            }
            .buttonStyle(.abastevoWideFilled)
            .accessibilityIdentifier("capture-photo")
        }
        .padding(.horizontal, 16)
        .padding(.top, 4)
        .padding(.bottom, 16)
        .background(AbastevoTheme.cardBackground(scheme), in: RoundedRectangle(cornerRadius: 16, style: .continuous))
        .overlay { RoundedRectangle(cornerRadius: 16, style: .continuous).strokeBorder(AbastevoTheme.primary(scheme), lineWidth: 2) }
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("station-summary")
    }
}

/// Tax id, registry sources and the one-shot location check, only when the driver asks for them.
@MainActor
private struct ContributionStationDetails: View {
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var viewModel: AppStateViewModel
    let station: StationRecord
    @State private var showsSources = false

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            if let cnpj = BrazilianCNPJ.normalized(station.cnpj) {
                Text(String(localized: "station.price.tax_id", defaultValue: "CNPJ: \(cnpj)")).font(.bodySmall).foregroundStyle(AbastevoTheme.primary(scheme))
            }
            Button(String(localized: "capture.station_sources")) { showsSources = true }.buttonStyle(.abastevoText)
            Button(String(localized: "capture.location_request")) {
                Task { await viewModel.requestOneShotDeviceLocation(forMap: false) }
            }
            .buttonStyle(.abastevoText)
            if let risk = viewModel.lastLocationRisk {
                Text(String(localized: "capture.location_status", defaultValue: "Status: \(Self.words(risk.verdict)) · Accuracy: \(Self.words(risk.accuracy)) · Freshness: \(Self.words(risk.freshness))"))
                    .font(.bodySmall)
                    .foregroundStyle(AbastevoTheme.muted(scheme))
            }
        }
        .sheet(isPresented: $showsSources) {
            ContributionSheet(title: String(localized: "android.capture_station_details")) {
                ContributionStationSources(viewModel: viewModel, station: station)
            }
        }
    }

    private static func words(_ code: String) -> String {
        switch code {
        case PortableLocation.verified: return String(localized: "capture.verdict_verified")
        case PortableLocation.degraded: return String(localized: "capture.verdict_degraded")
        case PortableLocation.manual: return String(localized: "capture.verdict_manual")
        case PortableLocation.denied: return String(localized: "capture.verdict_denied")
        case PortableLocation.simulated: return String(localized: "capture.verdict_simulated")
        case PortableLocation.accuracyAccurate: return String(localized: "capture.accuracy_accurate")
        case PortableLocation.accuracyCoarse: return String(localized: "capture.accuracy_coarse")
        case PortableLocation.freshnessFresh: return String(localized: "capture.freshness_fresh")
        case PortableLocation.freshnessStale: return String(localized: "capture.freshness_stale")
        default: return String(localized: "capture.location_unknown")
        }
    }
}

@MainActor
private struct ContributionStationSources: View {
    @ObservedObject var viewModel: AppStateViewModel
    let station: StationRecord
    @StateObject private var dossier = StationDossierModel()

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            if let identity = dossier.identity {
                StationDirectorySourcesCard(dossier: identity)
            } else if dossier.identityState == .loading {
                ProgressView().frame(maxWidth: .infinity)
            } else {
                Text(String(localized: "station.dossier.not_found")).font(.bodyMedium)
            }
        }
        .task(id: station.id) { await dossier.load(station, on: viewModel) }
    }
}

// MARK: - Station list

/// Stations as one white card with divided rows: name, address and, when known, the distance.
@MainActor
private struct ContributionStationGroup: View {
    @ObservedObject var viewModel: AppStateViewModel
    let stations: [StationRecord]
    let distances: [String: Double]
    var showsCity = false
    let select: (StationRecord) -> Void

    var body: some View {
        RowsCard {
            ForEach(Array(stations.enumerated()), id: \.element.id) { index, station in
                if index > 0 { RowDivider() }
                ContributionStationRow(
                    name: StationText.display(station.name),
                    address: viewModel.contributionAddress(station, showsCity: showsCity),
                    distance: distances[station.id].map(StationDistance.text), wrapsAddress: showsCity
                ) { select(station) }
            }
        }
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("station-results")
    }
}

private struct ContributionStationRow: View {
    @Environment(\.colorScheme) private var scheme
    @Environment(\.dynamicTypeSize) private var typeSize
    let name: String
    let address: String
    let distance: String?
    let wrapsAddress: Bool
    let action: () -> Void

    private var isStacked: Bool { typeSize.isContributionStacked }

    var body: some View {
        Button(action: action) {
            HStack(spacing: 10) {
                VStack(alignment: .leading, spacing: 3) {
                    Text(name).font(.titleSmallBold)
                    Text(address)
                        .font(.bodySmall)
                        .foregroundStyle(AbastevoTheme.muted(scheme))
                        .lineLimit(isStacked || wrapsAddress ? nil : 2)
                    if isStacked { away }
                }
                .multilineTextAlignment(.leading)
                .frame(maxWidth: .infinity, alignment: .leading)
                if !isStacked { away }
                AbIcon("chevron_right")
            }
            .foregroundStyle(AbastevoTheme.primary(scheme))
            .padding(.leading, 16)
            .padding(.trailing, 12)
            .padding(.vertical, 12)
            .frame(minHeight: 64)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(.isButton)
    }

    @ViewBuilder
    private var away: some View {
        if let distance {
            Text(distance).font(.labelLarge.bold()).foregroundStyle(AbastevoTheme.accent(scheme))
        }
    }
}

// MARK: - Location help

/// Location help while no station is selected: progress, the permission or an honest miss.
private struct ContributionLocationHelp: View {
    @Environment(\.colorScheme) private var scheme
    let assist: StationLocationAssist
    let useLocation: () -> Void

    var body: some View {
        switch assist {
        case .locating:
            HStack(spacing: 12) {
                ProgressView()
                Text(String(localized: "android.capture_locating_station"))
                    .font(.bodyMedium)
                    .foregroundStyle(AbastevoTheme.muted(scheme))
            }
            .accessibilityElement(children: .combine)
        case .permissionDenied(let canAskAgain):
            card(
                String(localized: "android.capture_location_rationale"),
                action: canAskAgain ? String(localized: "android.capture_use_my_location") : String(localized: "android.capture_open_location_settings")
            )
        case .unavailable:
            card(String(localized: "android.capture_location_unavailable"), action: String(localized: "android.action_retry"))
        case .choices:
            Text(String(localized: "android.capture_verify_station_city"))
                .font(.bodyMedium)
                .foregroundStyle(AbastevoTheme.primary(scheme))
        case .noneNearby:
            Text(String(localized: "android.capture_station_none")).font(.bodyMedium).foregroundStyle(AbastevoTheme.muted(scheme))
        case .dismissed:
            Button(action: useLocation) {
                IconLabel(title: String(localized: "android.capture_use_my_location"), icon: "my_location", size: 20)
            }
            .buttonStyle(.abastevoWideOutlined)
        case .idle, .suggested:
            EmptyView()
        }
    }

    /// A black location badge, one short bold line and the only action, so it is a filled button.
    private func card(_ message: String, action: String) -> some View {
        FormCard {
            HStack(spacing: 12) {
                IconBadge(icon: "my_location", size: 40)
                Text(message)
                    .font(.titleSmallBold)
                    .foregroundStyle(AbastevoTheme.primary(scheme))
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
            Button(action, action: useLocation).buttonStyle(.abastevoWideFilled)
        }
    }
}

// MARK: - Words

/// "350 m" or "2,4 km", as Android writes distances.
enum StationDistance {
    static func text(_ metres: Double) -> String {
        guard metres >= 1_000 else { return "\(max(0, Int(metres.rounded()))) m" }
        return (metres / 1_000).formatted(.number.precision(.fractionLength(1))) + " km"
    }
}

extension DynamicTypeSize {
    /// Large text: elements that sit side by side are stacked instead, as Android does from 130%.
    var isContributionStacked: Bool { self >= .xxLarge }
}

extension AppStateViewModel {
    /// Street, number and district are enough inside one city. `showsCity` adds the city and the state, for the chosen
    /// station and for candidates that may sit across a city border.
    func contributionAddress(_ station: StationRecord, showsCity: Bool) -> String {
        let written = StationText.display(station.address).replacingOccurrences(of: " – ", with: " · ")
        let district = StationText.display(station.neighborhood)
        var parts = [written, district].filter { !$0.isEmpty }
        guard !parts.isEmpty else {
            return BrazilianCNPJ.normalized(station.cnpj).map { String(localized: "station.price.tax_id", defaultValue: "CNPJ: \($0)") } ?? String(localized: "android.station_missing_address")
        }
        if showsCity, let city = municipalityCatalog.municipality(code: station.municipalityCode) {
            let place = StationText.display(city.name) + "/" + city.state.rawValue
            if !written.hasSuffix(place) { parts.append(place) }
        }
        return parts.joined(separator: " · ")
    }
}
