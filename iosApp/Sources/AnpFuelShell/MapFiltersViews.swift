import AnpFuelCore
import SwiftUI

/// What the map shows.
struct MapFilters: Equatable {
    var source = MapStationSource.anp
    var services = MapServiceChoice()
    var communityOnly = false
    var tolls = true
    /// Chargers on the map. The charging page has its own.
    var charging = ChargingFilter()
}

/// Where the filters lead. The map opens it once the sheet is gone.
enum MapFilterExit {
    /// The choices wait for the new city, as on Android.
    case city(MapFilters, FuelProduct)
    case page(AppModalSheet)
    case addChargingSite
}

/// The map's filters (Android `MapFiltersDialog.kt`). Nothing changes until Apply.
@MainActor
struct MapFiltersSheet: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var viewModel: AppStateViewModel
    @State private var draft: MapFilters
    @State private var fuel: FuelProduct
    @Binding private var exit: MapFilterExit?
    /// No charger of the visible area passes the applied filters.
    private let chargingGap: Bool
    private let apply: (MapFilters, FuelProduct) -> Void

    init(
        viewModel: AppStateViewModel, applied: MapFilters, fuel: FuelProduct, chargingGap: Bool, exit: Binding<MapFilterExit?>,
        apply: @escaping (MapFilters, FuelProduct) -> Void
    ) {
        self.viewModel = viewModel
        self.chargingGap = chargingGap
        self.apply = apply
        _exit = exit
        _draft = State(initialValue: applied)
        _fuel = State(initialValue: fuel)
    }

    var body: some View {
        VStack(spacing: 0) {
            MapSheetHeader(title: String(localized: "android.map_filters"), font: .headlineSmall) { dismiss() }
            ScrollView {
                VStack(alignment: .leading, spacing: 16) {
                    city
                    sources
                    services
                    road
                    if draft.services.showsFuel {
                        section(String(localized: "android.map_filter_fuel_product")) {
                            FuelSelectorMenu(selected: fuel) { fuel = $0 }
                        }
                    }
                    if draft.services.showsCharging {
                        MapChargingFilters(filter: $draft.charging, coverage: coverage, showsGap: chargingGap) { leave(.addChargingSite) }
                    }
                    RowDivider()
                    pages
                }
                .padding(.horizontal, 24)
                .padding(.vertical, 16)
            }
            RowDivider()
            footer
        }
        .background(AbastevoTheme.cardBackground(scheme).ignoresSafeArea())
        .presentationDetents([.fraction(0.92)])
        .presentationDragIndicator(.visible)
        .presentationCornerRadius(28)
    }

    private var city: some View {
        Button { leave(.city(draft, fuel)) } label: {
            OutlinedValue(label: String(localized: "android.map_city_label"), value: viewModel.municipalityLabel)
        }
        .buttonStyle(.plain)
        .accessibilityIdentifier("map.filter.city")
    }

    private var sources: some View {
        section(String(localized: "android.map_filter_source")) {
            FlowRow(spacing: 8, lineSpacing: 4) {
                ForEach([MapStationSource.anp, .community], id: \.self) { option in
                    MapChip(title: option.title, showsCheck: true, isSelected: draft.source == option) { draft.source = option }
                }
                MapChip(
                    title: String(localized: "map.station.community_only"), showsCheck: true, isSelected: draft.communityOnly
                ) { draft.communityOnly.toggle() }
            }
        }
    }

    private var services: some View {
        section(String(localized: "android.map_filter_service")) {
            FlowRow(spacing: 8, lineSpacing: 4) {
                MapChip(title: String(localized: "android.map_filter_fuel"), icon: "local_gas_station", isSelected: draft.services.fuel) {
                    draft.services.fuel.toggle()
                }
                MapChip(title: String(localized: "android.map_filter_charging"), icon: "ev_station", isSelected: draft.services.charging) {
                    draft.services.charging.toggle()
                }
            }
        }
    }

    private var road: some View {
        section(String(localized: "android.road_filter_title")) { MapTollChip(isOn: $draft.tolls) }
    }

    private var coverage: String {
        guard viewModel.evCatalog.snapshot != nil || viewModel.evCatalog.isLoading else {
            return String(localized: "android.charging_catalog_unavailable")
        }
        return chargingGap ? String(localized: "android.charging_map_gap") : String(localized: "android.charging_open_sources")
    }

    /// Pages Android opens from the profile and the route, kept one tap away from the map.
    private var pages: some View {
        FlowRow(spacing: 8, lineSpacing: 4) {
            PillButton(title: String(localized: "map.saved"), icon: "bookmark_border") { leave(.page(.savedPlaces)) }
            PillButton(title: String(localized: "ev.catalog.title"), icon: "ev_station") {
                // The filter of a vehicle or a question does not belong to this visit.
                viewModel.evCatalog.filter = ChargingFilter()
                leave(.page(.evExplore))
            }
            PillButton(title: String(localized: "map.ev_route"), icon: "route_outlined") { leave(.page(.evTripPlanner)) }
        }
    }

    private var footer: some View {
        HStack(spacing: 12) {
            Button(String(localized: "android.action_cancel")) { dismiss() }
                .buttonStyle(.abastevoWideOutlined)
            Button(String(localized: "android.map_apply")) {
                apply(draft, fuel)
                dismiss()
            }
            .buttonStyle(.abastevoWideFilled)
        }
        .padding(.horizontal, 24)
        .padding(.vertical, 12)
    }

    private func section<Content: View>(_ title: String, @ViewBuilder content: @escaping () -> Content) -> some View {
        MapFilterSection(title: title, content: content)
    }

    private func leave(_ target: MapFilterExit) {
        exit = target
        dismiss()
    }
}

