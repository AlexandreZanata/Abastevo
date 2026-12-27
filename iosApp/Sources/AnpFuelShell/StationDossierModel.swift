import SwiftUI
import AnpFuelCore

/// One station: its directory record, its official prices and its community prices. Reloading keeps the page as it is
/// until an answer arrives; `StationPageState` says what a refusal leaves.
@MainActor
final class StationDossierModel: ObservableObject {
    enum IdentityState: Equatable {
        case loading, resolved, unavailable, notFound
    }

    @Published private(set) var page = StationPageState()
    /// Prices saved on the device, for a station whose prices this visit never got from the server.
    @Published private(set) var stored: OfficialPriceRead?
    /// The feed of the city for a fuel that the app does not have open, read for this page only.
    @Published private var otherFuel: (fuel: FuelProduct, price: CachedCommunityItem?)?
    @Published private(set) var isFeedRefused = false
    @Published private(set) var loadedOrigin: String?
    @Published private(set) var loadedSeedId: String?

    private var generation = UUID()

    var identity: StationDossier? { page.dossier }
    var canonicalStation: StationRecord? { page.dossier?.station }
    var community: [FuelProduct: StationDossierCommunityPrice] { page.community }

    var officialRead: OfficialPriceRead? {
        page.official.map { OfficialPriceRead(prices: $0, source: .live) } ?? stored
    }

    var identityState: IdentityState {
        if page.dossier != nil { return .resolved }
        switch page.directory {
        case .loading, .confirmed: return .loading
        case .refused: return .unavailable
        case .notFound: return .notFound
        }
    }

    var priceState: PublicReadState {
        if page.official != nil { return .loaded }
        return page.isLoading ? .loading : .unavailable
    }

    func matches(seed: StationRecord, origin: String) -> Bool {
        loadedSeedId == seed.id && loadedOrigin == origin
    }

    func load(_ seed: StationRecord, on host: AppStateViewModel) async {
        let token = UUID()
        generation = token
        let origin = host.snapshot.apiEnvironment.origin
        if !matches(seed: seed, origin: origin) {
            loadedOrigin = origin
            loadedSeedId = seed.id
            page = StationPageState()
            stored = nil
            otherFuel = nil
        }
        page.reload(at: Date())
        guard let key = StationDossierIdentity.from(seed) else {
            page.refuseDirectory(at: Date())
            return
        }
        var isConfirmed = false
        do {
            let client = try host.socialReadClient()
            let resolved = try await client.fetchStationDossier(key)
            guard active(host, origin: origin, token: token) else { return }
            page.confirm(resolved)
            isConfirmed = true
            let prices = try await client.fetchStationDossierPrices(stationId: resolved.station.id)
            guard active(host, origin: origin, token: token) else { return }
            page.fill(prices)
            stored = nil
            host.publicReadCache.saveStationPrices(
                origin: origin, stationId: resolved.station.id,
                municipalityCode: resolved.station.municipalityCode, prices: prices.official
            )
        } catch {
            guard active(host, origin: origin, token: token) else { return }
            if isConfirmed {
                page.refusePrices(at: Date())
            } else if let error = error as? HttpClientError, case .httpStatus(404, _) = error {
                page.forget()
            } else {
                page.refuseDirectory(at: Date())
            }
            if page.official == nil { stored = savedPrices(seed, key: key, origin: origin, host: host) }
        }
    }

    /// The last saved answer of this server, else the downloaded ANP week matched by CNPJ. Each keeps its date.
    private func savedPrices(
        _ seed: StationRecord, key: StationDossierIdentity, origin: String, host: AppStateViewModel
    ) -> OfficialPriceRead? {
        let station = canonicalStation ?? seed
        if case .canonical = key {
            // The directory answered that this station is not there.
            if page.directory == .notFound { return nil }
            if let cached = host.publicReadCache.stationPrices(origin: origin, stationId: station.id) {
                return OfficialPriceRead(
                    prices: cached.prices.map(\.officialPrice),
                    source: .cached(Date(timeIntervalSince1970: TimeInterval(cached.savedAtEpochSeconds)))
                )
            }
        }
        guard let week = host.anpSurvey.stationWeek else { return nil }
        let rows = host.anpSurvey.stationWeekPrices(cnpj: station.cnpj)
        return rows.isEmpty ? nil : OfficialPriceRead(prices: AnpOfficialRules.officialPrices(rows, week: week), source: .anpDownload(week))
    }

    /// The city feed carries the community price with the reference that votes and reports need, for the same verified
    /// station and fuel only.
    func feedPrice(for fuel: FuelProduct, on host: AppStateViewModel) -> CommunityPriceObservation? {
        guard let station = canonicalStation,
              host.selectedMunicipality?.ibgeCode == station.municipalityCode else { return nil }
        if fuel == host.snapshot.selectedFuel { return host.communityObservation(stationId: station.id, product: fuel) }
        guard let otherFuel, otherFuel.fuel == fuel, let price = otherFuel.price,
              price.isLive(nowEpochSeconds: Int64(Date().timeIntervalSince1970)) else { return nil }
        return price.observation
    }

