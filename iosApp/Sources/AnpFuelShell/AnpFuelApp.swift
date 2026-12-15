import SwiftUI
import AnpFuelCore

/// Main Abastevo iPhone/iPad application shell synchronized with `main` (v3.1.18).
/// Preserves `TankFillViewModel` and `TankFillView` for P12 contract tests.
@main
struct AnpFuelApp: App {
    @StateObject private var viewModel = AppStateViewModel()

    var body: some Scene {
        WindowGroup {
            AbastevoRootView(viewModel: viewModel)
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
                        OnboardingFlowView(viewModel: viewModel).statusBarStrip()
                    } else {
                        mainFourTabShell
                    }
                }
                .sheet(item: $viewModel.selectedStation) { station in
                    StationDetailSheetView(viewModel: viewModel, station: station)
                }
                .sheet(item: $viewModel.activeSheet) { sheet in
                    sheetDestination(sheet)
                }
                .sheet(item: $viewModel.navigationDestination) { destination in
                    ActiveNavigationSheetView(viewModel: viewModel, destination: destination)
                }
            }
        }
        .onChange(of: scenePhase) { _, phase in
            if phase == .active {
                viewModel.recheckTerms()
                guard viewModel.hasAcceptedTerms else { return }
                viewModel.premiumStore.foregrounded()
                viewModel.driverGPS.verifyOwner()
                viewModel.navigation.foregrounded()
                viewModel.driverAccounting.foregrounded()
                viewModel.configureTrainingConsent()
                viewModel.trainingConsent.foregrounded()
                viewModel.anpSurvey.automaticSyncIfDue()
                viewModel.publicCatalog.syncIfDue()
            } else {
                #if os(iOS)
                if phase == .background {
                    viewModel.clearMapLocation()
                    viewModel.personalInbox.schedule(on: viewModel)
                }
                #endif
                viewModel.trainingConsent.backgrounded()
                viewModel.driverAccounting.backgrounded()
            }
        }
        .task(id: viewModel.hasAcceptedTerms) {
            guard viewModel.hasAcceptedTerms else { return }
            if scenePhase == .active {
                viewModel.trainingConsent.foregrounded()
                viewModel.driverAccounting.foregrounded()
            }
            viewModel.anpSurvey.automaticSyncIfDue()
        }
    }

    private var mainFourTabShell: some View {
        VStack(spacing: 0) {
            AbastevoTopChromeBar(
                locationLabel: viewModel.municipalityLabel,
                anp: viewModel.anpSurvey,
                isOffline: viewModel.isOfflineSimulation,
                signedInAlias: viewModel.signedInAlias,
                onLocationTap: { viewModel.activeSheet = .locationPicker },
                onWeekTap: { viewModel.activeSheet = .weekPicker },
                onNotificationsTap: { viewModel.activeSheet = .personalInbox },
                onProfileTap: { viewModel.selectTab(.profile) }
            )

            Group {
                switch viewModel.selectedTab {
                case .explore:
                    ExploreRootView(viewModel: viewModel)
                case .community:
                    CommunityRootView(viewModel: viewModel)
                case .map:
                    MapRootView(viewModel: viewModel)
                case .profile:
                    ProfileRootView(viewModel: viewModel)
                }
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)

            AbastevoBottomTabBar(
                selectedTab: viewModel.selectedTab,
                onSelectTab: { viewModel.selectTab($0) }
            )
        }
    }

    @ViewBuilder
    private func sheetDestination(_ sheet: AppModalSheet) -> some View {
        switch sheet {
        case .locationPicker:
            LocationPickerSheetView(viewModel: viewModel)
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
                .id(viewModel.officialQualityScope)
        case .capturePrice:
            CapturePriceSheetView(viewModel: viewModel)
        case .forumFeed:
            ForumFeedSheetView(viewModel: viewModel)
        case .contributors:
            ContributorsSheetView(viewModel: viewModel)
        case .myContributions:
            MyContributionsSheetView(viewModel: viewModel)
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
                PremiumGuestOverview { viewModel.activeSheet = .auth }
            } else {
                PremiumStoreSheetView(model: viewModel.premiumStore)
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
            Text(String(localized: "tankFill.cheapest")).font(.headline)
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

private extension View {
    /// The clock is always light, so every full screen starts with the brand's black band.
    func statusBarStrip() -> some View {
        overlay(alignment: .top) { AbastevoTheme.ink.ignoresSafeArea(edges: .top).frame(height: 0) }
    }
}
