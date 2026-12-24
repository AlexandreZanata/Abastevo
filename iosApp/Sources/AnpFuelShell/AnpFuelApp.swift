import SwiftUI
import AnpFuelCore

/// Main Abastevo iPhone/iPad application shell.
/// Preserves `TankFillViewModel` and `TankFillView` for P12 contract tests.
@main
struct AnpFuelApp: App {
    @StateObject private var viewModel = AppStateViewModel()

    init() {
        #if DEBUG && targetEnvironment(simulator)
        InterfaceTestData.installIfRequested()
        #endif
        AbastevoAppearance.install()
        #if os(iOS)
        AdvancedAlertNotificationPresenter.install(on: .current())
        #endif
    }

    var body: some Scene {
        WindowGroup {
            AbastevoRootView(viewModel: viewModel)
                .abastevoDefaults()
                .preferredColorScheme(viewModel.preferredColorScheme)
        }
        #if os(iOS)
        .backgroundTask(.appRefresh(PersonalInboxModel.refreshIdentifier)) {
            await viewModel.personalInbox.runScheduledRefresh(on: viewModel)
        }
        #endif
    }
}

public struct AbastevoRootView: View {
    @ObservedObject var viewModel: AppStateViewModel
    @Environment(\.scenePhase) private var scenePhase
    @State private var showsWeeks = false
    @State private var pendingLink: PublicWebLinks.Destination?
    @State private var linkedCity: Municipality?
    #if os(iOS)
    @ObservedObject private var presenter = AdvancedAlertNotificationPresenter.shared
    private var readyReminder: String? {
        guard pendingLink == nil, viewModel.hasAcceptedTerms, viewModel.snapshot.onboardingCompleted || viewModel.skippedSetup,
              scenePhase == .active, !showsWeeks, viewModel.activeSheet == nil, !viewModel.isAuthWorking,
              viewModel.navigationDestination == nil, viewModel.selectedStation == nil else { return nil }
        return presenter.openedReminder
    }
    #endif

    // Wait through setup, terms and active sheets. A link cannot interrupt a trip or discard an edit.
    private var readyLink: PublicWebLinks.Destination? {
        guard viewModel.hasAcceptedTerms, viewModel.snapshot.onboardingCompleted || viewModel.skippedSetup,
              scenePhase == .active, !showsWeeks, viewModel.activeSheet == nil,
              viewModel.navigationDestination == nil, viewModel.selectedStation == nil else { return nil }
        return pendingLink
    }

    @MainActor
    private func openPublicLink(_ link: PublicWebLinks.Destination) async {
        guard readyLink == link else { return }
        switch link {
        case .city(let state, let slug):
            linkedCity = viewModel.municipalityCatalog.linkedCity(state: state, slug: slug)
            pendingLink = nil
            viewModel.activeSheet = .locationPicker
        case .station(let id):
            let context = viewModel.officialQualityScope
            guard !viewModel.isOfflineSimulation, viewModel.snapshot.apiEnvironment == .staging else {
                pendingLink = nil
                viewModel.bannerMessage = String(localized: "alerts.station_unavailable")
                return
            }
            let resolved = try? await viewModel.socialReadClient().fetchStationDossier(.canonical(id))
            guard !Task.isCancelled, readyLink == link else { return }
            pendingLink = nil
            guard !viewModel.isOfflineSimulation, context == viewModel.officialQualityScope,
                  let station = resolved?.station, station.id.lowercased() == id else {
                viewModel.bannerMessage = String(localized: "alerts.station_unavailable")
                return
            }
            viewModel.selectedStation = station
        }
    }

    public init(viewModel: AppStateViewModel) {
        self.viewModel = viewModel
    }

