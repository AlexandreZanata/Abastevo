#!/usr/bin/env python3
"""The device tests that run on the virtual phone without network, and the proof that they ran.

    ./gradlew :data:connectedDebugAndroidTest "$(python3 scripts/android/device_tests.py select data)"
    python3 scripts/android/device_tests.py check data

The app module runs a chosen list, which device_run.py starts. The data module runs everything except the classes
below, so a new test runs without a change here. The maps/engine module has no part in the workflow. Every class that
does not run is listed with its reason, and a class in no list fails the quick verification.
"""
from pathlib import Path
import re
import sys
import xml.etree.ElementTree as ElementTree

ROOT = Path(__file__).resolve().parents[2]
RUNNER = '-Pandroid.testInstrumentationRunnerArguments.'

# These journeys must each appear in the device report. A class can contain
# several independent scenarios, even if instrumentation ends after just one.
APP_JOURNEYS = {
    'com.anpfuel.app.startup.AppJourneyDeviceTest': (
        'theFirstStartAsksForTheTermsAndThenIntroducesTheApp',
        'aReturningDriverReachesHomeAStationAndTheContributionWithoutNetwork',
    ),
    'com.anpfuel.app.ui.map.HomeRouteHandoffTest': (
        'cardWithAFix',
        'cardWithoutAFix',
        'cardWithDeniedPermission',
    ),
    'com.anpfuel.app.ui.map.CompanyAddressRouteTest': (
        'aCompanyAddressSurvivesRotationAndIsGoneAfterProcessDeath',
        'aPublicStationAddressAlsoReturnsAfterProcessDeath',
    ),
    'com.anpfuel.app.ui.map.MapRouteOverlayInstrumentedTest': (
        'deniedLocationAnnouncesFailureAndRequiresExplicitBrowserFallbackAtDoubleFontSize',
        'missingMapUsesTheSameRegionNameAsDownloadsWithoutInventingAnEstimate',
        'externalNavigationKeepsThePreviewAndPrivateTripsHaveNoHandoff',
        'privateLegRequiresConfirmationAndQuickStopsDoNotConfirmArrival',
        'openingTheTurnsShowsThemWithoutScrollingAndClosingKeepsThePreview',
        'aLongRouteStartsAtItsFirstTurnAndReachesTheLast',
        'aNewRouteClosesTheTurnsOfTheOldOne',
    ),
    'com.anpfuel.app.ui.map.EvTripSectionAccessibilityTest': (
        'fieldsAndPlanRemainUsableAtTwoHundredPercentFontOnANarrowScreen',
    ),
    'com.anpfuel.app.ui.map.RouteSearchSectionInstrumentedTest': (
        'matchingStreetNamesShowTheirLocalitiesAndKeepTheSelectedPoint',
        'anAddressWithoutAPositionAsksTheDriverToChoose',
        'aSearchThatFindsNothingSaysSo',
    ),
    'com.anpfuel.app.ui.settings.MapEngineCreditsTest': (
        'creditsExposePackagedNoticeAndSourceOfflineAtDoubleFontSize',
    ),
}

