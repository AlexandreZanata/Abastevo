import AnpFuelCore
import SwiftUI

// Shared pieces of the map's cards and panels (Android `StationPanel.kt` and `MapBottomControls.kt`).

/// Takes its content's height up to a limit. Past it only the scrolling child shrinks, so a header and an action bar
/// around it stay in view.
struct BoundedColumn: Layout {
    let limit: CGFloat
    var scrolling = 0

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        let width = proposal.replacingUnspecifiedDimensions().width
        return CGSize(width: width, height: heights(subviews, width: width).reduce(0, +))
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        var top = bounds.minY
        for (view, height) in zip(subviews, heights(subviews, width: bounds.width)) {
            view.place(
                at: CGPoint(x: bounds.minX, y: top), anchor: .topLeading,
                proposal: ProposedViewSize(width: bounds.width, height: height)
            )
            top += height
        }
    }

    private func heights(_ subviews: Subviews, width: CGFloat) -> [CGFloat] {
        var result = subviews.map { $0.sizeThatFits(ProposedViewSize(width: width, height: nil)).height }
        guard result.indices.contains(scrolling) else { return result }
        let fixed = result.reduce(0, +) - result[scrolling]
        result[scrolling] = min(result[scrolling], max(0, limit - fixed))
        return result
    }
}

/// Children side by side with Android's `weight` shares of the row.
struct WeightedRow: Layout {
    let weights: [CGFloat]
    var spacing: CGFloat = 10

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        let width = proposal.replacingUnspecifiedDimensions().width
        let heights = zip(subviews, widths(subviews.count, total: width)).map { view, share in
            view.sizeThatFits(ProposedViewSize(width: share, height: nil)).height
        }
        return CGSize(width: width, height: heights.max() ?? 0)
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        var leading = bounds.minX
        for (view, share) in zip(subviews, widths(subviews.count, total: bounds.width)) {
            view.place(
                at: CGPoint(x: leading, y: bounds.minY), anchor: .topLeading,
                proposal: ProposedViewSize(width: share, height: bounds.height)
            )
            leading += share + spacing
        }
    }

    private func widths(_ count: Int, total: CGFloat) -> [CGFloat] {
        guard count > 0 else { return [] }
        let shares = (0..<count).map { weights.indices.contains($0) ? weights[$0] : 1 }
        let free = max(0, total - spacing * CGFloat(count - 1))
        let sum = shares.reduce(0, +)
        return shares.map { free * $0 / max(sum, 0.001) }
    }
}

extension View {
    /// White panel with rounded top corners over the map.
    func mapPanel(_ scheme: ColorScheme, shadow: CGFloat = 8) -> some View {
        let shape = UnevenRoundedRectangle(topLeadingRadius: 28, topTrailingRadius: 28, style: .continuous)
        return frame(maxWidth: .infinity)
            .background(AbastevoTheme.cardBackground(scheme), in: shape)
            .clipShape(shape)
            .shadow(color: .black.opacity(0.18), radius: shadow, y: -2)
    }

    /// White card that floats over the map.
    func floatingMapCard(_ scheme: ColorScheme, radius: CGFloat = 16, shadow: CGFloat = 5) -> some View {
        let shape = RoundedRectangle(cornerRadius: radius, style: .continuous)
        return background(AbastevoTheme.cardBackground(scheme), in: shape)
            .clipShape(shape)
            .shadow(color: .black.opacity(0.18), radius: shadow, y: 2)
    }
}

/// Icon and label of a panel button. The label keeps one line, as on Android.
struct MapActionLabel: View {
    let icon: String
    let title: String
    var iconSize: CGFloat = 18

    var body: some View {
        HStack(spacing: 8) {
            AbIcon(icon, size: iconSize)
            Text(title).lineLimit(1).minimumScaleFactor(0.7)
        }
        .padding(.horizontal, -8)
        .frame(maxWidth: .infinity)
    }
}

/// Android's square 48 dp outlined icon button.
struct OutlinedIconButton: View {
    @Environment(\.colorScheme) private var scheme
    @Environment(\.isEnabled) private var isEnabled
    let icon: String
    let label: String
    let action: () -> Void

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: 12, style: .continuous)
        Button(action: action) {
            AbIcon(icon, size: 20)
                .foregroundStyle(AbastevoTheme.primary(scheme))
                .frame(minWidth: 48, minHeight: 48)
                .overlay { shape.strokeBorder(AbastevoTheme.primary(scheme), lineWidth: 1.5) }
                .contentShape(shape)
        }
        .buttonStyle(.plain)
        .opacity(isEnabled ? 1 : 0.45)
        .accessibilityLabel(label)
    }
}

