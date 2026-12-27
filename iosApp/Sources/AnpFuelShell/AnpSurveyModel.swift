import Foundation
import Combine
import UserNotifications
import AnpFuelCore

/// ANP survey weeks, downloads, active week, city averages, history and local
/// price-drop alerts. Android references: `WeekPickerViewModel`,
/// `ActiveSurveyWeekViewModel`, `HomeViewModel.refresh`, `HistoryViewModel`,
/// `SyncWorker` / `AutoDownloadLatestWeekUseCase` and `EvaluatePriceDropAlertsUseCase`.
@MainActor
public final class AnpSurveyModel: ObservableObject {
    public enum Notice: Equatable {
        case updated(String)
        case partial(String)
        case verifiedNoNewWeek(AnpSurveyWeekRef, Int64)
        case completed
        case alreadyDownloaded(String)
    }

    @Published public private(set) var catalog: [AnpSurveyCatalogEntry] = []
    @Published public private(set) var isLoadingCatalog = false
    @Published public private(set) var catalogError: String?
    @Published public private(set) var manifests: [AnpWeekManifest] = []
    @Published public private(set) var syncingWeekId: String?
    @Published public private(set) var isCheckingLatest = false
    @Published public private(set) var progress: AnpDownloadProgress?
    @Published public private(set) var syncError: String?
    @Published private(set) var manualSyncNeedsRetry = false
    @Published public private(set) var notice: Notice?
    @Published public private(set) var displayWeek: AnpSurveyWeekRef?
    @Published public private(set) var cityAverages: [AnpMunicipalityAverage] = []
    @Published public private(set) var cityAvailability: AnpCityAvailability?
    /// The stations of `displayWeek`. Costs and alerts never mix two weeks.
    @Published public private(set) var displayStations: [AnpStationWeekPrice] = []
    /// B-BR-APP-SURVEY-04: the station prices may be of another week than the averages, before or after it.
    @Published private(set) var stationWeek: AnpSurveyWeekRef?
    /// The stations of `stationWeek`, for the list and the station pages.
    @Published private(set) var listedStations: [AnpStationWeekPrice] = []
    /// B-BR-APP-SURVEY-05. The last answer stays while a sync runs: only its end says whether the file can be used.
    @Published private(set) var newerWeek: NewerSurveyWeek?
    @Published private(set) var syncErrorIsRefusal = false
    /// B-BR-APP-SURVEY-07: the averages of `newerWeek` by the server, beside `cityAverages`. Empty while there is none.
    @Published private(set) var serverAverages: [AnpMunicipalityAverage] = []
    @Published public private(set) var weekLabel = String(localized: "anp.survey")
    @Published public private(set) var lastCatalogCheck: Date?
    @Published public private(set) var verification: AnpManualVerification?

    let service: AnpSurveyService
    private weak var host: AppStateViewModel?
    private var pendingDetail: (week: AnpSurveyWeekRef, city: Municipality, explicit: Bool)?
    private var syncTask: Task<Bool, Never>?
    private var activeSync: UUID?
    private var noticeExpiry: Task<Void, Never>?
    @Published private(set) var readingStations = false
    private var stationsLoad: Task<Void, Never>?
    private var isEvaluatingPriceDrops = false
    private var askedForNewerWeek = false
    private struct ServerQuestion: Equatable {
        let week: AnpSurveyWeekRef
        let city: Municipality
    }
    /// The last answer of the server, so coming back to Explore does not ask again.
    private var serverAnswer: (question: ServerQuestion, averages: [AnpMunicipalityAverage])?
    private var serverRead: (question: ServerQuestion, task: Task<Void, Never>)?
    /// B-BR-FIRST-01: the first survey, as every screen that waits for it sees it.
    @Published private(set) var firstSurvey = FirstSurveyState()
    private(set) lazy var firstRun = FirstSurveyDownload(FirstSurveyDownload.Source(
        discover: { [weak self] in try await self?.firstCatalog() ?? [] },
        startsAlone: { [weak self] in self?.preferences.autoDownloadLatest == true },
        importWeek: { [weak self] entry in try await self?.importForSetup(entry) },
        describe: { ($0 as? SetupFailure)?.message ?? AnpSurveyModel.message(for: $0) }
    )) { [weak self] state in self?.firstSurvey = state }

    private struct SetupFailure: Error { let message: String }

    init(service: AnpSurveyService = AnpSurveyService()) {
        self.service = service
    }

    func attach(_ host: AppStateViewModel) {
        self.host = host
        reloadLocal()
    }

    // MARK: - Derived state

    public var isSyncing: Bool { syncingWeekId != nil || isCheckingLatest }

    /// The week being downloaded for the first time. Checking a kept week, or adding its stations, needs no dialog.
    var newWeekInTransfer: AnpSurveyWeekRef? {
        guard let syncingWeekId, !manifests.contains(where: { $0.week.id == syncingWeekId }) else { return nil }
        return catalog.first { $0.week.id == syncingWeekId }?.week
    }

    public var latestDownloadedWeek: AnpSurveyWeekRef? { AnpOfficialRules.latestWeek(manifests) }

    public var readiness: AnpDataReadiness {
        AnpOfficialRules.readiness(manifests: manifests, scope: host?.selectedMunicipality?.state, todayIso: AnpCalendar.localTodayIso())
    }

    public var isStale: Bool { readiness == .stale }

    public var isDisplayingLatest: Bool { displayWeek != nil && displayWeek == latestDownloadedWeek }

