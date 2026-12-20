package com.anpfuel.app.ui.location

import app.cash.turbine.test
import com.anpfuel.app.location.DeviceCityFollowGate
import com.anpfuel.app.location.LocationPermissionHandler
import com.anpfuel.application.usecase.location.CatalogMunicipalityItem
import com.anpfuel.application.usecase.location.LocationMunicipalitiesResult
import com.anpfuel.application.usecase.location.LocationStatesResult
import com.anpfuel.application.usecase.location.LocationSurveyWeekRequiredException
import com.anpfuel.application.usecase.location.ResolveDeviceLocationOutcome
import com.anpfuel.application.usecase.location.ResolveDeviceLocationUseCase
import com.anpfuel.application.usecase.location.SearchMunicipalityOutcome
import com.anpfuel.application.usecase.location.SearchMunicipalityUseCase
import com.anpfuel.application.usecase.location.SelectLocationUseCase
import com.anpfuel.application.usecase.onboarding.FirstSurveyDownload
import com.anpfuel.application.usecase.onboarding.FirstSurveyPhase
import com.anpfuel.application.usecase.onboarding.FirstSurveyState
import com.anpfuel.domain.exception.DomainException
import com.anpfuel.domain.model.MunicipalitySearchResult
import com.anpfuel.domain.model.SurveyWeekCatalogEntry
import com.anpfuel.domain.valueobject.BrazilianState
import com.anpfuel.domain.valueobject.DataAvailability
import com.anpfuel.domain.valueobject.DeviceLocation
import com.anpfuel.domain.valueobject.SurveyWeek
import io.mockk.coEvery
import io.mockk.coVerify
import io.mockk.every
import io.mockk.mockk
import io.mockk.verify
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.test.setMain
import kotlinx.coroutines.withContext
import org.junit.jupiter.api.AfterEach
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.BeforeEach
import org.junit.jupiter.api.Test

/**
 * MEX-06 — Fast picker UI: generation fencing for async loads, immediate
 * bounded results, retained data on failure, no-week discovery.
 */
@OptIn(ExperimentalCoroutinesApi::class)
class LocationPickerViewModelTest {

    private val dispatcher = StandardTestDispatcher()

    private val selectLocationUseCase = mockk<SelectLocationUseCase>()
    private val resolveDeviceLocationUseCase = mockk<ResolveDeviceLocationUseCase>()
    private val locationPermissionHandler = mockk<LocationPermissionHandler>()

    private lateinit var viewModel: LocationPickerViewModel

    private val surveyWeek = SurveyWeek.fromIsoDates("2026-06-07", "2026-06-13")
    private val saoPaulo = BrazilianState.SAO_PAULO
    private val rio = BrazilianState.RIO_DE_JANEIRO

    @BeforeEach
    fun setUp() {
        Dispatchers.setMain(dispatcher)
        coEvery { selectLocationUseCase.getPreferredLocation() } returns null
        coEvery { selectLocationUseCase.getStatesWithData() } returns LocationStatesResult(
            surveyWeek = surveyWeek,
            states = listOf(saoPaulo, rio),
        )
    }

    @AfterEach
    fun tearDown() {
        Dispatchers.resetMain()
    }

    private fun municipalitiesResult(state: BrazilianState, vararg names: String) =
        LocationMunicipalitiesResult(
            surveyWeek = surveyWeek,
            state = state,
            municipalities = names.map {
                CatalogMunicipalityItem(it, DataAvailability.NEVER_IN_ANP)
            },
        )

    private fun openMunicipalities(gate: DeviceCityFollowGate = DeviceCityFollowGate()) {
        viewModel = LocationPickerViewModel(
            selectLocationUseCase, resolveDeviceLocationUseCase, locationPermissionHandler, gate,
        )
        viewModel.onStateSelected(saoPaulo)
    }

