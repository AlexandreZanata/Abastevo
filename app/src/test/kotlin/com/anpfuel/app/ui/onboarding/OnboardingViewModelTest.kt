package com.anpfuel.app.ui.onboarding

import app.cash.turbine.test
import com.anpfuel.app.location.DeviceCityFollowGate
import com.anpfuel.app.location.LocationPermissionHandler
import com.anpfuel.application.error.AppError
import com.anpfuel.application.usecase.location.ResolveDeviceLocationOutcome
import com.anpfuel.application.usecase.location.ResolveDeviceLocationUseCase
import com.anpfuel.application.usecase.location.SelectLocationResult
import com.anpfuel.application.usecase.onboarding.CompleteLocationPromptUseCase
import com.anpfuel.application.usecase.onboarding.CompleteOnboardingResult
import com.anpfuel.application.usecase.onboarding.CompleteOnboardingUseCase
import com.anpfuel.application.usecase.onboarding.FirstSurveyDownload
import com.anpfuel.application.usecase.onboarding.FirstSurveyPhase
import com.anpfuel.application.usecase.onboarding.OnboardingSelectWeekAndSyncResult
import com.anpfuel.application.usecase.onboarding.OnboardingSelectWeekAndSyncUseCase
import com.anpfuel.application.usecase.sync.DiscoverSurveyWeekCatalogOutcome
import com.anpfuel.application.usecase.sync.DiscoverSurveyWeekCatalogUseCase
import com.anpfuel.application.usecase.sync.SyncPriceTablesResult
import com.anpfuel.domain.event.CitySelected
import com.anpfuel.domain.event.SyncJobOutcome
import com.anpfuel.domain.exception.DomainException
import com.anpfuel.domain.model.ReverseGeocodeResult
import com.anpfuel.domain.model.SurveyWeekCatalogEntry
import com.anpfuel.domain.model.UserPreferences
import com.anpfuel.domain.repository.UserPreferencesRepository
import com.anpfuel.domain.valueobject.BrazilianState
import com.anpfuel.domain.valueobject.DeviceLocation
import com.anpfuel.domain.valueobject.DomainId
import com.anpfuel.domain.valueobject.SurveyWeek
import com.anpfuel.domain.valueobject.SurveyWeekSelectionMode
import io.mockk.coEvery
import io.mockk.coVerify
import io.mockk.every
import io.mockk.mockk
import java.time.LocalDate
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.awaitCancellation
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.test.setMain
import kotlinx.coroutines.withTimeoutOrNull
import org.junit.jupiter.api.AfterEach
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.BeforeEach
import org.junit.jupiter.api.Test

@OptIn(ExperimentalCoroutinesApi::class)
class OnboardingViewModelTest {

    private val dispatcher = StandardTestDispatcher()

    private val discoverSurveyWeekCatalogUseCase = mockk<DiscoverSurveyWeekCatalogUseCase>()
    private val onboardingSelectWeekAndSyncUseCase = mockk<OnboardingSelectWeekAndSyncUseCase>()
    private val completeOnboardingUseCase = mockk<CompleteOnboardingUseCase>()
    private val completeLocationPromptUseCase = mockk<CompleteLocationPromptUseCase>()
    private val resolveDeviceLocationUseCase = mockk<ResolveDeviceLocationUseCase>()
    private val locationPermissionHandler = mockk<LocationPermissionHandler>()
    private val userPreferencesRepository = mockk<UserPreferencesRepository>()
    private val gate = DeviceCityFollowGate()

    private lateinit var firstSurvey: FirstSurveyDownload
    private lateinit var viewModel: OnboardingViewModel

    private val surveyWeek = SurveyWeek.fromIsoDates("2026-06-07", "2026-06-13")
    private val catalogEntry = SurveyWeekCatalogEntry.create(
        surveyWeek = surveyWeek,
        summaryUrl = "https://example.com/summary.xlsx",
        stationUrl = "https://example.com/station.xlsx",
        publishedAt = LocalDate.parse("2026-06-12"),
    )
    private val older = SurveyWeekCatalogEntry.create(
        surveyWeek = SurveyWeek.fromIsoDates("2026-05-31", "2026-06-06"),
        summaryUrl = "https://example.com/may.xlsx",
        stationUrl = "https://example.com/stations-may.xlsx",
        publishedAt = LocalDate.parse("2026-06-05"),
    )
    private val completed = OnboardingSelectWeekAndSyncResult.Completed(
        syncResult = SyncPriceTablesResult(outcome = SyncJobOutcome.SUCCESS),
        onboardingResult = CompleteOnboardingResult.Completed,
    )
    private val offline = OnboardingSelectWeekAndSyncResult.SyncFailed(AppError.SyncNetworkError)
    private val deviceLocation = DeviceLocation.of(-25.4284, -49.2733)