    public var body: some View {
        Group {
            if !viewModel.hasAcceptedTerms {
                TermsGateView(viewModel: viewModel).statusBarStrip()
            } else {
                Group {
                    if !viewModel.snapshot.onboardingCompleted && !viewModel.skippedSetup {
                        OnboardingFlowView(viewModel: viewModel)
                    } else {
                        mainFourTabShell
                    }
                }
                .pageCover(item: $viewModel.selectedStation) { station in
                    StationDetailSheetView(viewModel: viewModel, station: station)
                }
                .sheet(isPresented: $showsWeeks) {
                    WeekPickerSheetView(viewModel: viewModel, inSheet: true).abastevoDefaults()
                }
                .fullScreenCover(item: $viewModel.navigationDestination) { destination in
                    ActiveNavigationSheetView(viewModel: viewModel, destination: destination).abastevoDefaults()
                }
                .holdsPages(at: PagePlace(app: viewModel, level: 0) { page in
                    AnyView(sheetDestination(page).modifier(AppNotice(viewModel: viewModel)))
                })
                .environment(\.tabOpener, TabOpener(open: { openTab($0) }))
            }
        }
        .onOpenURL { url in
            if let link = PublicWebLinks.destination(url) { pendingLink = link }
        }
        .onContinueUserActivity(NSUserActivityTypeBrowsingWeb) { activity in
            if let url = activity.webpageURL, let link = PublicWebLinks.destination(url) { pendingLink = link }
        }
        #if os(iOS)
        .task(id: readyReminder) {
            guard let id = readyReminder else { return }
            presenter.openedReminder = nil
            pendingLink = viewModel.personalInbox.openReminder(id, on: viewModel)
        }
        .task(id: scenePhase == .active && viewModel.hasAcceptedTerms) {
            guard scenePhase == .active, viewModel.hasAcceptedTerms else { return }
            await viewModel.weatherAlerts.check(on: viewModel)
            await viewModel.personalInbox.evaluateReminders(on: viewModel)
        }
        #endif
        .task(id: readyLink) {
            if let link = readyLink { await openPublicLink(link) }
        }
        .onChange(of: viewModel.activeSheet) { _, sheet in
            if sheet != .locationPicker { linkedCity = nil }
        }
        .onChange(of: viewModel.bannerMessage) { _, message in AppNotice.announce(message) }
        .onChange(of: scenePhase) { _, phase in
            if phase == .active {
                viewModel.recheckTerms()
                guard viewModel.hasAcceptedTerms else { return }
                viewModel.premiumStore.foregrounded()
                viewModel.sendChargingReports()
                viewModel.driverGPS.verifyOwner()
                viewModel.driverWork.checkpoint()
                viewModel.navigation.foregrounded()
                viewModel.driverAccounting.foregrounded()
                viewModel.configureTrainingConsent()
                viewModel.trainingConsent.foregrounded()
                viewModel.anpSurvey.automaticSyncIfDue()
                viewModel.publicCatalog.syncIfDue()
                Task { await viewModel.followCityIfDue() }
            } else {
                #if os(iOS)
                if phase == .background {
                    viewModel.clearMapLocation()
                    viewModel.personalInbox.schedule(on: viewModel)
                }
                #endif
                if phase == .background { viewModel.enterprise.unconfirm() }
                viewModel.trainingConsent.backgrounded()
                viewModel.driverAccounting.backgrounded()
            }
        }
        .task(id: viewModel.hasAcceptedTerms) {
            guard viewModel.hasAcceptedTerms else { return }
            #if DEBUG && targetEnvironment(simulator)
            let flags = ProcessInfo.processInfo.arguments
            if InterfaceTestData.isActive, flags.contains("-AbastevoDriveControls") {
                viewModel.navigationDestination = viewModel.navigation.startInterfaceDrive(
                    weakSignal: flags.contains("-AbastevoDriveSignalLoss"), driving: !flags.contains("-AbastevoDrivePreview")
                )
            }
            #endif
            if scenePhase == .active {
                viewModel.trainingConsent.foregrounded()
                viewModel.driverAccounting.foregrounded()
            }
            viewModel.anpSurvey.automaticSyncIfDue()
        }
    }

    /// The bar may be used from a page over other pages, so all of them leave together.
    private func openTab(_ tab: AppTab) {
        viewModel.openPages.close(from: 1)
        viewModel.selectedStation = nil
        viewModel.selectTab(tab)
    }

    /// On Community the coins take the place of the profile, and only while the server offers the program.
    private var headerCoins: HeaderCoins? {
        guard viewModel.selectedTab == .community, let program = viewModel.coins.community.tab?.program else { return nil }
        return HeaderCoins(balance: program.shownBalance) { viewModel.coins.openCoins(program) }
    }