    @Test
    fun cityLinkMatchesOneCatalogNameWithoutChangingPreferences() = runTest {
        coEvery { selectLocationUseCase.getMunicipalities(saoPaulo) } returns
            municipalitiesResult(saoPaulo, "São Paulo", "Campinas")
        viewModel = LocationPickerViewModel(selectLocationUseCase, resolveDeviceLocationUseCase, locationPermissionHandler)
        viewModel.openSharedCity("sp", "sao-paulo")
        advanceUntilIdle()
        assertEquals("São Paulo", viewModel.uiState.value.municipalitySearchQuery)
        coVerify(exactly = 0) { selectLocationUseCase.selectLocation(any(), any()) }
    }

    @Test
    fun ambiguousOrUnknownCityNeverBecomesAStoredLocation() = runTest {
        for (slug in listOf("sao-paulo", "unknown", "../sao-paulo")) {
            coEvery { selectLocationUseCase.getMunicipalities(saoPaulo) } returns
                municipalitiesResult(saoPaulo, "São Paulo", "Sao Paulo")
            viewModel = LocationPickerViewModel(selectLocationUseCase, resolveDeviceLocationUseCase, locationPermissionHandler)
            viewModel.openSharedCity("sp", slug)
            advanceUntilIdle()
            assertEquals("", viewModel.uiState.value.municipalitySearchQuery)
        }
        coVerify(exactly = 0) { selectLocationUseCase.selectLocation(any(), any()) }
    }

    @Test
    fun cityWithoutAnImportedSurveyDoesNotTryToSaveOrUseDeviceLocation() = runTest {
        val gate = DeviceCityFollowGate()
        coEvery { selectLocationUseCase.getMunicipalities(saoPaulo) } returns
            municipalitiesResult(saoPaulo, "São Paulo").copy(surveyWeek = null)
        openMunicipalities(gate)
        advanceUntilIdle()
        viewModel.onMunicipalitySearchQueryChange("sao")

        viewModel.onMunicipalitySelected("São Paulo")
        advanceUntilIdle()

        assertEquals("São Paulo", viewModel.uiState.value.municipalityAwaitingWeek)
        coVerify(exactly = 0) { selectLocationUseCase.selectLocation(any(), any()) }
        coVerify(exactly = 0) { resolveDeviceLocationUseCase(any()) }
        verify(exactly = 0) { locationPermissionHandler.hasLocationPermission() }
        assertFalse(gate.isSuppressed)
        assertEquals("sao", viewModel.uiState.value.municipalitySearchQuery)
        assertNull(viewModel.uiState.value.errorMessage)
        assertFalse(viewModel.uiState.value.isSaving)
    }

    @Test
    fun rapidMunicipalityTapsStartOnlyOneSave() = runTest {
        coEvery { selectLocationUseCase.getMunicipalities(saoPaulo) } returns
            municipalitiesResult(saoPaulo, "São Paulo", "Campinas")
        coEvery { selectLocationUseCase.selectLocation(any(), any()) } returns mockk()
        openMunicipalities()
        advanceUntilIdle()

        viewModel.onMunicipalitySelected("São Paulo")
        viewModel.onMunicipalitySelected("Campinas")
        advanceUntilIdle()

        coVerify(exactly = 1) { selectLocationUseCase.selectLocation(saoPaulo, "São Paulo") }
        coVerify(exactly = 0) { selectLocationUseCase.selectLocation(saoPaulo, "Campinas") }
    }

    @Test
    fun dismissingTheWeekPickerKeepsTheSearchAndInvalidatesConfirmation() = runTest {
        coEvery { selectLocationUseCase.getMunicipalities(saoPaulo) } returns
            municipalitiesResult(saoPaulo, "São Paulo", "Campinas").copy(surveyWeek = null)
        openMunicipalities()
        advanceUntilIdle()
        viewModel.onMunicipalitySearchQueryChange("sao")
        viewModel.onMunicipalitySelected("São Paulo")
        viewModel.onMunicipalitySelected("Campinas")
        assertEquals("São Paulo", viewModel.uiState.value.municipalityAwaitingWeek)

        viewModel.onWeekPickerDismissed()
        viewModel.onWeekSelected()
        advanceUntilIdle()

        assertNull(viewModel.uiState.value.municipalityAwaitingWeek)
        assertEquals("sao", viewModel.uiState.value.municipalitySearchQuery)
        assertEquals(2, viewModel.uiState.value.municipalities.size)
        coVerify(exactly = 0) { selectLocationUseCase.selectLocation(any(), any()) }
    }

