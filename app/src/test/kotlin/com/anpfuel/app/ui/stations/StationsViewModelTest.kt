package com.anpfuel.app.ui.stations

import androidx.lifecycle.SavedStateHandle
import com.anpfuel.app.location.LocationPermissionHandler
import com.anpfuel.application.usecase.location.PreferredLocation
import com.anpfuel.application.usecase.location.SelectLocationUseCase
import com.anpfuel.application.usecase.network.ObserveNetworkConnectivityUseCase
import com.anpfuel.application.usecase.price.GetStationPricesUseCase
import com.anpfuel.application.usecase.price.StationPricesOutcome
import com.anpfuel.application.usecase.price.StationPricesPageOutcome
import com.anpfuel.domain.discovery.DiscoveryStationsRule
import com.anpfuel.application.usecase.station.BuildStationNavigationQueryUseCase
import com.anpfuel.application.usecase.station.FindNearestBestPriceStationUseCase
import com.anpfuel.application.usecase.station.FindNearestStationOutcome
import com.anpfuel.application.usecase.sync.DownloadStationDetailUseCase
import com.anpfuel.domain.model.RetailStation
import com.anpfuel.domain.model.StationPrice
import com.anpfuel.domain.valueobject.BrazilianState
import com.anpfuel.domain.valueobject.Cnpj
import com.anpfuel.domain.valueobject.DeviceLocation
import com.anpfuel.domain.valueobject.DomainId
import com.anpfuel.domain.valueobject.FuelProduct
import com.anpfuel.domain.valueobject.PriceAmount
import com.anpfuel.domain.valueobject.SurveyWeek
import java.time.LocalDate
import java.util.Locale
import io.mockk.coEvery
import io.mockk.every
import io.mockk.mockk
import io.mockk.verify
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.flowOf
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.test.setMain
import org.junit.jupiter.api.AfterEach
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNotNull
import org.junit.jupiter.api.BeforeEach
import org.junit.jupiter.api.Test

@OptIn(ExperimentalCoroutinesApi::class)
class StationsViewModelTest {

    private val dispatcher = StandardTestDispatcher()

    private val getStationPricesUseCase = mockk<GetStationPricesUseCase>()
    private val buildStationNavigationQueryUseCase = mockk<BuildStationNavigationQueryUseCase>()
    private val downloadStationDetailUseCase = mockk<DownloadStationDetailUseCase>()
    private val findNearestBestPriceStationUseCase = mockk<FindNearestBestPriceStationUseCase>()
    private val locationPermissionHandler = mockk<LocationPermissionHandler>()
    private val selectLocationUseCase = mockk<SelectLocationUseCase>()
    private val observeNetworkConnectivityUseCase = mockk<ObserveNetworkConnectivityUseCase>()

    private val driverEngagement = mockk<com.anpfuel.data.local.preferences.DriverEngagementStore>(relaxed = true)

    private val stationPin = mockk<com.anpfuel.application.usecase.directory.FindStationPinUseCase>()

    private lateinit var viewModel: StationsViewModel

    private val deviceLocation = DeviceLocation.of(-25.4284, -49.2733)
    private val station = RetailStation.create(
        cnpj = Cnpj.parse("61602199002409"),
        legalName = "POSTO CENTRO",
        tradeName = "POSTO CENTRO",
        address = "RUA XV DE NOVEMBRO, 1000",
        municipality = "Curitiba",
        state = BrazilianState.PARANA,
        brand = "BR",
    )

    @BeforeEach
    fun setUp() {
        Dispatchers.setMain(dispatcher)
        every { observeNetworkConnectivityUseCase.invoke() } returns flowOf(true)
        every { locationPermissionHandler.hasLocationPermission() } returns false
        coEvery { locationPermissionHandler.getCurrentLocation(any()) } returns null

        viewModel = StationsViewModel(
            getStationPricesUseCase = getStationPricesUseCase,
            buildStationNavigationQueryUseCase = buildStationNavigationQueryUseCase,
            downloadStationDetailUseCase = downloadStationDetailUseCase,
            findNearestBestPriceStationUseCase = findNearestBestPriceStationUseCase,
            locationPermissionHandler = locationPermissionHandler,
            selectLocationUseCase = selectLocationUseCase,
            observeNetworkConnectivityUseCase = observeNetworkConnectivityUseCase,
            savedStateHandle = SavedStateHandle(mapOf("fuelProduct" to FuelProduct.ETHANOL.name)),
            driverEngagement = driverEngagement,
            stationPin = stationPin,
        )
        coEvery { stationPin(station.cnpj.digits) } returns com.anpfuel.domain.valueobject.GeoCoordinates.of(-25.43, -49.27)
    }

