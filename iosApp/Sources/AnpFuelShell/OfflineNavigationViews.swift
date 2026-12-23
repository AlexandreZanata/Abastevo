import SwiftUI
import AnpFuelCore

/// Android's `MapDownloadsScreen.kt` for the iPhone (B-BR-IOS-01): turn-by-turn navigation without a
/// connection uses the offline maps the user downloads in Apple Maps (iOS 17+). The app never
/// downloads its own regional packages or claims offline availability it
/// cannot verify; it hands a routable station to Apple Maps.
public struct MapDownloadsSheetView: View {
    @Environment(\.colorScheme) private var scheme
    @Environment(\.dismiss) private var dismiss
    @ObservedObject var viewModel: AppStateViewModel

    public init(viewModel: AppStateViewModel) {
        self.viewModel = viewModel
    }

    /// Opens Apple Maps on the selected city so the user can download it.
    static func appleMapsURL(for municipality: Municipality?) -> URL? {
        guard let municipality else { return URL(string: "https://maps.apple.com/") }
        var components = URLComponents(string: "https://maps.apple.com/")
        components?.queryItems = [URLQueryItem(name: "q", value: "\(municipality.name), \(municipality.state.rawValue), Brasil")]
        return components?.url
    }

    public var body: some View {
        NavigationStack {
            CardPage(spacing: 16) {
                header
                DownloadCard {
                    status
                    steps
                    if let url = Self.appleMapsURL(for: viewModel.selectedMunicipality) {
                        Link(destination: url) {
                            MapActionLabel(
                                icon: "open_in_new",
                                title: String(localized: "map.offline.open_city", defaultValue: "Open \(viewModel.municipalityLabel) in Apple Maps"),
                                iconSize: 20
                            )
                        }
                        .buttonStyle(.abastevoWideFilled)
                        .accessibilityIdentifier("map.downloads.open")
                    }
                }
                Button(String(localized: "android.map_downloads_ok")) { dismiss() }
                    .buttonStyle(.abastevoWideFilled)
                    .accessibilityIdentifier("map.downloads.done")
            }
            .rootPageTitle(String(localized: "android.map_downloads"))
            .lightsTab(.map)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    PageBackButton { dismiss() }
                }
            }
        }
    }

    private var header: some View {
        HStack(spacing: 14) {
            AbIcon("map")
                .frame(width: 52, height: 52)
                .background(scheme == .dark ? Color(hex: 0x2F3033) : AbastevoTheme.paper, in: Circle())
            VStack(alignment: .leading, spacing: 2) {
                Text(viewModel.municipalityLabel).font(.titleLarge).accessibilityAddTraits(.isHeader)
                Text(String(localized: "android.map_downloads_subtitle")).font(.bodyMedium).foregroundStyle(.secondary)
            }
        }
    }

    /// Android says here which package works offline. The iPhone has none of its own.
    private var status: some View {
        HStack(alignment: .top, spacing: 12) {
            AbIcon("sd_storage").foregroundStyle(AbastevoTheme.muted(scheme))
            VStack(alignment: .leading, spacing: 2) {
                Text(String(localized: "map.offline.unavailable")).font(.titleMedium)
                Text(String(localized: "map.offline.description")).font(.bodySmall).foregroundStyle(.secondary)
            }
        }
    }

    private var steps: some View {
        VStack(alignment: .leading, spacing: 12) {
            Label(String(localized: "map.offline.open_city_instruction"), systemImage: "1.circle")
            Label(String(localized: "map.offline.apple_maps"), systemImage: "2.circle")
            Label(String(localized: "map.offline.download_area"), systemImage: "3.circle")
            Label(String(localized: "map.offline.station_instruction"), systemImage: "4.circle")
        }
        .font(.bodyMedium)
    }
}

/// Android's download card: white, with larger corners than the other cards.
private struct DownloadCard<Content: View>: View {
    @Environment(\.colorScheme) private var scheme
    @ViewBuilder let content: () -> Content

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: 24, style: .continuous)
        VStack(alignment: .leading, spacing: 12, content: content)
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(16)
            .background(AbastevoTheme.cardBackground(scheme), in: shape)
            .overlay { shape.strokeBorder(AbastevoTheme.divider(scheme)) }
    }
}