    @BeforeEach
    fun setUp() {
        Dispatchers.setMain(dispatcher)
        firstSurvey = FirstSurveyDownload(
            discoverSurveyWeekCatalogUseCase = discoverSurveyWeekCatalogUseCase,
            onboardingSelectWeekAndSyncUseCase = onboardingSelectWeekAndSyncUseCase,
            userPreferencesRepository = userPreferencesRepository,
            scope = CoroutineScope(dispatcher),
        )
        viewModel = OnboardingViewModel(
            firstSurvey = firstSurvey,
            completeOnboardingUseCase = completeOnboardingUseCase,
            completeLocationPromptUseCase = completeLocationPromptUseCase,
            resolveDeviceLocationUseCase = resolveDeviceLocationUseCase,
            locationPermissionHandler = locationPermissionHandler,
            userPreferencesRepository = userPreferencesRepository,
            cityFollowGate = gate,
        )
        coEvery { completeLocationPromptUseCase.invoke() } returns Unit
        coEvery { discoverSurveyWeekCatalogUseCase() } returns DiscoverSurveyWeekCatalogOutcome.Success(
            catalog = listOf(catalogEntry, older),
        )
        coEvery { userPreferencesRepository.getPreferences() } returns UserPreferences()
        stubImport(catalogEntry, SurveyWeekSelectionMode.LATEST, completed)
    }

    @AfterEach
    fun tearDown() {
        Dispatchers.resetMain()
    }

    @Test
    fun optionalTourExplainsFreePricesCommunityAndPremiumBeforeTheCity() = runTest {
        assertEquals(
            listOf(
                OnboardingPage.PRICES,
                OnboardingPage.OFFLINE,
                OnboardingPage.CONTRIBUTE,
                OnboardingPage.PREMIUM,
                OnboardingPage.CITY,
            ),
            OnboardingPage.entries,
        )
        assertEquals(OnboardingPage.entries.size, OnboardingViewModel.PAGE_COUNT)

        repeat(4) { viewModel.onNextPage() }
        assertEquals(4, viewModel.uiState.value.pageIndex)
        assertEquals(OnboardingPage.CITY, viewModel.uiState.value.page)
        assertTrue(viewModel.uiState.value.isOnLastPage)

        viewModel.onNextPage()
        assertEquals(4, viewModel.uiState.value.pageIndex)

        viewModel.onPreviousPage()
        assertEquals(3, viewModel.uiState.value.pageIndex)
        assertFalse(viewModel.uiState.value.isOnLastPage)
    }

    @Test
    fun theNewestSurveyDownloadsOnceWhileTheCityIsAsked() = runTest {
        assertEquals(OnboardingPage.PRICES, viewModel.uiState.value.page)
        viewModel.proceedToSetup()
        viewModel.proceedToSetup()
        assertEquals(OnboardingStep.SETUP, viewModel.uiState.value.step)
        assertTrue(viewModel.uiState.value.survey.isRunning)
        advanceUntilIdle()

        val survey = viewModel.uiState.value.survey
        assertEquals(FirstSurveyPhase.READY, survey.phase)
        assertEquals(catalogEntry, survey.selected)
        assertEquals(OnboardingStep.SETUP, viewModel.uiState.value.step)
        coVerify(exactly = 1) { discoverSurveyWeekCatalogUseCase() }
        coVerify(exactly = 1) { onboardingSelectWeekAndSyncUseCase(catalogEntry, SurveyWeekSelectionMode.LATEST) }
    }