# Screens, storage and system services of the app that need no map engine, network, photo recognition or real phone.
APP = (
    *APP_JOURNEYS,
    'com.anpfuel.app.ui.terms.TermsGateDeviceTest',
    'com.anpfuel.app.ui.onboarding.OnboardingContentTest',
    'com.anpfuel.app.ui.home.HomeScreenTest',
    'com.anpfuel.app.navigation.BottomTabNavigationDeviceTest',
    'com.anpfuel.app.ui.stations.StationsListSummaryTest',
    'com.anpfuel.app.ui.stations.StationsPaginationDeviceTest',
    'com.anpfuel.app.ui.stations.ServerStationDetailSheetTest',
    'com.anpfuel.app.ui.stationprofile.StationProfileUiDeviceTest',
    'com.anpfuel.app.capture.ContributionSheetsTest',
    'com.anpfuel.app.ui.coins.CoinsScreensTest',
    'com.anpfuel.app.ui.community.CommunityDriversScreenTest',
    'com.anpfuel.app.ui.map.LiveDirectionsTest',
    'com.anpfuel.app.ui.map.MapAssistantInstrumentedTest',
    'com.anpfuel.app.ui.account.AccountArchiveCardTest',
    'com.anpfuel.app.ui.account.AssistantConnectionsCardTest',
    'com.anpfuel.app.ui.enterprise.CompanyReturnsDeviceTest',
    'com.anpfuel.app.capture.MlKitStartupDeviceTest',
    'com.anpfuel.app.capture.OfflineManualOcrDeviceTest',
    'com.anpfuel.app.capture.PhotoSubmissionFeedbackDeviceTest',
    'com.anpfuel.app.community.CommunityPriceDisplayDeviceTest',
    'com.anpfuel.app.games.GamesScreenDeviceTest',
    'com.anpfuel.app.locale.AppLanguageContractTest',
    'com.anpfuel.app.navigation.BottomBarLabelsTest',
    'com.anpfuel.app.navigation.LocationPickerNavigationDeviceTest',
    'com.anpfuel.app.navigation.PrivacyDocumentLinksDeviceTest',
    'com.anpfuel.app.settings.TrainingConsentDeviceTest',
    'com.anpfuel.app.settings.TrainingConsentKeyStoreDeviceTest',
    'com.anpfuel.app.settings.TrainingConsentPersistenceDeviceTest',
    'com.anpfuel.app.ui.accessibility.AccessibilityUiTest',
    'com.anpfuel.app.ui.auth.AuthAccountContinuityDeviceTest',
    'com.anpfuel.app.ui.charging.ChargingAttributionDetailTest',
    'com.anpfuel.app.ui.charging.HomeChargingFlagTest',
    'com.anpfuel.app.ui.community.CommunityFeedScreenTest',
    'com.anpfuel.app.ui.components.AnpScaffoldTest',
    'com.anpfuel.app.ui.components.AnpSourceLinkTest',
    'com.anpfuel.app.ui.components.FuelProductIconScreenshotTest',
    'com.anpfuel.app.ui.contributors.ClaimScreenTest',
    'com.anpfuel.app.ui.contributors.ContributorsScreenTest',
    'com.anpfuel.app.ui.contributors.ProfileEditScreenTest',
    'com.anpfuel.app.ui.driver.DriverHubScreenTest',
    'com.anpfuel.app.ui.driver.LocalEstimateTest',
    'com.anpfuel.app.ui.driver.work.DriverWorkScreenRoomTest',
    'com.anpfuel.app.ui.enterprise.TripFieldCardsDeviceTest',
    'com.anpfuel.app.ui.forum.ForumFilterSheetTest',
    'com.anpfuel.app.ui.home.HomeEconomyTest',
    'com.anpfuel.app.ui.home.HomePremiumOfferCardTest',
    'com.anpfuel.app.ui.ledger.DriverFoundationComposeTest',
    'com.anpfuel.app.ui.map.MapScreenInstrumentedTest',
    'com.anpfuel.app.ui.map.SavedPlacesDeviceTest',
    'com.anpfuel.app.ui.map.StationPanelInstrumentedTest',
    'com.anpfuel.app.ui.notifications.PriceRadarUiTest',
    'com.anpfuel.app.ui.notifications.WeeklyAlertAccessTest',
    'com.anpfuel.app.ui.notifications.WeeklyNoticeSheetTest',
    'com.anpfuel.app.ui.premium.PremiumStoreSectionTest',
    'com.anpfuel.app.ui.profile.ContributionLedgerRowTest',
    'com.anpfuel.app.ui.profile.ProfileContributorsCardTest',
    'com.anpfuel.app.ui.quality.QualityReportsUiDeviceTest',
    'com.anpfuel.app.ui.quality.QualityUiDeviceTest',
    'com.anpfuel.app.ui.roadcost.TripCalculatorLockedTest',
    'com.anpfuel.app.ui.stationprofile.SignedClaimDocumentDeviceTest',
    'com.anpfuel.app.ui.stations.StationComparisonSheetTest',
    'com.anpfuel.app.ui.stations.StationCorrectionSheetTest',
    'com.anpfuel.app.ui.stations.StationLinkedChargersTest',
    'com.anpfuel.app.ui.theme.ThemeDefaultsTest',
    'com.anpfuel.app.ui.vehicle.VehicleEntryTest',
    'com.anpfuel.app.ui.weekpicker.WeekPickerRowsDeviceTest',
    'com.anpfuel.app.validation.AppendixA2PostSyncTest',
)