    var isLatestAvailable: Bool {
        isDisplayingLatest && (catalog.first == nil || catalog.first?.week == displayWeek)
    }

    var latestIsStale: Bool {
        guard isLatestAvailable, let displayWeek else { return false }
        return AnpOfficialRules.isStale(weekEndIso: displayWeek.endIso, todayIso: AnpCalendar.localTodayIso())
    }

    public var isStaleVerified: Bool {
        latestIsStale && verification?.applies(
            displayed: displayWeek, imported: latestDownloadedWeek, listed: catalog.first?.week,
            now: Int64(Date().timeIntervalSince1970)
        ) == true
    }

    /// The week of what a screen shows. Only the averages say whether it is the latest one.
    func accessibilityLabel(week: AnpSurveyWeekRef) -> String {
        let format: String
        if week != displayWeek {
            format = String(localized: "android.a11y_survey_week_chip")
        } else if latestIsStale {
            format = String(localized: "android.a11y_survey_week_chip_stale_latest")
        } else if isLatestAvailable {
            format = String(localized: "android.a11y_survey_week_chip_latest")
        } else {
            format = String(localized: "android.a11y_survey_week_chip")
        }
        return String(format: format, AnpWeekText.range(week))
    }

    public var displayManifest: AnpWeekManifest? {
        guard let displayWeek else { return nil }
        return manifests.first { $0.week == displayWeek }
    }

    private var stationManifest: AnpWeekManifest? { manifests.first { $0.week == stationWeek } }

    /// The week whose stations did not come yet, while the list shows the ones before it.
    var awaitedWeek: AnpSurveyWeekRef? {
        guard let displayWeek, let stationWeek, displayWeek.endIso > stationWeek.endIso else { return nil }
        return displayWeek
    }

    /// The week that the map shows and asks the server for.
    var mapWeek: AnpSurveyWeekRef? { AnpOfficialRules.mapWeek(activeWeekId: activeWeekId, manifests: manifests) }

    public var activeWeekId: String { host?.snapshot.selectedWeekId ?? "" }

    /// The chosen week is on the device; its averages may still be missing.
    func isInUse(_ week: AnpSurveyWeekRef) -> Bool {
        displayWeek == week || (activeWeekId == week.id && manifests.contains { $0.week == week })
    }

    /// Choosing the newest week that can be shown goes on following the survey: ANP may list a later one that has only
    /// its stations, or whose averages cannot be used.
    private func isNewestUsable(_ week: AnpSurveyWeekRef) -> Bool {
        guard let newest = catalog.first(where: { $0.summaryUrl.map { !service.store.wasRefused($0) } == true }) else { return true }
        return newest.week <= week
    }

    public func manifest(for entry: AnpSurveyCatalogEntry) -> AnpWeekManifest? {
        manifests.first { $0.week == entry.week }
    }

    private var followsLatest: Bool {
        AnpOfficialRules.followsLatest(host?.snapshot.followsLatestSurvey, selected: activeWeekId, latest: latestDownloadedWeek)
    }

    public var storedBytes: Int64 { manifests.reduce(0) { $0 + $1.storedBytes } }

    /// Official station prices of `stationWeek`, matched by CNPJ.
    public func stationWeekPrices(cnpj: String) -> [AnpStationWeekPrice] {
        guard let stationWeek else { return [] }
        return AnpOfficialRules.stationPrices(rows: AnpWeekRows(week: stationWeek, averages: [], stations: listedStations), cnpj: cnpj)
    }

    // MARK: - Local data

    func reloadLocal() {
        manifests = service.store.manifests()
        let state = service.store.loadState()
        lastCatalogCheck = state.lastCatalogCheckEpochSeconds.map { Date(timeIntervalSince1970: TimeInterval($0)) }
        verification = state.verification
        displayWeek = AnpOfficialRules.displayWeek(activeWeekId: activeWeekId, manifests: manifests)
        // Without the stations of every week, the station page belongs to the week of the averages.
        stationWeek = preferences.syncStations
            ? AnpOfficialRules.stationWeek(activeWeekId: activeWeekId, manifests: manifests) : displayWeek
        if !isSyncing {
            newerWeek = AnpOfficialRules.newerWeek(activeWeekId: activeWeekId, manifests: manifests, refused: state.refusedFiles)
        }
        weekLabel = displayWeek.map(AnpWeekText.compact) ?? String(localized: "anp.survey")
        cityContextChanged()
    }

    /// Recomputes the selected city's averages and reloads the station rows off the main thread.
    func cityContextChanged() {
        stationsLoad?.cancel()
        readingStations = false
        displayStations = []
        listedStations = []
        defer { askServerForAverages() }
        guard let city = host?.selectedMunicipality else {
            cityAverages = []
            cityAvailability = nil
            return
        }
        readAverages(of: city)
        readStations(of: city)
    }

    /// Only for a week whose averages of ANP could not be used, and beside the last good ones. A running sync asks for
    /// nothing: the server is asked when it ends.
    func askServerForAverages() {
        let question = host?.selectedMunicipality.flatMap { city in
            newerWeek.flatMap { $0.reason == .unreadable && !cityAverages.isEmpty ? ServerQuestion(week: $0.week, city: city) : nil }
        }
        serverAverages = question == serverAnswer?.question ? serverAnswer?.averages ?? [] : []
        if serverRead?.question != question {
            serverRead?.task.cancel()
            serverRead = nil
        }
        guard let question, serverAverages.isEmpty, serverRead == nil, !isSyncing, host?.snapshot.apiEnvironment != .preview,
              let client = try? host?.socialReadClient() else { return }
        serverRead = (question, Task { [weak self] in
            let averages = await PublishedCityAverages.read(week: question.week, city: question.city) { try await client.explorePrices($0) }
            guard !Task.isCancelled, let self else { return }
            self.serverRead = nil
            self.serverAnswer = (question, averages)
            self.serverAverages = averages
        })
    }