    @Test
    fun aConfirmedWeekSavesOnlyThePendingCityOnceEvenWithoutCityCoverage() = runTest {
        val gate = DeviceCityFollowGate()
        val catalog = municipalitiesResult(saoPaulo, "São Paulo", "Campinas")
        coEvery { selectLocationUseCase.getMunicipalities(saoPaulo) } returnsMany
            listOf(catalog.copy(surveyWeek = null), catalog)
        coEvery { selectLocationUseCase.selectLocation(saoPaulo, "São Paulo") } returns mockk()
        openMunicipalities(gate)
        advanceUntilIdle()
        viewModel.onMunicipalitySearchQueryChange("sao")
        viewModel.onMunicipalitySelected("São Paulo")
        viewModel.onWeekSelected()
        viewModel.onWeekSelected()
        viewModel.onMunicipalitySelected("Campinas")
        advanceUntilIdle()

        // Rotation can briefly leave no collector when the save succeeds.
        viewModel.navigation.test {
            assertEquals(LocationPickerNavigation.ToHome, awaitItem())
            expectNoEvents()
        }
        assertTrue(gate.isSuppressed)
        assertNull(viewModel.uiState.value.municipalityAwaitingWeek)
        assertFalse(viewModel.uiState.value.isSaving)
        assertEquals("sao", viewModel.uiState.value.municipalitySearchQuery)
        coVerify(exactly = 2) { selectLocationUseCase.getMunicipalities(saoPaulo) }
        coVerify(exactly = 1) { selectLocationUseCase.selectLocation(saoPaulo, "São Paulo") }
        coVerify(exactly = 0) { selectLocationUseCase.selectLocation(saoPaulo, "Campinas") }
    }

    @Test
    fun confirmationRequiresAnImportedSurveyAndTheSameCityAndState() = runTest {
        val catalog = municipalitiesResult(saoPaulo, "São Paulo")
        val missing = catalog.copy(surveyWeek = null)
        for (refreshed in listOf(missing, catalog.copy(state = rio), municipalitiesResult(saoPaulo, "Campinas"))) {
            coEvery { selectLocationUseCase.getMunicipalities(saoPaulo) } returnsMany listOf(missing, refreshed)
            openMunicipalities()
            advanceUntilIdle()
            viewModel.onMunicipalitySelected("São Paulo")
            viewModel.onWeekSelected()
            advanceUntilIdle()

            assertFalse(viewModel.uiState.value.isSaving)
            assertNull(viewModel.uiState.value.errorMessage)
        }
        coVerify(exactly = 0) { selectLocationUseCase.selectLocation(any(), any()) }
    }

    @Test
    fun switchingStatesDuringRevalidationCannotSaveAnObsoleteCity() = runTest {
        val catalog = municipalitiesResult(saoPaulo, "São Paulo")
        coEvery { selectLocationUseCase.getMunicipalities(saoPaulo) } returns catalog.copy(surveyWeek = null)
        coEvery { selectLocationUseCase.getMunicipalities(rio) } returns municipalitiesResult(rio, "Rio")
        openMunicipalities()
        advanceUntilIdle()
        viewModel.onMunicipalitySelected("São Paulo")
        val response = CompletableDeferred<LocationMunicipalitiesResult>()
        coEvery { selectLocationUseCase.getMunicipalities(saoPaulo) } coAnswers {
            withContext(NonCancellable) { response.await() }
        }
        viewModel.onWeekSelected()
        runCurrent()
        viewModel.onBackToStates()
        viewModel.onStateSelected(rio)
        response.complete(catalog)
        advanceUntilIdle()

        assertEquals(LocationPickerStep.MunicipalityList(rio), viewModel.uiState.value.step)
        assertEquals("Rio", viewModel.uiState.value.municipalities.single().municipality)
        assertNull(viewModel.uiState.value.municipalityAwaitingWeek)
        assertFalse(viewModel.uiState.value.isSaving)
        coVerify(exactly = 0) { selectLocationUseCase.selectLocation(any(), any()) }
    }

