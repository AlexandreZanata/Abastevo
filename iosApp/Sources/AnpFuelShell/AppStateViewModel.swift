import Foundation
import Combine
import SwiftUI
import CoreLocation
import AnpFuelCore

public struct AppValidationError: LocalizedError {
    public let message: String

    public init(_ message: String) {
        self.message = message
    }

    public var errorDescription: String? { message }
}

/// Central MainActor view-model coordinating all Abastevo iOS flows.
@MainActor
public final class AppStateViewModel: ObservableObject {
    @Published public var snapshot: PersistedAppSnapshot
    @Published private(set) var acceptedTerms: TermsAcceptance?
    @Published private(set) var termsDocumentsChanged = false
    var hasAcceptedTerms: Bool { acceptedTerms != nil }
    @Published private(set) var skippedSetup = false
    @Published private(set) var followedCity: Municipality?
    private var previousCityCode: String?
    private var suppressCityFollow = false
    private var lastCityLookup: TimeInterval?
    private var cityChoiceGeneration = UUID()
    public let municipalityCatalog: MunicipalityCatalog
    @Published public var selectedTab: AppTab = .explore
    @Published public var activeSheet: AppModalSheet?
    @Published public var selectedStation: StationRecord?
    @Published public var sortOrder: StationSortOrder = .lowestPrice
    @Published public var feedSortOrder: FeedSortOrder = .recent {
        didSet { if oldValue != feedSortOrder { reloadCityData() } }
    }
    @Published public var isOfflineSimulation: Bool = false {
        didSet {
            if oldValue != isOfflineSimulation {
                if !isOfflineSimulation {
                    premiumStore.foregrounded()
                    sendChargingReports()
                }
                configureTrainingConsent()
                driverAccounting.contextChanged()
                reloadCityData()
            }
        }
    }
    @Published public var isSyncing: Bool = false
    @Published public var bannerMessage: String?
    @Published public private(set) var apiEnvironmentError: String?

    // Auth & Identity
    @Published public var authFlowState: AuthFlowState = .loggedOut
    @Published public var signedInAlias: String?
    @Published public var authStatusMessage: String?
    @Published public private(set) var isAuthWorking = false

    // Location & Map
    @Published private var mapCoordinate: CLLocationCoordinate2D?
    public var lastDeviceCoordinate: CLLocationCoordinate2D? { recentMapCoordinate(at: .now) }
    @Published public var lastLocationRisk: PortableLocation.FixRisk?
    @Published public var isVoiceGuidanceEnabled: Bool = true
    @Published public var navigationDestination: NavigationDestination?
    let navigation: NavigationCoordinator
    let driverGPS: DriverGpsCoordinator
    let tripRecording: TripRecordingCoordinator
    lazy var driverAccounting = DriverAccountingModel(host: self)
    private(set) lazy var roadCosts = RoadCostCenter(host: self)
    lazy var driverWork = DriverWorkModel(host: self)

    // Community & Outbox
    @Published public var communityFeed: [CommunityPriceObservation] = []
    @Published public var stations: [StationRecord] = []
    @Published public var evMapPoints: [ChargingMapPoint] = []
    @Published private(set) var stationReadState: PublicReadState = .loading
    @Published private(set) var communityReadState: PublicReadState = .loading
    @Published private(set) var nextStationCursor: String?
    @Published private(set) var isLoadingMoreStations = false
    @Published private(set) var stationPageUnavailable = false
    @Published private(set) var nextCommunityCursor: String?
    @Published private(set) var isLoadingMoreCommunity = false
    /// The last read of the prices failed. Those on the screen stay.
    @Published private(set) var communityReadFailed = false
    /// The oldest rows left a very long list. Only the first page brings them back.
    @Published private(set) var communityTrimmed = false

    // Official ANP weeks, EV catalog and offline public reads
    public let anpSurvey: AnpSurveyModel
    public let evCatalog: EvCatalogModel
    let publicReadCache: PublicReadCache
    /// Optional offline copy of the selected city's station directory.
    let publicCatalog: PublicCatalogModel
    let mapSession = MapSessionModel()
    @Published public private(set) var directoryCachedAt: Date?
    /// The first page changed while later pages are on screen. The list stays where the person is reading.
    @Published private(set) var hasNewCommunityPrices = false
    private var communityHead: [CommunityPriceObservation] = []
    private var communityRefresh = CommunityFeedRefresh()
    private var communityPageTurn = 0
    var communityIsStale: Bool { communityRefresh.isStale(at: Date()) }
    @Published public private(set) var communityExpiredCount = 0
    @Published private var surveyWeekTitle = String(localized: "app.survey.label")
    private var communityExpiries: [String: Int64] = [:]

    // Navigation paths per tab (reset on tab re-tap per B-BR-NAV-01/02)
    @Published public var explorePath = NavigationPath()
    /// Explore shows community prices instead of the ANP week. The header then hides the week.
    @Published var exploreShowsCommunity = false
    @Published public var communityPath = NavigationPath()
    @Published public var mapPath = NavigationPath()
    @Published public var profilePath = NavigationPath()

    private let store: IosLocalStore
    let vehicleDetails = VehicleDetailsStore()
    private var openReferences: VehicleReferences?
    /// Public consumption, energy and motor oil tables of the current server.
    var vehicleReferences: VehicleReferences {
        if let openReferences { return openReferences }
        let references = VehicleReferences(environment: snapshot.apiEnvironment)
        openReferences = references
        return references
    }
    @Published private(set) var vehicleDetailsRevision = UUID()
    @Published private var vehicleOwnerGeneration = UUID()
    let savedMapStore: SavedMapStore
    @Published private var savedMapInventory = SavedMapInventory()
    @Published private(set) var savedMapMessage: String?
    private var presentedSavedMapScope: SavedMapScope?
    private let keychain: IosKeychainSecretStore
    private let proofSigner: IosDeviceProofSigner
    private let httpClient: AbastevoHttpClient
    let authFlow: AuthFlow
    private let photoCache: IosTransientPhotoCache
    private let photoFlow: PhotoFlow
    private let locationManager = IosLocationManager()
    private let mapLocationManager = IosLocationManager()
    private var mapRead: Task<Void, Never>?
    private var mapGeneration = UUID()
    private var mapFixRequest: MapStationRoute.LocationRequest?
    private var directoryRead: Task<Void, Never>?
    private var communityRead: Task<Void, Never>?
    private var cityReadGeneration = UUID()
    /// Device contributor identity and signed community writes (outbox, receipts, owner history).
    public let identity: IdentityCoordinator
    public let communitySafety = CommunitySafetyViewModel()
    public let trainingConsent = TrainingConsentModel()
    public var communityGateway: CommunityWriteClient { identity.communityGateway }
    let advancedAlerts = AdvancedAlertsModel()
    let personalInbox = PersonalInboxModel()
    let profileHeader = ProfileHeaderModel()
    let weatherAlerts = WeatherAlertModel()
    let engagement = DriverEngagementModel()
    var accountDataExportScope: AccountDataExportScope? {
        isOfflineSimulation ? nil : advancedAlertScope
    }

    var advancedAlertScope: AccountDataExportScope? { privateAccountScope }

    var privateAccountScope: AccountDataExportScope? {
        guard snapshot.apiEnvironment != .preview, !isAuthWorking else { return nil }
        let session: PortableAuth.Session
        switch authFlow.rehydrate() {
        case .active(let owner), .needsRefresh(let owner): session = owner
        case .loggedOut, .pendingKeyAccount: return nil
        }
        guard session.accountId == currentAccountIdOrNil,
              let scope = communityGateway.transport.ownerScope(),
              scope.hasPrefix("account:\(session.accountId):") else { return nil }
        return AccountDataExportScope(
            origin: snapshot.apiEnvironment.origin, ownerScope: scope, sessionFamilyId: session.familyId
        )
    }

    let qualityPublicCache = QualityPublicCache()
    let qualityReportJournal = QualityReportJournal()
    /// Reads anybody may do without an account.
    var publicClient: AbastevoHttpClient { httpClient }
    let chargingReports = ChargingReportQueue()

    var qualityReportScope: QualityReportScope? {
        guard !isAuthWorking, let session = authFlow.currentSession(), session.accountId == currentAccountIdOrNil,
              let scope = communityGateway.transport.ownerScope(), scope.hasPrefix("account:\(session.accountId):") else {
            return nil
        }
        return QualityReportScope(origin: snapshot.apiEnvironment.origin, ownerScope: scope, familyId: session.familyId)
    }
    /// Abastevo Empresas: company access, the protected per-organization queue and signed company commands.
    public let enterprise: EnterpriseCoordinator
    private var identityRelay: AnyCancellable?
    private var pendingAppleNonce: String?

    /// StoreKit 2 Premium; the server verifies every App Store transaction.
    public lazy var premiumStore: PremiumStoreModel = PremiumStoreModel(
        client: httpClient, authFlow: authFlow,
        signer: { [weak self] in self?.premiumRequestSigner() },
        isOffline: { [weak self] in self?.isOfflineSimulation ?? true },
        isAuthenticating: { [weak self] in self?.hasAcceptedTerms != true || self?.isAuthWorking == true },
        onStatus: { [weak self] status, account, origin in
            self?.ledger.applyPremiumStatus(status, accountId: account, origin: origin)
        }
    )

    /// Verified sign-up, key recovery, public name and recovery e-mail (B-BR-IOS-ID).
    public lazy var accountAccess: AccountAccessModel = AccountAccessModel(host: self)

    /// Vehicle ledger, monthly indicators, admission and private cloud sync (B-BR-IOS-VEHICLE).
    public lazy var ledger: LedgerCoordinator = LedgerCoordinator(
        host: self,
        sessions: AuthFlowSessionSource(flow: authFlow),
        store: LedgerSyncStore(localStore: store)
    )

