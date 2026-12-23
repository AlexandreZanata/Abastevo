import SwiftUI
import AnpFuelCore

/// The page still shows its fuel, search and city while the prices are read.
struct StationsSkeleton: View {
    var body: some View {
        SkeletonGroup {
            SkeletonBlock(width: 220, height: 28)
            ForEach(0..<4, id: \.self) { _ in SkeletonCard(height: 96) }
        }
    }
}

/// Which city, fuel and order the list below shows.
struct StationsSummaryCard: View {
    @Environment(\.colorScheme) private var scheme
    let city: Municipality
    let product: FuelProduct

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Text(String(localized: "android.stations_list_summary"))
                .font(.labelMedium)
                .foregroundStyle(AbastevoTheme.muted(scheme))
            Text(city.displayTitle).font(.titleLarge)
            HStack(spacing: 8) {
                FuelIcon(product, size: 20)
                Text(product.localizedName).font(.bodyLarge)
            }
            Text(String(format: String(localized: "android.stations_summary_order"), String(localized: "android.stations_sort_by_price")))
                .font(.bodySmall)
                .foregroundStyle(AbastevoTheme.muted(scheme))
        }
        .foregroundStyle(AbastevoTheme.primary(scheme))
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(16)
        .background(AbastevoTheme.cardBackground(scheme))
        .abastevoCardOutline(AbastevoTheme.cardBorder(scheme))
        .accessibilityElement(children: .combine)
    }
}

/// What a tap on a station does.
struct StationsNavigateHint: View {
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        HStack(spacing: 8) {
            AbIcon("priority_high")
            Text(String(localized: "android.stations_tap_to_navigate_hint")).font(.labelLarge)
        }
        .foregroundStyle(AbastevoTheme.primary(scheme))
        .padding(.horizontal, 12)
        .padding(.vertical, 10)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(
            scheme == .dark ? Color(hex: 0x2F3033) : AbastevoTheme.paper, in: RoundedRectangle(cornerRadius: 16, style: .continuous)
        )
        .padding(.vertical, 4)
        .accessibilityElement(children: .combine)
    }
}

/// Names ANP and opens its page.
struct AnpSourceLink: View {
    var body: some View {
        if let url = URL(string: OfficialAnpAverage.anpOfficialSourceUrl) {
            Link(String(localized: "android.prices_anp_attribution"), destination: url)
                .buttonStyle(.abastevoText)
                .multilineTextAlignment(.leading)
        }
    }
}

/// One station of the survey: brand mark, identity and its price.
struct AnpStationRow: View {
    @Environment(\.colorScheme) private var scheme
    let row: AnpStationWeekPrice
    let action: () -> Void

    private var price: String { AnpPriceRounding.formatBrl(milli: row.priceMilli, locale: .current) }

    private var collected: String {
        row.collectedOnIso.map { String(format: String(localized: "android.stations_collected_at_label"), AnpWeekText.day($0)) }
            ?? String(localized: "android.station_detail_unknown_date")
    }

    var body: some View {
        Button(action: action) {
            HStack(alignment: .top, spacing: 12) {
                AbastevoMark(size: 28).frame(width: 44, height: 44)
                VStack(alignment: .leading, spacing: 4) {
                    Text(row.displayName).font(.titleMedium).foregroundStyle(AbastevoTheme.primary(scheme))
                    if let legal = row.secondaryLegalName { Text(legal).font(.bodySmall) }
                    if let brand = row.brand, !brand.isEmpty {
                        Text(String(format: String(localized: "android.stations_brand_label"), brand)).font(.bodyMedium)
                    }
                    if !row.address.isEmpty { Text(row.address).font(.bodyMedium) }
                    Text(collected).font(.bodySmall)
                }
                .foregroundStyle(AbastevoTheme.muted(scheme))
                .multilineTextAlignment(.leading)
                .frame(maxWidth: .infinity, alignment: .leading)
                Text(price).font(.titleMedium).foregroundStyle(AbastevoTheme.primary(scheme)).fixedSize()
            }
            .padding(16)
            .background(AbastevoTheme.cardBackground(scheme))
            .abastevoCardOutline(AbastevoTheme.cardBorder(scheme))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(String(format: String(localized: "android.a11y_station_price_row"), row.displayName, price) + ", " + collected)
    }
}

/// A station of the public directory, with how its position is known.
private struct DirectoryStationRow: View {
    @Environment(\.colorScheme) private var scheme
    let station: StationRecord
    let price: CommunityPriceObservation?
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            HStack(spacing: 16) {
                AbastevoMark(size: 30).frame(width: 48, height: 48)
                VStack(alignment: .leading, spacing: 2) {
                    Text(station.name).font(.bodyLarge).foregroundStyle(AbastevoTheme.primary(scheme))
                    if let promotion = station.ownerPromotionText { Text(promotion).font(.bodySmall) }
                    if !address.isEmpty { Text(address).font(.bodyMedium) }
                    Text(station.pinTier.directoryLabel).font(.labelSmall)
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                if let price {
                    VStack(alignment: .trailing, spacing: 2) {
                        Text(AbastevoTheme.formatBrlMilli(price.amountMilli))
                            .font(.titleMedium)
                            .foregroundStyle(AbastevoTheme.primary(scheme))
                            .fixedSize()
                        Text(String(localized: "station.price.confirmations_short", defaultValue: "Confirmations: \(price.confirmations.formatted())"))
                            .font(.labelSmall)
                    }
                }
            }
            .foregroundStyle(AbastevoTheme.muted(scheme))
            .multilineTextAlignment(.leading)
            .padding(.horizontal, 16)
            .padding(.vertical, 8)
            .frame(minHeight: 72)
            .background(AbastevoTheme.cardBackground(scheme))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(.isButton)
    }