    @Test
    fun surveyRemovedSinceLoadingTheListReopensWeekChoiceWithoutTechnicalError() = runTest {
        val gate = DeviceCityFollowGate()
        coEvery { selectLocationUseCase.getMunicipalities(saoPaulo) } returns municipalitiesResult(saoPaulo, "São Paulo")
        coEvery { selectLocationUseCase.selectLocation(saoPaulo, "São Paulo") } throws LocationSurveyWeekRequiredException()
        openMunicipalities(gate)
        advanceUntilIdle()
        viewModel.onMunicipalitySelected("São Paulo")
        advanceUntilIdle()

        assertEquals("São Paulo", viewModel.uiState.value.municipalityAwaitingWeek)
        assertNull(viewModel.uiState.value.errorMessage)
        assertFalse(viewModel.uiState.value.isSaving)
        assertFalse(gate.isSuppressed)
    }

    /** B-BR-FIRST-01 — the driver reaches this list while the first survey is still downloading. */
    private fun pickerWhileDownloading(phase: FirstSurveyPhase): Pair<MutableStateFlow<FirstSurveyState>, FirstSurveyDownload> {
        val survey = MutableStateFlow(FirstSurveyState(phase))
        val download = mockk<FirstSurveyDownload>(relaxUnitFun = true)
        every { download.state } returns survey
        viewModel = LocationPickerViewModel(
            selectLocationUseCase, resolveDeviceLocationUseCase, locationPermissionHandler, firstSurvey = download,
        )
        return survey to download
    }

    private fun stubCatalogBeforeAndAfterTheSurvey() {
        val after = municipalitiesResult(saoPaulo, "São Paulo", "Campinas")
        coEvery { selectLocationUseCase.getMunicipalities(saoPaulo) } returnsMany listOf(after.copy(surveyWeek = null), after)
        coEvery { selectLocationUseCase.selectLocation(saoPaulo, "São Paulo") } returns mockk()
    }

    @Test
    fun aCityTappedBeforeTheSurveyIsReadyIsSavedWithoutAnotherTap() = runTest {
        stubCatalogBeforeAndAfterTheSurvey()
        val (survey, _) = pickerWhileDownloading(FirstSurveyPhase.IMPORTING)
        viewModel.onStateSelected(saoPaulo)
        advanceUntilIdle()
        viewModel.onMunicipalitySelected("São Paulo")
        advanceUntilIdle()
        assertTrue(viewModel.uiState.value.isAwaitingFirstSurvey)
        assertNull(viewModel.uiState.value.municipalityAwaitingWeek)
        coVerify(exactly = 0) { selectLocationUseCase.selectLocation(any(), any()) }

        viewModel.navigation.test {
            survey.value = FirstSurveyState(FirstSurveyPhase.READY)
            assertEquals(LocationPickerNavigation.ToHome, awaitItem())
        }
        coVerify(exactly = 1) { selectLocationUseCase.selectLocation(saoPaulo, "São Paulo") }
    }

    @Test
    fun aFailedSurveyKeepsTheTappedCityForTheRetry() = runTest {
        stubCatalogBeforeAndAfterTheSurvey()
        val (survey, download) = pickerWhileDownloading(FirstSurveyPhase.IMPORTING)
        viewModel.onStateSelected(saoPaulo)
        advanceUntilIdle()
        viewModel.onMunicipalitySelected("São Paulo")
        survey.value = FirstSurveyState(FirstSurveyPhase.FAILED)
        advanceUntilIdle()
        assertTrue(viewModel.uiState.value.isAwaitingFirstSurvey)

        viewModel.retryFirstSurvey()
        verify(exactly = 1) { download.retry() }
        viewModel.navigation.test {
            survey.value = FirstSurveyState(FirstSurveyPhase.IMPORTING)
            runCurrent()
            survey.value = FirstSurveyState(FirstSurveyPhase.READY)
            assertEquals(LocationPickerNavigation.ToHome, awaitItem())
        }
    }