    public init(store: IosLocalStore = IosLocalStore()) {
        self.store = store
        let record = store.readTerms()
        let now = Int64(Date().timeIntervalSince1970 * 1_000)
        self.acceptedTerms = record?.isCurrent(nowMillis: now) == true ? record : nil
        self.termsDocumentsChanged = record?.documentsChanged == true
        let continuousLocation = ActiveNavigationLocation()
        self.driverGPS = DriverGpsCoordinator(location: continuousLocation)
        let savedMapStore = SavedMapStore(directory: store.savedMapDirectory)
        self.savedMapStore = savedMapStore
        self.navigation = NavigationCoordinator(location: continuousLocation, store: savedMapStore)
        self.tripRecording = TripRecordingCoordinator(location: continuousLocation, store: savedMapStore)
        self.municipalityCatalog = (try? MunicipalityCatalog(bundle: .main)) ?? .empty
        let loaded = store.load()
        self.snapshot = loaded
        #if DEBUG && targetEnvironment(simulator)
        self.keychain = InterfaceTestData.secretStore() ?? IosKeychainSecretStore()
        #else
        self.keychain = IosKeychainSecretStore()
        #endif
        self.proofSigner = IosDeviceProofSigner()
        self.httpClient = AbastevoHttpClient(environment: loaded.apiEnvironment)
        let ports = AuthPorts(
            store: keychain,
            keys: keychain,
            clock: SystemWallClock(),
            nonces: RandomNonceSource(),
            api: httpClient
        )
        self.authFlow = AuthFlow(ports: ports)
        let cache = IosTransientPhotoCache(
            directory: IosTransientPhotoCache.defaultDirectory(),
            clock: { Int64(Date().timeIntervalSince1970 * 1000) }
        )
        self.photoCache = cache
        self.photoFlow = PhotoFlow(
            ports: PhotoPorts(
                decoder: IosImageIoPhotoCodec(),
                encoder: IosImageIoPhotoCodec(),
                cache: cache,
                clock: SystemPhotoClock(),
                ids: RandomPhotoIdSource()
            )
        )
        self.identity = IdentityCoordinator(
            authFlow: authFlow,
            signer: proofSigner,
            photoCache: cache,
            environment: loaded.apiEnvironment
        )
        self.anpSurvey = AnpSurveyModel()
        self.evCatalog = EvCatalogModel()
        self.publicReadCache = PublicReadCache()
        self.publicCatalog = PublicCatalogModel()
        self.enterprise = EnterpriseCoordinator(sessions: AuthFlowSessionSource(flow: authFlow), identity: identity)
        _ = self.photoFlow.sweepExpired()
        identityRelay = identity.objectWillChange.sink { [weak self] _ in
            self?.objectWillChange.send()
        }
        identity.isOfflineProbe = { [weak self] in
            self?.hasAcceptedTerms != true || self?.isOfflineSimulation == true
        }
        enterprise.isOfflineProbe = { [weak self] in
            #if DEBUG && targetEnvironment(simulator)
            if InterfaceTestData.showsCompany { return false }
            #endif
            return self?.hasAcceptedTerms != true || self?.isOfflineSimulation == true
        }
        anpSurvey.attach(self)
        publicCatalog.attach(self)
        anpSurvey.$weekLabel.assign(to: &$surveyWeekTitle)
        if hasAcceptedTerms { resumeAfterAcceptance() }
        else { identity.discardCapture() }
    }

    private var servicesStarted = false

    private func resumeAfterAcceptance() {
        guard hasAcceptedTerms else { return }
        rehydrateAuth()
        reloadCityData()
        if servicesStarted {
            identity.dispatchPending()
            sendChargingReports()
            premiumStore.foregrounded()
        } else {
            servicesStarted = true
            identity.start()
            sendChargingReports()
            premiumStore.start()
            evCatalog.attach(self)
        }
    }

    /// Charging reports kept without a connection leave when the app is open again.
    func sendChargingReports() {
        guard !isOfflineSimulation, let scope = privateAccountScope else { return }
        let queue = chargingReports
        let client = communityGateway
        Task { _ = await queue.send(scope: scope, client: client) }
    }

    private func purgeChargingReports() {
        let queue = chargingReports
        Task { await queue.purge() }
    }

    public var selectedMunicipality: Municipality? { municipalityCatalog.municipality(code: snapshot.selectedMunicipalityCode) }

    public var municipalityLabel: String { selectedMunicipality?.displayTitle ?? String(localized: "android.feed_choose_city") }

    public var surveyWeekLabel: String { surveyWeekTitle }

    public var sortedStations: [StationRecord] {
        sortStationRows(stations)
    }

    func sortStationRows(_ rows: [StationRecord]) -> [StationRecord] {
        let fuel = snapshot.selectedFuel
        let referenceLocation = sortOrder == .distance ? recentMapCoordinate(at: .now) : nil
        return rows.sorted { lhs, rhs in
            switch sortOrder {
            case .lowestPrice:
                let lp = communityObservation(stationId: lhs.id, product: fuel)?.amountMilli ?? Int64.max
                let rp = communityObservation(stationId: rhs.id, product: fuel)?.amountMilli ?? Int64.max
                if lp != rp { return lp < rp }
                return lhs.name < rhs.name
            case .mostRecent:
                let lt = communityObservation(stationId: lhs.id, product: fuel)?.observedEpochSeconds ?? 0
                let rt = communityObservation(stationId: rhs.id, product: fuel)?.observedEpochSeconds ?? 0
                if lt != rt { return lt > rt }
                return lhs.name < rhs.name
            case .distance:
                guard let referenceLocation else { return lhs.name < rhs.name }
                if lhs.pinTier.allowsMapPin != rhs.pinTier.allowsMapPin { return lhs.pinTier.allowsMapPin }
                guard lhs.pinTier.allowsMapPin else { return lhs.name < rhs.name }
                return lhs.distanceKm(fromLat: referenceLocation.latitude, fromLon: referenceLocation.longitude)
                    < rhs.distanceKm(fromLat: referenceLocation.latitude, fromLon: referenceLocation.longitude)
            case .name:
                return lhs.name.localizedCaseInsensitiveCompare(rhs.name) == .orderedAscending
            }
        }
    }

    var communityExpiryDates: [Date] {
        communityExpiries.values.map { Date(timeIntervalSince1970: Double($0)) }.sorted()
    }

    var standardTankOffers: [CommunityPriceObservation] {
        visibleCommunityFeed.filter {
            $0.condition == .standard && $0.product.unitWire == "L" && communityExpiries[$0.id] != nil
        }
    }

    public var visibleCommunityFeed: [CommunityPriceObservation] {
        let fuel = snapshot.selectedFuel
        guard let city = selectedMunicipality else { return [] }
        let now = Int64(Date().timeIntervalSince1970)
        let values = communityFeed.filter {
            $0.product == fuel && $0.municipalityCode == city.ibgeCode && (communityExpiries[$0.id].map { $0 > now } ?? true)
        }
        switch feedSortOrder {
        case .recent:
            return values.sorted { $0.observedEpochSeconds > $1.observedEpochSeconds }
        case .cheapest:
            return values.sorted { $0.amountMilli < $1.amountMilli }
        case .best, .worst:
            return values
        }
    }

    public func communityObservation(stationId: String, product: FuelProduct) -> CommunityPriceObservation? {
        let now = Int64(Date().timeIntervalSince1970)
        return communityFeed.first {
            $0.stationId == stationId && $0.product == product && (communityExpiries[$0.id].map { $0 > now } ?? true)
        }
    }

    /// Light until the person turns the dark theme on, as on Android.
    public var preferredColorScheme: ColorScheme {
        snapshot.darkThemeEnabled == true ? .dark : .light
    }

    // MARK: - Navigation (B-BR-NAV-01/02)

    public func selectTab(_ tab: AppTab) {
        if selectedTab == tab {
            resetPath(for: tab)
        } else {
            selectedTab = tab
            resetPath(for: tab)
        }
    }

    private func resetPath(for tab: AppTab) {
        switch tab {
        case .explore: explorePath = NavigationPath()
        case .community: communityPath = NavigationPath()
        case .map: mapPath = NavigationPath()
        case .profile: profilePath = NavigationPath()
        }
    }

    // MARK: - Terms & Onboarding

    func acceptTerms(ticked: Bool) -> Bool {
        let now = Int64(Date().timeIntervalSince1970 * 1_000)
        guard acceptedTerms == nil, let saved = store.acceptTerms(ticked: ticked, nowMillis: now),
              saved.isCurrent(nowMillis: now) else { return false }
        termsDocumentsChanged = false
        acceptedTerms = saved
        resumeAfterAcceptance()
        anpSurvey.automaticSyncIfDue()
        return true
    }

    func revokeTerms() -> Bool {
        guard store.revokeTerms() else { return false }
        closeTermsGate(changed: false)
        return true
    }

    func recheckTerms() {
        guard hasAcceptedTerms else { return }
        let saved = store.readTerms()
        let now = Int64(Date().timeIntervalSince1970 * 1_000)
        if let saved, saved.isCurrent(nowMillis: now) {
            if acceptedTerms != saved { acceptedTerms = saved }
        } else {
            closeTermsGate(changed: saved?.documentsChanged == true)
        }
    }

    private func closeTermsGate(changed: Bool) {
        termsDocumentsChanged = changed
        acceptedTerms = nil
        identity.discardCapture()
        clearMapLocation()
        activeSheet = nil
        selectedStation = nil
        navigation.stop()
        navigation.refreshRecovery(in: nil)
        driverGPS.stop()
        navigationDestination = nil
        directoryRead?.cancel()
        communityRead?.cancel()
        cityReadGeneration = UUID()
        anpSurvey.cancelSync()
        premiumStore.invalidate()
        trainingConsent.backgrounded()
        driverAccounting.backgrounded()
        explorePath = NavigationPath()
        communityPath = NavigationPath()
        mapPath = NavigationPath()
        profilePath = NavigationPath()
    }

    /// Publish a preference only after its atomic write succeeds.
    func saveSelection(_ next: PersistedAppSnapshot) -> Bool {
        do {
            try store.saveChecked(next)
            if next.selectedMunicipalityCode != snapshot.selectedMunicipalityCode {
                identity.discardCapture()
            }
            snapshot = next
            return true
        } catch {
            return false
        }
    }

    /// Opens Explore without a city. Skipping also stops the download; a tab or the city list leaves it running.
    func skipSetup(keepingDownload: Bool = false) {
        if !keepingDownload { anpSurvey.firstRun.cancel() }
        selectedTab = .explore
        skippedSetup = true
        suppressCityFollow = true
    }

    /// B-BR-FIRST-01: the city list opens at once. A survey still on its way holds the chosen city.
    func chooseSetupCity() {
        guard !finishSetup(openPicker: true) else { return }
        skipSetup(keepingDownload: true)
        activeSheet = .locationPicker
    }