    @Test
    fun goingBackToTheIntroKeepsTheDownloadAndTheChosenWeek() = runTest {
        stubImport(older, SurveyWeekSelectionMode.SPECIFIC, completed)
        openSetup()
        chooseOlderWeek()
        viewModel.backToIntro()
        assertEquals(OnboardingStep.INTRO, viewModel.uiState.value.step)
        viewModel.proceedToSetup()
        advanceUntilIdle()

        assertEquals(FirstSurveyPhase.READY, viewModel.uiState.value.survey.phase)
        assertEquals(older, viewModel.uiState.value.survey.selected)
        coVerify(exactly = 1) { discoverSurveyWeekCatalogUseCase() }
        coVerify(exactly = 1) { onboardingSelectWeekAndSyncUseCase(older, SurveyWeekSelectionMode.SPECIFIC) }
    }

    @Test
    fun withAutomaticUpdatesOffTheWeekIsChosenBeforeAnyDownload() = runTest {
        coEvery { userPreferencesRepository.getPreferences() } returns UserPreferences(autoDownloadLatestWeek = false)
        openSetup()
        assertEquals(FirstSurveyPhase.NEEDS_CHOICE, viewModel.uiState.value.survey.phase)
        coVerify(exactly = 0) { onboardingSelectWeekAndSyncUseCase(any(), any()) }

        viewModel.selectWeek(catalogEntry)
        viewModel.selectWeek(catalogEntry)
        advanceUntilIdle()
        assertEquals(FirstSurveyPhase.READY, viewModel.uiState.value.survey.phase)
        coVerify(exactly = 1) { onboardingSelectWeekAndSyncUseCase(catalogEntry, SurveyWeekSelectionMode.LATEST) }
    }

    @Test
    fun earlierWeekRequiresConfirmationAndRetryKeepsTheChosenWeek() = runTest {
        coEvery { onboardingSelectWeekAndSyncUseCase(older, SurveyWeekSelectionMode.SPECIFIC) } returnsMany
            listOf(offline, completed)
        openSetup()
        viewModel.selectWeek(older)
        assertEquals(older, viewModel.uiState.value.pendingConfirmation)
        viewModel.dismissPendingConfirmation()
        advanceUntilIdle()
        coVerify(exactly = 0) { onboardingSelectWeekAndSyncUseCase(older, any()) }

        chooseOlderWeek()
        assertEquals(AppError.SyncNetworkError, viewModel.uiState.value.survey.error)
        assertEquals(older, viewModel.uiState.value.survey.selected)
        viewModel.retrySurvey()
        viewModel.retrySurvey()
        advanceUntilIdle()
        assertEquals(FirstSurveyPhase.READY, viewModel.uiState.value.survey.phase)
        assertEquals(older, viewModel.uiState.value.survey.selected)
        coVerify(exactly = 2) { onboardingSelectWeekAndSyncUseCase(older, SurveyWeekSelectionMode.SPECIFIC) }
    }

    @Test
    fun discoveryFailureOffersRetryBesideTheCityQuestion() = runTest {
        coEvery { discoverSurveyWeekCatalogUseCase() } throws DomainException("BR-001")
        openSetup()
        assertEquals(AppError.SyncParseError, viewModel.uiState.value.survey.error)
        coEvery { discoverSurveyWeekCatalogUseCase() } returns DiscoverSurveyWeekCatalogOutcome.Success(listOf(catalogEntry))
        viewModel.retrySurvey()
        advanceUntilIdle()
        assertEquals(null, viewModel.uiState.value.survey.error)
        assertEquals(FirstSurveyPhase.READY, viewModel.uiState.value.survey.phase)
    }

    @Test
    fun skippingSlowDiscoveryCancelsItWithoutStartingAnImportOrPrompt() = runTest {
        var cancelled = false
        coEvery { discoverSurveyWeekCatalogUseCase() } coAnswers {
            try { awaitCancellation() } finally { cancelled = true }
        }
        coEvery { completeOnboardingUseCase.skipSync() } returns CompleteOnboardingResult.Skipped
        viewModel.navigation.test {
            viewModel.proceedToSetup()
            runCurrent()
            viewModel.skipSync()
            viewModel.skipSync()
            assertEquals(OnboardingNavigation.ToHome, awaitItem())
            advanceUntilIdle()
            expectNoEvents()
        }
        assertTrue(cancelled)
        assertFalse(gate.claimPermissionPrompt())
        coVerify(exactly = 1) { completeOnboardingUseCase.skipSync() }
        coVerify(exactly = 0) { onboardingSelectWeekAndSyncUseCase(any(), any()) }
    }

