import AnpFuelCore
import SwiftUI

/// B-BR-PR13: where the driver refuelled, by name. Optional, and removed with one tap.
struct RefuelStationField: View {
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var host: AppStateViewModel
    @Binding var stationId: String
    let error: String?
    /// The name of `named`; a saved entry keeps only the ID, and offline it still says that it has a station.
    @State private var name: String?
    @State private var named = ""
    @State private var isChoosing = false
    /// The last chosen city stays for the next opening of the sheet.
    @State private var otherCity: Municipality?

    private var chosen: String {
        if stationId.isEmpty { return String(localized: "android.ledger_entry_station_choose") }
        guard named == stationId, let name else { return String(localized: "android.ledger_entry_station_saved") }
        return StationText.display(name)
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(String(localized: "android.ledger_entry_station")).font(.labelLarge).accessibilityHidden(true)
            Button(chosen) { isChoosing = true }
                .buttonStyle(.abastevoWideOutlined)
                .accessibilityLabel(Text(verbatim: String(localized: "android.ledger_entry_station") + ": " + chosen))
                .accessibilityIdentifier("refuel-station")
            if !stationId.isEmpty {
                Button(String(localized: "android.ledger_entry_station_remove")) { stationId = "" }.buttonStyle(.abastevoText)
            }
            if let error { Text(error).font(.bodySmall).foregroundStyle(AbastevoTheme.error(scheme)) }
        }
        .task(id: stationId) { await readName() }
        .sheet(isPresented: $isChoosing) {
            RefuelStationSheet(host: host, other: $otherCity) { station in
                named = station.id
                name = station.name
                stationId = station.id
                isChoosing = false
            }
        }
    }

    private func readName() async {
        let id = stationId
        guard !id.isEmpty, named != id else { return }
        if let known = host.stations.first(where: { $0.id == id }) {
            (named, name) = (id, known.name)
        } else if let dossier = try? await host.socialReadClient().fetchStationDossier(.canonical(id)), id == stationId {
            (named, name) = (id, dossier.station.name)
        }
    }
}

/// The driver's own city comes first; another one is chosen from the cities of the trip calculator, because a refuel often
/// happens away from home. Without a text the first stations of the city; the server needs two letters to search.
private struct RefuelStationSheet: View {
    private struct Search: Equatable {
        let city: String?
        let text: String
        let attempt: Int
    }

    private static let rows = 20

    @Environment(\.colorScheme) private var scheme
    @ObservedObject var host: AppStateViewModel
    @Binding var other: Municipality?
    let choose: (StationRecord) -> Void
    @State private var cities: [RoadCity]?
    @State private var citiesFailed = false
    @State private var query = ""
    @State private var attempt = 0
    @State private var stations: [StationRecord] = []
    @State private var searching = false
    @State private var failed = false

    private var city: Municipality? { other ?? host.selectedMunicipality }
    private var typed: String { query.trimmingCharacters(in: .whitespacesAndNewlines) }

    var body: some View {
        ContributionSheet(title: String(localized: "android.ledger_entry_station_choose")) {
            RoadCityField(
                title: String(localized: "android.map_city_label"), chosen: city?.displayTitle, id: "refuel-station-city",
                cities: cities, failed: citiesFailed, load: loadCities
            ) { other = municipality($0) }
            if city != nil {
                ContributionSearchField(text: $query)
                found
            }
        }
        .task(id: Search(city: city?.ibgeCode, text: typed, attempt: attempt)) { await search() }
    }

    @ViewBuilder
    private var found: some View {
        if searching {
            ProgressView().frame(maxWidth: .infinity)
        } else if failed {
            Text(String(localized: "android.capture_search_failed")).font(.bodyMedium).foregroundStyle(AbastevoTheme.error(scheme))
            Button(String(localized: "android.driver_hub_retry")) { attempt += 1 }.buttonStyle(.abastevoWideOutlined)
        } else if stations.isEmpty {
            Text(typed.count == 1 ? String(localized: "android.capture_search_short") : String(localized: "android.capture_search_empty"))
                .font(.bodyMedium)
                .foregroundStyle(AbastevoTheme.muted(scheme))
        } else {
            ContributionStationGroup(viewModel: host, stations: stations, distances: [:], select: choose)
        }
    }

    private func search() async {
        stations = []
        failed = false
        searching = false
        let text = StationDossierCodec.normalizedSearch(typed)
        guard let city, typed.isEmpty || !text.isEmpty else { return }
        searching = true
        do {
            if !text.isEmpty { try await Task.sleep(for: .milliseconds(300)) }
            let client = try host.socialReadClient()
            let page = text.isEmpty ? try await client.fetchStations(in: city)
                : try await client.searchStationDirectory(in: city, query: text, pageSize: Self.rows)
            try Task.checkCancellation()
            stations = Array(page.stations.filter { $0.municipalityCode == city.ibgeCode }.prefix(Self.rows))
        } catch {
            // Another text or city took over: its own search says what is happening.
            guard !Task.isCancelled else { return }
            failed = true
        }
        searching = false
    }

    private func municipality(_ chosen: RoadCity) -> Municipality? {
        host.municipalityCatalog.municipality(code: chosen.ibge)
            ?? BrazilianState(rawValue: chosen.uf).map { Municipality(ibgeCode: chosen.ibge, name: chosen.name, state: $0) }
    }

    private func loadCities() {
        citiesFailed = false
        Task {
            let found = (try? await host.roadCosts.repository.cities()) ?? []
            cities = found.isEmpty ? nil : found
            citiesFailed = found.isEmpty
        }
    }
}