    private func readAverages(of city: Municipality) {
        guard let week = displayWeek else {
            cityAverages = []
            cityAvailability = nil
            return
        }
        let averages = service.store.averages(weekId: week.id) ?? []
        cityAverages = AnpOfficialRules.cityAverages(averages, city: city)
        if cityAverages.isEmpty {
            let others = manifests.filter { $0.week != week }.prefix(8).compactMap { manifest -> AnpWeekRows? in
                guard let rows = service.store.averages(weekId: manifest.week.id) else { return nil }
                return AnpWeekRows(week: manifest.week, averages: rows)
            }
            cityAvailability = AnpOfficialRules.availability(
                displayWeek: AnpWeekRows(week: week, averages: averages), otherWeeks: Array(others), city: city
            )
        } else {
            cityAvailability = .hasData
        }
        if manifests.count != service.store.manifests().count { manifests = service.store.manifests() }
    }

    /// The rows of the averages' week and of the station week, usually the same one.
    private func readStations(of city: Municipality) {
        let shown = displayManifest.flatMap { $0.hasStations(of: city.state) ? $0.id : nil }
        let listed = stationManifest.flatMap { $0.hasStations(of: city.state) ? $0.id : nil }
        let wanted = Set([shown, listed].compactMap { $0 })
        guard !wanted.isEmpty else { return }
        readingStations = true
        let store = service.store
        let weeks = (displayWeek, stationWeek)
        stationsLoad = Task { [weak self] in
            let rows = await Task.detached(priority: .utility) {
                wanted.reduce(into: [String: [AnpStationWeekPrice]]()) { $0[$1] = store.stations(weekId: $1) }
            }.value
            guard !Task.isCancelled, let self, (self.displayWeek, self.stationWeek) == weeks else { return }
            self.readingStations = false
            if rows.count < wanted.count {
                self.report(String(localized: "anp.error.read"))
                self.manifests = store.manifests()
            }
            self.displayStations = shown.flatMap { rows[$0] } ?? []
            self.listedStations = listed.flatMap { rows[$0] } ?? []
        }
    }

    /// UC-005: the cities of a state without a price in the displayed week that had one in another kept week.
    func citiesWithoutPrices(in state: BrazilianState) async -> (missing: Set<String>, emptyState: Bool) {
        guard let displayed = displayWeek else { return ([], false) }
        let store = service.store
        let others = manifests.map(\.week).filter { $0 != displayed }.prefix(8)
        return await Task.detached(priority: .userInitiated) {
            func cities(_ week: AnpSurveyWeekRef) -> Set<String>? {
                AnpOfficialRules.pricedCities(in: state, rows: store.averages(weekId: week.id))
            }
            guard let current = cities(displayed) else { return (Set<String>(), false) }
            let previous = others.reduce(into: Set<String>()) { $0.formUnion(cities($1) ?? []) }
            return (previous.subtracting(current), current.isEmpty)
        }.value
    }

    /// UC-006 city history for one fuel from every downloaded week.
    public func cityHistory(product: FuelProduct) async -> AnpCityHistory? {
        guard let city = host?.selectedMunicipality else { return nil }
        let store = service.store
        let weeks = manifests.map(\.week)
        return await Task.detached(priority: .userInitiated) { () -> AnpCityHistory in
            let rows = weeks.compactMap { week -> AnpWeekRows? in
                guard let averages = store.averages(weekId: week.id) else { return nil }
                return AnpWeekRows(week: week, averages: averages)
            }
            return AnpOfficialRules.history(weeks: rows, city: city, product: product)
        }.value
    }

    // MARK: - Catalog and downloads

    private var preferences: AnpPreferences { host?.snapshot.surveyPreferences ?? AnpPreferences() }

    private func transferService(automatic: Bool) -> AnpSurveyService {
        guard automatic, !preferences.wifiOnly else { return service }
        return AnpSurveyService(store: service.store, client: AnpSurveyClient(wifiOnly: false))
    }

    public func loadCatalog(automatic: Bool = false) {
        guard let host, !isLoadingCatalog, !isSyncing else { return }
        guard !host.isOfflineSimulation else {
            catalogError = String(localized: "anp.catalog.offline")
            return
        }
        isLoadingCatalog = true
        catalogError = nil
        let service = transferService(automatic: automatic)
        Task { [weak self] in
            do {
                let entries = try await service.discoverCatalog(automatic: automatic)
                guard let self else { return }
                self.catalog = entries
                self.isLoadingCatalog = false
                self.reloadState()
                if let requested = self.pendingDetail {
                    self.pendingDetail = nil
                    guard self.stationWeek == requested.week, self.host?.selectedMunicipality == requested.city else { return }
                    self.loadStationDetail(for: requested.city, refreshCatalog: false, explicit: requested.explicit)
                }
            } catch {
                guard let self else { return }
                self.isLoadingCatalog = false
                self.catalogError = Self.message(for: error)
                if self.pendingDetail != nil {
                    self.pendingDetail = nil
                    self.report(self.catalogError)
                }
            }
        }
    }