    private var address: String { [station.address, station.neighborhood].filter { !$0.isEmpty }.joined(separator: " – ") }
}

private extension CoordinatePinTier {
    var directoryLabel: String {
        switch self {
        case .reviewed: return String(localized: "android.server_station_quality_reviewed")
        case .osmMapped: return String(localized: "android.server_station_quality_osm_mapped")
        case .anpReported: return String(localized: "android.server_station_quality_anp_reported")
        case .addressPoint: return String(localized: "android.server_station_quality_address_point")
        case .cityCentroid: return String(localized: "android.server_station_quality_centroid")
        }
    }
}

/// Outlined search field with a leading icon.
struct SearchField: View {
    @Environment(\.colorScheme) private var scheme
    let placeholder: String
    @Binding var text: String

    var body: some View {
        HStack(spacing: 12) {
            AbIcon("search").foregroundStyle(AbastevoTheme.muted(scheme))
            TextField(placeholder, text: $text, prompt: Text(placeholder).foregroundStyle(AbastevoTheme.muted(scheme)))
                .textFieldStyle(.plain)
                .font(.bodyLarge)
                .autocorrectionDisabled()
                .submitLabel(.search)
            if !text.isEmpty {
                Button { text = "" } label: {
                    AbIcon("close", size: 20)
                        .foregroundStyle(AbastevoTheme.muted(scheme))
                        .frame(minWidth: 44, minHeight: 44)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel(String(localized: "android.map_clear_search"))
            }
        }
        .padding(.leading, 12)
        .padding(.trailing, text.isEmpty ? 12 : 0)
        .frame(minHeight: 56)
        .overlay { RoundedRectangle(cornerRadius: 12, style: .continuous).strokeBorder(AbastevoTheme.outline(scheme)) }
    }
}

/// Opt-in notice when the week's official price of one fuel falls.
struct AnpPriceAlertToggle: View {
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var anp: AnpSurveyModel
    let fuel: FuelProduct
    @State private var problem: String?

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            Toggle(isOn: Binding(
                get: { anp.isAlertEnabled(fuel) },
                set: { enabled in
                    Task {
                        let allowed = await anp.setAlert(fuel, enabled: enabled)
                        problem = enabled && !allowed ? String(localized: "anp.alert.settings_permission") : nil
                    }
                }
            )) {
                Text(String(localized: "anp.alert.toggle", defaultValue: "Notify me when the ANP price for \(fuel.localizedName) falls"))
                    .font(.bodyMedium)
            }
            if let problem { Text(problem).font(.bodySmall).foregroundStyle(AbastevoTheme.error(scheme)) }
        }
    }
}

/// Every public station of the city, with the current community price of the chosen fuel.
@MainActor
struct StationDirectorySection: View {
    @ObservedObject var viewModel: AppStateViewModel
    @Environment(\.colorScheme) private var scheme
    @StateObject private var search = StationCatalogSearchModel()
    let query: String
    let open: (StationRecord) -> Void

    init(viewModel: AppStateViewModel, query: String, open: @escaping (StationRecord) -> Void) {
        self.viewModel = viewModel
        self.query = query
        self.open = open
    }

    private var scope: StationCatalogSearchModel.Scope {
        search.activeScope(for: query, on: viewModel)
    }

