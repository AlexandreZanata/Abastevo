import AnpFuelCore
import SwiftUI

/// Search, city and price source over the map (Android `MapControlsCard.kt`). Opening the details never moves the map.
@MainActor
struct MapControlsCard<Pills: View>: View {
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var viewModel: AppStateViewModel
    @ObservedObject var survey: AnpSurveyModel
    @ObservedObject var search: MapSearchSession
    @Binding var text: String
    @Binding var source: MapStationSource
    /// Stations of the city that have no position to draw.
    let missing: Int
    let maxHeight: CGFloat
    let submit: () -> Void
    let planRoute: () -> Void
    /// Ongoing guidance and recording, which Android keeps in its notification.
    @ViewBuilder let pills: () -> Pills
    @State private var expanded = false
    @FocusState private var typing: Bool

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            field
            FlowRow(spacing: 8, lineSpacing: 8) {
                city
                sourceToggle
                pills()
            }
            if expanded || search.isSearching || status != nil || needsCity { details }
        }
        .padding(.horizontal, 12)
        .padding(.vertical, 8)
    }

    // MARK: Search

    private var field: some View {
        HStack(spacing: 4) {
            AbIcon("search").foregroundStyle(AbastevoTheme.muted(scheme)).padding(.leading, 12)
            TextField(
                String(localized: "android.map_search_hint"), text: $text,
                prompt: Text(String(localized: "android.map_search_hint")).foregroundStyle(AbastevoTheme.muted(scheme))
            )
            // The pill is the outline of this field.
            .textFieldStyle(.plain)
            .font(.bodyLarge)
            .foregroundStyle(AbastevoTheme.primary(scheme))
            .submitLabel(.search)
            .autocorrectionDisabled()
            .focused($typing)
            .onSubmit(submit)
            .padding(.leading, 8)
            .frame(minHeight: 56)
            .accessibilityIdentifier("map.search")
            if !text.trimmingCharacters(in: .whitespaces).isEmpty {
                PlainIconButton(icon: "close", label: String(localized: "android.map_clear_search")) {
                    text = ""
                    typing = false
                }
                PlainIconButton(icon: "arrow_forward", label: String(localized: "android.map_route_search")) {
                    typing = false
                    submit()
                }
                .accessibilityIdentifier("map.search.submit")
            }
        }
        .padding(.trailing, 4)
        .background(AbastevoTheme.cardBackground(scheme), in: Capsule())
        .overlay { Capsule().strokeBorder(AbastevoTheme.divider(scheme)).allowsHitTesting(false) }
        .shadow(color: .black.opacity(0.18), radius: 5, y: 2)
    }

    // MARK: Pills

    private var city: some View {
        Button { viewModel.activeSheet = .locationPicker } label: {
            MapPillLabel(title: viewModel.selectedMunicipality?.name.uppercased() ?? String(localized: "android.map_city_label"), trailing: "expand_more") {
                AbIcon("location_on", size: 20).foregroundStyle(AbastevoTheme.accent(scheme))
            }
        }
        .buttonStyle(.plain)
        .accessibilityIdentifier("map.city")
    }

    private var fuelAndSource: String {
        viewModel.snapshot.selectedFuel.localizedName + " · " + source.title
    }

    private var sourceToggle: some View {
        Button {
            withAnimation(.easeOut(duration: 0.2)) { expanded.toggle() }
        } label: {
            MapPillLabel(title: fuelAndSource, trailing: expanded ? "expand_less" : "expand_more", lines: 2) {
                FuelIcon(viewModel.snapshot.selectedFuel, size: 20)
            }
        }
        .buttonStyle(.plain)
        .accessibilityLabel(
            expanded ? String(localized: "android.map_controls_collapse") : String(localized: "android.map_controls_expand")
        )
        .accessibilityValue(fuelAndSource)
        .accessibilityIdentifier("map.controls")
    }

    // MARK: Details

    /// Android starts in Curitiba instead. Here the whole country is on the map, and its stations need a city.
    private var needsCity: Bool { viewModel.selectedMunicipality == nil }

    /// No station could be read, or a later page of the city is missing.
    private var stationsFailed: Bool {
        !needsCity && (viewModel.stationReadState == .unavailable || viewModel.stationPageUnavailable)
    }

    private var status: String? {
        if let status = search.status { return status }
        guard !expanded, !needsCity else { return nil }
        if stationsFailed { return String(localized: "android.map_station_search_failed") }
        return viewModel.directoryCachedAt == nil ? nil : String(localized: "android.server_station_cached")
    }

    private var details: some View {
        BoundedColumn(limit: maxHeight, scrolling: 1) {
            VStack(alignment: .leading, spacing: 10) {
                if let status {
                    Text(status).font(.labelMedium).foregroundStyle(AbastevoTheme.muted(scheme))
                }
                if search.isSearching {
                    ProgressView().progressViewStyle(.linear).accessibilityLabel(String(localized: "android.map_search"))
                }
                if needsCity {
                    Button(String(localized: "android.feed_choose_city")) { viewModel.activeSheet = .locationPicker }
                        .buttonStyle(.abastevoWideOutlined)
                        .accessibilityIdentifier("map.chooseCity")
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(.bottom, expanded && (status != nil || search.isSearching || needsCity) ? 10 : 0)
            ScrollView {
                if expanded { options }
            }
            .scrollBounceBehavior(.basedOnSize)
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 12)
        .floatingMapCard(scheme)
    }

    private var options: some View {
        VStack(alignment: .leading, spacing: 16) {
            labelled(String(localized: "android.map_filter_source")) {
                MapEqualRow {
                    ForEach([MapStationSource.anp, .community], id: \.self) { option in
                        MapChip(title: option.title, showsCheck: true, isWide: true, isSelected: source == option) { source = option }
                    }
                }
            }
            if source == .anp {
                labelled(String(localized: "android.week_picker_title")) {
                    PageWeekChip(anp: survey, week: survey.mapWeek) { viewModel.activeSheet = .weekPicker }
                }
            }
            Button(action: planRoute) {
                MapActionLabel(icon: "route", title: String(localized: "map.route.plan"), iconSize: 20)
            }
            .buttonStyle(.abastevoWideOutlined)
            .accessibilityIdentifier("map.route.plan")
            if let cached = viewModel.directoryCachedAt { note(viewModel.cachedLabel(cached)) }
            if stationsFailed {
                Button(String(localized: "android.map_retry"), action: retryStations).buttonStyle(.abastevoText)
            }
            if missing > 0 { missingStations }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private func retryStations() {
        if viewModel.stationReadState == .unavailable {
            viewModel.reloadCityData()
        } else {
            Task { await viewModel.loadWholeCity() }
        }
    }

    /// Only a list can show these stations.
    private var missingStations: some View {
        Button { viewModel.activeSheet = .stations } label: {
            HStack(spacing: 8) {
                AbIcon("info_outlined", size: 18)
                Text(String(localized: "map.stations_without_pin", defaultValue: "Stations without a map pin: \(missing.formatted()). Find them in the list."))
                    .font(.bodySmall)
                    .multilineTextAlignment(.leading)
                    .frame(maxWidth: .infinity, alignment: .leading)
                AbIcon("chevron_right", size: 20)
            }
            .foregroundStyle(AbastevoTheme.muted(scheme))
            .frame(minHeight: 44)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityHint(String(localized: "map.show_list"))
    }

    private func note(_ text: String) -> some View {
        Text(text).font(.bodySmall).foregroundStyle(AbastevoTheme.muted(scheme))
    }

    private func labelled<Content: View>(_ title: String, @ViewBuilder content: () -> Content) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            Text(title)
                .font(.labelMedium)
                .foregroundStyle(AbastevoTheme.muted(scheme))
                .accessibilityAddTraits(.isHeader)
            content()
        }
    }
}

/// Two options side by side, one under the other with large text.
struct MapEqualRow<Content: View>: View {
    @Environment(\.dynamicTypeSize) private var size
    var spacing: CGFloat = 8
    @ViewBuilder let content: () -> Content

    var body: some View {
        if size > .xxLarge {
            VStack(spacing: spacing, content: content)
        } else {
            HStack(spacing: spacing, content: content)
        }
    }
}

/// Android's filter chip: an outlined pill, solid once chosen.
struct MapChip: View {
    @Environment(\.colorScheme) private var scheme
    let title: String
    var icon: String?
    var showsCheck = false
    /// Fills its share of the row with the corners of a button, as in the controls card.
    var isWide = false
    let isSelected: Bool
    let action: () -> Void

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: isWide ? 12 : 24, style: .continuous)
        Button(action: action) {
            HStack(spacing: 8) {
                if let icon { AbIcon(icon, size: 20) } else if showsCheck, isSelected { AbIcon("check", size: 18) }
                Text(title).font(.labelLarge)
            }
            .foregroundStyle(isSelected ? AbastevoTheme.onPrimary(scheme) : AbastevoTheme.muted(scheme))
            .padding(.horizontal, 16)
            .frame(maxWidth: isWide ? .infinity : nil, minHeight: 48)
            .background(isSelected ? AbastevoTheme.primary(scheme) : .clear, in: shape)
            .overlay { if !isSelected { shape.strokeBorder(AbastevoTheme.outline(scheme)) } }
            .contentShape(shape)
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(isSelected ? .isSelected : [])
    }
}

/// White capsule over the map: an icon, a name and what a tap does.
struct MapPillLabel<Icon: View>: View {
    @Environment(\.colorScheme) private var scheme
    let title: String
    var trailing: String?
    var lines = 1
    @ViewBuilder let icon: () -> Icon

    var body: some View {
        HStack(spacing: 8) {
            icon()
            Text(title).font(.titleSmall).lineLimit(lines)
            if let trailing { AbIcon(trailing, size: 20) }
        }
        .foregroundStyle(AbastevoTheme.primary(scheme))
        .padding(.horizontal, 14)
        .padding(.vertical, 10)
        .frame(minHeight: 48)
        .background(AbastevoTheme.cardBackground(scheme), in: Capsule())
        .shadow(color: .black.opacity(0.18), radius: 5, y: 2)
        .contentShape(Capsule())
    }
}

/// Round white button at the edge of the map.
struct MapRoundButton: View {
    @Environment(\.colorScheme) private var scheme
    let icon: String
    let label: String
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            AbIcon(icon)
                .foregroundStyle(AbastevoTheme.primary(scheme))
                .frame(minWidth: 56, minHeight: 56)
                .background(AbastevoTheme.cardBackground(scheme), in: Circle())
                .shadow(color: .black.opacity(0.2), radius: 5, y: 2)
                .contentShape(Circle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(label)
    }
}

/// The sheet with Filters and Download. Its handle hides both (Android `MapBottomControls.kt`).
struct MapBottomControls: View {
    @Environment(\.colorScheme) private var scheme
    let filters: () -> Void
    let downloads: () -> Void
    @State private var expanded = true

    var body: some View {
        VStack(spacing: 0) {
            handle
            if expanded {
                MapEqualRow(spacing: 10) {
                    Button(action: filters) { label("filter_alt", String(localized: "android.map_filters")) }
                        .buttonStyle(.abastevoWideFilled)
                        .accessibilityIdentifier("map.filters")
                    Button(action: downloads) { label("download", String(localized: "android.map_download")) }
                        .buttonStyle(.abastevoWideOutlined)
                        .accessibilityIdentifier("map.downloads")
                }
                .padding(.bottom, 16)
                .transition(.opacity)
            }
        }
        .padding(.horizontal, 16)
        .mapPanel(scheme)
    }

    private func label(_ icon: String, _ title: String) -> some View {
        MapActionLabel(icon: icon, title: title, iconSize: 20).font(.titleSmall).frame(minHeight: 28)
    }

    private var handle: some View {
        Button { set(!expanded) } label: {
            Capsule()
                .fill(AbastevoTheme.primary(scheme).opacity(expanded ? 0.22 : 0.4))
                .frame(width: expanded ? 36 : 48, height: 5)
                .frame(maxWidth: .infinity, minHeight: 48)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .simultaneousGesture(DragGesture(minimumDistance: 24).onEnded { drag in
            if abs(drag.translation.height) > abs(drag.translation.width) { set(drag.translation.height < 0) }
        })
        .accessibilityLabel(expanded ? String(localized: "android.map_actions_hide") : String(localized: "android.map_actions_show"))
        .accessibilityIdentifier("map.actions")
    }

    private func set(_ value: Bool) {
        withAnimation(.spring(duration: 0.35)) { expanded = value }
    }
}

/// Offers the offline map of the opened city's state once (Android `MapRegionSuggestionCard.kt`). Apple Maps keeps it.
struct MapRegionSuggestionCard: View {
    @Environment(\.colorScheme) private var scheme
    let region: String
    let download: () -> Void
    let dismiss: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            Text(String(format: String(localized: "android.map_region_suggestion_no_size"), region))
                .font(.titleSmall)
                .foregroundStyle(AbastevoTheme.primary(scheme))
            Text(String(localized: "map.region.apple_maps"))
                .font(.bodySmall)
                .foregroundStyle(AbastevoTheme.muted(scheme))
                .padding(.top, 2)
            HStack(spacing: 8) {
                Spacer(minLength: 0)
                Button(String(localized: "android.map_region_not_now"), action: dismiss).buttonStyle(.abastevoText)
                    .accessibilityIdentifier("map.region.dismiss")
                Button(String(localized: "android.map_download"), action: download).buttonStyle(.abastevoFilled)
                    .accessibilityIdentifier("map.region.download")
            }
            .padding(.top, 8)
        }
        .padding(.horizontal, 16)
        .padding(.vertical, 12)
        .floatingMapCard(scheme, shadow: 3)
        .overlay {
            RoundedRectangle(cornerRadius: 16, style: .continuous)
                .strokeBorder(AbastevoTheme.divider(scheme))
                .allowsHitTesting(false)
        }
        .padding(.horizontal, 12)
    }
}