    @Test
    fun skippingTheFreeTourAndSyncOpensHomeWithoutPermissionsOrDownloads() = runTest {
        coEvery { completeOnboardingUseCase.skipSync() } returns CompleteOnboardingResult.Skipped
        viewModel.navigation.test {
            viewModel.onSkipIntro()
            viewModel.skipSync()
            assertEquals(OnboardingNavigation.ToHome, awaitItem())
        }
        coVerify(exactly = 0) { discoverSurveyWeekCatalogUseCase() }
        coVerify(exactly = 0) { completeLocationPromptUseCase() }
        coVerify(exactly = 0) { resolveDeviceLocationUseCase(any()) }
    }

    @Test
    fun skippingSyncDuringRotationDeliversHomeOnceToTheRecreatedScreen() = runTest {
        val saved = CompletableDeferred<Unit>()
        coEvery { completeOnboardingUseCase.skipSync() } coAnswers {
            saved.await()
            CompleteOnboardingResult.Skipped
        }
        viewModel.navigation.test {
            viewModel.skipSync()
            runCurrent()
            expectNoEvents()
        }
        // The old screen has left composition, and the new one is not collecting yet.
        saved.complete(Unit)
        advanceUntilIdle()
        assertSingleDestinationAfterRotation(OnboardingNavigation.ToHome)
        coVerify(exactly = 1) { completeOnboardingUseCase.skipSync() }
    }

    @Test
    fun choosingManualLocationDuringRotationDeliversPickerOnceToTheRecreatedScreen() = runTest {
        openSetup()

        val saved = CompletableDeferred<Unit>()
        coEvery { completeLocationPromptUseCase() } coAnswers { saved.await() }
        viewModel.navigation.test {
            viewModel.onChooseManualLocation()
            runCurrent()
            expectNoEvents()
        }
        saved.complete(Unit)
        advanceUntilIdle()
        assertSingleDestinationAfterRotation(OnboardingNavigation.ToLocation)
        assertFalse(gate.claimPermissionPrompt())
        coVerify(exactly = 1) { completeLocationPromptUseCase() }
    }

    private suspend fun TestScope.assertSingleDestinationAfterRotation(expected: OnboardingNavigation) {
        assertEquals(expected, withTimeoutOrNull(1_000L) { viewModel.navigation.first() })
        viewModel.navigation.test {
            runCurrent()
            expectNoEvents()
        }
    }

    @Test
    fun skipIntroJumpsToTheLastPageWithoutLeavingTheIntro() = runTest {
        viewModel.onNextPage()

        viewModel.onSkipIntro()

        val state = viewModel.uiState.value
        assertEquals(OnboardingStep.INTRO, state.step)
        assertEquals(OnboardingPage.CITY, state.page)
        assertTrue(state.isOnLastPage)
        advanceUntilIdle()
        coVerify(exactly = 0) { completeOnboardingUseCase.skipSync() }
    }

    @Test
    fun aCityRestoredBeforeTheFirstSurveyOpensHomeWhenItIsReady() = runTest {
        coEvery { userPreferencesRepository.getPreferences() } returns UserPreferences(
            onboardingCompleted = true,
            preferredState = BrazilianState.PARANA,
            preferredMunicipality = "CURITIBA",
        )

        viewModel.navigation.test {
            viewModel.proceedToSetup()
            assertEquals(OnboardingNavigation.ToHome, awaitItem())
            advanceUntilIdle()
            expectNoEvents()
        }
    }

    @Test
    fun choosingTheCityByHandLeavesTheDownloadRunning() = runTest {
        val finished = CompletableDeferred<Unit>()
        coEvery { onboardingSelectWeekAndSyncUseCase(catalogEntry, any()) } coAnswers { finished.await(); completed }
        openSetup()
        viewModel.navigation.test {
            viewModel.onChooseManualLocation()
            assertEquals(OnboardingNavigation.ToLocation, awaitItem())
        }
        assertEquals(FirstSurveyPhase.IMPORTING, firstSurvey.state.value.phase)
        finished.complete(Unit)
        advanceUntilIdle()
        assertEquals(FirstSurveyPhase.READY, firstSurvey.state.value.phase)
    }