    /// Activate only after verifying the local rows. A failed import keeps the prior choice.
    public func select(_ entry: AnpSurveyCatalogEntry) {
        guard !isSyncing, !isLoadingCatalog, catalog.contains(entry) else { return }
        // Averages that were published later still have to come.
        if let kept = manifest(for: entry), kept.hasAverages || entry.summaryUrl == nil {
            useStoredWeek(entry.week)
            return
        }
        runSync(entry, automatic: false, activateOnSuccess: true)
    }

    func useStoredWeek(_ week: AnpSurveyWeekRef) {
        guard !isSyncing else { return }
        clearMessages()
        let shouldFollow = catalog.isEmpty ? week.id == activeWeekId && followsLatest : isNewestUsable(week)
        guard setActiveWeek(week.id, followsLatest: shouldFollow) else { return }
        notice = .alreadyDownloaded(AnpWeekText.compact(week))
        Task { [weak self] in await self?.evaluatePriceDrops() }
        if let city = host?.selectedMunicipality { loadStationDetail(for: city) }
    }

    private func firstCatalog() async throws -> [AnpSurveyCatalogEntry] {
        guard let host, !host.isOfflineSimulation else { throw SetupFailure(message: String(localized: "anp.catalog.offline")) }
        isLoadingCatalog = true
        catalogError = nil
        defer { isLoadingCatalog = false }
        let entries = try await service.discoverCatalog(automatic: false)
        try Task.checkCancellation()
        catalog = entries
        reloadState()
        return entries
    }

    /// Only `firstRun` calls this. Its own cancellation reaches the transfer.
    private func importForSetup(_ entry: AnpSurveyCatalogEntry) async throws {
        guard let host, !host.isOfflineSimulation else { throw SetupFailure(message: String(localized: "anp.sync.offline")) }
        guard !isSyncing, catalog.contains(entry) else { throw AnpSurveyClientError.transport }
        if manifest(for: entry)?.hasAverages == true {
            guard setActiveWeek(entry.week.id, followsLatest: isNewestUsable(entry.week)) else { throw failedSetup() }
            return
        }
        runSync(entry, automatic: false, activateOnSuccess: true)
        guard let transfer = syncTask, syncingWeekId == entry.week.id else { throw AnpSurveyClientError.transport }
        let imported = await withTaskCancellationHandler(operation: { await transfer.value }, onCancel: { transfer.cancel() })
        // The stations may come alone. The first screen shows averages, so that is not a first survey yet.
        guard imported, manifest(for: entry)?.hasAverages == true else { throw failedSetup() }
        // The screens of the first run say it themselves.
        notice = nil
    }

    /// The reason moves to the first survey, so that a page never reports the same failure twice.
    private func failedSetup() -> Error {
        defer { report(nil) }
        return syncError.map { SetupFailure(message: $0) } ?? CancellationError()
    }

    var needsStationDetail: Bool {
        guard let city = host?.selectedMunicipality, let manifest = stationManifest else { return false }
        return !manifest.hasStations(of: city.state)
    }

    func loadStationDetail(for city: Municipality, refreshCatalog: Bool = true, explicit: Bool = false) {
        guard host?.hasAcceptedTerms == true, explicit || preferences.syncStations,
              !isSyncing, host?.isOfflineSimulation == false, host?.selectedMunicipality == city,
              let week = stationWeek, needsStationDetail else { return }
        // The newest of the two weeks on the screen whose stations are out.
        let listed = catalog.filter { $0.week == week || $0.week == displayWeek }
        guard !listed.isEmpty else {
            guard refreshCatalog else {
                report(String(localized: "anp.error.week"))
                return
            }
            pendingDetail = (week, city, explicit)
            loadCatalog(automatic: !explicit)
            return
        }
        guard let entry = listed.first(where: {
            service.missingFiles($0, scope: city.state, automatic: !explicit).contains(.stationDetail)
        }) else {
            if explicit { report(String(localized: "android.week_picker_only_averages")) }
            return
        }
        runSync(entry, automatic: !explicit, activateOnSuccess: false, explicitDetail: explicit)
    }

    private func report(_ message: String?, isRefusal: Bool = false) {
        syncErrorIsRefusal = isRefusal
        syncError = message
    }

    private func report(_ error: Error) { report(Self.message(for: error), isRefusal: error is AnpSurveyRefusal) }

    /// Downloads in place without changing the active week (Android `downloadWeek`).
    public func download(_ entry: AnpSurveyCatalogEntry) {
        guard !isSyncing else { return }
        runSync(entry, automatic: false, activateOnSuccess: false)
    }

    public func delete(weekId: String) {
        guard syncingWeekId != weekId else { return }
        service.store.delete(weekId: weekId)
        if activeWeekId == weekId { _ = setActiveWeek("", followsLatest: true) }
        reloadLocal()
    }

    /// Android `CacheClearScope.STATION_DETAIL_ONLY`: retention only, never the municipal averages.
    func applyStationRetention() -> Bool {
        do {
            try service.store.applyStationRetention(weeks: preferences.stationRetention, displayed: displayWeek?.id)
            return true
        } catch {
            return false
        }
    }

    func clearStationCache() -> Bool {
        guard !isSyncing else { return false }
        let applied = applyStationRetention()
        reloadLocal()
        return applied
    }