FIXTURE = 'needs a private fixture of a disposable company, in stages'
RECOGNITION = 'needs the text recognition model that Google Play services downloads'
NETWORK = 'needs the network'
TIME = 'has a time limit, which only a real phone can judge'
ENGINE = 'needs the native map engine'
REGION = 'needs the native map engine and a downloaded region'
MAP_SERVER = 'needs the native map engine and a local map server'
PERMISSIONS = 'needs GPS fixes, and a script that changes permissions between its tests'
NO_PART = 'needs neither engine nor network, but the workflow has no part for this module'
SCREENSHOT = 'takes large screenshots, and a virtual phone on a busy computer does not always draw them within 2 s'
APP_EXCLUDED = {
    'com.anpfuel.app.capture.PhotoReviewDeviceTest': 'needs private photos',
    'com.anpfuel.app.diagnostics.CrashAfterExitTest': 'needs a crash of the app before it, which a script causes',
    'com.anpfuel.app.enterprise.EnterpriseOperationProductDeviceTest': NETWORK,
    'com.anpfuel.app.settings.TrainingConsentRecoveryDeviceTest': NETWORK,
    'com.anpfuel.app.startup.AppStartupPerformanceTest': TIME,
    'com.anpfuel.app.startup.ExplorationPerformanceTest': 'runs on its pinned disposable AVD via exploration_performance.py',
    'com.anpfuel.app.ui.components.SafeAreaScreenshotMatrixTest': SCREENSHOT,
    'com.anpfuel.app.ui.driver.DriverGpsServiceTest': 'needs a phone with GPS on',
    'com.anpfuel.app.ui.map.ColdMapStartupTest': ENGINE,
    'com.anpfuel.app.ui.map.DynamicRoadNavigatorInstrumentedTest': REGION,
    'com.anpfuel.app.ui.map.EvTripRealEngineInstrumentedTest': REGION,
    'com.anpfuel.app.ui.map.EvTripUiInstrumentedTest': REGION,
    'com.anpfuel.app.ui.map.GuidanceInstrumentedTest': REGION,
    'com.anpfuel.app.ui.map.GuidanceServiceInstrumentedTest': REGION,
    'com.anpfuel.app.ui.map.MapNativeDownloadInstrumentedTest': MAP_SERVER,
    'com.anpfuel.app.ui.map.MapOfflineJourneyInstrumentedTest': MAP_SERVER,
    'com.anpfuel.app.ui.map.MapPerformanceInstrumentedTest': REGION,
    'com.anpfuel.app.ui.map.MapRouteInstrumentedTest': ENGINE,
    'com.anpfuel.app.ui.map.NativeRouteCrossRegionInstrumentedTest': REGION,
    'com.anpfuel.app.ui.map.NativeRoutePlannerInstrumentedTest': REGION,
    'com.anpfuel.app.ui.map.NativeRouteScreenInstrumentedTest': REGION,
    'com.anpfuel.app.ui.map.TripRecordingServiceDeviceTest': PERMISSIONS,
    'com.anpfuel.app.ui.map.VehicleReplayTest': REGION,
    'com.anpfuel.app.ui.stationprofile.StagingAnonymousReadDeviceTest': NETWORK,
    'com.anpfuel.app.ui.stations.StagingDirectorySyncDeviceTest': NETWORK,
    'com.anpfuel.app.ui.stations.StationsScrollFrameDeviceTest': 'measures drawing times, which only a real phone can judge',
    'com.anpfuel.app.validation.AppendixA2FreshInstallTest': NETWORK,
}
ENGINE_EXCLUDED = {
    'com.anpfuel.maps.engine.GuidanceEngineInstrumentedTest': REGION,
    'com.anpfuel.maps.engine.MapHostInstrumentedTest': NO_PART,
    'com.anpfuel.maps.engine.MapHostLifecycleInstrumentedTest': NO_PART,
    'com.anpfuel.maps.engine.MapHostRealEngineInstrumentedTest': ENGINE,
    'com.anpfuel.maps.engine.MapOverlayListAccessibilityTest': NO_PART,
    'com.anpfuel.maps.engine.MapOverlayListInstrumentedTest': NO_PART,
}
DATA_EXCLUDED = {
    'com.anpfuel.data.enterprise.EnterpriseAttachmentNativeDeviceTest': FIXTURE,
    'com.anpfuel.data.enterprise.EnterpriseChecklistNativeDeviceTest': FIXTURE,
    'com.anpfuel.data.enterprise.EnterpriseExpenseNativeDeviceTest': FIXTURE,
    'com.anpfuel.data.enterprise.EnterpriseFuelingNativeDeviceTest': FIXTURE,
    'com.anpfuel.data.enterprise.EnterpriseMissionNativeDeviceTest': FIXTURE,
    'com.anpfuel.data.enterprise.EnterpriseOperationQueueDeviceTest': FIXTURE,
    'com.anpfuel.data.enterprise.EnterpriseProtectedVaultDeviceTest': 'needs a screen lock',
    'com.anpfuel.data.enterprise.EnterpriseReceiptNativeDeviceTest': FIXTURE,
    'com.anpfuel.data.enterprise.EnterpriseReferenceFeedDeviceTest': FIXTURE,
    'com.anpfuel.data.enterprise.EnterpriseReviewPollingDeviceTest': FIXTURE,
    'com.anpfuel.data.enterprise.EnterpriseSignedContactDeviceTest': FIXTURE,
    'com.anpfuel.data.enterprise.EnterpriseSyncResilienceNativeDeviceTest': FIXTURE,
    'com.anpfuel.data.enterprise.EnterpriseSyncStatusVisibilityDeviceTest': 'needs a restart of the process between its two tests',
    'com.anpfuel.data.enterprise.EnterpriseTrackingNativeDeviceTest': FIXTURE,
    'com.anpfuel.data.enterprise.EnterpriseTripNativeDeviceTest': FIXTURE,
    'com.anpfuel.data.local.importing.DatabasePocGateTest': TIME,
    'com.anpfuel.data.local.importing.ImportPerformanceTest': TIME,
    'com.anpfuel.data.local.importing.ImportPipelinePocTest': TIME,
    'com.anpfuel.data.local.importing.MunicipalityCatalogPocTest': TIME,
    'com.anpfuel.data.map.MapOfflineDistributionInstrumentedTest': 'needs a local map server',
    'com.anpfuel.data.ocr.BoardDecisionDeviceTest': RECOGNITION,
    'com.anpfuel.data.ocr.FuelLabelTypefaceDeviceTest': RECOGNITION,
    'com.anpfuel.data.ocr.LiveBoardLocatorDeviceTest': RECOGNITION,
    'com.anpfuel.data.ocr.OcrFormatMatrixDeviceTest': RECOGNITION,
    'com.anpfuel.data.ocr.OcrFramingDeviceTest': RECOGNITION,
    'com.anpfuel.data.ocr.RealImageOcrDeviceTest': RECOGNITION,
    'com.anpfuel.data.remote.AnpFileDownloaderLiveTest': NETWORK,
    'com.anpfuel.data.remote.AnpListingLiveRequestTest': NETWORK,
}
EXCLUDED = {'app': APP_EXCLUDED, 'data': DATA_EXCLUDED, 'maps/engine': ENGINE_EXCLUDED}