    @Test
    fun theDevicePositionWaitsForTheSurveyAndIsNotAskedForAgain() = runTest {
        val finished = CompletableDeferred<Unit>()
        coEvery { onboardingSelectWeekAndSyncUseCase(catalogEntry, any()) } coAnswers { finished.await(); completed }
        coEvery { resolveDeviceLocationUseCase(deviceLocation) } returns mockk<ResolveDeviceLocationOutcome.Success>()
        openSetup()
        viewModel.navigation.test {
            viewModel.onResolveDeviceLocation(deviceLocation)
            advanceUntilIdle()
            assertTrue(viewModel.uiState.value.isWaitingForSurvey)
            coVerify(exactly = 0) { resolveDeviceLocationUseCase(any()) }
            finished.complete(Unit)
            assertEquals(OnboardingNavigation.ToHome, awaitItem())
        }
        coVerify(exactly = 1) { resolveDeviceLocationUseCase(deviceLocation) }
    }

    @Test
    fun aFailedDownloadKeepsTheDevicePositionForTheRetry() = runTest {
        coEvery { onboardingSelectWeekAndSyncUseCase(catalogEntry, any()) } returnsMany listOf(offline, completed)
        coEvery { resolveDeviceLocationUseCase(deviceLocation) } returns mockk<ResolveDeviceLocationOutcome.Success>()
        openSetup()
        viewModel.navigation.test {
            viewModel.onResolveDeviceLocation(deviceLocation)
            advanceUntilIdle()
            expectNoEvents()
            assertFalse(viewModel.uiState.value.isResolvingLocation)
            assertEquals(FirstSurveyPhase.FAILED, viewModel.uiState.value.survey.phase)

            viewModel.retrySurvey()
            assertEquals(OnboardingNavigation.ToHome, awaitItem())
        }
        coVerify(exactly = 1) { resolveDeviceLocationUseCase(deviceLocation) }
    }

    @Test
    fun chooseManualLocationCompletesPromptAndNavigatesToLocationPicker() = runTest {
        viewModel.navigation.test {
            viewModel.onChooseManualLocation()
            viewModel.onChooseManualLocation()
            assertEquals(OnboardingNavigation.ToLocation, awaitItem())
            advanceUntilIdle()
            expectNoEvents()
        }

        assertFalse(gate.claimPermissionPrompt())
        coVerify(exactly = 1) { completeLocationPromptUseCase.invoke() }
    }

    @Test
    fun permissionDeniedCompletesPromptAndNavigatesToLocationPicker() = runTest {
        viewModel.navigation.test {
            viewModel.onLocationPermissionDenied()
            assertEquals(OnboardingNavigation.ToLocation, awaitItem())
        }

        coVerify(exactly = 1) { completeLocationPromptUseCase.invoke() }
    }

    @Test
    fun successfulGeocodeNavigatesToHome() = runTest {
        val selectLocationResult = SelectLocationResult(
            event = CitySelected.create(
                payload = CitySelected.Payload(
                    municipality = "CURITIBA",
                    state = BrazilianState.PARANA,
                    surveyWeekId = DomainId.generate(),
                ),
            ),
            preferences = UserPreferences(
                preferredState = BrazilianState.PARANA,
                preferredMunicipality = "CURITIBA",
            ),
        )
        coEvery { resolveDeviceLocationUseCase(deviceLocation) } returns ResolveDeviceLocationOutcome.Success(
            reverseGeocodeResult = ReverseGeocodeResult(
                state = BrazilianState.PARANA,
                municipality = "CURITIBA",
            ),
            selectLocationResult = selectLocationResult,
        )

        viewModel.navigation.test {
            viewModel.onResolveDeviceLocation(deviceLocation)
            assertEquals(OnboardingNavigation.ToHome, awaitItem())
        }

        coVerify(exactly = 1) { completeLocationPromptUseCase.invoke() }
    }

    @Test
    fun geocodeFailureNavigatesToLocationPicker() = runTest {
        coEvery { resolveDeviceLocationUseCase(deviceLocation) } returns
            ResolveDeviceLocationOutcome.NetworkError

        viewModel.navigation.test {
            viewModel.onResolveDeviceLocation(deviceLocation)
            assertEquals(OnboardingNavigation.ToLocation, awaitItem())
        }

        coVerify(exactly = 1) { completeLocationPromptUseCase.invoke() }
    }