    func deleteAllWeeks() -> Bool {
        guard !isSyncing else { return false }
        clearMessages()
        let removed = (try? service.store.deleteAllWeeks()) != nil
        reloadLocal()
        return removed
    }

    public func cancelSync() {
        syncTask?.cancel()
    }

    /// A page showed the notice, so it does not come back.
    func noticeShown(_ shown: Notice) {
        guard notice == shown else { return }
        noticeExpiry?.cancel()
        notice = nil
    }

    public func clearMessages() {
        noticeExpiry?.cancel()
        manualSyncNeedsRetry = false
        notice = nil
        report(nil)
    }

    /// Manual sync (pull to refresh): the newest listing week, or a verified "no new week".
    public func manualSync() async {
        guard let host, !isSyncing, !isLoadingCatalog else { return }
        clearMessages()
        manualSyncNeedsRetry = true
        guard !host.isOfflineSimulation else {
            report(String(localized: "anp.sync.offline"))
            return
        }
        isCheckingLatest = true
        do {
            let entries = try await service.discoverCatalog(automatic: false)
            try Task.checkCancellation()
            isCheckingLatest = false
            catalog = entries
            reloadState()
            let scope = preferences.scope(host.selectedMunicipality?.state, explicitDetail: false)
            let wanted = AnpOfficialRules.newestFiles(entries, stations: scope != nil)
            guard !host.isOfflineSimulation, let latest = wanted.last else {
                report(String(localized: "anp.sync.offline"))
                return
            }
            for older in wanted.dropLast() where !service.missingFiles(older, scope: scope, automatic: false).isEmpty {
                runSync(older, automatic: false, activateOnSuccess: false)
                _ = await syncTask?.value
                try Task.checkCancellation()
            }
            // Reuse the importer's integrity check even when a manifest already exists.
            runSync(latest, automatic: false, activateOnSuccess: followsLatest, manualLatest: true)
            _ = await syncTask?.value
        } catch {
            isCheckingLatest = false
            if error is CancellationError { manualSyncNeedsRetry = false } else { report(error) }
        }
    }

    private func showManualResult(_ outcome: AnpSyncOutcome) {
        guard let manifest = outcome.manifest, manifest.hasAverages else {
            // The averages are what the person asked for. When only the stations came, the notice of the newer week says it.
            if let failure = outcome.failures[.weeklySummary] { return report(failure) }
            manualSyncNeedsRetry = false
            if !outcome.stored.isEmpty || newerWeek == nil { announce(.completed) }
            return
        }
        let week = manifest.week
        guard let verification, verification.weekId == week.id, latestDownloadedWeek == week else {
            report(String(localized: "anp.error.save"))
            return
        }
        manualSyncNeedsRetry = false
        let old = AnpOfficialRules.isStale(weekEndIso: week.endIso, todayIso: AnpCalendar.localTodayIso())
        announce(outcome.stored.isEmpty || old ? .verifiedNoNewWeek(week, verification.verifiedAtEpochSeconds) : .completed)
    }

    private func announce(_ result: Notice) {
        noticeExpiry?.cancel()
        notice = result
        noticeExpiry = Task { [weak self] in
            try? await Task.sleep(nanoseconds: 6_000_000_000)
            guard !Task.isCancelled, self?.notice == result else { return }
            self?.notice = nil
        }
    }

    var automaticRefreshEnabled: Bool {
        guard let host else { return false }
        return host.hasAcceptedTerms && !host.isOfflineSimulation && host.snapshot.apiEnvironment != .preview &&
            preferences.autoDownloadLatest && host.snapshot.onboardingCompleted && !manifests.isEmpty
    }

    public func automaticSyncIfDue(now: Date = Date()) {
        Task { [weak self] in await self?.checkAutomaticSurvey(now: now) }
    }

    /// Await the import inside the OS refresh budget. Cancellation must not affect a manual download.
    func checkAutomaticSurvey(now: Date = Date()) async {
        guard let host, automaticRefreshEnabled, !isSyncing, !isLoadingCatalog, !Task.isCancelled else { return }
        let state = service.store.loadState()
        // Averages that are missing are asked for at every start too. ANP may have corrected the file.
        guard (newerWeek != nil && !askedForNewerWeek) || AnpOfficialRules.shouldRunAutomaticCheck(
            lastCheckEpochSeconds: state.lastCatalogCheckEpochSeconds, nowEpochSeconds: Int64(now.timeIntervalSince1970)
        ) else { return }
        askedForNewerWeek = true
        isCheckingLatest = true
        let service = transferService(automatic: true)
        let initial = preferences
        let city = host.selectedMunicipality
        let scope = initial.scope(city?.state, explicitDetail: false)
        let discovered = try? await service.discoverCatalog(automatic: true)
        isCheckingLatest = false
        guard !Task.isCancelled, automaticRefreshEnabled, initial == preferences, city == host.selectedMunicipality,
              !isSyncing, !isLoadingCatalog, let entries = discovered else { return }
        catalog = entries
        let wanted = AnpOfficialRules.newestFiles(entries, stations: scope != nil)
        let missing = wanted.filter { !service.missingFiles($0, scope: scope, automatic: true).isEmpty }
        if missing.isEmpty { reloadState() }
        for entry in missing where !Task.isCancelled {
            runSync(entry, automatic: true, activateOnSuccess: followsLatest && entry.week == wanted.last?.week)
            guard let transfer = syncTask, syncingWeekId == entry.week.id else { return }
            _ = await withTaskCancellationHandler(operation: { await transfer.value }, onCancel: { transfer.cancel() })
        }
    }