/// Icon alone in a 48 pt target, as Android's `IconButton`.
struct PlainIconButton: View {
    @Environment(\.colorScheme) private var scheme
    let icon: String
    let label: String
    var tint: Color?
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            AbIcon(icon)
                .foregroundStyle(tint ?? AbastevoTheme.primary(scheme))
                .frame(minWidth: 48, minHeight: 48)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(label)
    }
}

/// Title and close button at the top of a bottom sheet.
struct MapSheetHeader: View {
    let title: String
    var font: Font = .titleLarge
    var closeLabel = String(localized: "android.action_dismiss")
    var closeIdentifier = ""
    let close: () -> Void

    var body: some View {
        HStack(spacing: 8) {
            Text(title)
                .font(font)
                .frame(maxWidth: .infinity, alignment: .leading)
                .accessibilityAddTraits(.isHeader)
            PlainIconButton(icon: "close", label: closeLabel, action: close)
                .accessibilityIdentifier(closeIdentifier)
        }
        .padding(.leading, 24)
        .padding(.trailing, 12)
        .padding(.top, 16)
    }
}

// MARK: - Station panel

enum StationPanelTab: Int, CaseIterable {
    case prices, place, source

    var title: String {
        switch self {
        case .prices: return String(localized: "android.station_tab_prices")
        case .place: return String(localized: "android.station_tab_place")
        case .source: return String(localized: "android.station_tab_source")
        }
    }

    var icon: String {
        switch self {
        case .prices: return "local_offer"
        case .place: return "location_on"
        case .source: return "info"
        }
    }
}

/// One outlined pill whose selected segment is filled black.
struct StationPanelTabs: View {
    @Environment(\.colorScheme) private var scheme
    @Binding var selection: StationPanelTab
    let compact: Bool

    var body: some View {
        WeightedRow(weights: [1, 1, 1], spacing: 4) {
            ForEach(StationPanelTab.allCases, id: \.self) { tab in segment(tab) }
        }
        .padding(4)
        .overlay { Capsule().strokeBorder(AbastevoTheme.divider(scheme)).allowsHitTesting(false) }
        .accessibilityElement(children: .contain)
        .accessibilityLabel(String(localized: "android.station_details"))
    }

    private func segment(_ tab: StationPanelTab) -> some View {
        let active = tab == selection
        return Button {
            IosHaptics.lightTap()
            withAnimation(.easeOut(duration: 0.15)) { selection = tab }
        } label: {
            HStack(spacing: 6) {
                if !compact { AbIcon(tab.icon, size: 18) }
                Text(tab.title).font(.labelLarge).lineLimit(1).minimumScaleFactor(0.7)
            }
            .foregroundStyle(active ? AbastevoTheme.onPrimary(scheme) : AbastevoTheme.muted(scheme))
            .padding(.horizontal, 6)
            .frame(maxWidth: .infinity, minHeight: 44)
            .background(active ? AbastevoTheme.primary(scheme) : .clear, in: Capsule())
            .contentShape(Capsule())
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(active ? .isSelected : [])
    }
}

struct StationPanelFavorite {
    let isSaved: Bool
    let isEnabled: Bool
    let toggle: () -> Void
}

/// Frame of the fuel and charging panels: handle, header, scrolling content and a fixed action bar. The exposed part
/// of the map stays interactive.
struct StationPanelFrame<Content: View, Actions: View>: View {
    @Environment(\.colorScheme) private var scheme
    let title: String
    let subtitle: String
    let limit: CGFloat
    let compact: Bool
    /// A station without a position has nothing to show on the map, so its panel stays open.
    let routable: Bool
    @Binding var expanded: Bool
    let tab: StationPanelTab
    var favorite: StationPanelFavorite?
    let close: () -> Void
    @ViewBuilder let content: () -> Content
    @ViewBuilder let actions: () -> Actions

    private struct Position: Equatable {
        let expanded: Bool
        let tab: StationPanelTab
    }

    var body: some View {
        BoundedColumn(limit: limit, scrolling: 1) {
            header
            scroll
            HStack(spacing: 10, content: actions).padding(.vertical, 12)
        }
        .padding(.horizontal, 16)
        .accessibilityElement(children: .contain)
        .accessibilityAction(.escape) {
            if expanded, routable { setExpanded(false) } else { close() }
        }
    }