    /** A replaced week can leave its summary behind; it must not answer for the week the driver chose. */
    @Test
    fun anotherImportedWeekNeverStandsInForTheOneStillDownloading() = runTest {
        val replaced = SurveyWeek.fromIsoDates("2026-06-14", "2026-06-20")
        val chosen = SurveyWeekCatalogEntry.create(
            surveyWeek = surveyWeek,
            summaryUrl = "https://example.invalid/summary.xlsx",
            stationUrl = "https://example.invalid/stations.xlsx",
        )
        val catalog = municipalitiesResult(saoPaulo, "São Paulo")
        coEvery { selectLocationUseCase.getMunicipalities(saoPaulo) } returnsMany
            listOf(catalog.copy(surveyWeek = replaced), catalog)
        coEvery { selectLocationUseCase.selectLocation(saoPaulo, "São Paulo") } returns mockk()
        val (survey, _) = pickerWhileDownloading(FirstSurveyPhase.IMPORTING)
        viewModel.onStateSelected(saoPaulo)
        advanceUntilIdle()

        viewModel.onMunicipalitySelected("São Paulo")
        advanceUntilIdle()
        assertTrue(viewModel.uiState.value.isAwaitingFirstSurvey)
        coVerify(exactly = 0) { selectLocationUseCase.selectLocation(any(), any()) }

        viewModel.stopAwaitingFirstSurvey()
        survey.value = FirstSurveyState(FirstSurveyPhase.READY, listOf(chosen), chosen)
        advanceUntilIdle()
        assertEquals(surveyWeek, viewModel.uiState.value.surveyWeek)
    }

    @Test
    fun leavingTheWaitKeepsTheListAndForgetsTheCity() = runTest {
        stubCatalogBeforeAndAfterTheSurvey()
        val (survey, _) = pickerWhileDownloading(FirstSurveyPhase.IMPORTING)
        viewModel.onStateSelected(saoPaulo)
        advanceUntilIdle()
        viewModel.onMunicipalitySearchQueryChange("pau")
        viewModel.onMunicipalitySelected("São Paulo")
        viewModel.stopAwaitingFirstSurvey()
        survey.value = FirstSurveyState(FirstSurveyPhase.READY)
        advanceUntilIdle()

        val state = viewModel.uiState.value
        assertEquals("pau", state.municipalitySearchQuery)
        assertEquals(LocationPickerStep.MunicipalityList(saoPaulo), state.step)
        // The list learned which cities the new survey has, without being closed or reloaded.
        assertEquals(surveyWeek, state.surveyWeek)
        coVerify(exactly = 0) { selectLocationUseCase.selectLocation(any(), any()) }
    }

    @Test
    fun anotherWeekCanBeChosenForTheSameCityAfterAFailure() = runTest {
        stubCatalogBeforeAndAfterTheSurvey()
        val (survey, _) = pickerWhileDownloading(FirstSurveyPhase.FAILED)
        viewModel.onStateSelected(saoPaulo)
        advanceUntilIdle()
        viewModel.onMunicipalitySelected("São Paulo")
        assertTrue(viewModel.uiState.value.isAwaitingFirstSurvey)
        viewModel.chooseWeekInstead()

        assertFalse(viewModel.uiState.value.isAwaitingFirstSurvey)
        assertEquals("São Paulo", viewModel.uiState.value.municipalityAwaitingWeek)
        // The week sheet ends the failed download before it reports the new week.
        survey.value = FirstSurveyState()
        viewModel.onWeekSelected()
        advanceUntilIdle()
        coVerify(exactly = 1) { selectLocationUseCase.selectLocation(saoPaulo, "São Paulo") }
    }

    @Test
    fun aSurveyRemovedAfterTheFirstDownloadAsksForAWeekInsteadOfLooping() = runTest {
        coEvery { selectLocationUseCase.getMunicipalities(saoPaulo) } returns
            municipalitiesResult(saoPaulo, "São Paulo").copy(surveyWeek = null)
        pickerWhileDownloading(FirstSurveyPhase.READY)
        viewModel.onStateSelected(saoPaulo)
        advanceUntilIdle()
        viewModel.onMunicipalitySelected("São Paulo")
        advanceUntilIdle()
        assertEquals("São Paulo", viewModel.uiState.value.municipalityAwaitingWeek)
    }