    private func runSync(
        _ entry: AnpSurveyCatalogEntry, automatic: Bool, activateOnSuccess: Bool,
        manualLatest: Bool = false, explicitDetail: Bool = false
    ) {
        guard syncingWeekId == nil, host?.hasAcceptedTerms == true, host?.isOfflineSimulation == false else { return }
        let scope = preferences.scope(host?.selectedMunicipality?.state, explicitDetail: explicitDetail)
        let latest = isNewestUsable(entry.week)
        let awaitsNewest = activateOnSuccess && followsLatest && latestDownloadedWeek.map { $0 < entry.week } == true
        manualSyncNeedsRetry = manualLatest
        notice = nil
        syncingWeekId = entry.week.id
        report(nil)
        progress = AnpDownloadProgress(stage: .summary)
        let service = transferService(automatic: automatic)
        let transfer = UUID()
        activeSync = transfer
        let update: @Sendable (AnpDownloadProgress) -> Void = { [weak self] value in
            Task { @MainActor [weak self] in
                guard let self, self.activeSync == transfer else { return }
                self.progress = value
            }
        }
        syncTask = Task { [weak self] in
            do {
                let outcome = try await service.sync(entry: entry, scope: scope, automatic: automatic,
                                                     manualLatest: manualLatest, progress: update)
                try Task.checkCancellation()
                guard let self else { return false }
                self.finishSync()
                let sameSelection = manualLatest && outcome.stored.isEmpty && self.displayWeek == entry.week
                // Nothing of the week may be wanted here: only its stations are out, and they are not downloaded.
                if activateOnSuccess, outcome.manifest != nil, !sameSelection,
                   !self.setActiveWeek(entry.week.id, followsLatest: latest) {
                    return false
                }
                if outcome.manifest?.hasStationData == true { _ = self.applyStationRetention() }
                self.reloadLocal()
                if manualLatest {
                    self.showManualResult(outcome)
                } else if !outcome.stored.isEmpty {
                    let label = AnpWeekText.compact(entry.week)
                    if let failure = outcome.failures[.weeklySummary] {
                        if !automatic { self.report(failure) }
                    } else {
                        self.notice = outcome.failures.isEmpty ? .updated(label) : .partial(label)
                    }
                } else if !automatic, outcome.manifest == nil, outcome.failures.isEmpty {
                    // Only its stations are out and they are not wanted here: nothing came, so say why (B-BR-APP-SURVEY-04).
                    self.report(String(localized: "android.error_station_detail_missing"))
                }
                await self.evaluatePriceDrops()
                if let city = self.host?.selectedMunicipality, city.state != scope {
                    self.loadStationDetail(for: city)
                }
                return true
            } catch {
                guard let self else { return false }
                self.finishSync()
                if !(error is CancellationError) {
                    if !automatic { self.report(error) }
                    if awaitsNewest { self.awaitNewest(entry.week) }
                }
                self.reloadLocal()
                return false
            }
        }
    }

    private func finishSync() {
        activeSync = nil
        syncingWeekId = nil
        progress = nil
    }

    private func reloadState() {
        let state = service.store.loadState()
        lastCatalogCheck = state.lastCatalogCheckEpochSeconds.map { Date(timeIntervalSince1970: TimeInterval($0)) }
        verification = state.verification
    }

    /// The newest week stays chosen when nothing of it could be used, so that the last good one is shown as what it is.
    private func awaitNewest(_ week: AnpSurveyWeekRef) {
        guard let host, host.snapshot.selectedWeekId != week.id else { return }
        var next = host.snapshot
        next.selectedWeekId = week.id
        next.followsLatestSurvey = true
        _ = host.saveSelection(next)
    }

    private func setActiveWeek(_ id: String, followsLatest: Bool) -> Bool {
        guard let host else { return false }
        let hasAverages = service.store.averages(weekId: id)?.isEmpty == false
        guard id.isEmpty || hasAverages || service.store.manifest(weekId: id)?.hasStationData == true else {
            report(String(localized: "anp.error.read"))
            reloadLocal()
            return false
        }
        var next = host.snapshot
        next.selectedWeekId = id
        if hasAverages, host.skippedSetup { next.onboardingCompleted = true }
        next.followsLatestSurvey = followsLatest
        guard host.saveSelection(next) else {
            report(String(localized: "anp.error.save"))
            return false
        }
        reloadLocal()
        if hasAverages { firstRun.weekChosen(id) }
        return true
    }

    // MARK: - Price-drop alerts (UC-014 / BR-025)

    public func isAlertEnabled(_ product: FuelProduct) -> Bool {
        host?.snapshot.priceDropAlerts.contains(product.rawValue) ?? false
    }

    /// Enabling asks for notification permission at this user action only.
    public func setAlert(_ product: FuelProduct, enabled: Bool) async -> Bool {
        guard let host else { return false }
        if enabled {
            let allowed = await requestPriceDropAuthorization()
            if !host.snapshot.priceDropAlerts.contains(product.rawValue) {
                host.snapshot.priceDropAlerts.append(product.rawValue)
                host.persist()
            }
            return allowed
        }
        host.snapshot.priceDropAlerts.removeAll { $0 == product.rawValue }
        host.persist()
        return true
    }

