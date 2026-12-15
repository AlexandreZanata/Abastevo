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
import com.anpfuel.application.usecase.location.SelectLocationUseCase
import com.anpfuel.domain.exception.DomainException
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
