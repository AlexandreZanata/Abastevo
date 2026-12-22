package com.anpfuel.app.ui.map

import com.anpfuel.domain.discovery.NearbyServerStation
import com.anpfuel.domain.discovery.ServerStation
import com.anpfuel.domain.discovery.StationLocationQuality
import com.anpfuel.domain.repository.ServerStationGateway
import com.anpfuel.domain.roadcost.RoadCostRepository
import com.anpfuel.domain.roadcost.RoadOperator
import com.anpfuel.domain.roadcost.RoadOperatorDirectory
import com.anpfuel.domain.roadcost.Toll
import com.anpfuel.domain.roadcost.TollCatalog
import com.anpfuel.domain.roadcost.TollKind
import com.anpfuel.maps.engine.MapCamera
import com.anpfuel.maps.engine.MapEngine
import com.anpfuel.maps.engine.MapOverlayMarker
import com.anpfuel.maps.engine.MapOverlaySelection
import com.anpfuel.maps.engine.MapTollKind
import io.mockk.coEvery
import io.mockk.every
import io.mockk.mockk
import io.mockk.slot
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.test.setMain
import org.junit.jupiter.api.AfterEach
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.BeforeEach
import org.junit.jupiter.api.Test

/** B-BR-MAP-TOLL-01. */
@OptIn(ExperimentalCoroutinesApi::class)
class MapTollLayerTest {
    private val dispatcher = StandardTestDispatcher()
    private val plaza = Toll("osm-1", "Praça", TollKind.PLAZA, -25.43, -49.28, operatorId = "op")
    private val gantry = Toll("osm-2", "Pórtico", TollKind.FREE_FLOW, -25.60, -49.28)
    private val distant = Toll("osm-3", "Longe", TollKind.PLAZA, -10.0, -49.28)
    private val station = ServerStation.create(
        stationId = "11111111-1111-4111-8111-111111111111",
        displayName = "Posto",
        locationQuality = StationLocationQuality.REVIEWED,
        latitude = -25.43,
        longitude = -49.27,
        cnpjNormalized = null,
        municipalityCode = "4106902",
        state = "PR",
        currentRevisionId = null,
    )

    private var zoom = 13
    private var pins: List<MapOverlayMarker> = emptyList()
    private val tap = slot<(MapOverlaySelection) -> Unit>()
    private val background = slot<() -> Unit>()
    private val highlights = mutableListOf<MapOverlayMarker?>()
    private val engine = mockk<MapEngine>(relaxed = true) {
        every { currentCamera() } answers { MapCamera(-25.43, -49.28, zoom) }
        every { setOverlayMarkers(any()) } answers { pins = firstArg(); true }
        every { setOnOverlaySelected(capture(tap)) } returns Unit
        every { setOnMapBackgroundTap(capture(background)) } returns Unit
        every { setHighlightedMarker(any()) } answers { highlights += firstArg<MapOverlayMarker?>() }
    }
    private val stations = mockk<ServerStationGateway> {
        coEvery { nearby(any(), any(), any(), any()) } returns listOf(NearbyServerStation(station, 10.0))
    }
    private val roadCosts = mockk<RoadCostRepository> {
        coEvery { tolls() } returns TollCatalog(null, "OSM", listOf(plaza, gantry, distant))
        coEvery { refreshIfDue() } returns false
        coEvery { operators() } returns
            RoadOperatorDirectory(null, listOf(RoadOperator("op", "Concessionária", "0800 000 0000")), emptyList(), 30)
    }

    @BeforeEach
    fun setUp() = Dispatchers.setMain(dispatcher)

    @AfterEach
    fun tearDown() = Dispatchers.resetMain()

    private fun viewModel() = MapDiscoveryViewModel(
        stations = stations,
        charging = { emptyList() },
        engine = engine,
        userPreferences = null,
        catalog = null,
        roadCosts = roadCosts,
    )

    private fun tolls() = pins.filter { it.toll != null }.map { it.title }

    @Test
    fun `tolls join the stations on the map and leave them alone when turned off`() = runTest(dispatcher) {
        val viewModel = viewModel()
        zoom = 11
        viewModel.onViewport(-25.43, -49.28)
        advanceUntilIdle()

        assertEquals(listOf("Praça", "Pórtico"), tolls())
        assertEquals(MapTollKind.FREE_FLOW, pins.single { it.title == "Pórtico" }.toll)
        assertEquals(1, pins.count { it.fuel })
        assertEquals(listOf(station.stationId), viewModel.ui.value.listItems.map { it.uuid })

        viewModel.onTollFilter(false)
        assertEquals(listOf("Posto"), pins.map { it.title })
    }

    @Test
    fun `a wide view hides the layer but keeps the tolls of the route`() = runTest(dispatcher) {
        val viewModel = viewModel()
        zoom = TOLLS_MIN_ZOOM - 1
        viewModel.onViewport(-25.43, -49.28)
        advanceUntilIdle()
        assertTrue(tolls().isEmpty())

        viewModel.setRouteTolls(listOf(distant))
        assertEquals(listOf("Longe"), tolls())
        viewModel.setRouteTolls(emptyList())
        assertTrue(tolls().isEmpty())
    }

    @Test
    fun `a tapped toll opens its own panel and never a station`() = runTest(dispatcher) {
        val viewModel = viewModel()
        viewModel.onViewport(-25.43, -49.28)
        advanceUntilIdle()

        tap.captured(MapOverlaySelection.Station(plaza.markerUuid))
        advanceUntilIdle()

        val selection = viewModel.ui.value.selectedToll
        assertEquals(plaza, selection?.toll)
        assertEquals("0800 000 0000", selection?.operator?.phone)
        assertEquals(30, selection?.freeFlowDueDays)
        assertNull(viewModel.ui.value.selectedUuid)
        assertEquals(plaza.markerUuid, highlights.last()?.uuid)

        background.captured()
        assertEquals(plaza, viewModel.ui.value.selectedToll?.toll)
        tap.captured(MapOverlaySelection.Station(station.stationId))
        assertNull(viewModel.ui.value.selectedToll)
        assertEquals(station.stationId, viewModel.ui.value.selectedUuid)
    }

    @Test
    fun `marker identities are stable canonical UUIDs`() {
        assertEquals(plaza.markerUuid, plaza.copy(name = "Outro").markerUuid)
        assertTrue(Regex("[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}").matches(plaza.markerUuid))
    }
}