    var body: some View {
        let searching = !scope.query.isEmpty
        let current = search.isCurrent(scope)
        let rows = searching ? (current ? viewModel.sortStationRows(search.rows) : []) : viewModel.sortedStations
        VStack(alignment: .leading, spacing: 12) {
            if viewModel.selectedMunicipality != nil {
                Text(String(localized: "android.server_stations_title"))
                    .font(.titleMedium)
                    .foregroundStyle(AbastevoTheme.primary(scheme))
                    .accessibilityAddTraits(.isHeader)
                sortMenu
                status(searching: searching, current: current, isEmpty: rows.isEmpty)
                if !searching, let cachedAt = viewModel.directoryCachedAt {
                    Text(String(localized: "android.server_station_cached") + " " + viewModel.cachedLabel(cachedAt))
                        .font(.bodySmall)
                        .foregroundStyle(AbastevoTheme.error(scheme))
                }
                if viewModel.sortOrder == .distance && viewModel.recentMapCoordinate(at: .now) == nil {
                    Text(String(localized: "explore.stations.sort_by_location")).font(.bodySmall)
                }
                ForEach(rows) { station in row(station) }
                more(searching: searching, current: current)
            }
        }
        .task(id: scope) {
            guard searching else { return }
            await search.load(scope, host: viewModel, reset: true, debounce: true)
        }
    }

    private var sortMenu: some View {
        Menu {
            Picker(String(localized: "android.home_filter_title"), selection: $viewModel.sortOrder) {
                ForEach(StationSortOrder.allCases) { order in
                    Text(order.localizedLabel).tag(order)
                }
            }
        } label: {
            SelectorCard(title: viewModel.sortOrder.localizedLabel) {
                AbIcon("filter_list").foregroundStyle(AbastevoTheme.muted(scheme))
            }
        }
        .buttonStyle(.plain)
        .accessibilityLabel(String(localized: "android.home_filter_title"))
        .accessibilityValue(viewModel.sortOrder.localizedLabel)
    }

    @ViewBuilder
    private func status(searching: Bool, current: Bool, isEmpty: Bool) -> some View {
        if searching {
            if !current || search.isLoading {
                ProgressView().frame(maxWidth: .infinity)
            } else if let failure = search.failure {
                if search.showsLoadedFallback && !isEmpty {
                    Text(String(localized: "station.directory.loaded_matches")).font(.bodySmall)
                } else if failure == .httpStatus(400, "station.bad-cursor") {
                    Text(String(localized: "station.directory.cursor_invalid")).font(.bodySmall)
                } else {
                    unavailable
                }
            } else if isEmpty {
                Text(String(localized: "explore.stations.no_match")).font(.bodyMedium)
            }
        } else if viewModel.stationReadState == .loading {
            ProgressView().frame(maxWidth: .infinity)
        } else if viewModel.stationReadState == .unavailable {
            unavailable
            retry { viewModel.reloadCityData() }
        } else if isEmpty {
            Text(String(localized: "explore.stations.no_match")).font(.bodyMedium)
        }
    }

    private var unavailable: some View {
        Text(String(localized: "android.server_stations_unavailable"))
            .font(.bodyMedium)
            .foregroundStyle(AbastevoTheme.muted(scheme))
    }

    @ViewBuilder
    private func more(searching: Bool, current: Bool) -> some View {
        if searching {
            if current, let failure = search.failure {
                let staleCursor = failure == .httpStatus(400, "station.bad-cursor")
                retry {
                    Task { await search.load(scope, host: viewModel, reset: staleCursor || search.cursor == nil) }
                }
                .disabled(search.isLoading)
            } else if current, !search.isLoading, search.cursor != nil {
                next { Task { await search.load(scope, host: viewModel, reset: false) } }
            }
        } else {
            if viewModel.stationPageUnavailable {
                Text(String(localized: "android.server_stations_load_more_failed"))
                    .font(.bodyMedium)
                    .foregroundStyle(AbastevoTheme.error(scheme))
            }
            if viewModel.isLoadingMoreStations {
                ProgressView().frame(maxWidth: .infinity)
            } else if viewModel.stationPageUnavailable {
                retry { Task { await viewModel.loadMoreStations() } }
            } else if viewModel.nextStationCursor != nil {
                next { Task { await viewModel.loadMoreStations() } }
            }
        }
    }

    private func retry(_ action: @escaping () -> Void) -> some View {
        Button(String(localized: "android.action_retry"), action: action).buttonStyle(.abastevoWideOutlined)
    }

    private func next(_ action: @escaping () -> Void) -> some View {
        Button(String(localized: "android.server_stations_load_more"), action: action).buttonStyle(.abastevoWideOutlined)
    }

    private func row(_ station: StationRecord) -> some View {
        DirectoryStationRow(
            station: station,
            price: viewModel.communityObservation(stationId: station.id, product: viewModel.snapshot.selectedFuel)
        ) { open(station) }
    }
}