    func finishSetup(openPicker: Bool = false, city: Municipality? = nil) -> Bool {
        guard !snapshot.onboardingCompleted else { return true }
        guard anpSurvey.displayWeek != nil else { return false }
        var next = snapshot
        next.onboardingCompleted = true
        if let city { next.selectedMunicipalityCode = city.ibgeCode }
        guard saveSelection(next) else { return false }
        selectedTab = .explore
        if openPicker { activeSheet = .locationPicker }
        if openPicker { suppressCityFollow = true }
        lastCityLookup = ProcessInfo.processInfo.systemUptime
        if let city {
            reloadCityData()
            anpSurvey.loadStationDetail(for: city)
        }
        return true
    }

    /// A single foreground reading. Only the resulting station rows leave this method.
    private func nearbyDirectory() async -> (matches: [NearbyStationMatch], accuracy: Double)? {
        let origin = snapshot.apiEnvironment
        let choice = cityChoiceGeneration
        guard !isOfflineSimulation, origin == .staging, let request = mapLocationRequest else { return nil }
        let (reading, point) = await locationManager.requestOneShotFix()
        guard !Task.isCancelled, !reading.simulated, reading.permissionGranted, reading.hasAccuracy,
              reading.accuracyMeters.isFinite, reading.accuracyMeters >= 0,
              let age = reading.fixAgeSeconds, age >= 0, age <= PortableLocation.maxFixAgeSeconds,
              let point, CLLocationCoordinate2DIsValid(point),
              request == mapLocationRequest, locationManager.currentAuthorizationStatus(),
              choice == cityChoiceGeneration, snapshot.apiEnvironment == origin, !isOfflineSimulation else { return nil }
        // Capture the origin before suspension. Do not let a settings change redirect this fix.
        let client = AbastevoHttpClient(environment: origin)
        guard let matches = try? await client.nearbyStations(latitude: point.latitude, longitude: point.longitude),
              !Task.isCancelled, snapshot.apiEnvironment == origin, !isOfflineSimulation,
              request == mapLocationRequest, locationManager.currentAuthorizationStatus(),
              choice == cityChoiceGeneration else { return nil }
        return (matches, reading.accuracyMeters)
    }

    private func nearestCity(_ matches: [NearbyStationMatch]) -> Municipality? {
        for match in matches {
            if let code = match.municipalityCode, let city = municipalityCatalog.municipality(code: code),
               city.state == match.state { return city }
        }
        return nil
    }

    func deviceCity() async -> Municipality? {
        guard let result = await nearbyDirectory() else { return nil }
        return nearestCity(result.matches)
    }

    func followCityIfDue() async {
        guard !suppressCityFollow, snapshot.onboardingCompleted, anpSurvey.displayWeek != nil,
              activeSheet == nil, selectedTab == .explore, !isOfflineSimulation else { return }
        let now = ProcessInfo.processInfo.systemUptime
        if let lastCityLookup, now - lastCityLookup < 15 * 60 { return }
        lastCityLookup = now
        guard let result = await nearbyDirectory(), !Task.isCancelled,
              selectedTab == .explore, activeSheet == nil else { return }
        follow(nearestCity(result.matches))
    }

    private func follow(_ city: Municipality?) {
        guard let city, !suppressCityFollow, city != selectedMunicipality else { return }
        let previous = snapshot.selectedMunicipalityCode
        guard storeMunicipality(city) else { return }
        previousCityCode = previous
        followedCity = city
    }

    func undoCityFollow() {
        guard let previousCityCode, let followedCity, selectedMunicipality == followedCity else { return }
        var next = snapshot
        next.selectedMunicipalityCode = previousCityCode
        guard saveSelection(next) else { return }
        stopCityFollow()
        reloadCityData()
        if let city = selectedMunicipality { anpSurvey.loadStationDetail(for: city) }
    }

    func captureStationChoices(followDeviceCity: Bool = true) async -> PhotoStationChoices? {
        guard let result = await nearbyDirectory(), !Task.isCancelled else { return nil }
        let deviceCity = nearestCity(result.matches)
        if followDeviceCity && anpSurvey.displayWeek != nil {
            lastCityLookup = ProcessInfo.processInfo.systemUptime
            follow(deviceCity)
        }
        return PhotoStationChoices(matches: result.matches, accuracy: result.accuracy, city: selectedMunicipality)
    }

    /// The message about the followed city is gone; the city stays.
    func cityFollowShown() { followedCity = nil }

    private func stopCityFollow() {
        suppressCityFollow = true
        cityChoiceGeneration = UUID()
        followedCity = nil
        previousCityCode = nil
    }

    // MARK: - Preferences & Catalog

    @discardableResult
    public func selectMunicipality(_ city: Municipality) -> Bool {
        guard storeMunicipality(city) else { return false }
        stopCityFollow()
        return true
    }

    private func storeMunicipality(_ city: Municipality) -> Bool {
        guard let week = anpSurvey.displayWeek,
              anpSurvey.service.store.averages(weekId: week.id)?.isEmpty == false else {
            anpSurvey.reloadLocal()
            return false
        }
        var next = snapshot
        next.selectedMunicipalityCode = city.ibgeCode
        guard saveSelection(next) else { return false }
        reloadCityData()
        anpSurvey.loadStationDetail(for: city)
        return true
    }

    public func selectFuel(_ fuel: FuelProduct) {
        guard snapshot.selectedFuel != fuel else { return }
        snapshot.selectedFuel = fuel
        persist()
        reloadCityData()
    }

    public func setTheme(dark: Bool?) {
        snapshot.darkThemeEnabled = dark
        persist()
    }

    public var canSwitchApiEnvironment: Bool {
        !isAuthWorking && keychain.load() == nil && keychain.loadKey() == nil
    }

    public func setApiEnvironment(_ env: ApiEnvironment) {
        guard env != snapshot.apiEnvironment, canSwitchApiEnvironment else { return }
        apiEnvironmentError = nil
        guard migrateSavedMapIfNeeded() else {
            apiEnvironmentError = SavedMapError.localStorage.savedMessage
            return
        }
        let cleanup = purgeSavedAndEstimatedData(accountId: currentAccountIdOrNil, origin: snapshot.apiEnvironment.origin)
        guard cleanup.savedMap, cleanup.estimates else {
            apiEnvironmentError = String(localized: "account.map_preferences.origin_cleanup_failed")
            return
        }
        driverAccounting.purge()
        clearMapLocation()
        purgeDriverGps(previousOrigin: snapshot.apiEnvironment.origin)
        navigation.stop()
        navigationDestination = nil
        purgeVehiclePreferences(previousOrigin: snapshot.apiEnvironment.origin)
        trainingConsent.purgeProtectedState(keepPendingRevocations: true)
        qualityPublicCache.purge()
        qualityReportJournal.purge()
        advancedAlerts.purge()
        purgeChargingReports()
        personalInbox.purge()
        profileHeader.purge()
        let previousDriverOrigin = snapshot.apiEnvironment.origin
        snapshot.driverShifts.removeAll { $0.ownerApiOrigin == nil || $0.ownerApiOrigin == previousDriverOrigin }
        premiumStore.invalidate()
        snapshot.apiEnvironment = env
        openReferences = nil
        refreshSavedMap()
        httpClient.environment = env
        identity.updateEnvironment(env)
        driverAccounting.contextChanged()
        configureCommunitySafety()
        configureTrainingConsent()
        enterprise.purgeOwnedData()
        persist()
        evCatalog.originChanged()
        reloadCityData()
    }

    public func togglePriceDropAlert(product: FuelProduct) {
        if let idx = snapshot.priceDropAlerts.firstIndex(of: product.rawValue) {
            snapshot.priceDropAlerts.remove(at: idx)
        } else {
            snapshot.priceDropAlerts.append(product.rawValue)
        }
        persist()
    }

    public func reloadCityData() {
        directoryRead?.cancel()
        communityRead?.cancel()
        let generation = UUID()
        cityReadGeneration = generation
        let municipality = selectedMunicipality
        let fuel = snapshot.selectedFuel
        let order = feedSortOrder
        let client = httpClient
        let cache = publicReadCache
        let origin = snapshot.apiEnvironment.origin

        stations = []
        communityFeed = []
        communityExpiries = [:]
        nextStationCursor = nil
        isLoadingMoreStations = false
        stationPageUnavailable = false
        nextCommunityCursor = nil
        isLoadingMoreCommunity = false
        communityReadFailed = false
        communityTrimmed = false
        directoryCachedAt = nil
        communityExpiredCount = 0
        hasNewCommunityPrices = false
        communityHead = []
        communityRefresh = CommunityFeedRefresh()
        anpSurvey.cityContextChanged()
        guard let municipality else {
            stationReadState = .unavailable
            communityReadState = .unavailable
            return
        }
        guard !isOfflineSimulation else {
            applyCachedDirectory(origin: origin, municipality: municipality)
            applyCachedCommunity(origin: origin, municipality: municipality, fuel: fuel, sort: order)
            return
        }
        stationReadState = .loading
        communityReadState = .loading

        directoryRead = Task { [weak self] in
            let loaded = try? await client.fetchStations(in: municipality)
            guard !Task.isCancelled, let self, self.cityReadGeneration == generation else { return }
            guard let page = loaded else {
                self.applyCachedDirectory(origin: origin, municipality: municipality)
                return
            }
            self.stations = page.stations
            self.nextStationCursor = page.nextCursor
            self.stationReadState = .loaded
            cache.saveDirectory(origin: origin, municipalityCode: municipality.ibgeCode, stations: page.stations)
            self.publicCatalog.syncIfDue()
        }
        communityRead = Task { [weak self] in
            let fetched = try? await client.fetchCommunityFeedPage(
                state: municipality.state, municipalityCode: municipality.ibgeCode, fuel: fuel, sort: order
            )
            guard !Task.isCancelled, let self, self.cityReadGeneration == generation else { return }
            guard let page = fetched else {
                self.communityRefresh.failed(at: Date())
                self.applyCachedCommunity(origin: origin, municipality: municipality, fuel: fuel, sort: order)
                return
            }
            self.communityRefresh.succeeded(at: Date())
            self.showCommunityHead(page)
            cache.saveCommunityFeed(origin: origin, municipalityCode: municipality.ibgeCode, fuel: fuel, sort: order, items: page.items)
        }
    }