    public func requestPriceDropAuthorization() async -> Bool {
        let center = UNUserNotificationCenter.current()
        let settings = await center.notificationSettings()
        if settings.authorizationStatus == .notDetermined {
            return (try? await center.requestAuthorization(options: [.alert, .sound])) ?? false
        }
        return settings.authorizationStatus == .authorized || settings.authorizationStatus == .provisional
    }

    /// Reads the answer without asking, for an alert that is already on.
    func priceDropNoticesAreDenied() async -> Bool {
        await UNUserNotificationCenter.current().notificationSettings().authorizationStatus == .denied
    }

    func cancelVehiclePriceDrop(vehicleId: String) {
        let id = VehiclePriceDropRule.notificationIdentifier(vehicleId: vehicleId)
        let center = UNUserNotificationCenter.current()
        center.removePendingNotificationRequests(withIdentifiers: [id])
        center.removeDeliveredNotifications(withIdentifiers: [id])
    }

    /// The city's averages in the week a notice names, or nil when that week is not on the device.
    /// The week chosen on Explore stays as it is.
    func noticePrices(week: AnpSurveyWeekRef, city: Municipality) async -> (AnpCityAvailability, [AnpMunicipalityAverage])? {
        let store = service.store
        let others = store.manifests().map(\.week).filter { $0 != week }
        return await Task.detached(priority: .userInitiated) { () -> (AnpCityAvailability, [AnpMunicipalityAverage])? in
            guard let averages = store.averages(weekId: week.id), !averages.isEmpty else { return nil }
            let rows = AnpWeekRows(week: week, averages: averages)
            let prices = AnpOfficialRules.cityAverages(averages, city: city)
            let older = prices.isEmpty ? others.map { AnpWeekRows(week: $0, averages: store.averages(weekId: $0.id) ?? []) } : []
            return (AnpOfficialRules.availability(displayWeek: rows, otherWeeks: older, city: city), prices)
        }.value
    }

    func evaluatePriceDrops() async {
        guard !isEvaluatingPriceDrops, let host, let newest = latestDownloadedWeek else { return }
        isEvaluatingPriceDrops = true
        defer { isEvaluatingPriceDrops = false }
        let context = host.vehicleEditorContext
        host.personalInbox.record(on: host) { state, now in state.recordWeek(newest, now: now) }
        guard let city = host.selectedMunicipality, let current = displayWeek else { return }
        let store = service.store
        if let prior = AnpOfficialRules.previousWeek(current: newest, weeks: AnpOfficialRules.averageWeeks(manifests)) {
            let prices = await Task.detached(priority: .utility) {
                (AnpWeekRows(week: newest, averages: store.averages(weekId: newest.id) ?? []),
                 AnpWeekRows(week: prior, averages: store.averages(weekId: prior.id) ?? []))
            }.value
            guard priceDropScopeIsCurrent(host, context: context, city: city, current: current),
                  latestDownloadedWeek == newest else { return }
            host.personalInbox.record(on: host) { state, now in
                state.recordCity(city, current: prices.0, previous: prices.1, now: now)
            }
        }
        let products = host.snapshot.priceDropAlerts.compactMap { FuelProduct(rawValue: $0) }
        let vehicles = host.snapshot.vehicles.filter { $0.propulsion.supportsFuel }
        guard !products.isEmpty || !vehicles.isEmpty else { return }

        let center = UNUserNotificationCenter.current()
        let settings = await center.notificationSettings()
        let canPost = settings.authorizationStatus == .authorized || settings.authorizationStatus == .provisional
        guard let previous = AnpOfficialRules.previousWeek(current: current, weeks: AnpOfficialRules.averageWeeks(manifests)) else { return }
        let rows = await Task.detached(priority: .utility) { () -> (AnpWeekRows, AnpWeekRows) in
            (AnpWeekRows(week: current, averages: store.averages(weekId: current.id) ?? [], stations: store.stations(weekId: current.id) ?? []),
             AnpWeekRows(week: previous, averages: store.averages(weekId: previous.id) ?? [], stations: store.stations(weekId: previous.id) ?? []))
        }.value
        guard priceDropScopeIsCurrent(host, context: context, city: city, current: current) else { return }
        let drops = AnpOfficialRules.priceDrops(
            products: products, city: city, current: rows.0, previous: rows.1,
            notifiedWeekByAlert: store.loadState().notifiedWeekByAlert
        )
        for drop in drops where canPost {
            let content = UNMutableNotificationContent()
            content.title = String(localized: "anp.alert.drop", defaultValue: "Price drop: \(drop.product.localizedName)")
            content.body = String(localized: "anp.alert.survey_price", defaultValue: "\(city.displayTitle): \(AnpPriceRounding.formatBrl(milli: drop.currentMilli, locale: .current)) in the \(AnpWeekText.compact(current)) ANP survey (previously \(AnpPriceRounding.formatBrl(milli: drop.previousMilli, locale: .current))).")
            let request = UNNotificationRequest(identifier: "\(drop.alertKey):\(drop.weekId)", content: content, trigger: nil)
            do {
                try await center.add(request)
                store.mutateState { $0.notifiedWeekByAlert[drop.alertKey] = drop.weekId }
            } catch {
                continue
            }
        }
        for vehicle in vehicles {
            guard priceDropScopeIsCurrent(host, context: context, city: city, current: current) else { return }
            await notifyVehiclePriceDrop(vehicle, host: host, context: context, city: city, current: rows.0, previous: rows.1, center: center, canPost: canPost)
        }
    }