    @Test
    fun theDevicePositionWaitsForTheFirstSurvey() = runTest {
        val fix = DeviceLocation.of(-23.5505, -46.6333)
        every { locationPermissionHandler.hasLocationPermission() } returns true
        every { locationPermissionHandler.getLastKnownLocation() } returns fix
        coEvery { resolveDeviceLocationUseCase(fix) } returns mockk<ResolveDeviceLocationOutcome.Success>()
        val (survey, _) = pickerWhileDownloading(FirstSurveyPhase.IMPORTING)
        viewModel.onUseCurrentLocationClick()
        advanceUntilIdle()
        assertTrue(viewModel.uiState.value.isAwaitingFirstSurvey)
        coVerify(exactly = 0) { resolveDeviceLocationUseCase(any()) }

        viewModel.navigation.test {
            survey.value = FirstSurveyState(FirstSurveyPhase.READY)
            assertEquals(LocationPickerNavigation.ToHome, awaitItem())
        }
        coVerify(exactly = 1) { resolveDeviceLocationUseCase(fix) }
    }

    private fun pickerWithCitySearch(search: SearchMunicipalityUseCase) {
        viewModel = LocationPickerViewModel(
            selectLocationUseCase, resolveDeviceLocationUseCase, locationPermissionHandler, searchMunicipality = search,
        )
    }

    /** UC-004 — a driver types the city, not the state it belongs to. */
    @Test
    fun aCityTypedInTheFirstFieldIsChosenInOneTap() = runTest {
        val match = MunicipalitySearchResult("Campinas", saoPaulo, DataAvailability.HAS_DATA)
        val search = mockk<SearchMunicipalityUseCase>()
        coEvery { search.search(any(), any()) } returns SearchMunicipalityOutcome.Success(listOf(match))
        coEvery { selectLocationUseCase.getMunicipalities(saoPaulo) } returns
            municipalitiesResult(saoPaulo, "Campinas", "São Paulo")
        coEvery { selectLocationUseCase.selectLocation(saoPaulo, "Campinas") } returns mockk()
        pickerWithCitySearch(search)
        advanceUntilIdle()
        for (typed in listOf("c", "ca", "cam", "camp")) viewModel.onStateSearchQueryChange(typed)
        assertTrue(viewModel.uiState.value.isSearchingCities)
        advanceUntilIdle()
        assertEquals(listOf(match), viewModel.uiState.value.cityMatches)
        assertFalse(viewModel.uiState.value.isSearchingCities)
        coVerify(exactly = 1) { search.search("camp", any()) }
        coVerify(exactly = 1) { search.search(any(), any()) }

        viewModel.navigation.test {
            viewModel.onCityMatchSelected(match)
            assertEquals(LocationPickerNavigation.ToHome, awaitItem())
        }
        coVerify(exactly = 1) { selectLocationUseCase.selectLocation(saoPaulo, "Campinas") }
        assertEquals("Campinas", viewModel.uiState.value.municipalitySearchQuery)
        viewModel.onBackToStates()
        assertEquals("camp", viewModel.uiState.value.stateSearchQuery)
    }

    @Test
    fun aClearedOrFailedCitySearchLeavesTheStateListUsable() = runTest {
        val match = MunicipalitySearchResult("Campinas", saoPaulo, DataAvailability.HAS_DATA)
        val search = mockk<SearchMunicipalityUseCase>()
        coEvery { search.search("camp", any()) } returns SearchMunicipalityOutcome.Success(listOf(match))
        coEvery { search.search("para", any()) } throws DomainException("index unavailable")
        pickerWithCitySearch(search)
        advanceUntilIdle()
        viewModel.onStateSearchQueryChange("camp")
        advanceUntilIdle()
        viewModel.onStateSearchQueryChange("c")
        assertEquals(emptyList<MunicipalitySearchResult>(), viewModel.uiState.value.cityMatches)
        viewModel.onStateSearchQueryChange("para")
        advanceUntilIdle()

        val state = viewModel.uiState.value
        assertEquals(emptyList<MunicipalitySearchResult>(), state.cityMatches)
        assertFalse(state.isSearchingCities)
        assertNull(state.errorMessage)
        assertEquals(listOf(rio, saoPaulo), state.states)
    }