    @AfterEach
    fun tearDown() {
        Dispatchers.resetMain()
    }

    @Test
    fun requestsLocationPermissionWhenItWasNeverGranted() = runTest(dispatcher) {
        val permissionRequests = mutableListOf<Unit>()
        backgroundScope.launch(UnconfinedTestDispatcher(testScheduler)) {
            viewModel.locationPermissionRequest.collect { permissionRequests.add(it) }
        }

        viewModel.onFindNearestStation()
        advanceUntilIdle()

        assertEquals(1, permissionRequests.size)
    }

    @Test
    fun emitsNeedsLocationWhenPermissionIsDenied() = runTest(dispatcher) {
        val messages = mutableListOf<StationsMessage>()
        backgroundScope.launch(UnconfinedTestDispatcher(testScheduler)) {
            viewModel.messages.collect { messages.add(it) }
        }

        viewModel.onLocationPermissionDenied()
        advanceUntilIdle()

        assertEquals(listOf(StationsMessage.NearestNeedsLocation), messages)
    }

    @Test
    fun emitsNoFixMessageWhenPermissionGrantedButNoLocationFix() = runTest(dispatcher) {
        every { locationPermissionHandler.hasLocationPermission() } returns true
        val messages = mutableListOf<StationsMessage>()
        backgroundScope.launch(UnconfinedTestDispatcher(testScheduler)) {
            viewModel.messages.collect { messages.add(it) }
        }

        viewModel.onFindNearestStation()
        advanceUntilIdle()

        assertEquals(listOf(StationsMessage.NearestNoFix), messages)
    }

    @Test
    fun opensMapsForTheRecommendedStation() = runTest(dispatcher) {
        every { locationPermissionHandler.hasLocationPermission() } returns true
        coEvery { locationPermissionHandler.getCurrentLocation(any()) } returns deviceLocation
        coEvery {
            findNearestBestPriceStationUseCase.invoke(
                fuelProduct = FuelProduct.ETHANOL,
                deviceLocation = deviceLocation.coordinates,
            )
        } returns FindNearestStationOutcome.Success(
            station = station,
            price = PriceAmount.of("5.89"),
            distanceMeters = 111.0,
            navigationQuery = "POSTO CENTRO, RUA XV DE NOVEMBRO, 1000, Curitiba - PR, Brazil",
            stationName = "POSTO CENTRO",
        )
        val effects = mutableListOf<StationsNavigationEffect>()
        backgroundScope.launch(UnconfinedTestDispatcher(testScheduler)) {
            viewModel.navigationEffects.collect { effects.add(it) }
        }

        viewModel.onFindNearestStation()
        advanceUntilIdle()

        assertEquals(
            listOf(
                StationsNavigationEffect.LaunchMaps("-25.43,-49.27", "POSTO CENTRO"),
            ),
            effects,
        )
        assertFalse(viewModel.uiState.value.isFindingNearest)

        // Without a known position the address search is the honest fallback.
        coEvery { stationPin(station.cnpj.digits) } returns null
        viewModel.onFindNearestStation()
        advanceUntilIdle()
        assertEquals(
            StationsNavigationEffect.LaunchMaps(
                "POSTO CENTRO, RUA XV DE NOVEMBRO, 1000, Curitiba - PR, Brazil",
                "POSTO CENTRO",
            ),
            effects.last(),
        )
    }