    private var mainFourTabShell: some View {
        VStack(spacing: 0) {
            // The map floats its own controls, so it keeps only the black band behind the clock.
            if viewModel.selectedTab != .map {
                AbastevoTopChromeBar(
                    locationLabel: viewModel.selectedMunicipality == nil
                        ? viewModel.municipalityLabel : viewModel.municipalityLabel.uppercased(),
                    anp: viewModel.anpSurvey,
                    isOffline: viewModel.isOfflineSimulation,
                    signedInAlias: viewModel.signedInAlias,
                    // Without a city Explore asks for one in the page; Community asks in this field.
                    showsCity: viewModel.selectedTab == .community
                        || (viewModel.selectedTab == .explore && viewModel.selectedMunicipality != nil),
                    showsWeek: viewModel.selectedTab != .explore || !viewModel.exploreShowsCommunity,
                    showsProfile: viewModel.selectedTab != .profile,
                    coins: headerCoins,
                    onLocationTap: { viewModel.activeSheet = .locationPicker },
                    onWeekTap: { showsWeeks = true },
                    onNotificationsTap: { viewModel.activeSheet = .personalInbox },
                    onProfileTap: { viewModel.selectTab(.profile) }
                )
            }

            Group {
                switch viewModel.selectedTab {
                case .explore:
                    ExploreRootView(viewModel: viewModel)
                case .community:
                    CommunityRootView(viewModel: viewModel)
                case .map:
                    MapRootView(viewModel: viewModel).statusBarStrip()
                case .profile:
                    ProfileRootView(viewModel: viewModel)
                }
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            .modifier(AppNotice(viewModel: viewModel))

            AbastevoBottomTabBar(
                selectedTab: viewModel.selectedTab,
                onSelectTab: { viewModel.selectTab($0) }
            )
        }
        // Explore has no field of its own, so a keyboard there belongs to a sheet above it and must not move the page.
        .ignoresSafeArea(viewModel.selectedTab == .explore ? .keyboard : [], edges: .bottom)
        .environment(\.tabOpener, TabOpener(closesPages: false, open: { openTab($0) }))
    }

    @ViewBuilder
    private func sheetDestination(_ sheet: AppModalSheet) -> some View {
        switch sheet {
        case .stations:
            StationsPageView(app: viewModel, anp: viewModel.anpSurvey)
        case .locationPicker:
            LocationPickerSheetView(viewModel: viewModel, linkedCity: linkedCity)
        case .weekPicker:
            WeekPickerSheetView(viewModel: viewModel)
        case .priceHistory:
            PriceHistorySheetView(viewModel: viewModel)
        case .evExplore:
            EvChargingExploreSheetView(viewModel: viewModel)
        case .qualityReports:
            OfficialOccurrenceExplorerView(viewModel: viewModel)
        case .qualityReportHistory:
            QualityReportHistoryView(viewModel: viewModel)
        case .suggestStation:
            SuggestStationSheetView(viewModel: viewModel)
        case .masterFaq:
            MasterFaqSheetView(app: viewModel, survey: viewModel.anpSurvey)
                .freshForAnotherAccount(viewModel.officialQualityScope)
        case .capturePrice:
            CapturePriceSheetView(viewModel: viewModel)
        case .forumFeed:
            ForumFeedSheetView(viewModel: viewModel)
        case .contributors:
            ContributorsSheetView(viewModel: viewModel)
        case .myContributions:
            MyContributionsSheetView(viewModel: viewModel)
        case .driverRanking:
            DriverRankingPage(host: viewModel)
        case .coinsWallet:
            CoinsPage(host: viewModel, joins: false)
        case .coinsJoin:
            CoinsPage(host: viewModel, joins: true)
        case .missionsMap:
            MissionsMapView(host: viewModel)
        case .missionPrice:
            CapturePriceSheetView(viewModel: viewModel, station: viewModel.coins.priceStation)
        case .evTripPlanner:
            EvTripPlannerSheetView(viewModel: viewModel)
        case .savedPlaces:
            SavedPlacesSheetView(viewModel: viewModel)
        case .mapDownloads:
            MapDownloadsSheetView(viewModel: viewModel)
        case .auth:
            AuthSheetView(viewModel: viewModel)
        case .accountManagement:
            AccountManagementSheetView(viewModel: viewModel)
        case .premium:
            if viewModel.currentAccountIdOrNil == nil {
                PremiumGuestOverview(host: viewModel) { viewModel.activeSheet = .auth }
            } else {
                PremiumStoreSheetView(model: viewModel.premiumStore) { viewModel.activeSheet = .auth }
            }
        case .vehiclesLedger:
            VehiclesAndLedgerSheetView(viewModel: viewModel)
        case .personalInbox:
            PersonalInboxView(host: viewModel, model: viewModel.personalInbox)
        case .advancedAlerts:
            AdvancedAlertsView(viewModel: viewModel)
        case .driverHub:
            DriverHubSheetView(viewModel: viewModel)
        case .enterpriseHub:
            EnterpriseHubSheetView(viewModel: viewModel)
        case .arcadeGames:
            ArcadeGamesSheetView(viewModel: viewModel)
        case .trainingConsent:
            TrainingConsentSheetView(model: viewModel.trainingConsent, onSignIn: { viewModel.activeSheet = .auth })
        case .settings:
            SettingsSheetView(viewModel: viewModel)
        case .help:
            HelpSheetView(viewModel: viewModel)
        case .privacy:
            PrivacyDocumentSheet(viewModel: viewModel)
        }
    }
}

struct TankFillViewModel {
    let prices: [StationPrice]
    let capacityMilliLiters: Int64

    var result: TankFillResult? {
        try? TankFillUseCase.fillCheapest(
            prices: prices,
            capacityMilliLiters: capacityMilliLiters
        )
    }

    var totalText: String {
        guard let result else { return "—" }
        return AbastevoTheme.formatBrlMilli(result.totalMilli)
    }
}

struct TankFillView: View {
    let viewModel: TankFillViewModel

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Text(String(localized: "tankFill.cheapest")).font(.titleMedium)
            if let result = viewModel.result {
                Text(result.station)
                Text(viewModel.totalText).font(.title)
            } else {
                Text(String(localized: "tankFill.noPrices")).foregroundStyle(.secondary)
            }
        }
        .padding()
    }
}

extension View {
    /// The clock is always light, so every full screen starts with the brand's black band.
    func statusBarStrip() -> some View {
        overlay(alignment: .top) { AbastevoTheme.ink.ignoresSafeArea(edges: .top).frame(height: 0) }
    }
}