    @Test
    fun rapidStateTapsKeepOnlyLatestMunicipalities() = runTest {
        coEvery { selectLocationUseCase.getMunicipalities(saoPaulo) } coAnswers {
            delay(1_000)
            municipalitiesResult(saoPaulo, "São Paulo")
        }
        coEvery { selectLocationUseCase.getMunicipalities(rio) } returns
            municipalitiesResult(rio, "Rio de Janeiro")
        viewModel = LocationPickerViewModel(
            selectLocationUseCase,
            resolveDeviceLocationUseCase,
            locationPermissionHandler,
        )
        advanceUntilIdle()

        viewModel.onStateSelected(saoPaulo)
        viewModel.onStateSelected(rio)
        advanceUntilIdle()

        val municipalities = viewModel.uiState.value.municipalities.map { it.municipality }
        assertEquals(listOf("Rio de Janeiro"), municipalities)
        coVerify(exactly = 1) { selectLocationUseCase.getMunicipalities(rio) }
    }

    @Test
    fun staleStatesLoadCannotOverwriteFreshLoad() = runTest {
        coEvery { selectLocationUseCase.getStatesWithData() } coAnswers {
            delay(1_000)
            LocationStatesResult(surveyWeek, listOf(saoPaulo))
        }
        viewModel = LocationPickerViewModel(
            selectLocationUseCase,
            resolveDeviceLocationUseCase,
            locationPermissionHandler,
        )
        runCurrent()

        coEvery { selectLocationUseCase.getStatesWithData() } returns
            LocationStatesResult(surveyWeek, listOf(saoPaulo, rio))
        viewModel.loadStates()
        advanceUntilIdle()

        assertEquals(listOf(rio, saoPaulo), viewModel.uiState.value.states)
        assertFalse(viewModel.uiState.value.isLoading)
    }

    @Test
    fun offlineFailureRetainsLoadedStates() = runTest {
        viewModel = LocationPickerViewModel(
            selectLocationUseCase,
            resolveDeviceLocationUseCase,
            locationPermissionHandler,
        )
        advanceUntilIdle()
        assertEquals(listOf(rio, saoPaulo), viewModel.uiState.value.states)

        coEvery { selectLocationUseCase.getStatesWithData() } throws
            DomainException("offline")
        viewModel.loadStates()
        advanceUntilIdle()

        // Retained useful data is never cleared on refresh failure.
        assertEquals(listOf(rio, saoPaulo), viewModel.uiState.value.states)
        assertEquals("offline", viewModel.uiState.value.errorMessage)
        assertFalse(viewModel.uiState.value.isLoading)
    }

    @Test
    fun listsStatesWithoutImportedWeek() = runTest {
        coEvery { selectLocationUseCase.getStatesWithData() } returns LocationStatesResult(
            surveyWeek = null,
            states = listOf(saoPaulo),
        )
        viewModel = LocationPickerViewModel(
            selectLocationUseCase,
            resolveDeviceLocationUseCase,
            locationPermissionHandler,
        )
        advanceUntilIdle()

        assertEquals(listOf(saoPaulo), viewModel.uiState.value.states)
        assertNull(viewModel.uiState.value.errorMessage)
        assertFalse(viewModel.uiState.value.isLoading)
    }

    @Test
    fun selectionFailureResetsSavingAndSurfacesError() = runTest {
        coEvery { selectLocationUseCase.getMunicipalities(saoPaulo) } returns
            municipalitiesResult(saoPaulo, "São Paulo")
        coEvery {
            selectLocationUseCase.selectLocation(saoPaulo, "São Paulo")
        } throws DomainException("catalog unavailable")
        viewModel = LocationPickerViewModel(
            selectLocationUseCase,
            resolveDeviceLocationUseCase,
            locationPermissionHandler,
        )
        advanceUntilIdle()

        viewModel.onStateSelected(saoPaulo)
        advanceUntilIdle()
        viewModel.onMunicipalitySelected("São Paulo")
        advanceUntilIdle()

        assertEquals("catalog unavailable", viewModel.uiState.value.errorMessage)
        assertNull(viewModel.uiState.value.municipalityAwaitingWeek)
        assertFalse(viewModel.uiState.value.isSaving)
    }