    private fun pageOf(
        week: SurveyWeek,
        vararg prices: StationPrice,
        totalCount: Int = prices.size,
        hasMore: Boolean = false,
    ) = StationPricesPageOutcome.Success(
        surveyWeek = week,
        state = BrazilianState.PARANA,
        municipality = "Curitiba",
        fuelProduct = FuelProduct.ETHANOL,
        page = DiscoveryStationsRule.DiscoveryPage(
            items = prices.toList(),
            hasMore = hasMore,
            totalCount = totalCount,
        ),
    )

    @Test
    fun onlyAListWithPricesCountsAsAStationVisit() = runTest(dispatcher) {
        val week = SurveyWeek.fromIsoDates("2026-06-07", "2026-06-13")
        coEvery { selectLocationUseCase.getPreferredLocation() } returns PreferredLocation(
            state = BrazilianState.PARANA,
            municipality = "Curitiba",
        )
        coEvery { getStationPricesUseCase.page(any(), any(), any(), any(), any(), any(), any(), any()) } returns pageOf(week)
        viewModel.load(Locale.US)
        advanceUntilIdle()
        verify(exactly = 0) { driverEngagement.recordStationVisit(any()) }

        coEvery { getStationPricesUseCase.page(any(), any(), any(), any(), any(), any(), any(), any()) } returns
            pageOf(week, stationPrice("POSTO CENTRO", "5.19", week))
        viewModel.load(Locale.US)
        advanceUntilIdle()
        verify(exactly = 1) { driverEngagement.recordStationVisit(any()) }
    }

    @Test
    fun failedRefreshKeepsStations() = runTest(dispatcher) {
        val week = SurveyWeek.fromIsoDates("2026-06-07", "2026-06-13")
        coEvery { selectLocationUseCase.getPreferredLocation() } returns PreferredLocation(
            state = BrazilianState.PARANA,
            municipality = "Curitiba",
        )
        coEvery { getStationPricesUseCase.page(any(), any(), any(), any(), any(), any(), any(), any()) } returns
            pageOf(week, stationPrice("POSTO CENTRO", "5.19", week), stationPrice("POSTO LESTE", "5.29", week))

        viewModel.load(Locale.US)
        advanceUntilIdle()
        assertEquals(2, viewModel.uiState.value.stations.size)

        coEvery { getStationPricesUseCase.page(any(), any(), any(), any(), any(), any(), any(), any()) } throws
            RuntimeException("boom")
        viewModel.load(Locale.US)
        advanceUntilIdle()

        assertEquals(2, viewModel.uiState.value.stations.size)
        assertEquals(false, viewModel.uiState.value.isLoading)
    }

    @Test
    fun searchQueryLoadsBoundedWindowsLocally() = runTest(dispatcher) {
        val week = SurveyWeek.fromIsoDates("2026-06-07", "2026-06-13")
        coEvery { selectLocationUseCase.getPreferredLocation() } returns PreferredLocation(
            state = BrazilianState.PARANA,
            municipality = "Curitiba",
        )
        coEvery { getStationPricesUseCase.page(any(), any(), any(), any(), any(), any(), any(), any()) } coAnswers {
            val search = it.invocation.args[4] as String
            when (search) {
                "leste" -> pageOf(week, stationPrice("POSTO LESTE", "5.29", week), totalCount = 1)
                "inexistente" -> pageOf(week, totalCount = 0)
                else -> pageOf(
                    week,
                    stationPrice("POSTO CENTRO", "5.19", week),
                    stationPrice("POSTO LESTE", "5.29", week),
                    totalCount = 2,
                )
            }
        }

        viewModel.load(Locale.US)
        advanceUntilIdle()

        viewModel.onSearchQueryChanged("leste", Locale.US)
        advanceUntilIdle()
        assertEquals(1, viewModel.uiState.value.stations.size)
        assertEquals("POSTO LESTE", viewModel.uiState.value.stations.first().displayName)
        assertEquals(null, viewModel.uiState.value.searchNoMatch)

        viewModel.onSearchQueryChanged("inexistente", Locale.US)
        advanceUntilIdle()
        assertEquals(0, viewModel.uiState.value.stations.size)
        assertEquals("inexistente", viewModel.uiState.value.searchNoMatch)
        assertEquals(false, viewModel.uiState.value.showEmpty)

        viewModel.onSearchQueryChanged("", Locale.US)
        advanceUntilIdle()
        assertEquals(2, viewModel.uiState.value.stations.size)
        assertEquals(null, viewModel.uiState.value.searchNoMatch)
    }