    @Test
    fun rejectedCitySelectionNavigatesToLocationPicker() = runTest {
        coEvery { resolveDeviceLocationUseCase(deviceLocation) } returns
            ResolveDeviceLocationOutcome.SelectionRejected

        viewModel.navigation.test {
            viewModel.onResolveDeviceLocation(deviceLocation)
            assertEquals(OnboardingNavigation.ToLocation, awaitItem())
        }

        assertFalse(viewModel.uiState.value.isResolvingLocation)
        coVerify(exactly = 1) { completeLocationPromptUseCase.invoke() }
    }

    @Test
    fun onboardingLocationPromptIsTheSessionPromptForCityFollow() = runTest {
        val gate = com.anpfuel.app.location.DeviceCityFollowGate()
        every { locationPermissionHandler.hasLocationPermission() } returns false
        val vm = OnboardingViewModel(
            firstSurvey = firstSurvey,
            completeOnboardingUseCase = completeOnboardingUseCase,
            completeLocationPromptUseCase = completeLocationPromptUseCase,
            resolveDeviceLocationUseCase = resolveDeviceLocationUseCase,
            locationPermissionHandler = locationPermissionHandler,
            userPreferencesRepository = userPreferencesRepository,
            cityFollowGate = gate,
        )

        vm.locationPermissionRequest.test {
            vm.onUseDeviceLocationClick()
            awaitItem()
        }

        assertFalse(gate.claimPermissionPrompt())
    }

    @Test
    fun useDeviceLocationWithPermissionResolvesLocation() = runTest {
        every { locationPermissionHandler.hasLocationPermission() } returns true
        every { locationPermissionHandler.getLastKnownLocation() } returns deviceLocation
        coEvery { resolveDeviceLocationUseCase(deviceLocation) } returns
            ResolveDeviceLocationOutcome.NetworkError

        viewModel.navigation.test {
            viewModel.onUseDeviceLocationClick()
            assertEquals(OnboardingNavigation.ToLocation, awaitItem())
        }

        coVerify(exactly = 1) { resolveDeviceLocationUseCase(deviceLocation) }
    }

    @Test
    fun phoneWithoutCachedPositionWaitsForOneFixBeforeTheManualList() = runTest {
        every { locationPermissionHandler.hasLocationPermission() } returns true
        every { locationPermissionHandler.getLastKnownLocation() } returns null
        val fix = CompletableDeferred<DeviceLocation?>()
        coEvery { locationPermissionHandler.getCurrentLocation(any()) } coAnswers { fix.await() }
        coEvery { resolveDeviceLocationUseCase(deviceLocation) } returns
            ResolveDeviceLocationOutcome.NetworkError

        viewModel.onLocationPermissionGranted()
        advanceUntilIdle()
        assertTrue(viewModel.uiState.value.isResolvingLocation)

        viewModel.onLocationPermissionGranted()
        fix.complete(deviceLocation)
        advanceUntilIdle()

        coVerify(exactly = 1) { locationPermissionHandler.getCurrentLocation(any()) }
        coVerify(exactly = 1) { resolveDeviceLocationUseCase(deviceLocation) }
    }

    @Test
    fun missingFixOpensTheManualList() = runTest {
        every { locationPermissionHandler.hasLocationPermission() } returns true
        every { locationPermissionHandler.getLastKnownLocation() } returns null
        coEvery { locationPermissionHandler.getCurrentLocation(any()) } returns null

        viewModel.navigation.test {
            viewModel.onUseDeviceLocationClick()
            assertEquals(OnboardingNavigation.ToLocation, awaitItem())
        }
        coVerify(exactly = 0) { resolveDeviceLocationUseCase(any()) }
    }

    private fun stubImport(
        entry: SurveyWeekCatalogEntry,
        mode: SurveyWeekSelectionMode,
        result: OnboardingSelectWeekAndSyncResult,
    ) = coEvery { onboardingSelectWeekAndSyncUseCase(entry, mode) } returns result

    private fun TestScope.openSetup() {
        viewModel.proceedToSetup()
        advanceUntilIdle()
    }

    private fun TestScope.chooseOlderWeek() {
        viewModel.selectWeek(older)
        viewModel.confirmPendingWeek()
        advanceUntilIdle()
    }
}