    private func showCommunityHead(_ page: CommunityFeedPage) {
        let now = Int64(Date().timeIntervalSince1970)
        let live = page.items.filter { $0.isLive(nowEpochSeconds: now) }
        communityFeed = live.map(\.observation)
        communityExpiries = Dictionary(live.map { ($0.observation.id, $0.expiresAtEpochSeconds) }, uniquingKeysWith: { first, _ in first })
        communityHead = communityFeed
        nextCommunityCursor = page.nextCursor
        communityExpiredCount = 0
        communityReadState = .loaded
        communityReadFailed = false
        communityTrimmed = false
        hasNewCommunityPrices = false
    }

    /// Reads the first page again while the feed is open, without a spinner and without moving a longer list.
    func refreshCommunityFeedIfDue() async {
        guard !isLoadingMoreCommunity, communityRefresh.isDue(at: Date()) else { return }
        await readCommunityHead(restarts: false)
    }

    /// The person asked for the newest prices. Those on the screen stay until the answer arrives.
    func refreshCommunityPrices() async {
        guard !communityFeed.isEmpty, !isOfflineSimulation else {
            await refreshCityData()
            return
        }
        communityPageTurn += 1
        isLoadingMoreCommunity = false
        await readCommunityHead(restarts: true)
    }

    private func readCommunityHead(restarts: Bool) async {
        guard !isOfflineSimulation, communityReadState != .loading, let municipality = selectedMunicipality else { return }
        let generation = cityReadGeneration
        let fuel = snapshot.selectedFuel
        let sort = feedSortOrder
        let page = try? await httpClient.fetchCommunityFeedPage(
            state: municipality.state, municipalityCode: municipality.ibgeCode, fuel: fuel, sort: sort
        )
        guard !Task.isCancelled, cityReadGeneration == generation else { return }
        guard let page else {
            communityRefresh.failed(at: Date())
            communityReadFailed = true
            return
        }
        communityRefresh.succeeded(at: Date())
        publicReadCache.saveCommunityFeed(
            origin: snapshot.apiEnvironment.origin, municipalityCode: municipality.ibgeCode, fuel: fuel, sort: sort, items: page.items
        )
        if !restarts, communityFeed.count > communityHead.count || isLoadingMoreCommunity || communityTrimmed {
            communityReadFailed = false
            let now = Int64(Date().timeIntervalSince1970)
            hasNewCommunityPrices = page.items.filter { $0.isLive(nowEpochSeconds: now) }.map(\.observation) != communityHead
        } else {
            showCommunityHead(page)
        }
    }

    /// The complete offline copy when the person keeps one, otherwise the last page read online.
    func savedDirectory(origin: String, municipalityCode: String) -> CachedDirectory? {
        publicCatalog.directory(origin: origin, municipalityCode: municipalityCode)
            ?? publicReadCache.directory(origin: origin, municipalityCode: municipalityCode)
    }

    /// Last directory saved for this origin and city, labelled with its save time.
    private func applyCachedDirectory(origin: String, municipality: Municipality) {
        guard let cached = savedDirectory(origin: origin, municipalityCode: municipality.ibgeCode) else {
            stationReadState = .unavailable
            return
        }
        stations = cached.stations
        nextStationCursor = nil
        directoryCachedAt = Date(timeIntervalSince1970: TimeInterval(cached.savedAtEpochSeconds))
        stationReadState = .loaded
    }

    /// Saved community prices still before their server expiry; expired ones are only counted.
    private func applyCachedCommunity(origin: String, municipality: Municipality, fuel: FuelProduct, sort: FeedSortOrder) {
        communityReadFailed = true
        guard let cached = publicReadCache.communityFeed(origin: origin, municipalityCode: municipality.ibgeCode, fuel: fuel, sort: sort) else {
            communityReadState = .unavailable
            return
        }
        let now = Int64(Date().timeIntervalSince1970)
        let live = cached.items.filter { $0.isLive(nowEpochSeconds: now) }
        communityFeed = live.map(\.observation)
        communityExpiries = Dictionary(live.map { ($0.observation.id, $0.expiresAtEpochSeconds) }, uniquingKeysWith: { first, _ in first })
        communityExpiredCount = cached.expiredCount(nowEpochSeconds: now)
        communityReadState = .loaded
    }

    public func refreshCityData() async {
        reloadCityData()
        let directory = directoryRead
        let community = communityRead
        await directory?.value
        await community?.value
    }

    public func loadMoreStations() async {
        guard !isLoadingMoreStations, let cursor = nextStationCursor, let municipality = selectedMunicipality else { return }
        let generation = cityReadGeneration
        isLoadingMoreStations = true
        stationPageUnavailable = false
        let page = try? await httpClient.fetchStations(in: municipality, after: cursor)
        guard cityReadGeneration == generation else { return }
        isLoadingMoreStations = false
        guard !Task.isCancelled else { return }
        guard let page else {
            stationPageUnavailable = true
            return
        }
        let currentIds = Set(stations.map(\.id))
        stations.append(contentsOf: page.stations.filter { !currentIds.contains($0.id) })
        nextStationCursor = cursor == page.nextCursor ? nil : page.nextCursor
    }

    /// The map draws the whole city, so while it is open it asks for the pages the list reads one by one.
    func loadWholeCity() async {
        let generation = cityReadGeneration
        await directoryRead?.value
        var pages = MapCityPages()
        var gained = false
        while !Task.isCancelled, generation == cityReadGeneration, !isOfflineSimulation {
            // The list may be reading a page of its own.
            if isLoadingMoreStations {
                try? await Task.sleep(for: .milliseconds(200))
                continue
            }
            guard let cursor = pages.next(nextStationCursor) else { break }
            await loadMoreStations()
            guard !stationPageUnavailable, nextStationCursor != cursor else { return }
            gained = true
        }
        guard gained, !Task.isCancelled, generation == cityReadGeneration, nextStationCursor == nil,
              let city = selectedMunicipality else { return }
        publicReadCache.saveDirectory(
            origin: snapshot.apiEnvironment.origin, municipalityCode: city.ibgeCode, stations: stations
        )
    }

    public func loadMoreCommunity() async {
        guard !isOfflineSimulation, !isLoadingMoreCommunity,
              let cursor = nextCommunityCursor, let municipality = selectedMunicipality else { return }
        let generation = cityReadGeneration
        let fuel = snapshot.selectedFuel
        let sort = feedSortOrder
        isLoadingMoreCommunity = true
        communityPageTurn += 1
        let turn = communityPageTurn
        let page = try? await httpClient.fetchCommunityFeedPage(
            state: municipality.state, municipalityCode: municipality.ibgeCode, fuel: fuel, sort: sort, after: cursor
        )
        guard cityReadGeneration == generation, communityPageTurn == turn else { return }
        isLoadingMoreCommunity = false
        guard !Task.isCancelled else { return }
        guard let page else {
            communityReadFailed = true
            return
        }
        communityReadFailed = false
        let now = Int64(Date().timeIntervalSince1970)
        let live = page.items.filter { $0.isLive(nowEpochSeconds: now) }
        for item in live where communityExpiries[item.observation.id] == nil {
            communityExpiries[item.observation.id] = item.expiresAtEpochSeconds
        }
        let longer = CommunityFeedWindow.appending(live.map(\.observation), to: communityFeed, id: \.stationId)
        communityFeed = longer.items
        communityTrimmed = communityTrimmed || longer.trimmed
        nextCommunityCursor = cursor == page.nextCursor ? nil : page.nextCursor
    }

    public func officialPrices(for station: StationRecord) async throws -> [OfficialStationPrice] {
        guard !isOfflineSimulation else { throw HttpClientError.unavailable }
        let generation = cityReadGeneration
        let prices = try await httpClient.fetchOfficialStationPrices(stationId: station.id)
        guard cityReadGeneration == generation else { throw CancellationError() }
        return prices
    }

    // MARK: - One-shot Core Location (no polling / no background)

    public func requestOneShotDeviceLocation(forMap: Bool = true) async {
        if forMap { await requestMapLocation(); return }
        guard let request = mapLocationRequest else { return }
        let (reading, coord) = await locationManager.requestOneShotFix()
        guard !Task.isCancelled, request == mapLocationRequest else { return }
        let risk = PortableLocation.classify(
            PortableLocation.FixInput(
                permissionGranted: reading.permissionGranted,
                hasFix: coord != nil,
                sourceInfoPresent: reading.sourceInfoAvailable,
                simulated: reading.simulated,
                accuracyMeters: reading.hasAccuracy ? reading.accuracyMeters : nil,
                fixAgeSeconds: reading.fixAgeSeconds,
                clockSkewSeconds: 0,
                manual: false
            )
        )
        self.lastLocationRisk = risk
    }

    // MARK: - Auth & Account Management

    public func rehydrateAuth() {
        let previousAccount = currentAccountIdOrNil
        let state = authFlow.rehydrate()
        self.authFlowState = state
        driverGPS.verifyOwner()
        if previousAccount != currentAccountIdOrNil {
            _ = identity.recoverCapture()
            clearMapLocation()
            premiumStore.invalidate()
            navigation.stop()
            navigationDestination = nil
        }
        accountAccess.ownerChanged(to: currentAccountIdOrNil)
        switch state {
        case .active(let session), .needsRefresh(let session):
            self.signedInAlias = accountAccess.publicName(for: session.accountId)
                ?? authFlow.currentKey()?.username
                ?? String(localized: "auth.account.shortLabel", defaultValue: "Account \(String(session.accountId.prefix(6)))")
        case .pendingKeyAccount, .loggedOut:
            self.signedInAlias = nil
        }
        refreshSavedMap()
        configureCommunitySafety()
        configureTrainingConsent()
        driverAccounting.contextChanged()
    }

    public func configureTrainingConsent() {
        let client = communityGateway
        // An expired 15-minute access token still names the owner: the consent calls refresh it
        // through `liveSession()` and the server authenticates the signed proof (Android
        // `TrainingConsentOwner` accepts NeedsRefresh too).
        let session: PortableAuth.Session?
        switch authFlowState {
        case .active(let stored), .needsRefresh(let stored):
            session = isAuthWorking ? nil : stored
        case .pendingKeyAccount, .loggedOut:
            session = nil
        }
        let ownerScope = session != nil ? client.transport.ownerScope() : nil
        trainingConsent.configure(client: client, origin: snapshot.apiEnvironment.origin,
                                  ownerScope: ownerScope, familyId: session?.familyId, offline: isOfflineSimulation)
    }