    private var scroll: some View {
        ScrollViewReader { reader in
            ScrollView {
                VStack(alignment: .leading, spacing: 8, content: content)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .id("panel.top")
            }
            .scrollBounceBehavior(.basedOnSize)
            .onChange(of: Position(expanded: expanded, tab: tab)) { _, _ in reader.scrollTo("panel.top", anchor: .top) }
        }
    }

    private var header: some View {
        VStack(spacing: 0) {
            Capsule()
                .fill(AbastevoTheme.divider(scheme))
                .frame(width: 36, height: 4)
                .padding(.top, 10)
                .padding(.bottom, 4)
                .accessibilityHidden(true)
            HStack(alignment: .top, spacing: 0) {
                titles
                if let favorite { favoriteButton(favorite) }
                if compact || expanded {
                    PlainIconButton(
                        icon: expanded ? "expand_more" : "expand_less",
                        label: expanded ? String(localized: "android.station_collapse") : String(localized: "android.station_expand")
                    ) { setExpanded(!expanded) }
                }
                PlainIconButton(icon: "close", label: String(localized: "android.feed_close"), action: close)
            }
        }
        .contentShape(Rectangle())
        .simultaneousGesture(DragGesture(minimumDistance: 24).onEnded(dragged))
    }

    private var titles: some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(title)
                .font(.titleLarge)
                .foregroundStyle(AbastevoTheme.primary(scheme))
                .lineLimit(compact ? 1 : 2)
                .accessibilityAddTraits(.isHeader)
            Text(subtitle)
                .font(.bodyMedium)
                .foregroundStyle(AbastevoTheme.muted(scheme))
                .lineLimit(compact ? 2 : 1)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(.top, 6)
        .padding(.trailing, 4)
        .padding(.bottom, 4)
    }

    private func favoriteButton(_ favorite: StationPanelFavorite) -> some View {
        PlainIconButton(
            icon: favorite.isSaved ? "bookmark" : "bookmark_border",
            label: favorite.isSaved
                ? String(localized: "android.map25_favorite_remove") : String(localized: "android.map25_favorite_add"),
            tint: favorite.isSaved ? AbastevoTheme.accent(scheme) : nil, action: favorite.toggle
        )
        .disabled(!favorite.isEnabled)
        .opacity(favorite.isEnabled ? 1 : 0.38)
        .accessibilityIdentifier("map.sheet.favorite")
    }

    private func dragged(_ drag: DragGesture.Value) {
        let height = drag.translation.height
        guard abs(height) > abs(drag.translation.width) else { return }
        if height < 0 {
            setExpanded(true)
        } else if expanded {
            setExpanded(false)
        } else {
            close()
        }
    }

    private func setExpanded(_ value: Bool) {
        withAnimation(.easeOut(duration: 0.2)) { expanded = value }
    }
}

/// The price block of every state, in one outlined container, so a missing price keeps the same alignment.
struct StationPriceHero: View {
    @Environment(\.colorScheme) private var scheme

    struct Quote: Equatable {
        let amount: String
        let unit: String
        let condition: String
        var conditional = false
        let date: String
    }

    let caption: String
    let quote: Quote?
    /// Shown in place of a price.
    let message: String

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(caption).font(.labelLarge).foregroundStyle(AbastevoTheme.muted(scheme))
            if let quote {
                price(quote)
                FlowRow(spacing: 8, lineSpacing: 2) {
                    Text(quote.condition)
                        .font(.labelMedium)
                        .foregroundStyle(quote.conditional ? warning : AbastevoTheme.muted(scheme))
                    Text(quote.date).font(.bodySmall).foregroundStyle(AbastevoTheme.muted(scheme))
                }
            } else {
                HStack(spacing: 10) {
                    AbIcon("info", size: 20).foregroundStyle(AbastevoTheme.muted(scheme))
                    Text(message).font(.bodyLarge).foregroundStyle(AbastevoTheme.primary(scheme))
                }
                .padding(.vertical, 4)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(.horizontal, 16)
        .padding(.vertical, 12)
        .overlay {
            RoundedRectangle(cornerRadius: 16, style: .continuous)
                .strokeBorder(AbastevoTheme.divider(scheme))
                .allowsHitTesting(false)
        }
        .padding(.top, 4)
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(.updatesFrequently)
        .accessibilityIdentifier("map.sheet.price")
    }