    @Test
    fun manualCityChoiceStopsCityFollowForTheSession() = runTest {
        val gate = com.anpfuel.app.location.DeviceCityFollowGate()
        coEvery { selectLocationUseCase.getMunicipalities(saoPaulo) } returns
            municipalitiesResult(saoPaulo, "São Paulo")
        coEvery { selectLocationUseCase.selectLocation(saoPaulo, "São Paulo") } returns io.mockk.mockk()
        viewModel = LocationPickerViewModel(
            selectLocationUseCase,
            resolveDeviceLocationUseCase,
            locationPermissionHandler,
            gate,
        )
        advanceUntilIdle()

        viewModel.onStateSelected(saoPaulo)
        advanceUntilIdle()
        viewModel.onMunicipalitySelected("São Paulo")
        advanceUntilIdle()

        assertTrue(gate.isSuppressed)
    }

    @Test
    fun failedCityChoiceKeepsCityFollow() = runTest {
        val gate = com.anpfuel.app.location.DeviceCityFollowGate()
        coEvery { selectLocationUseCase.getMunicipalities(saoPaulo) } returns
            municipalitiesResult(saoPaulo, "São Paulo")
        coEvery { selectLocationUseCase.selectLocation(saoPaulo, "São Paulo") } throws DomainException("BR-006")
        viewModel = LocationPickerViewModel(
            selectLocationUseCase,
            resolveDeviceLocationUseCase,
            locationPermissionHandler,
            gate,
        )
        advanceUntilIdle()

        viewModel.onStateSelected(saoPaulo)
        advanceUntilIdle()
        viewModel.onMunicipalitySelected("São Paulo")
        advanceUntilIdle()

        assertFalse(gate.isSuppressed)
    }

    @Test
    fun rejectedDeviceCitySurfacesCurrentLocationFailure() = runTest {
        // Play 3.1.1 crash: "use current location" without an imported week.
        val fix = DeviceLocation.of(-23.5505, -46.6333)
        every { locationPermissionHandler.hasLocationPermission() } returns true
        every { locationPermissionHandler.getLastKnownLocation() } returns fix
        coEvery { resolveDeviceLocationUseCase(fix) } returns
            ResolveDeviceLocationOutcome.SelectionRejected
        viewModel = LocationPickerViewModel(
            selectLocationUseCase,
            resolveDeviceLocationUseCase,
            locationPermissionHandler,
        )
        advanceUntilIdle()

        viewModel.onUseCurrentLocationClick()
        advanceUntilIdle()

        assertEquals("location_current_failed", viewModel.uiState.value.locationResolveError)
        assertFalse(viewModel.uiState.value.isResolvingLocation)
    }

    @Test
    fun currentLocationAsksForAFixWhenNothingIsCached() = runTest {
        val fix = DeviceLocation.of(-23.5505, -46.6333)
        every { locationPermissionHandler.hasLocationPermission() } returns true
        every { locationPermissionHandler.getLastKnownLocation() } returns null
        coEvery { locationPermissionHandler.getCurrentLocation(any()) } returnsMany listOf(null, fix)
        coEvery { resolveDeviceLocationUseCase(fix) } returns ResolveDeviceLocationOutcome.NetworkError
        viewModel = LocationPickerViewModel(
            selectLocationUseCase,
            resolveDeviceLocationUseCase,
            locationPermissionHandler,
        )
        advanceUntilIdle()

        viewModel.onUseCurrentLocationClick()
        advanceUntilIdle()
        assertEquals("location_current_failed", viewModel.uiState.value.locationResolveError)
        coVerify(exactly = 0) { resolveDeviceLocationUseCase(any()) }

        viewModel.onUseCurrentLocationClick()
        advanceUntilIdle()
        coVerify(exactly = 1) { resolveDeviceLocationUseCase(fix) }
        assertFalse(viewModel.uiState.value.isResolvingLocation)
    }
}