    private func configureCommunitySafety() {
        let client = communityGateway
        let scope = currentAccountIdOrNil == nil ? nil : client.transport.ownerScope()
        communitySafety.configure(client: client, ownerScope: scope, origin: snapshot.apiEnvironment.origin)
    }

    public var currentAccountIdOrNil: String? {
        switch authFlowState {
        case .active(let session), .needsRefresh(let session):
            return session.accountId
        case .pendingKeyAccount, .loggedOut:
            return nil
        }
    }

    public func loginWithAccountKey(_ rawKey: String) {
        let flow = authFlow
        runAuth({ flow.loginWithKey(rawKey: rawKey) }) { viewModel, result in
            switch result {
            case .ok:
                viewModel.authStatusMessage = String(localized: "auth.key.restored")
                viewModel.completeSignIn()
            case .err(let verdict):
                viewModel.authStatusMessage = Self.authErrorMessage(for: verdict)
            }
        }
    }

    /// Hands the pending raw nonce to one Apple reply (sign-in or re-authentication) and forgets it.
    func takeAppleNonce() -> String? {
        let raw = pendingAppleNonce
        pendingAppleNonce = nil
        return raw
    }

    /// Value for `ASAuthorizationAppleIDRequest.nonce`; the raw nonce stays here until the reply arrives.
    public func prepareAppleSignInNonce() -> String? {
        guard let raw = AppleSignInNonce.makeRawNonce() else {
            pendingAppleNonce = nil
            return nil
        }
        pendingAppleNonce = raw
        return AppleSignInNonce.requestNonce(forRaw: raw)
    }

    public func completeAppleSignIn(identityToken: Data?, authorizationCode: Data?) {
        guard let rawNonce = pendingAppleNonce else {
            authStatusMessage = String(localized: "auth.apple.startFailed")
            return
        }
        pendingAppleNonce = nil
        guard let tokenData = identityToken,
              let idToken = String(data: tokenData, encoding: .utf8),
              !idToken.isEmpty else {
            authStatusMessage = String(localized: "auth.apple.tokenMissing")
            return
        }
        guard !isOfflineSimulation else {
            authStatusMessage = String(localized: "auth.apple.connect")
            return
        }
        let code = authorizationCode.flatMap { String(data: $0, encoding: .utf8) }
        let hasKeyAccount = authFlow.currentKey() != nil
        let flow = authFlow
        runAuth({
            flow.loginWithProvider(
                provider: PortableAuth.providerApple,
                idToken: idToken,
                rawNonce: rawNonce,
                authorizationCode: code
            )
        }) { viewModel, result in
            switch result {
            case .ok(let outcome):
                viewModel.authStatusMessage = outcome.created ? String(localized: "auth.apple.accountCreated") : String(localized: "auth.apple.signedIn")
                viewModel.completeSignIn()
            case .err(let verdict):
                if verdict == AuthFlow.clientInvalid && hasKeyAccount {
                    viewModel.authStatusMessage = String(localized: "auth.apple.keyAccountActive")
                } else {
                    viewModel.authStatusMessage = Self.authErrorMessage(for: verdict)
                }
            }
        }
    }

    public func failAppleSignIn(cancelled: Bool) {
        pendingAppleNonce = nil
        authStatusMessage = cancelled ? String(localized: "auth.apple.cancelled") : String(localized: "auth.apple.deviceUnavailable")
    }

    /// Mirrors Android AuthViewModel; provider refusals share one public message.
    private static func authErrorMessage(for verdict: String) -> String {
        AccountAccessCopy.message(for: AccountAccessError(verdict: verdict))
    }

    /// After any login: refresh the visible state, then register and bind the device key for owner-signed writes.
    func completeSignIn() {
        rehydrateAuth()
        identity.afterSignIn()
        premiumStore.foregrounded()
    }

    /// Runs one blocking `AuthFlow` call off the main actor and applies its result on the main actor.
    func runAuth<T>(
        _ work: @escaping @Sendable () -> T,
        apply: @escaping (AppStateViewModel, T) -> Void
    ) {
        isAuthWorking = true
        driverGPS.verifyOwner()
        configureTrainingConsent()
        Task { [weak self] in
            let result = await AuthBlockingWork.run(work)
            guard let self else { return }
            self.isAuthWorking = false
            apply(self, result)
            self.configureTrainingConsent()
            self.driverAccounting.contextChanged()
        }
    }

    public func logout() {
        clearMapLocation()
        premiumStore.invalidate()
        let ownerId = currentAccountIdOrNil
        let cleanup = purgeSavedAndEstimatedData(accountId: ownerId, origin: snapshot.apiEnvironment.origin)
        driverAccounting.purge()
        purgeDriverGps()
        navigation.stop()
        navigationDestination = nil
        purgeVehiclePreferences()
        trainingConsent.purgeProtectedState(keepPendingRevocations: true)
        qualityPublicCache.purge()
        qualityReportJournal.purge()
        advancedAlerts.purge()
        purgeChargingReports()
        personalInbox.purge()
        profileHeader.purge()
        communitySafety.clear()
        photoCache.purgeAll()
        identity.purgeOwnedData()
        enterprise.purgeOwnedData()
        ledger.purgeOwnedData(accountId: ownerId)
        store.purgeOwnedData(snapshot: &snapshot, ownerAccountId: ownerId)
        let flow = authFlow
        runAuth({ flow.logout() }) { viewModel, _ in
            viewModel.rehydrateAuth()
            viewModel.authStatusMessage = cleanup.savedMap && cleanup.estimates
                ? String(localized: "auth.account.signedOutPurged")
                : String(localized: "account.map_preferences.logout_cleanup_failed")
        }
    }

    public func deleteAccountAndPurge() {
        guard !isOfflineSimulation, let ownerId = currentAccountIdOrNil else {
            authStatusMessage = String(localized: "auth.delete.connect")
            return
        }
        let flow = authFlow
        clearMapLocation()
        premiumStore.invalidate()
        runAuth({ flow.deleteAccount() }) { viewModel, result in
            switch result {
            case .ok:
                viewModel.finishAccountDeletion(ownerId: ownerId)
            case .err(let verdict):
                viewModel.rehydrateAuth()
                guard viewModel.currentAccountIdOrNil == ownerId else { return }
                let refusal = AccountAccessError(verdict: verdict)
                viewModel.authStatusMessage = [.revendasRenewal, .pautaRenewal].contains(refusal)
                    ? AccountAccessCopy.message(for: refusal) : String(localized: "auth.delete.failed")
            }
        }
    }

    private func finishAccountDeletion(ownerId: String) {
        UserDefaults.standard.removeObject(forKey: AccountProtection.dismissedKey)
        driverAccounting.purge()
        purgeDriverGps()
        navigation.stop()
        navigationDestination = nil
        purgeVehiclePreferences()
        trainingConsent.purgeProtectedState()
        qualityPublicCache.purge()
        qualityReportJournal.purge()
        advancedAlerts.purge()
        purgeChargingReports()
        personalInbox.purge()
        profileHeader.purge()
        communitySafety.clear()
        proofSigner.resetKey()
        identity.forgetDeviceIdentity()
        enterprise.purgeOwnedData()
        ledger.purgeOwnedData(accountId: ownerId)
        photoCache.purgeAll()
        store.purgeOwnedData(snapshot: &snapshot, ownerAccountId: ownerId)
        let cleanup = purgeSavedAndEstimatedData(accountId: ownerId, origin: snapshot.apiEnvironment.origin)
        rehydrateAuth()
        switch cleanup {
        case (true, true):
            authStatusMessage = String(localized: "auth.delete.accepted")
        case (false, true):
            authStatusMessage = String(localized: "map.saved.account_delete_cleanup_failed")
        case (true, false):
            authStatusMessage = String(localized: "ledger.estimate.account_delete_cleanup_failed")
        case (false, false):
            authStatusMessage = String(localized: "account.map_preferences.deletion_cleanup_failed")
        }
    }

    private func purgeSavedAndEstimatedData(
        accountId: String?, origin: String
    ) -> (savedMap: Bool, estimates: Bool) {
        guard let savedScope = SavedMapScope(owner: accountId ?? SavedMapScope.guest, origin: origin),
              let estimateScope = LedgerEstimateScope(accountId: accountId, origin: origin) else {
            return (false, false)
        }
        if presentedSavedMapScope == savedScope {
            presentedSavedMapScope = nil
            savedMapInventory = SavedMapInventory()
        }
        tripRecording.stopCollecting()
        let savedMapPurged: Bool
        do {
            try savedMapStore.erase(savedScope)
            savedMapPurged = true
        } catch {
            savedMapPurged = false
        }
        let estimatesPurged: Bool
        do {
            try ledger.eraseEstimatedEfficiency(in: estimateScope)
            estimatesPurged = true
        } catch {
            estimatesPurged = false
        }
        return (savedMapPurged, estimatesPurged)
    }

    public func exportMyDataJson() -> String {
        var local = snapshot
        let map = visibleSavedMap
        local.savedPlaces = map.legacyPlaces
        local.savedTrips = map.legacyTrips
        let encoder = JSONEncoder()
        guard let snapshotData = try? encoder.encode(local),
              var document = (try? JSONSerialization.jsonObject(with: snapshotData)) as? [String: Any] else {
            return "{}"
        }
        if let data = try? encoder.encode(map), let ownedMap = try? JSONSerialization.jsonObject(with: data) {
            document["savedMap"] = ownedMap
        }
        guard let export = try? JSONSerialization.data(withJSONObject: document, options: [.prettyPrinted, .sortedKeys]) else {
            return "{}"
        }
        return String(decoding: export, as: UTF8.self)
    }

    // MARK: - Contributions and Photo Pipeline