    @Test
    fun loadMoreAppendsAndClearsContinuation() = runTest(dispatcher) {
        val week = SurveyWeek.fromIsoDates("2026-06-07", "2026-06-13")
        coEvery { selectLocationUseCase.getPreferredLocation() } returns PreferredLocation(
            state = BrazilianState.PARANA,
            municipality = "Curitiba",
        )
        coEvery { getStationPricesUseCase.page(any(), any(), any(), any(), any(), any(), 0, any()) } returns
            pageOf(week, stationPrice("POSTO CENTRO", "5.19", week), totalCount = 2, hasMore = true)
        coEvery { getStationPricesUseCase.page(any(), any(), any(), any(), any(), any(), 1, any()) } returns
            pageOf(week, stationPrice("POSTO LESTE", "5.29", week), totalCount = 2)

        viewModel.load(Locale.US)
        advanceUntilIdle()
        assertEquals(true, viewModel.uiState.value.anpHasMore)

        viewModel.loadMoreAnpStations()
        advanceUntilIdle()

        assertEquals(2, viewModel.uiState.value.stations.size)
        assertEquals(false, viewModel.uiState.value.anpHasMore)
        assertEquals(null, viewModel.uiState.value.anpMoreError)
    }

    @Test
    fun failedContinuationKeepsRowsAndRetries() = runTest(dispatcher) {
        val week = SurveyWeek.fromIsoDates("2026-06-07", "2026-06-13")
        coEvery { selectLocationUseCase.getPreferredLocation() } returns PreferredLocation(
            state = BrazilianState.PARANA,
            municipality = "Curitiba",
        )
        coEvery { getStationPricesUseCase.page(any(), any(), any(), any(), any(), any(), 0, any()) } returns
            pageOf(week, stationPrice("POSTO CENTRO", "5.19", week), totalCount = 2, hasMore = true)
        coEvery { getStationPricesUseCase.page(any(), any(), any(), any(), any(), any(), 1, any()) } throws
            RuntimeException("boom") andThen
            pageOf(week, stationPrice("POSTO LESTE", "5.29", week), totalCount = 2)

        viewModel.load(Locale.US)
        advanceUntilIdle()
        viewModel.loadMoreAnpStations()
        advanceUntilIdle()

        assertEquals(1, viewModel.uiState.value.stations.size)
        assertEquals(true, viewModel.uiState.value.anpHasMore)
        assertNotNull(viewModel.uiState.value.anpMoreError)

        viewModel.loadMoreAnpStations()
        advanceUntilIdle()

        assertEquals(2, viewModel.uiState.value.stations.size)
        assertEquals(null, viewModel.uiState.value.anpMoreError)
    }

    @Test
    fun selectingStationReadsTargetedRow() = runTest(dispatcher) {
        val week = SurveyWeek.fromIsoDates("2026-06-07", "2026-06-13")
        coEvery { selectLocationUseCase.getPreferredLocation() } returns PreferredLocation(
            state = BrazilianState.PARANA,
            municipality = "Curitiba",
        )
        coEvery { getStationPricesUseCase.page(any(), any(), any(), any(), any(), any(), any(), any()) } returns
            pageOf(week, stationPrice("POSTO CENTRO", "5.19", week), totalCount = 1)
        coEvery {
            getStationPricesUseCase.findStationPrice(
                BrazilianState.PARANA, "Curitiba", FuelProduct.ETHANOL, week, "61602199002409",
            )
        } returns stationPrice("POSTO CENTRO", "5.19", week)

        viewModel.load(Locale.US)
        advanceUntilIdle()

        viewModel.onStationSelected("61602199002409")
        advanceUntilIdle()
        val detail = viewModel.uiState.value.selectedDetail
        assertNotNull(detail)
        assertEquals("POSTO CENTRO", detail?.station?.displayName)
        assertEquals(false, detail?.dateUnknown)
        assertEquals(false, detail?.communityDisputed)
        assertNotNull(detail?.surveyWeekLabel)

        viewModel.onDetailDismissed()
        assertEquals(null, viewModel.uiState.value.selectedDetail)
    }

