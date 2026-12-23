import SwiftUI
import AnpFuelCore

@MainActor
struct StationDirectorySourcesCard: View {
    let dossier: StationDossier

    var body: some View {
        StationSectionCard(title: String(localized: "station.dossier.registry_title")) {
            Text(dossier.station.pinTier.localizedLabel).font(.bodyMedium)
            if let cnpj = BrazilianCNPJ.normalized(dossier.station.cnpj) {
                Text(String(localized: "station.price.tax_id", defaultValue: "CNPJ: \(cnpj)"))
                    .font(.bodyMedium)
            }
            if let legalName = dossier.secondaryLegalName {
                Text(String(localized: "station.dossier.legal_name", defaultValue: "Legal name: \(legalName)"))
                    .font(.bodyMedium)
            }
            if let source = dossier.addressSource {
                Text(String(localized: "station.dossier.address_source", defaultValue: "Address source: \(addressSourceLabel(source))"))
                    .font(.bodySmall)
                if source.isApproximate && !dossier.station.address.isEmpty {
                    Text(String(localized: "android.server_station_approximate_address"))
                        .font(.bodySmall)
                        .foregroundStyle(.secondary)
                }
            }
            if let official = dossier.officialAnchor {
                SourceTrustBadge(isOfficial: true, label: String(localized: "station.dossier.official_registry"))
                Text(registrySourceLabel(official.source)).font(.bodyMedium)
                if let date = official.finishedDate {
                    Text(String(localized: "station.dossier.registry_as_of", defaultValue: "Registry snapshot: \(date.formatted(date: .abbreviated, time: .omitted))"))
                        .font(.bodySmall)
                        .foregroundStyle(.secondary)
                }
            } else {
                Text(String(localized: "station.dossier.registry_unknown"))
                    .font(.bodySmall)
                    .foregroundStyle(.secondary)
            }
        }
    }

    private func addressSourceLabel(_ source: StationDossierAddressSource) -> String {
        switch source {
        case .anp: return String(localized: "station.dossier.source.anp")
        case .rfb: return String(localized: "station.dossier.source.rfb")
        case .osm: return String(localized: "station.dossier.source.osm")
        case .cnefe: return String(localized: "station.dossier.source.cnefe")
        case .municipality: return String(localized: "station.dossier.source.municipality")
        }
    }

    private func registrySourceLabel(_ source: String) -> String {
        switch source {
        case "registry-csv": return String(localized: "station.dossier.source.registry_csv")
        case "registry-api": return String(localized: "station.dossier.source.registry_api")
        case "dou": return String(localized: "station.dossier.source.dou")
        default: return String(localized: "station.dossier.source.unknown")
        }
    }
}

/// "Do you manage this station?" on the brand navy, and the guide it opens (Android `StationOwnerCard`).
struct StationOwnerCard: View {
    @Environment(\.colorScheme) private var scheme
    @State private var showsGuide = false

    private static let navy = Color(red: 0.043, green: 0.094, blue: 0.286)
    private static let navyLifted = Color(red: 0.129, green: 0.2, blue: 0.502)
    private static let muted = Color(red: 0.827, green: 0.855, blue: 0.941)

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            AbIcon("business", size: 22)
                .foregroundStyle(Self.navy)
                .padding(11)
                .background(.white, in: Circle())
            Text(String(localized: "android.station_page_owner_title"))
                .font(.titleLarge)
                .accessibilityAddTraits(.isHeader)
            Text(String(localized: "android.station_page_owner_copy"))
                .font(.bodyMedium)
                .foregroundStyle(Self.muted)
            Button { showsGuide = true } label: {
                Text(String(localized: "android.station_page_owner_action")).frame(maxWidth: .infinity)
            }
            .buttonStyle(.abastevoOnHero)
        }
        .foregroundStyle(.white)
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(24)
        .background(scheme == .dark ? Self.navyLifted : Self.navy, in: RoundedRectangle(cornerRadius: 20, style: .continuous))
        .sheet(isPresented: $showsGuide) { StationOwnerGuide() }
    }
}

private struct StationOwnerGuide: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        NavigationStack {
            CardPage(spacing: 16) {
                Text(String(localized: "android.station_page_guide_intro"))
                Text(String(localized: "android.station_page_guide_account"))
                Text(String(localized: "android.station_page_guide_authority"))
                Text(String(localized: "android.station_page_guide_review"))
                Text(String(localized: "android.station_page_guide_beta"))
                Text(String(localized: "android.station_profile_representation_note"))
                    .font(.bodySmall)
                    .foregroundStyle(AbastevoTheme.muted(scheme))
            }
            .font(.bodyMedium)
            .rootPageTitle(String(localized: "android.station_page_guide_title"))
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    PageBackButton { dismiss() }
                }
            }
        }
        .presentationDetents([.medium, .large])
    }
}

@MainActor
struct StationLinkedPlacesCard: View {
    let app: AppStateViewModel
    @ObservedObject var evCatalog: EvCatalogModel
    let stationId: String
    @State private var selectedPlace: ChargingPlace?

    var body: some View {
        let places = evCatalog.places.filter {
            $0.linkedStationId?.caseInsensitiveCompare(stationId) == .orderedSame
        }
        if !places.isEmpty {
            StationSectionCard(title: String(localized: "android.station_linked_chargers")) {
                ForEach(places) { place in
                    Button { selectedPlace = place } label: {
                        VStack(alignment: .leading, spacing: 0) {
                            Text(place.name.isEmpty ? String(localized: "android.charging_place_unnamed") : place.name)
                            if place.confidence == .twoSource {
                                Text(String(localized: "android.charging_place_two_sources")).font(.labelMedium)
                            }
                        }
                    }
                    .buttonStyle(.abastevoWideOutlined)
                }
            }
            .sheet(item: $selectedPlace) { place in
                EvPlaceDetailSheet(app: app, place: place, snapshot: evCatalog.snapshot)
            }
        }
    }
}