    /// Queues a signed price observation (`POST /v1/observations`). An evidence photo needs a capture grant
    /// for the same station and a capture inside its camera window; other photos never leave the device.
    public func submitPriceContribution(
        station: StationRecord,
        product: FuelProduct,
        priceText: String,
        condition: PriceConditionKind,
        evidencePhoto: Data?,
        photoMime: String,
        photoCapturedAtMillis: Int64?,
        photoGrant: PhotoCaptureGrant?
    ) -> Result<CommunityOutboxItem, AppValidationError> {
        let milli: Int64
        do {
            milli = try PortableMoney.parse(PortableMoney.canonicalUserInput(priceText))
        } catch is PortableMoneyError {
            let example = (Decimal(5_999) / 1_000).formatted(.number.precision(.fractionLength(3)))
            return .failure(AppValidationError(String(localized: "community.price.invalidExample", defaultValue: "Enter a valid price, for example \(example).")))
        } catch {
            return .failure(AppValidationError(String(localized: "community.price.invalid")))
        }
        return submitPriceReview(
            station: station, amounts: [product: milli], condition: condition, evidencePhoto: evidencePhoto,
            photoMime: photoMime, photoCapturedAtMillis: photoCapturedAtMillis, photoGrant: photoGrant
        ).flatMap { items in
            guard let item = items.first else { return .failure(AppValidationError(String(localized: "capture.queue_failed"))) }
            return .success(item)
        }
    }

    func submitPriceReview(
        station: StationRecord, amounts: [FuelProduct: Int64], condition: PriceConditionKind,
        evidencePhoto: Data?, photoMime: String, photoCapturedAtMillis: Int64?, photoGrant: PhotoCaptureGrant?
    ) -> Result<[CommunityOutboxItem], AppValidationError> {
        guard CommunityWire.isUuid(station.id), !amounts.isEmpty,
              amounts.values.allSatisfy({ (1...CommunityWire.maxAmountMilli).contains($0) }) else {
            return .failure(AppValidationError(String(localized: "community.price.invalid")))
        }
        guard CommunityWire.conditionWire(condition) != nil else {
            return .failure(AppValidationError(String(localized: "community.price.pixUnavailable")))
        }

        let nowMs = Int64(Date().timeIntervalSince1970 * 1000)
        var photo: CommunityPhotoEvidence?
        if evidencePhoto != nil || photoGrant != nil || photoCapturedAtMillis != nil {
            guard let bytes = evidencePhoto, !bytes.isEmpty, let grant = photoGrant, nowMs < grant.expiresAtMillis,
                  let capturedAt = photoCapturedAtMillis,
                  grant.admits(stationId: station.id, capturedAtMillis: capturedAt) else {
                return .failure(AppValidationError(String(localized: "community.photo.grantInvalid")))
            }
            guard condition == .standard else {
                return .failure(AppValidationError(String(localized: "android.capture_conditional_warning")))
            }
            switch photoFlow.prepareAt(intentBytes: bytes, mime: photoMime, capturedAtMillis: min(capturedAt, nowMs)) {
            case .ready(let id, _, _):
                photo = CommunityPhotoEvidence(
                    photoId: id,
                    captureId: grant.captureId,
                    capturedAtMillis: capturedAt,
                    captureExpiresAtMillis: grant.expiresAtMillis
                )
            case .refused("photo.storage"):
                return .failure(AppValidationError(String(localized: "capture.queue_failed")))
            case .refused(let code):
                return .failure(AppValidationError(String(localized: "community.photo.refused", defaultValue: "Photo refused (\(code)). Use JPEG, HEIC or PNG up to 256 KiB after compression.")))
            }
        }

        let drafts = FuelProduct.allCases.compactMap { product -> CommunityPriceDraft? in
            guard let amount = amounts[product] else { return nil }
            return CommunityPriceDraft(
                stationId: station.id, stationName: station.name, product: product, amountMilli: amount,
                condition: condition, capturedAtMillis: photo?.capturedAtMillis ?? nowMs, photo: photo
            )
        }
        guard let items = identity.enqueueReview(drafts) else {
            if let photo { photoFlow.discard(id: photo.photoId) }
            return .failure(AppValidationError(String(localized: "capture.queue_failed")))
        }
        return .success(items)
    }

    // MARK: - Station Comments & Forum

    /// Queues a station comment (`POST /v1/feedback/comments`, account session). Up to 280 Unicode scalars.
    public func publishStationComment(stationId: String, product: FuelProduct, text: String) -> Result<CommunityOutboxItem, AppValidationError> {
        let normalized = PortableText.normalize(text)
        guard PortableText.isValidComment(normalized) else {
            return .failure(AppValidationError(String(localized: "community.comment.length")))
        }
        let draft = CommunityTextDraft(text: normalized, stationId: stationId, product: product)
        guard let item = identity.enqueue(kind: .stationComment, price: nil, text: draft) else {
            return .failure(AppValidationError(String(localized: "identity.device.keyUnavailable")))
        }
        return .success(item)
    }

    func socialReadClient() throws -> AbastevoHttpClient {
#if DEBUG && targetEnvironment(simulator)
        if InterfaceTestData.isActive { return httpClient }
#endif
        guard !isOfflineSimulation else { throw HttpClientError.unavailable }
        return httpClient
    }

    /// Queues a forum topic (`POST /v1/forum/topics`, account session plus device proof). It enters moderation.
    public func publishForumTopic(
        categoryCode: String, title: String, body: String, uf: String?, municipalityIbge: Int?,
        fuel: ForumFuelProduct?, alias: String
    ) -> Result<CommunityOutboxItem, AppValidationError> {
        let cleanTitle = title.trimmingCharacters(in: .whitespacesAndNewlines)
        let cleanBody = body.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !categoryCode.isEmpty else {
            return .failure(AppValidationError(String(localized: "android.forum_topic_validation_category")))
        }
        guard CommunityWire.isValidTopic(title: cleanTitle, body: cleanBody) else {
            return .failure(AppValidationError(String(localized: "forum.topic.invalidText")))
        }
        let name = alias.trimmingCharacters(in: .whitespacesAndNewlines)
        let draft = CommunityTextDraft(
            text: cleanBody,
            categoryCode: categoryCode,
            title: cleanTitle,
            regionUf: uf,
            regionMunicipalityIbge: municipalityIbge,
            topicFuel: fuel?.rawValue,
            publicAlias: name.isEmpty ? nil : name
        )
        guard let item = identity.enqueue(kind: .forumTopic, price: nil, text: draft) else {
            return .failure(AppValidationError(String(localized: "identity.device.keyUnavailable")))
        }
        return .success(item)
    }

    /// Queues a forum comment (`POST /v1/forum/posts/{id}/comments`). Up to 280 Unicode scalars.
    public func publishForumComment(postId: String, text: String, parentId: String? = nil) -> Result<CommunityOutboxItem, AppValidationError> {
        let normalized = PortableText.normalize(text)
        guard CommunityWire.isUuid(postId), parentId.map(CommunityWire.isUuid) ?? true,
              PortableText.isValidComment(normalized) else {
            return .failure(AppValidationError(String(localized: "community.comment.length")))
        }
        let draft = CommunityTextDraft(text: normalized, postId: postId, parentId: parentId)
        guard let item = identity.enqueue(kind: .forumComment, price: nil, text: draft) else {
            return .failure(AppValidationError(String(localized: "identity.device.keyUnavailable")))
        }
        return .success(item)
    }

    // MARK: - Vehicles, Ledger & Driver Hub

    var vehicleEditorContext: VehicleEditorContext {
        VehicleEditorContext(
            scope: VehicleLocalScope(accountId: currentAccountIdOrNil, origin: snapshot.apiEnvironment.origin),
            generation: vehicleOwnerGeneration
        )
    }

    public func addVehicle(
        name: String, propulsion: Propulsion, primaryFuel: FuelProduct, tankLitersText: String, batteryKwhText: String
    ) -> Result<VehicleRecord, AppValidationError> {
        var draft = VehicleEditorDraft()
        draft.name = name
        draft.propulsion = propulsion
        draft.fuel = primaryFuel
        draft.tankLiters = tankLitersText
        draft.batteryKwh = batteryKwhText
        return saveVehicle(draft, editing: nil, photo: .keep, context: vehicleEditorContext)
    }

    func saveVehicle(
        _ draft: VehicleEditorDraft, editing id: String?, photo: VehiclePhotoChange, context: VehicleEditorContext
    ) -> Result<VehicleRecord, AppValidationError> {
        guard context == vehicleEditorContext, !isAuthWorking else {
            return .failure(AppValidationError(String(localized: "vehicle.session_changed")))
        }
        let index = id.flatMap { target in snapshot.vehicles.firstIndex { $0.id == target } }
        if id != nil, index == nil {
            return .failure(AppValidationError(String(localized: "vehicle.unavailable")))
        }
        if index == nil {
            let admission = ledger.admissionForNewVehicle()
            guard admission == .accept else {
                return .failure(AppValidationError(LedgerCoordinator.admissionMessage(admission)))
            }
        }

        do {
            let edited = try draft.build(existing: index.map { snapshot.vehicles[$0] })
            let previous = try vehicleDetails.load(id: edited.vehicle.id, scope: context.scope)
            var next = snapshot
            if let index {
                next.vehicles[index] = edited.vehicle
            } else {
                next.vehicles.append(edited.vehicle)
            }
            try vehicleDetails.save(id: edited.vehicle.id, scope: context.scope, preference: edited.preference, photo: photo)
            do {
                try store.saveChecked(next)
            } catch {
                try? vehicleDetails.restore(id: edited.vehicle.id, scope: context.scope, details: previous)
                throw VehicleEditorError.storageUnavailable
            }
            snapshot = next
            vehicleDetailsRevision = UUID()
            if previous.preference.priceDropAlertEnabled && !edited.preference.priceDropAlertEnabled {
                anpSurvey.cancelVehiclePriceDrop(vehicleId: edited.vehicle.id)
            }
            return .success(edited.vehicle)
        } catch let error as VehicleEditorError {
            return .failure(AppValidationError(error.message))
        } catch {
            return .failure(AppValidationError(VehicleEditorError.storageUnavailable.message))
        }
    }

    func vehicleBackupInventory() throws -> [VehicleBackup.Car] {
        let scope = vehicleEditorContext.scope
        return try snapshot.vehicles.enumerated().map { index, vehicle in
            let preference = try vehicleDetails.load(id: vehicle.id, scope: scope).preference
            return VehicleBackup.Car(vehicle: vehicle, preference: preference, order: index)
        }
    }

