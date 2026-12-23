import AnpFuelCore
import MapKit
import SwiftUI

/// Toll pins of a map. They are never grouped with stations and never show a price (B-BR-MAP-TOLL-01).
/// Without `select` a pin only marks its place, as while driving.
struct MapTollMarkers: MapContent {
    let tolls: [Toll]
    var selected: String?
    var select: ((Toll) -> Void)?

    var body: some MapContent {
        ForEach(tolls) { toll in
            Annotation(
                RoadCostText.name(toll),
                coordinate: CLLocationCoordinate2D(latitude: toll.latitude, longitude: toll.longitude)
            ) {
                MapTollPin(toll: toll, isSelected: toll.id == selected, select: select)
            }
        }
        .annotationTitles(.hidden)
    }
}

private struct MapTollPin: View {
    let toll: Toll
    let isSelected: Bool
    let select: ((Toll) -> Void)?

    var body: some View {
        if let select {
            Button { select(toll) } label: {
                symbol.frame(minWidth: 44, minHeight: 44).contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel(name)
            .accessibilityAddTraits(isSelected ? .isSelected : [])
            .accessibilityIdentifier("map-toll-" + toll.id)
        } else {
            symbol.accessibilityElement().accessibilityLabel(name)
        }
    }

    private var symbol: some View { TollSymbol(kind: toll.kind, isSelected: isSelected, side: isSelected ? 44 : 30) }

    private var name: Text { Text(verbatim: RoadCostText.name(toll) + ", " + RoadCostText.kind(toll.kind)) }
}

private struct TollLayer: ViewModifier {
    @ObservedObject var tolls: MapTollsModel
    let isActive: Bool

    func body(content: Content) -> some View {
        content
            .background {
                GeometryReader { place in
                    Color.clear.onChange(of: place.size.width, initial: true) { _, width in
                        if isActive { tolls.width = width }
                    }
                }
            }
            .onChange(of: isActive) { _, active in if !active { tolls.clearSelection() } }
            .sheet(item: Binding(get: { isActive ? tolls.state.selection : nil }, set: { if $0 == nil { tolls.clearSelection() } })) {
                TollDetailSheet(selection: $0) { tolls.clearSelection() }.abastevoDefaults()
            }
    }
}

extension View {
    /// Goes on a map with `MapTollMarkers`: opens the sheet of the tapped toll and measures the map for its zoom.
    /// Only the map in front is active, because two pages cannot open the same sheet.
    func tollLayer(_ tolls: MapTollsModel, isActive: Bool = true) -> some View {
        modifier(TollLayer(tolls: tolls, isActive: isActive))
    }
}

/// The toll choice of the map filters. The choice counts when the filters are applied.
struct MapTollChip: View {
    @Environment(\.colorScheme) private var scheme
    @Binding var isOn: Bool

    var body: some View {
        Button { isOn.toggle() } label: {
            HStack(spacing: 8) {
                TollSymbol(kind: .plaza, side: 20)
                Text(String(localized: "android.road_tolls")).font(.labelLarge)
            }
            .foregroundStyle(isOn ? AbastevoTheme.onPrimary(scheme) : AbastevoTheme.muted(scheme))
            .padding(.horizontal, 16)
            .frame(minHeight: 48)
            .background(isOn ? AbastevoTheme.primary(scheme) : .clear, in: Capsule())
            .overlay { if !isOn { Capsule().strokeBorder(AbastevoTheme.outline(scheme)) } }
            .contentShape(Capsule())
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(isOn ? .isSelected : [])
        .accessibilityIdentifier("map-filter-tolls")
    }
}