    private func notifyVehiclePriceDrop(
        _ vehicle: VehicleRecord, host: AppStateViewModel, context: VehicleEditorContext, city: Municipality,
        current: AnpWeekRows, previous: AnpWeekRows, center: UNUserNotificationCenter, canPost: Bool
    ) async {
        guard host.snapshot.vehicles.contains(vehicle),
              let details = try? host.vehicleDetails.load(id: vehicle.id, scope: context.scope),
              let drop = VehiclePriceDropRule.detect(vehicle: vehicle, details: details, city: city, current: current, previous: previous) else {
            return
        }
        host.personalInbox.record(on: host) { state, now in
            state.recordVehicle(key: "\(vehicle.id):\(current.week.id)", name: vehicle.name, price: drop.currentMilli, now: now)
        }
        guard canPost else { return }
        let price = AnpPriceRounding.formatBrl(milli: drop.currentMilli, locale: .current)
        let content = UNMutableNotificationContent()
        content.title = String(localized: "vehicle.price_drop_title")
        content.body = String(localized: "vehicle.price_drop_body", defaultValue: "\(vehicle.name) is now \(price)")
        let request = UNNotificationRequest(identifier: drop.alertKey, content: content, trigger: nil)
        do {
            try await center.add(request)
        } catch {
            return
        }
        do {
            guard priceDropScopeIsCurrent(host, context: context, city: city, current: current.week),
                  host.snapshot.vehicles.contains(vehicle),
                  try host.vehicleDetails.recordNotified(
                    id: vehicle.id, scope: context.scope, week: current.week.id, matching: details.preference
                  ) else {
                cancelVehiclePriceDrop(vehicleId: vehicle.id)
                return
            }
        } catch {
            cancelVehiclePriceDrop(vehicleId: vehicle.id)
        }
    }

    private func priceDropScopeIsCurrent(
        _ host: AppStateViewModel, context: VehicleEditorContext, city: Municipality, current: AnpSurveyWeekRef
    ) -> Bool {
        !Task.isCancelled && host.vehicleEditorContext == context && host.selectedMunicipality == city && displayWeek == current
    }

    // MARK: - Messages

    static func message(for error: Error) -> String {
        if let client = error as? AnpSurveyClientError {
            switch client {
            case .refusedUrl: return String(localized: "anp.error.url")
            case .httpStatus(let code): return String(localized: "anp.error.http", defaultValue: "The ANP website returned an error (\(String(code))). Try again later.")
            case .tooLarge: return String(localized: "anp.error.size")
            case .empty, .unsupportedContentType: return String(localized: "anp.error.file")
            case .transport: return String(localized: "anp.error.connect")
            case .emptyCatalog: return String(localized: "anp.error.empty")
            }
        }
        if error is AnpSurveyRefusal { return String(localized: "android.error_sync_parse") }
        if error is AnpStoreError { return String(localized: "anp.error.save") }
        return String(localized: "anp.error.download")
    }
}

/// Display official survey dates in UTC with the user's regional format.
enum AnpWeekText {
    static func compact(_ week: AnpSurveyWeekRef) -> String {
        short(week, language: Locale.current.language.languageCode?.identifier ?? "en")
            ?? abbreviated(startIso: week.startIso, endIso: week.endIso)
    }

    /// Android's compact week: "8–14 nov. 2026" and "Nov 8–14, 2026". Other languages keep the system's form.
    private static func short(_ week: AnpSurveyWeekRef, language: String) -> String? {
        guard language == "pt" || language == "en",
              let start = AnpCalendar.parseIsoDay(week.startIso), let end = AnpCalendar.parseIsoDay(week.endIso), start < end else { return nil }
        let style = Date.FormatStyle(timeZone: .gmt)
        let day = style.day(), month = style.month(.abbreviated)
        let year = String(week.endYear)
        guard week.startIso.prefix(4) == week.endIso.prefix(4) else { return nil }
        let sameMonth = week.startIso.prefix(7) == week.endIso.prefix(7)
        let (from, to) = (start.formatted(day), end.formatted(day))
        let (first, last) = (start.formatted(month), end.formatted(month))
        if language == "pt" {
            return sameMonth ? "\(from)–\(to) \(last) \(year)" : "\(from) \(first) – \(to) \(last) \(year)"
        }
        return sameMonth ? "\(first) \(from)–\(to), \(year)" : "\(first) \(from) – \(last) \(to), \(year)"
    }

    static func range(_ week: AnpSurveyWeekRef) -> String {
        range(startIso: week.startIso, endIso: week.endIso)
    }

    static func range(startIso: String, endIso: String) -> String {
        AnpCalendar.mediumRange(startIso: startIso, endIso: endIso, locale: .current) ?? "—"
    }

    static func day(_ iso: String) -> String {
        AnpCalendar.mediumDay(iso, locale: .current) ?? "—"
    }

    private static func abbreviated(startIso: String, endIso: String) -> String {
        guard let start = AnpCalendar.parseIsoDay(startIso),
              let end = AnpCalendar.parseIsoDay(endIso), start <= end else { return "—" }
        if start == end { return day(startIso) }
        return (start..<end).formatted(Date.IntervalFormatStyle(date: .abbreviated, time: .omitted, timeZone: .gmt))
    }

    static func bytes(_ count: Int64) -> String {
        count.formatted(.byteCount(style: .file))
    }

    static func age(since date: Date) -> String {
        date.formatted(.relative(presentation: .numeric, unitsStyle: .wide))
    }
}