    private var warning: Color { scheme == .dark ? AbastevoTheme.warningDark : AbastevoTheme.warningLight }

    private func price(_ quote: Quote) -> some View {
        let unit: Text = Text(verbatim: " / " + quote.unit).font(.titleMedium).foregroundStyle(AbastevoTheme.muted(scheme))
        let amount: Text = Text(verbatim: quote.amount).font(.headlineMedium).foregroundStyle(AbastevoTheme.primary(scheme))
        return (amount + unit).monospacedDigit().fixedSize(horizontal: false, vertical: true)
    }
}

/// ANP or community, as two chips.
struct StationSourceChips: View {
    @Environment(\.colorScheme) private var scheme
    @Binding var source: MapStationSource
    var showsLabel = false

    var body: some View {
        FlowRow(spacing: 8, lineSpacing: 4) {
            if showsLabel {
                Text(String(localized: "android.map_filter_source"))
                    .font(.labelLarge)
                    .foregroundStyle(AbastevoTheme.muted(scheme))
                    .padding(.trailing, 4)
                    .frame(minHeight: 48)
                    .accessibilityHidden(true)
            }
            MapChip(title: MapStationSource.anp.title, isSelected: source == .anp) { source = .anp }
            MapChip(title: MapStationSource.community.title, isSelected: source == .community) { source = .community }
        }
        .accessibilityElement(children: .contain)
        .accessibilityLabel(String(localized: "android.map_filter_source"))
    }
}

extension MapStationSource {
    var title: String {
        self == .anp ? String(localized: "android.map_source_anp") : String(localized: "android.map_source_community")
    }
}

/// Address, details and the way to another station (Android `PlaceTab`).
struct StationPlaceTab: View {
    @Environment(\.colorScheme) private var scheme
    let address: StationText.Address?
    /// Legal name, distance and how sure the position is.
    let details: [String]
    let openList: (() -> Void)?

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack(alignment: .top, spacing: 12) {
                AbIcon("location_on", size: 20)
                    .foregroundStyle(AbastevoTheme.muted(scheme))
                    .padding(.top, 2)
                VStack(alignment: .leading, spacing: 2) {
                    Text(address?.street ?? String(localized: "android.station_missing_address"))
                        .font(.bodyLarge)
                        .foregroundStyle(AbastevoTheme.primary(scheme))
                    if let locality = address?.locality {
                        Text(locality).font(.bodyMedium).foregroundStyle(AbastevoTheme.muted(scheme))
                    }
                    VStack(alignment: .leading, spacing: 2) {
                        ForEach(details, id: \.self) { Text($0) }
                    }
                    .font(.bodySmall)
                    .foregroundStyle(AbastevoTheme.muted(scheme))
                    .padding(.top, 6)
                }
            }
            if let openList {
                Button(String(localized: "android.vehicle_select_station"), action: openList)
                    .buttonStyle(.abastevoWideOutlined)
            }
        }
        .padding(.bottom, 4)
    }
}

/// The fixed bar: details and directions, or two icons and directions once the details are open.
struct StationPanelActions: View {
    let compact: Bool
    let expanded: Bool
    let canRoute: Bool
    var canReport = true
    let reportLabel: String
    let expand: () -> Void
    let report: () -> Void
    let profile: () -> Void
    let route: () -> Void

    var body: some View {
        if expanded {
            OutlinedIconButton(icon: "edit", label: reportLabel, action: report)
                .disabled(!canReport)
                .accessibilityIdentifier("map.sheet.report")
            OutlinedIconButton(icon: "storefront_outlined", label: String(localized: "android.map_sheet_profile"), action: profile)
                .accessibilityIdentifier("map.sheet.profile")
            directions
        } else if compact {
            directions
        } else {
            WeightedRow(weights: [0.42, 0.58]) {
                Button(action: expand) {
                    MapActionLabel(icon: "expand_less", title: String(localized: "android.station_details"))
                }
                .buttonStyle(.abastevoWideOutlined)
                .accessibilityIdentifier("map.sheet.expand")
                directions
            }
        }
    }

    private var directions: some View {
        Button(action: route) {
            MapActionLabel(icon: "navigation", title: String(localized: "android.station_directions"))
        }
        .buttonStyle(.abastevoWideFilled)
        .disabled(!canRoute)
        .accessibilityIdentifier("map.sheet.route")
    }
}