    /// The feed that the app holds has only its own fuel, so another one of this page is read here, as on Android.
    func loadFeedPrice(for fuel: FuelProduct, on host: AppStateViewModel) async {
        if otherFuel?.fuel != fuel { otherFuel = nil }
        isFeedRefused = false
        guard let station = canonicalStation, fuel != host.snapshot.selectedFuel,
              let city = host.selectedMunicipality, city.ibgeCode == station.municipalityCode else { return }
        do {
            let feed = try await host.socialReadClient().fetchCommunityFeedPage(
                state: city.state, municipalityCode: city.ibgeCode, fuel: fuel, sort: .recent
            )
            guard !Task.isCancelled else { return }
            otherFuel = (fuel, feed.price(of: station.id))
        } catch {
            guard !Task.isCancelled else { return }
            isFeedRefused = true
        }
    }

    private func active(_ host: AppStateViewModel, origin: String, token: UUID) -> Bool {
        !Task.isCancelled && host.snapshot.apiEnvironment.origin == origin && generation == token
    }
}

@MainActor
final class StationCatalogSearchModel: ObservableObject {
    struct Scope: Hashable {
        let origin: String
        let municipalityCode: String?
        let query: String
        let offline: Bool
    }

    @Published private(set) var rows: [StationRecord] = []
    @Published private(set) var cursor: String?
    @Published private(set) var isLoading = false
    @Published private(set) var failure: HttpClientError?
    @Published private(set) var showsLoadedFallback = false
    private var scope: Scope?
    private var generation = UUID()
    private var usedCursors: Set<String> = []
    private let pageSize: Int

    init(pageSize: Int = 20) { self.pageSize = pageSize }

    func cancel() {
        scope = nil
        generation = UUID()
        usedCursors = []
        isLoading = false
        failure = nil
        showsLoadedFallback = false
        cursor = nil
        rows = []
    }

    func isCurrent(_ request: Scope) -> Bool { scope == request }

    func activeScope(for raw: String, on host: AppStateViewModel) -> Scope {
        Scope(
            origin: host.snapshot.apiEnvironment.origin, municipalityCode: host.selectedMunicipality?.ibgeCode,
            query: StationDossierCodec.normalizedSearch(raw), offline: host.isOfflineSimulation
        )
    }

    func load(_ requested: Scope, host: AppStateViewModel, reset: Bool, debounce: Bool = false) async {
        guard !requested.query.isEmpty, let city = host.selectedMunicipality,
              city.ibgeCode == requested.municipalityCode else { return }
        if !reset, scope != requested || isLoading || cursor == nil { return }
        if reset {
            if scope != requested { rows = [] }
            scope = requested
            generation = UUID()
            cursor = nil
            usedCursors = []
        }
        let token = generation
        let continuation = reset ? nil : cursor
        isLoading = true
        failure = nil
        showsLoadedFallback = false
        defer { if generation == token { isLoading = false } }

        do {
            if debounce { try await Task.sleep(for: .milliseconds(300)) }
            guard active(requested, on: host, token: token) else { return }
            let page = try await host.socialReadClient().searchStationDirectory(
                in: city, query: requested.query, cursor: continuation, pageSize: pageSize
            )
            guard active(requested, on: host, token: token) else { return }
            if let next = page.nextCursor, next == continuation || usedCursors.contains(next) {
                throw HttpClientError.httpStatus(400, "station.bad-cursor")
            }
            if let continuation { usedCursors.insert(continuation) }
            var seen = Set(reset ? [] : rows.map(\.id))
            let gained = page.stations.filter { seen.insert($0.id).inserted }
            rows = reset ? gained : rows + gained
            cursor = page.nextCursor
        } catch {
            guard active(requested, on: host, token: token) else { return }
            let http = error as? HttpClientError ?? .unavailable
            failure = http
            if case .httpStatus(400, "station.bad-cursor") = http { cursor = nil }
            if reset, rows.isEmpty, canUseFallback(http) {
                let cached = host.savedDirectory(origin: requested.origin, municipalityCode: city.ibgeCode)
                let available = host.stations.isEmpty ? (cached?.stations ?? []) : host.stations
                rows = Array(available.lazy.filter {
                    $0.municipalityCode == city.ibgeCode && $0.name.localizedStandardContains(requested.query)
                }.prefix(pageSize))
                showsLoadedFallback = !rows.isEmpty
            }
        }
    }

    private func canUseFallback(_ error: HttpClientError) -> Bool {
        switch error {
        case .unavailable: return true
        case .httpStatus(let status, _): return status == 408 || status == 429 || (500...599).contains(status)
        default: return false
        }
    }

    private func active(_ request: Scope, on host: AppStateViewModel, token: UUID) -> Bool {
        !Task.isCancelled && scope == request && generation == token
            && activeScope(for: request.query, on: host) == request
    }
}