def classes(module, root=ROOT):
    """Every class of the module that has a device test."""
    found = set()
    for path in (root / module / 'src/androidTest').rglob('*'):
        if path.suffix not in ('.kt', '.java'):
            continue
        source = path.read_text(encoding='utf-8')
        if re.search(r'@(?:org\.junit\.)?Test\b', source):
            # A few files are not in the folder of their package.
            found.add(re.search(r'(?m)^package ([\w.]+)', source).group(1) + '.' + path.stem)
    return found


def selected(module, root=ROOT):
    return set(APP) if module == 'app' else classes(module, root) - set(EXCLUDED[module])


def unplanned(root=ROOT):
    """Classes in no list, in two lists or without a reason, and names that are no longer a device test."""
    modules = {path.parents[1].relative_to(root).as_posix() for depth in ('*', '*/*')
               for path in root.glob(depth + '/src/androidTest')}
    found = []
    for module in sorted(modules | set(EXCLUDED)):
        present, left_out = classes(module, root), EXCLUDED.get(module, {})
        # Only the data module runs a new class by itself.
        chosen = {'app': set(APP), 'data': present - set(left_out)}.get(module, set())
        for name in sorted(present | chosen | set(left_out)):
            if name not in present:
                found.append(f'{module}: {name} is not a device test')
            elif name in chosen and name in left_out:
                found.append(f'{module}: {name} is chosen and left out')
            elif name not in chosen and name not in left_out:
                found.append(f'{module}: {name} is neither chosen nor left out')
            elif name in left_out and not left_out[name].strip():
                found.append(f'{module}: {name} is left out without a reason')
    return found