    func restoreMissingVehicle(_ car: VehicleBackup.Car, owner: AccountDataExportScope, proof: PremiumStatusWire) throws {
        var required: Set<String> = ["cloud.sync", "cloud.restore"]
        if snapshot.vehicles.count >= VehicleAdmissionRule.freeLimit { required.insert("vehicles.multiple") }
        guard accountDataExportScope == owner, premiumStore.status == proof, !Task.isCancelled,
              proof.permits(required, at: LedgerCoordinator.nowMillis()), ledger.admissionForNewVehicle() == .accept,
              !snapshot.vehicles.contains(where: { $0.id == car.vehicle.id }) else { throw CommunityWriteError.invalidReceipt }
        let scope = vehicleEditorContext.scope
        let previous = try vehicleDetails.load(id: car.vehicle.id, scope: scope)
        var next = snapshot
        next.vehicles.insert(car.vehicle, at: min(car.order, next.vehicles.count))
        try vehicleDetails.save(id: car.vehicle.id, scope: scope, preference: car.preference, photo: .keep)
        do {
            try store.saveChecked(next)
        } catch {
            try vehicleDetails.restore(id: car.vehicle.id, scope: scope, details: previous)
            throw error
        }
        snapshot = next
        vehicleDetailsRevision = UUID()
    }

    public func removeVehicles(_ vehicleIds: Set<String>) {
        var next = snapshot
        for id in vehicleIds where !snapshot.hasOpenShift(vehicleId: id) {
            do {
                try ledger.removeEstimatedEfficiency(for: [id])
                try vehicleDetails.remove(id: id)
                anpSurvey.cancelVehiclePriceDrop(vehicleId: id)
                next.vehicles.removeAll { $0.id == id }
            } catch {
                bannerMessage = VehicleEditorError.storageUnavailable.message
            }
        }
        do {
            try store.saveChecked(next)
            snapshot = next
            driverGPS.verifyOwner()
        } catch {
            bannerMessage = VehicleEditorError.storageUnavailable.message
        }
    }

    /// Logout and account deletion purge the departing owner's photos and preferences at this
    /// origin; the device's guest keeps its own. An origin switch passes the previous origin and
    /// purges every owner's scope there.
    func purgeVehiclePreferences(previousOrigin: String? = nil) {
        let departing = vehicleEditorContext.scope
        vehicleOwnerGeneration = UUID()
        for vehicle in snapshot.vehicles {
            anpSurvey.cancelVehiclePriceDrop(vehicleId: vehicle.id)
        }
        do {
            if let previousOrigin {
                try vehicleDetails.purge(origin: previousOrigin)
            } else {
                try vehicleDetails.purge(scope: departing)
            }
        } catch {
            bannerMessage = VehicleEditorError.storageUnavailable.message
        }
    }

    var driverVisibleShifts: [DriverShiftRecord] {
        snapshot.driverShifts.filter { $0.belongs(to: driverGpsScope) }
    }

    var driverGpsScope: DriverGpsScope {
        DriverGpsScope(accountId: currentAccountIdOrNil, origin: snapshot.apiEnvironment.origin)
    }

    private func driverGpsContext(shiftId: String) -> DriverGpsCoordinator.Context? {
        guard !isAuthWorking,
              let shift = driverVisibleShifts.first(where: { $0.id == shiftId && $0.isActive }),
              snapshot.vehicles.contains(where: { $0.id == shift.vehicleId }) else { return nil }
        let scope = driverGpsScope
        if let account = scope.accountId {
            guard let session = authFlow.currentSession(), session.accountId == account else { return nil }
            return DriverGpsCoordinator.Context(scope: scope, sessionFamilyId: session.familyId, shiftId: shiftId)
        }
        return DriverGpsCoordinator.Context(scope: scope, sessionFamilyId: nil, shiftId: shiftId)
    }

    func isDriverGpsAvailable(shiftId: String) -> Bool {
        driverGpsContext(shiftId: shiftId) != nil
    }

    func loadDriverGps(shiftId: String?) {
        driverGPS.load(shiftId.flatMap { driverGpsContext(shiftId: $0) })
    }

    func startDriverGps(shiftId: String) {
        guard let context = driverGpsContext(shiftId: shiftId) else { return }
        driverGPS.start(context) { [weak self] in
            self?.driverGpsContext(shiftId: shiftId) == context
        }
    }

    /// Logout and account deletion purge the departing owner's GPS checkpoints at this origin; the
    /// guest's stay. An origin switch passes the previous origin and purges every owner's there.
    func purgeDriverGps(previousOrigin: String? = nil) {
        driverWork.purge(previousOrigin: previousOrigin)
        do {
            if let previousOrigin {
                try driverGPS.purge(origin: previousOrigin)
            } else {
                try driverGPS.purge(scope: driverGpsScope)
            }
        } catch {
            bannerMessage = String(localized: "driver.gps_storage_unavailable")
        }
    }

    public func startDriverShift(vehicleId: String, startOdometerKm: Int64) -> Result<Void, AppValidationError> {
        guard !isAuthWorking, snapshot.vehicles.contains(where: { $0.id == vehicleId }) else {
            return .failure(AppValidationError(LedgerFormError.vehicleRequired.localizedMessage))
        }
        guard !driverVisibleShifts.contains(where: \.isActive) else {
            return .failure(AppValidationError(String(localized: "driver.shift.alreadyActive")))
        }
        guard (0...(DriverGpsAccumulator.maximumDistanceMetres / 1000)).contains(startOdometerKm) else {
            return .failure(AppValidationError(String(localized: "driver.shift.invalidStartOdometer")))
        }
        let scope = driverGpsScope
        let shift = DriverShiftRecord(
            vehicleId: vehicleId, startedAtLabel: Date().ISO8601Format(), startOdometerKm: startOdometerKm,
            ownerAccountId: scope.accountId, ownerApiOrigin: scope.origin, capturedTimezone: TimeZone.current.identifier
        )
        var next = snapshot
        next.driverShifts.insert(shift, at: 0)
        return saveDriverShiftSnapshot(next)
    }

    public func finishActiveDriverShift(
        shiftId: String, endOdometerKm: Int64?, grossCentavos: Int64, fuelCentavos: Int64, minutes: Int,
        distanceBasis: DriverShiftDistanceBasis = .odometer
    ) -> Result<Void, AppValidationError> {
        let scope = driverGpsScope
        guard !isAuthWorking,
              let index = snapshot.driverShifts.firstIndex(where: { $0.id == shiftId && $0.isActive && $0.belongs(to: scope) }) else {
            return .failure(AppValidationError(String(localized: "driver.shift.alreadyEnded")))
        }
        let current = snapshot.driverShifts[index]
        let gpsContext = driverGpsContext(shiftId: shiftId)
        let odometer: Int64?
        let gpsEstimate: DriverGpsShiftEstimate?
        switch distanceBasis {
        case .odometer:
            guard let endOdometerKm, endOdometerKm >= current.startOdometerKm,
                  (0...(DriverGpsAccumulator.maximumDistanceMetres / 1000)).contains(endOdometerKm) else {
                return .failure(AppValidationError(String(localized: "driver.shift.invalidEndOdometer")))
            }
            odometer = endOdometerKm
            gpsEstimate = nil
        case .gpsEstimate:
            guard let gpsContext, let recorded = try? driverGPS.finalEstimate(gpsContext) else {
                return .failure(AppValidationError(String(localized: "driver.gps_distance_required")))
            }
            odometer = nil
            gpsEstimate = recorded
        }
        guard [grossCentavos, fuelCentavos].allSatisfy({ (0...PortableMoney.maxRecordCentavos).contains($0) }), minutes >= 0 else {
            return .failure(AppValidationError(String(localized: "driver.shift.invalidTotals")))
        }
        var next = snapshot
        next.driverShifts[index] = DriverShiftRecord(
            id: current.id, vehicleId: current.vehicleId, startedAtLabel: current.startedAtLabel,
            endedAtLabel: Date().ISO8601Format(), startOdometerKm: current.startOdometerKm, endOdometerKm: odometer,
            grossEarningsCentavos: grossCentavos, fuelCostCentavos: fuelCentavos,
            otherExpenseCentavos: current.otherExpenseCentavos, activeMinutes: minutes, isActive: false,
            gpsDistanceMetres: gpsEstimate?.metres, ownerAccountId: scope.accountId, ownerApiOrigin: scope.origin,
            capturedTimezone: current.capturedTimezone, gpsDistanceIncomplete: gpsEstimate?.incomplete
        )
        let result = saveDriverShiftSnapshot(next)
        if case .success = result {
            do {
                try driverGPS.completed(scope: scope, shiftId: shiftId)
            } catch {
                bannerMessage = String(localized: "driver.gps_storage_unavailable")
            }
        }
        return result
    }

    private func saveDriverShiftSnapshot(_ next: PersistedAppSnapshot) -> Result<Void, AppValidationError> {
        do {
            try store.saveChecked(next)
            snapshot = next
            return .success(())
        } catch {
            return .failure(AppValidationError(String(localized: "driver.gps_storage_unavailable")))
        }
    }

    // MARK: - Map origin (separate from the contribution signal)

    var isRouteLocationAuthorized: Bool { locationManager.currentAuthorizationStatus() }

    var mapLocationAccess: MapPositionNotice.Access { mapLocationManager.access }

    var mapLocationRequest: MapStationRoute.LocationRequest? {
        guard hasAcceptedTerms else { return nil }
        return MapStationRoute.LocationRequest(scope: currentSavedMapScope, generation: mapGeneration)
    }

    func clearMapLocation() {
        mapGeneration = UUID()
        mapRead?.cancel()
        mapRead = nil
        mapFixRequest = nil
        mapCoordinate = nil
        lastLocationRisk = nil
    }

    func recentMapCoordinate(at now: Date) -> CLLocationCoordinate2D? {
        guard let request = mapFixRequest,
              request.matches(scope: currentSavedMapScope, generation: mapGeneration) else { return nil }
        return mapLocationManager.recentRouteCoordinate(matching: mapCoordinate, at: now)
    }

    func refreshAuthorizedMapLocation() async {
        guard mapLocationManager.currentAuthorizationStatus(), recentMapCoordinate(at: .now) == nil else { return }
        await requestMapLocation()
    }