private struct MapFilterSection<Content: View>: View {
    @Environment(\.colorScheme) private var scheme
    let title: String
    @ViewBuilder let content: () -> Content

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(title)
                .font(.titleSmall)
                .foregroundStyle(AbastevoTheme.muted(scheme))
                .accessibilityAddTraits(.isHeader)
            content()
        }
    }
}

/// Connector, current, power and access. A charger with unknown data stays on the map.
private struct MapChargingFilters: View {
    @Environment(\.colorScheme) private var scheme
    @Binding var filter: ChargingFilter
    let coverage: String
    let showsGap: Bool
    let addSite: () -> Void
    private let powers: [Int?] = [nil, 22, 50, 150]
    private let currents: [ChargingCurrent?] = [nil, .ac, .dc]

    var body: some View {
        VStack(alignment: .leading, spacing: 16) {
            note(coverage)
            if showsGap {
                Button(String(localized: "android.charging_add_site"), action: addSite).buttonStyle(.abastevoOutlined)
            }
            RowDivider()
            chips(String(localized: "android.map_filter_connector"), values: [nil] + ChargingConnector.allCases.map(Optional.some),
                  selected: filter.connector, label: { $0?.label ?? all }) { filter.connector = $0 }
            chips(String(localized: "android.map_filter_current"), values: currents,
                  selected: filter.current, label: { $0?.rawValue ?? all }) { filter.current = $0 }
            chips(String(localized: "android.map_filter_min_power"), values: powers,
                  selected: filter.minPowerKw, label: { $0.map { "\($0) kW" } ?? all }) { filter.minPowerKw = $0 }
            chips(String(localized: "android.map_filter_access"), values: [false, true], selected: filter.publicOnly,
                  label: { $0 ? String(localized: "android.charging_explore_public_only") : all }) { filter.publicOnly = $0 }
            note(String(localized: "android.map_hours_unknown"))
            note(String(localized: "android.map_filter_unknown_kept_note"))
        }
    }

    private var all: String { String(localized: "android.map_filter_all") }

    private func note(_ text: String) -> some View {
        Text(text).font(.bodySmall).foregroundStyle(AbastevoTheme.muted(scheme))
    }

    private func chips<Value: Hashable>(
        _ title: String, values: [Value], selected: Value, label: @escaping (Value) -> String, choose: @escaping (Value) -> Void
    ) -> some View {
        MapFilterSection(title: title) {
            FlowRow(spacing: 8, lineSpacing: 4) {
                ForEach(values, id: \.self) { value in
                    MapChip(title: label(value), isSelected: value == selected) { choose(value) }
                }
            }
        }
    }
}

/// Material's outlined field with its label on the border, used as a button.
struct OutlinedValue: View {
    @Environment(\.colorScheme) private var scheme
    let label: String
    let value: String

    var body: some View {
        HStack(spacing: 16) {
            AbIcon("search").foregroundStyle(AbastevoTheme.muted(scheme))
            Text(value)
                .font(.bodyLarge)
                .foregroundStyle(AbastevoTheme.primary(scheme))
                .multilineTextAlignment(.leading)
                .frame(maxWidth: .infinity, alignment: .leading)
            AbIcon("arrow_forward").foregroundStyle(AbastevoTheme.muted(scheme))
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 8)
        .frame(minHeight: 56)
        .overlay { RoundedRectangle(cornerRadius: 12, style: .continuous).strokeBorder(AbastevoTheme.outline(scheme)) }
        .overlay(alignment: .topLeading) {
            Text(label)
                .font(.bodySmall)
                .foregroundStyle(AbastevoTheme.muted(scheme))
                .padding(.horizontal, 4)
                .background(AbastevoTheme.cardBackground(scheme))
                .alignmentGuide(.top) { $0[VerticalAlignment.center] }
                .padding(.leading, 12)
        }
        .padding(.top, 8)
        .contentShape(Rectangle())
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(.isButton)
    }
}