def argument(module):
    return RUNNER + ('class=' + ','.join(APP) if module == 'app' else 'notClass=' + ','.join(sorted(DATA_EXCLUDED)))


def problems(expected, reports):
    """What is wrong with the reports: a test that failed or was skipped, or a class that did not pass a single one.

    No chosen test may skip itself: a condition that the virtual phone never meets belongs in the lists above.
    """
    passed, found = {}, []
    missing = {f'{cls}#{method}' for cls, methods in APP_JOURNEYS.items() if cls in expected
               for method in methods}
    for report in reports:
        for case in ElementTree.parse(report).getroot().iter('testcase'):
            name = f"{case.get('classname')}#{case.get('name')}"
            missing.discard(name)
            if case.find('failure') is not None or case.find('error') is not None:
                found.append(f'failed: {name}')
            elif case.find('skipped') is not None:
                found.append(f'skipped: {name}')
            else:
                passed[case.get('classname')] = passed.get(case.get('classname'), 0) + 1
    found += [f'did not run: {name}' for name in sorted(expected - set(passed))]
    # For a wholly absent class the class diagnostic already explains the gap.
    found += [f'did not run: {name}' for name in sorted(missing) if name.partition('#')[0] in passed]
    return sum(passed.values()), found


def main(command, module):
    if command == 'select':
        print(argument(module))
        return 0
    reports = sorted((ROOT / module / 'build/outputs/androidTest-results/connected').rglob('TEST-*.xml'))
    passed, found = problems(selected(module), reports)
    print('\n'.join([f'{module}: {passed} device tests passed', *found]))
    if module == 'app' and not found:
        print(f"Verified {sum(map(len, APP_JOURNEYS.values()))} named startup, route and credits journeys")
    return 1 if found else 0


if __name__ == '__main__':
    if len(sys.argv) != 3 or sys.argv[1] not in ('select', 'check') or sys.argv[2] not in ('app', 'data'):
        sys.exit(__doc__)
    sys.exit(main(sys.argv[1], sys.argv[2]))