    func requestMapLocation() async {
        guard let request = mapLocationRequest else { return }
        // Only the task that owns the request writes the result. Joiners cannot overwrite a newer fix.
        if let mapRead {
            await mapRead.value
            return
        }
        let manager = mapLocationManager
        let pending = Task { @MainActor [weak self] in
            guard !Task.isCancelled, self?.mapLocationRequest == request else { return }
            let (reading, point) = await manager.requestOneShotFix()
            guard !Task.isCancelled, let self, self.mapLocationRequest == request else { return }
            let fix = reading.permissionGranted ? manager.recentRouteCoordinate(matching: point, at: .now) : nil
            self.mapFixRequest = fix == nil ? nil : request
            self.mapCoordinate = fix
        }
        let generation = mapGeneration
        mapRead = pending
        await pending.value
        if generation == mapGeneration { mapRead = nil }
    }

    // MARK: - Map and route preview

    public func requestRouteOrigin() async -> CLLocationCoordinate2D? {
        guard let request = mapLocationRequest else { return nil }
        let (reading, coordinate) = await locationManager.requestOneShotFix()
        guard !Task.isCancelled, request == mapLocationRequest, reading.permissionGranted else { return nil }
        return locationManager.recentRouteCoordinate(matching: coordinate, at: .now)
    }

    var currentSavedMapScope: SavedMapScope? {
        isAuthWorking ? nil : savedMapOwner
    }

    private var savedMapOwner: SavedMapScope? {
        SavedMapScope(owner: currentAccountIdOrNil ?? SavedMapScope.guest, origin: snapshot.apiEnvironment.origin)
    }

    var visibleSavedMap: SavedMapInventory {
        guard let scope = currentSavedMapScope, scope == presentedSavedMapScope else { return SavedMapInventory() }
        return savedMapInventory
    }

    public func toggleSavedStation(_ station: StationRecord) {
        let subtitle = [station.brand, station.neighborhood].filter { !$0.isEmpty }.joined(separator: " · ")
        toggleSaved(
            id: station.id, name: station.name, at: EvCoordinate(latitude: station.latitude, longitude: station.longitude),
            source: .anp, note: subtitle.isEmpty ? nil : subtitle
        )
    }

    /// ANP does not know chargers, so Android keeps them with the community as their source.
    func toggleSavedCharger(_ place: ChargingPlace) {
        guard let point = place.coordinate else { return }
        toggleSaved(id: place.id, name: place.displayName, at: point, source: .community, note: place.addressLine)
    }

    private func toggleSaved(id: String, name: String, at place: EvCoordinate, source: SavedMapSource, note: String?) {
        guard let scope = currentSavedMapScope else { return }
        do {
            let point = try SavedGeoPoint(latitude: place.latitude, longitude: place.longitude)
            let now = Int64(Date().timeIntervalSince1970 * 1_000)
            let saved = try savedMapStore.toggleStation(
                id: id, name: name.trimmingCharacters(in: .whitespacesAndNewlines), point: point, source: source, note: note,
                nowMillis: now, in: scope
            )
            setSavedMap(saved, scope: scope)
        } catch let error as SavedMapError {
            savedMapMessage = error == .invalidRecord ? String(localized: "map.saved.favorite_failed") : error.savedMessage
        } catch {
            savedMapMessage = SavedMapError.localStorage.savedMessage
        }
    }

    func deleteSavedMap(_ selection: SavedMapStore.Selection) throws {
        guard let scope = currentSavedMapScope else { throw SavedMapError.scopeChanged }
        setSavedMap(try savedMapStore.delete(selection, in: scope), scope: scope)
    }

    func importSavedMapFile(
        _ content: SavedMapFileContent, confirmed: Bool, scope: SavedMapScope
    ) throws -> SavedMapImportResult {
        guard scope == currentSavedMapScope else { throw SavedMapError.scopeChanged }
        let result = try savedMapStore.importFile(content, restoringDeleted: confirmed, in: scope)
        setSavedMap(result.inventory, scope: scope)
        return result.result
    }

    func saveRoutePlan(name: String, points: [EvRoutePoint], roads: NavigationRoadChoices) throws {
        guard let scope = currentSavedMapScope else { throw SavedMapError.scopeChanged }
        let inventory = try savedMapStore.addRoutePlan(
            name: name, points: points.map { try SavedGeoPoint(latitude: $0.latitude, longitude: $0.longitude) },
            avoid: roads.names, nowMillis: Int64(Date().timeIntervalSince1970 * 1_000), in: scope
        )
        setSavedMap(inventory, scope: scope)
    }

    func startTripRecording(name: String) {
        guard let scope = currentSavedMapScope else { return }
        tripRecording.start(name: name, in: scope, guidanceActive: navigation.hasSession) { [weak self] in
            self?.savedMapOwner == scope
        }
    }

    /// True when a trip was saved; a recording without points is only discarded, like Android.
    func finishTripRecording(save: Bool) throws -> Bool {
        guard let scope = currentSavedMapScope else { throw SavedMapError.scopeChanged }
        tripRecording.stopCollecting()
        defer { tripRecording.refresh(in: scope) }
        let result = try savedMapStore.finishRecording(save: save, in: scope)
        setSavedMap(result.inventory, scope: scope)
        return result.saved
    }

    private func setSavedMap(_ inventory: SavedMapInventory, scope: SavedMapScope) {
        guard scope == currentSavedMapScope else { return }
        presentedSavedMapScope = scope
        savedMapInventory = inventory
        savedMapMessage = nil
        #if os(iOS)
        personalInbox.forgetMissing(on: self)
        #endif
    }

    private func refreshSavedMap() {
        presentedSavedMapScope = nil
        savedMapInventory = SavedMapInventory()
        savedMapMessage = nil
        navigation.refreshRecovery(in: savedMapOwner)
        tripRecording.refresh(in: savedMapOwner)
        guard migrateSavedMapIfNeeded(), let scope = currentSavedMapScope else { return }
        do {
            setSavedMap(try savedMapStore.inventory(in: scope), scope: scope)
        } catch {
            savedMapMessage = SavedMapError.localStorage.savedMessage
        }
    }

    @discardableResult
    private func migrateSavedMapIfNeeded() -> Bool {
        guard !snapshot.savedPlaces.isEmpty || !snapshot.savedTrips.isEmpty else { return true }
        guard let guest = SavedMapScope(owner: SavedMapScope.guest, origin: snapshot.apiEnvironment.origin) else { return false }
        do {
            try savedMapStore.migrateLegacy(snapshot.savedPlaces, trips: snapshot.savedTrips, inGuestScope: guest)
            snapshot.savedPlaces.removeAll()
            snapshot.savedTrips.removeAll()
            store.save(snapshot)
            return true
        } catch {
            savedMapMessage = SavedMapError.localStorage.savedMessage
            return false
        }
    }

    /// Android `CacheClearScope.ALL`: drop the imported surveys and return to the introduction.
    /// The account, vehicles, records and pending contributions stay.
    func clearImportedSurveys() -> Bool {
        guard !anpSurvey.isSyncing else { return false }
        var next = snapshot
        next.onboardingCompleted = false
        next.selectedMunicipalityCode = ""
        next.selectedWeekId = ""
        next.followsLatestSurvey = nil
        guard saveSelection(next) else { return false }
        let removed = anpSurvey.deleteAllWeeks()
        reloadCityData()
        guard removed else { return false }
        // The introduction starts its own download again.
        anpSurvey.firstRun.cancel()
        activeSheet = nil
        skippedSetup = false
        return true
    }

    public func clearOfflineCache() {
        identity.discardCapture()
        personalInbox.purge()
        profileHeader.purge()
        photoCache.purgeAll()
        publicReadCache.clear()
        publicCatalog.clear()
        qualityPublicCache.purge()
        store.clearCacheKeepingAccount(&snapshot)
        reloadCityData()
    }

    public func estimatedStorageKb() -> Int64 {
        let bytes = store.estimatedStorageBytes() + anpSurvey.storedBytes + evCatalog.storedBytes + publicReadCache.storedBytes() + publicCatalog.storedBytes
        return max(1, bytes / 1024)
    }

    public func persist() {
        store.save(snapshot)
    }

    /// The local records and switches of the games. Nothing here belongs to an account.
    var games: ArcadeRecords { snapshot.games ?? ArcadeRecords() }

    /// False leaves the earlier record in place, so the player can try again.
    @discardableResult
    func saveGames(_ games: ArcadeRecords) -> Bool {
        guard games != self.games else { return true }
        var next = snapshot
        next.games = games
        do {
            try store.saveChecked(next)
        } catch {
            return false
        }
        snapshot = next
        return true
    }

    /// The signed transport for the signed-in account; it registers and binds
    /// the device key on first use.
    func premiumRequestSigner() -> PremiumRequestSigner? {
        guard currentAccountIdOrNil != nil else { return nil }
        return identity.signedTransport
    }
}

public enum PublicReadState: Equatable {
    case loading
    case loaded
    case unavailable
}

public enum AppModalSheet: String, Identifiable {
    case stations
    case locationPicker
    case weekPicker
    case priceHistory
    case evExplore
    case qualityReports
    case qualityReportHistory
    case suggestStation
    case masterFaq
    case capturePrice
    case forumFeed
    case contributors
    case myContributions
    case driverRanking
    case evTripPlanner
    case savedPlaces
    case mapDownloads
    case auth
    case accountManagement
    case premium
    case vehiclesLedger
    case personalInbox
    case advancedAlerts
    case driverHub
    case enterpriseHub
    case arcadeGames
    case trainingConsent
    case settings
    case help
    case privacy

    public var id: String { rawValue }
}

private struct SystemWallClock: AuthWallClock {
    func nowEpochSeconds() -> Int64 {
        return Int64(Date().timeIntervalSince1970)
    }
}

private struct RandomNonceSource: PortableNonceSource {
    func nextNonce() -> String {
        return UUID().uuidString.lowercased()
    }
}

private struct SystemPhotoClock: PhotoClock {
    func nowMillis() -> Int64 {
        return Int64(Date().timeIntervalSince1970 * 1000)
    }
}

private struct RandomPhotoIdSource: PhotoIdSource {
    func nextId() -> String {
        return UUID().uuidString.lowercased()
    }
}
