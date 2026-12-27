#!/usr/bin/env python3
"""The device tests that run on the virtual phone without network, and the proof that they ran.

    ./gradlew :app:connectedDebugAndroidTest "$(python3 scripts/android/device_tests.py select app)"
    python3 scripts/android/device_tests.py check app

The app module runs a chosen list: each of its tests starts a new process and takes about four seconds. The data
module runs everything except the classes below, so a new test runs without a change here.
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

# App start, terms, onboarding, home, tabs, station list, station detail, station page, contribution entry and
# Abastevo Coins, offline guidance UI and assistant consent (no engine or third-party app required).
# Outside this selection are performance tests and map tests that need the engine or downloaded maps on a real
# phone; AppendixA2 and Staging tests, which need the network; and PhotoReviewDeviceTest, which needs private photos.
# The other classes of the module were not tried on the virtual phone.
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
    'com.anpfuel.app.ui.enterprise.CompanyReturnsDeviceTest',
)

FIXTURE = 'needs a private fixture of a disposable company, in stages'
RECOGNITION = 'needs the text recognition model that Google Play services downloads'
NETWORK = 'needs the network'
TIME = 'has a time limit, which only a real phone can judge'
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
    'com.anpfuel.data.ocr.LiveBoardLocatorDeviceTest': RECOGNITION,
    'com.anpfuel.data.ocr.OcrFormatMatrixDeviceTest': RECOGNITION,
    'com.anpfuel.data.ocr.OcrFramingDeviceTest': RECOGNITION,
    'com.anpfuel.data.ocr.RealImageOcrDeviceTest': RECOGNITION,
    'com.anpfuel.data.remote.AnpFileDownloaderLiveTest': NETWORK,
    'com.anpfuel.data.remote.AnpListingLiveRequestTest': NETWORK,
}


def classes(module, root=ROOT):
    """Every class of the module that has a device test."""
    found = set()
    for path in (root / module / 'src/androidTest/kotlin').rglob('*.kt'):
        source = path.read_text(encoding='utf-8')
        if re.search(r'@(?:org\.junit\.)?Test\b', source):
            # A few files are not in the folder of their package.
            found.add(re.search(r'(?m)^package (\S+)', source).group(1) + '.' + path.stem)
    return found


def selected(module, root=ROOT):
    return set(APP) if module == 'app' else classes(module, root) - set(DATA_EXCLUDED)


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