    @Test
    fun selectingUnknownStationYieldsNoDetail() = runTest(dispatcher) {
        val week = SurveyWeek.fromIsoDates("2026-06-07", "2026-06-13")
        coEvery { selectLocationUseCase.getPreferredLocation() } returns PreferredLocation(
            state = BrazilianState.PARANA,
            municipality = "Curitiba",
        )
        coEvery { getStationPricesUseCase.page(any(), any(), any(), any(), any(), any(), any(), any()) } returns
            pageOf(week, stationPrice("POSTO CENTRO", "5.19", week), totalCount = 1)
        coEvery {
            getStationPricesUseCase.findStationPrice(any(), any(), any(), any(), any())
        } returns null

        viewModel.load(Locale.US)
        advanceUntilIdle()

        viewModel.onStationSelected("00000000000000")
        advanceUntilIdle()
        assertEquals(null, viewModel.uiState.value.selectedDetail)
    }

    private fun stationPrice(tradeName: String, price: String, week: SurveyWeek): StationPrice =
        StationPrice.create(
            priceSurveyId = DomainId.forSurveyWeek(week),
            surveyWeek = week,
            station = RetailStation.create(
                cnpj = Cnpj.parse(if (tradeName.contains("LESTE")) "11111111111111" else "61602199002409"),
                legalName = "RAZAO $tradeName",
                tradeName = tradeName,
                address = "RUA XV DE NOVEMBRO, 1000",
                municipality = "Curitiba",
                state = BrazilianState.PARANA,
                brand = "BR",
            ),
            fuelProduct = FuelProduct.ETHANOL,
            price = PriceAmount.of(price),
            collectedAt = LocalDate.of(2026, 6, 10),
        )

    @Test
    fun emitsFailedMessageWhenGeocodingFails() = runTest(dispatcher) {
        every { locationPermissionHandler.hasLocationPermission() } returns true
        coEvery { locationPermissionHandler.getCurrentLocation(any()) } returns deviceLocation
        coEvery {
            findNearestBestPriceStationUseCase.invoke(any(), any())
        } returns FindNearestStationOutcome.GeocodingFailed
        val messages = mutableListOf<StationsMessage>()
        backgroundScope.launch(UnconfinedTestDispatcher(testScheduler)) {
            viewModel.messages.collect { messages.add(it) }
        }

        viewModel.onFindNearestStation()
        advanceUntilIdle()

        assertEquals(listOf(StationsMessage.NearestUnavailable), messages)
        assertFalse(viewModel.uiState.value.isFindingNearest)
    }
    @Test
    fun `retired ANP search cannot replace newer rows or fuel`() = runTest(dispatcher) {
        val week = SurveyWeek.fromIsoDates("2026-06-07", "2026-06-13")
        coEvery { selectLocationUseCase.getPreferredLocation() } returns PreferredLocation(BrazilianState.PARANA, "Curitiba")
        val release = kotlinx.coroutines.CompletableDeferred<Unit>()
        coEvery { getStationPricesUseCase.page(any(), any(), any(), any(), any(), any(), any(), any()) } coAnswers {
            if (it.invocation.args[4] == "old") {
                kotlinx.coroutines.withContext(kotlinx.coroutines.NonCancellable) { release.await() }
                pageOf(week, stationPrice("POSTO CENTRO", "5.19", week))
            } else pageOf(week, stationPrice("POSTO LESTE", "5.29", week))
        }
        viewModel.onSearchQueryChanged("old", Locale.US)
        advanceTimeBy(300)
        runCurrent()
        viewModel.onSearchQueryChanged("new", Locale.US)
        advanceTimeBy(300)
        runCurrent()
        release.complete(Unit)
        advanceUntilIdle()
        assertEquals("new", viewModel.uiState.value.searchQuery)
        assertEquals("POSTO LESTE", viewModel.uiState.value.stations.single().displayName)
    }

}
