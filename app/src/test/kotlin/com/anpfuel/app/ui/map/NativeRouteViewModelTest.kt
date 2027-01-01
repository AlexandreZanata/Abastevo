package com.anpfuel.app.ui.map

import androidx.lifecycle.SavedStateHandle
import com.anpfuel.data.map.RouteEntranceRepository
import com.anpfuel.domain.routing.*
import com.anpfuel.maps.engine.MapEngine
import io.mockk.*
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.*
import org.junit.jupiter.api.*
import org.junit.jupiter.api.Assertions.*

@OptIn(ExperimentalCoroutinesApi::class)
class NativeRouteViewModelTest {
    @Test fun replacementPlannerReceivesTheSameRequestWithoutCallingTheDisplayEngine() = runTest {
        val map = mockk<MapEngine>(relaxed = true)
        val requests = mutableListOf<NativeRouteRequest>()
        var cancelled = 0
        val replacement = object : NativeRoutePlanner {
            override fun buildRoute(request: NativeRouteRequest, onResult: (NativeRouteResult) -> Unit): Boolean {
                requests += request
                onResult(NativeRouteResult.Ready(preview))
                return true
            }

            override fun cancelRoute() { cancelled++ }
        }
        val vm = NativeRouteViewModel(map, SavedStateHandle(), routePlanner = replacement)
        vm.restorePlan(listOf(start, end), setOf(RoadAvoidance.TOLL))
        vm.build("pt")
        assertEquals(vm.request("pt"), requests.single())
        assertEquals(preview, vm.ui.value.preview)
        val before = cancelled
        vm.cancel()
        assertTrue(cancelled > before)
        verify(exactly = 0) { map.buildRoute(any(), any()) }
        verify(exactly = 0) { map.cancelRoute() }
    }

    @Test fun `home card keeps the destination when location is denied or granted across restoration`() = runTest {
        for (granted in listOf(false, true)) for (recreate in listOf(false, true)) {
            val engine = mockk<MapEngine>(relaxed = true)
            every { engine.buildRoute(any(), any()) } returns true
            val saved = SavedStateHandle()
            val query = MapRouteTarget.pointQuery(
                com.anpfuel.domain.valueobject.GeoCoordinates.of(end.latitude, end.longitude),
            )
            val target = MapRouteTarget.fromStationQuery(query, end.label) as MapRouteTarget.Point
            val initial = NativeRouteViewModel(engine, saved)
            initial.prepareDestination(target.point)
            if (!granted) initial.fail("no-permission")
            val vm = if (recreate) NativeRouteViewModel(engine, saved) else initial
            assertEquals(end, vm.ui.value.destination, "granted=$granted recreate=$recreate")
            assertNull(vm.ui.value.externalStationUri())
            assertNull(vm.ui.value.origin)
            if (granted) {
                vm.buildFromCurrentLocation("pt") { start }
                runCurrent()
            } else {
                vm.point(RouteInputSlot.ORIGIN, start)
                verify(exactly = 0) { engine.buildRoute(any(), any()) }
            }
            assertEquals(listOf(start, end), vm.request("pt")?.points)
            vm.cancel()
        }
    }
    @Test fun `alternative keeps stops and restrictions and can restore original after missing maps`() = runTest {
        val engine = mockk<MapEngine>(relaxed = true)
        val requests = mutableListOf<NativeRouteRequest>()
        val callbacks = mutableListOf<(NativeRouteResult) -> Unit>()
        every { engine.buildRoute(capture(requests), any()) } answers {
            callbacks += secondArg<(NativeRouteResult) -> Unit>()
            true
        }
        val vm = NativeRouteViewModel(engine, SavedStateHandle())
        val via = RoutePoint(-25.425, -49.265, "Stop")
        vm.restorePlan(listOf(start, via, end), setOf(RoadAvoidance.TOLL))
        vm.build("pt")
        callbacks.last()(NativeRouteResult.Ready(preview))
        vm.compareRoute("pt")
        assertEquals(setOf(RoadAvoidance.TOLL, RoadAvoidance.MOTORWAY), requests.last().avoid)
        assertEquals(listOf(start, via, end), requests.last().points)
        assertNull(vm.ui.value.preview)
        callbacks.last()(NativeRouteResult.Failed(9, listOf("Brazil_Parana_East")))
        assertNull(vm.ui.value.preview)
        assertEquals(setOf(RoadAvoidance.TOLL), vm.ui.value.avoid)
        vm.restorePrevious("pt")
        assertEquals(requests.first(), requests.last())
        callbacks[1](NativeRouteResult.Ready(preview))
        assertNull(vm.ui.value.preview)
        callbacks.last()(NativeRouteResult.Ready(preview))
        assertEquals(preview, vm.ui.value.preview)
        vm.compareRoute("pt")
        vm.point(RouteInputSlot.DESTINATION, via)
        assertNull(vm.ui.value.previousRoute)
        assertEquals(setOf(RoadAvoidance.TOLL), vm.ui.value.avoid)
        vm.cancel()
    }
    /** A planner whose engine answers only when the test calls the last entry of [callbacks]. */
    private inner class Planner(val saved: SavedStateHandle = SavedStateHandle()) {
        val engine = mockk<MapEngine>(relaxed = true)
        val requests = mutableListOf<NativeRouteRequest>()
        val callbacks = mutableListOf<(NativeRouteResult) -> Unit>()
        init {
            every { engine.buildRoute(capture(requests), any()) } answers {
                callbacks += secondArg<(NativeRouteResult) -> Unit>()
                true
            }
        }
        val vm = NativeRouteViewModel(engine, saved)
        fun ready() = callbacks.last()(NativeRouteResult.Ready(preview))
        fun recreated() = NativeRouteViewModel(engine, saved).ui.value
    }
    private fun comparing(): Planner = Planner().apply {
        vm.restorePlan(listOf(start, end), setOf(RoadAvoidance.TOLL))
        vm.build("pt")
        ready()
        vm.compareRoute("pt")
    }

    @Test fun `a finished comparison never becomes the choice of the driver`() = runTest {
        val planner = comparing()
        planner.ready()
        assertEquals(setOf(RoadAvoidance.TOLL, RoadAvoidance.MOTORWAY), planner.vm.ui.value.avoid)
        assertEquals(setOf(RoadAvoidance.TOLL), planner.recreated().avoid)
        planner.vm.prepareDestination(end)
        assertEquals(setOf(RoadAvoidance.TOLL), planner.vm.ui.value.avoid)
        planner.vm.buildFromCurrentLocation("pt") { start }
        runCurrent()
        assertEquals(setOf(RoadAvoidance.TOLL), planner.requests.last().avoid)
        planner.vm.cancel()
        assertEquals(setOf(RoadAvoidance.TOLL), planner.vm.ui.value.avoid)
    }

    @Test fun `each restriction chip changes what it shows beside a comparison`() = runTest {
        val shown = setOf(RoadAvoidance.TOLL, RoadAvoidance.MOTORWAY)
        for (option in RoadAvoidance.entries) {
            val planner = comparing()
            planner.ready()
            planner.vm.avoidance(option)
            val expected = if (option in shown) shown - option else shown + option
            assertEquals(expected, planner.vm.ui.value.avoid, "$option")
            assertEquals(expected, planner.recreated().avoid, "$option")
            planner.vm.cancel()
        }
    }

    @Test fun `stopping a comparison brings back the route that was ready`() = runTest {
        val planner = comparing()
        planner.vm.stopOrRestore("pt")
        assertEquals(planner.requests.first(), planner.requests.last())
        assertEquals(3, planner.requests.size)
        assertNull(planner.vm.ui.value.previousRoute)
        planner.ready()
        assertEquals(preview, planner.vm.ui.value.preview)
        assertEquals(setOf(RoadAvoidance.TOLL), planner.recreated().avoid)
        planner.vm.cancel()
    }

    @Test fun `closing the planner during a comparison calculates nothing and keeps the plan`() = runTest {
        val planner = comparing()
        planner.vm.stopCalculation()
        planner.ready()
        with(planner.vm.ui.value) {
            assertFalse(building)
            assertNull(preview)
            assertEquals(listOf(start, end), listOf(origin, destination))
            assertEquals(setOf(RoadAvoidance.TOLL), avoid)
        }
        assertEquals(2, planner.requests.size)
        verify { planner.engine.cancelSearch() }
        planner.vm.cancel()
    }

    @Test fun `stopping keeps the points of a company address or trip without saving them`() = runTest {
        val via = RoutePoint(-25.425, -49.265, "Stop")
        for (trip in listOf(false, true)) for (compared in listOf(false, true)) {
            val planner = Planner()
            planner.vm.prepareDestination(end, setOf(RoadAvoidance.TOLL).takeIf { trip }, transientAddress = !trip)
            planner.vm.point(RouteInputSlot.ORIGIN, start)
            planner.vm.point(RouteInputSlot.STOP, via)
            planner.vm.build("pt")
            if (compared) {
                planner.ready()
                planner.vm.compareRoute("pt")
            }
            planner.vm.stopOrRestore("pt")
            assertEquals(listOf(start, via, end), planner.vm.request("pt")?.points, "trip=$trip compared=$compared")
            assertNull(planner.recreated().destination)
            planner.vm.cancel()
            assertNull(planner.vm.ui.value.destination)
        }
    }

    private val dispatcher=StandardTestDispatcher()
    private val start=RoutePoint(-25.43,-49.27,"Origin")
    private val end=RoutePoint(-25.42,-49.26,"Destination")
    private val preview=NativeRoutePreview(1575.15,288,listOf(start,end),listOf(RouteManeuver("Turn",100.0,"Street")),false)
    @BeforeEach fun setup(){Dispatchers.setMain(dispatcher)}
    @AfterEach fun teardown(){Dispatchers.resetMain()}
    @Test fun `native route carries ordered stops and options without requesting GPS`()=runTest {
        val engine=mockk<MapEngine>(relaxed=true);val request=slot<NativeRouteRequest>()
        every {engine.buildRoute(capture(request),any())} returns true
        val vm=NativeRouteViewModel(engine,SavedStateHandle())
        vm.point(RouteInputSlot.ORIGIN,start);vm.point(RouteInputSlot.DESTINATION,end)
        val first=RoutePoint(-25.425,-49.265,"one");val second=RoutePoint(-25.423,-49.263,"two")
        vm.point(RouteInputSlot.STOP,first);vm.point(RouteInputSlot.STOP,second);vm.moveStop(1,-1)
        vm.avoidance(RoadAvoidance.TOLL);vm.build("pt")
        assertEquals(listOf(start,second,first,end),request.captured.points)
        assertEquals(setOf(RoadAvoidance.TOLL),request.captured.avoid)
        verify(exactly=0){engine.recenter()};vm.cancel()
    }
    @Test fun `obsolete build callback cannot replace changed request and missing maps revoke preview`()=runTest {
        val engine=mockk<MapEngine>(relaxed=true);val callbacks=mutableListOf<(NativeRouteResult)->Unit>()
        every {engine.buildRoute(any(),any())} answers {callbacks+=secondArg<(NativeRouteResult)->Unit>();true}
        val vm=NativeRouteViewModel(engine,SavedStateHandle())
        vm.point(RouteInputSlot.ORIGIN,start);vm.point(RouteInputSlot.DESTINATION,end);vm.build("en")
        vm.avoidance(RoadAvoidance.FERRY);callbacks.first()(NativeRouteResult.Ready(preview))
        assertNull(vm.ui.value.preview)
        vm.build("en");callbacks.last()(NativeRouteResult.Ready(preview));assertNotNull(vm.ui.value.preview)
        callbacks.last()(NativeRouteResult.Failed(9,listOf("Brazil_Santa Catarina")))
        assertNull(vm.ui.value.preview);assertEquals(listOf("Brazil_Santa Catarina"),vm.ui.value.missingMaps)
        vm.cancel();callbacks.last()(NativeRouteResult.Ready(preview));assertNull(vm.ui.value.preview)
    }
    @Test fun `manual invalid equal points and missing origin never build a drivable route`()=runTest {
        val engine=mockk<MapEngine>(relaxed=true);val vm=NativeRouteViewModel(engine,SavedStateHandle())
        vm.build("en");vm.manual(RouteInputSlot.ORIGIN,"NaN","0","bad");vm.point(RouteInputSlot.ORIGIN,start);vm.point(RouteInputSlot.DESTINATION,start);vm.build("en")
        verify(exactly=0){engine.buildRoute(any(),any())};assertNull(vm.ui.value.preview)
    }
    @Test fun `saved plan restores points and avoid without a native route`()=runTest {
        val engine=mockk<MapEngine>(relaxed=true)
        val saved=SavedStateHandle()
        val vm=NativeRouteViewModel(engine,saved)
        val via=RoutePoint(-25.425,-49.265,"saved via")
        vm.restorePlan(listOf(start,via,end),setOf(RoadAvoidance.TOLL))
        assertEquals(start,vm.ui.value.origin)
        assertEquals(end,vm.ui.value.destination)
        assertEquals(listOf(via),vm.ui.value.stops)
        assertEquals(setOf(RoadAvoidance.TOLL),vm.ui.value.avoid)
        val restored=NativeRouteViewModel(engine,saved)
        assertEquals(start,restored.ui.value.origin)
        assertEquals(listOf(via),restored.ui.value.stops)
        verify(exactly=0){engine.buildRoute(any(),any())}
    }
    @Test fun `timeout cancels native work and configuration restores only planning inputs`()=runTest {
        val engine=mockk<MapEngine>(relaxed=true);every{engine.buildRoute(any(),any())}returns true
        val saved=SavedStateHandle();val vm=NativeRouteViewModel(engine,saved)
        vm.point(RouteInputSlot.ORIGIN,start);vm.point(RouteInputSlot.DESTINATION,end);vm.avoidance(RoadAvoidance.MOTORWAY);vm.build("en")
        advanceTimeBy(90_001);runCurrent();assertEquals("timeout",vm.ui.value.error);assertFalse(vm.ui.value.building)
        val restored=NativeRouteViewModel(engine,saved)
        assertEquals(start,restored.ui.value.origin);assertEquals(setOf(RoadAvoidance.MOTORWAY),restored.ui.value.avoid);assertNull(restored.ui.value.preview)
    }

    @Test fun `a station route replaces the old origin and stops then builds from the fresh fix`() = runTest {
        val engine = mockk<MapEngine>(relaxed = true)
        val request = slot<NativeRouteRequest>()
        every { engine.buildRoute(capture(request), any()) } answers {
            secondArg<(NativeRouteResult) -> Unit>().invoke(NativeRouteResult.Ready(preview))
            true
        }
        val vm = NativeRouteViewModel(engine, SavedStateHandle())
        vm.restorePlan(listOf(start, RoutePoint(-25.425, -49.265, "Old stop"), end), setOf(RoadAvoidance.TOLL))
        val station = RoutePoint(-25.41, -49.25, "Station")
        val fresh = RoutePoint(-25.44, -49.28, "Current position")
        vm.prepareDestination(station)
        assertNull(vm.ui.value.origin)
        assertTrue(vm.ui.value.stops.isEmpty())
        vm.buildFromCurrentLocation("pt") { fresh }
        runCurrent()
        assertEquals(listOf(fresh, station), request.captured.points)
        assertEquals(setOf(RoadAvoidance.TOLL), request.captured.avoid)
        assertEquals(preview, vm.ui.value.preview)
        vm.cancel()
    }

    @Test fun `unavailable or obsolete location cannot build a route`() = runTest {
        val engine = mockk<MapEngine>(relaxed = true)
        val vm = NativeRouteViewModel(engine, SavedStateHandle())
        vm.prepareDestination(end)
        vm.buildFromCurrentLocation("en") { null }
        runCurrent()
        assertEquals("no-fix", vm.ui.value.error)
        assertEquals(end, vm.ui.value.destination)

        val delayed = CompletableDeferred<RoutePoint?>()
        vm.buildFromCurrentLocation("en") { delayed.await() }
        runCurrent()
        assertTrue(vm.ui.value.findingOrigin)
        vm.cancelOriginLookup()
        delayed.complete(start)
        runCurrent()
        assertFalse(vm.ui.value.findingOrigin)
        assertNull(vm.ui.value.origin)
        verify(exactly = 0) { engine.buildRoute(any(), any()) }
    }

    @Test fun `discarding the planner leaves an active service route alone`() {
        val engine = mockk<MapEngine>(relaxed = true)
        every { engine.isGuiding() } returns true
        NativeRouteViewModel(engine, SavedStateHandle()).cancel()
        verify(exactly = 0) { engine.cancelRoute() }
    }

    @Test fun `route handoff validates coordinate pairs and keeps addresses for selection`() {
        assertEquals(MapRouteTarget.Point(end), MapRouteTarget.fromStationQuery("-25.42,-49.26", "Destination"))
        assertNull(MapRouteTarget.fromStationQuery("NaN,-49.26", "Invalid"))
        assertNull(MapRouteTarget.fromStationQuery("91,-49.26", "Invalid"))
        assertEquals(MapRouteTarget.Address("Rua XV, 100", publicStation = true), MapRouteTarget.fromStationQuery("Rua XV, 100", "Station"))
    }

    @Test fun `private address point cannot become a saved Home handoff`() {
        val engine = mockk<MapEngine>(relaxed = true)
        val saved = SavedStateHandle()
        val vm = NativeRouteViewModel(engine, saved)
        vm.prepareDestination(end, transientAddress = true)
        assertNull(NativeRouteViewModel(engine, saved).ui.value.destination)
        vm.point(RouteInputSlot.ORIGIN, start)
        assertNull(NativeRouteViewModel(engine, saved).ui.value.destination)
        vm.cancel()
        assertNull(vm.ui.value.destination)
        vm.restorePlan(listOf(start, end), emptySet())
        assertEquals(end, NativeRouteViewModel(engine, saved).ui.value.destination)
    }

    @Test fun `a company address survives a rotation in memory and is in no saved key`() {
        val query = "Rua da Entrega, 100"
        val address = MapRouteTarget.Address(query)
        val planner = Planner()
        val kept = androidx.compose.runtime.mutableStateOf<MapRouteTarget?>(null)
        RouteTargetState(planner.vm::privateAddress, kept).value = address
        // The rotated screen has the same view model and starts from what the saver kept.
        assertNull(kept.value)
        assertEquals(address, RouteTargetState(planner.vm::privateAddress, androidx.compose.runtime.mutableStateOf(null)).value)
        for (key in planner.saved.keys()) {
            assertFalse(planner.saved.get<Any>(key).toString().contains("Entrega"), key)
        }
        assertFalse(planner.vm.takeLostPrivateRoute())
        val afterDeath = NativeRouteViewModel(planner.engine, planner.saved)
        assertNull(afterDeath.privateAddress)
        assertTrue(afterDeath.takeLostPrivateRoute())
        assertFalse(afterDeath.takeLostPrivateRoute())
    }

    @Test fun `a public address is saved and replaces a private one`() {
        val planner = Planner()
        val saved = androidx.compose.runtime.mutableStateOf<MapRouteTarget?>(null)
        val target = RouteTargetState(planner.vm::privateAddress, saved)
        val station = MapRouteTarget.fromStationQuery("Rua XV, 100", "Station")
        target.value = MapRouteTarget.Address("Rua da Entrega, 100")
        target.value = station
        assertNull(planner.vm.privateAddress)
        assertEquals(station, saved.value)
        assertEquals(station, target.value)
        assertFalse(NativeRouteViewModel(planner.engine, planner.saved).takeLostPrivateRoute())
    }

    @Test fun `only an open private route is reported lost after process death`() = runTest {
        fun lost(open: (NativeRouteViewModel) -> Unit): Boolean {
            val planner = Planner()
            open(planner.vm)
            return NativeRouteViewModel(planner.engine, planner.saved).takeLostPrivateRoute()
        }
        assertTrue(lost { it.prepareDestination(end, transientAddress = true) })
        assertTrue(lost { it.prepareDestination(end, setOf(RoadAvoidance.TOLL)) })
        assertFalse(lost { it.prepareDestination(end) })
        assertFalse(lost { it.prepareDestination(end, transientAddress = true); it.cancel() })
        assertFalse(lost { it.prepareDestination(end, setOf(RoadAvoidance.TOLL)); it.restorePlan(listOf(start, end), emptySet()) })
        assertFalse(lost { it.prepareDestination(end, transientAddress = true); it.prepareDestination(start) })
    }

    @Test fun `a trip preview uses its own options and never persists private points`() = runTest {
        val engine = mockk<MapEngine>(relaxed = true)
        val request = slot<NativeRouteRequest>()
        every { engine.buildRoute(capture(request), any()) } returns true
        val saved = SavedStateHandle()
        val vm = NativeRouteViewModel(engine, saved)
        val personal = RoutePoint(-25.41, -49.25, "Personal")
        vm.restorePlan(listOf(start, personal), setOf(RoadAvoidance.MOTORWAY))
        vm.prepareDestination(end, setOf(RoadAvoidance.TOLL))
        vm.buildFromCurrentLocation("pt") { start }
        runCurrent()
        assertTrue(vm.ui.value.tripPreview)
        assertEquals(listOf(start, end), request.captured.points)
        assertEquals(setOf(RoadAvoidance.TOLL), request.captured.avoid)
        val restored = NativeRouteViewModel(engine, saved)
        assertEquals(personal, restored.ui.value.destination)
        assertEquals(setOf(RoadAvoidance.MOTORWAY), restored.ui.value.avoid)
        vm.cancel()
        assertNull(vm.ui.value.destination)
    }

    @Test fun `invalid native distance or ETA cannot present an estimate or enable guidance`() = runTest {
        for (invalid in listOf(
            preview.copy(distanceMeters = Double.NaN),
            preview.copy(distanceMeters = Double.POSITIVE_INFINITY),
            preview.copy(distanceMeters = -1.0),
            preview.copy(seconds = -1),
        )) {
            val engine = mockk<MapEngine>(relaxed = true)
            every { engine.buildRoute(any(), any()) } answers {
                secondArg<(NativeRouteResult) -> Unit>()(NativeRouteResult.Ready(invalid))
                true
            }
            val vm = NativeRouteViewModel(engine, SavedStateHandle())
            vm.restorePlan(listOf(start, end), emptySet())
            vm.build("pt")
            assertNull(vm.ui.value.preview)
            assertEquals("invalid-estimate", vm.ui.value.error)
            assertFalse(vm.ui.value.building)
        }
    }

    @Test fun `a rejected route cannot later replace the failure with a stale preview`() = runTest {
        val engine = mockk<MapEngine>(relaxed = true)
        val callback = slot<(NativeRouteResult) -> Unit>()
        every { engine.buildRoute(any(), capture(callback)) } returns false
        val vm = NativeRouteViewModel(engine, SavedStateHandle())
        vm.restorePlan(listOf(start, end), emptySet())
        vm.build("pt")
        callback.captured(NativeRouteResult.Ready(preview))
        assertNull(vm.ui.value.preview)
        assertEquals("not-ready", vm.ui.value.error)
    }

    @Test fun `invalid destination never requests a position`() = runTest {
        val vm = NativeRouteViewModel(mockk(relaxed = true), SavedStateHandle())
        vm.prepareDestination(end.copy(longitude = 181.0))
        assertNull(vm.ui.value.destination)
        assertEquals("invalid", vm.ui.value.error)
        vm.buildFromCurrentLocation("pt") { error("Unexpected location read") }
        runCurrent()
    }

    @Test fun `the fresh fix waits for reviewed access and a replaced station cannot redirect routing`() = runTest {
        val engine = mockk<MapEngine>(relaxed = true)
        val request = slot<NativeRouteRequest>()
        every { engine.buildRoute(capture(request), any()) } returns true
        val repository = mockk<RouteEntranceRepository>()
        val delayed = CompletableDeferred<RoutePoint?>()
        val stationB = end.copy(latitude = -25.425, label = "Another station")
        val entrance = stationB.copy(longitude = -49.261, approximateEntrance = false)
        coEvery { repository.find("a", end, false) } coAnswers { delayed.await() }
        coEvery { repository.find("b", stationB, true) } coAnswers {
            kotlinx.coroutines.delay(150)
            entrance
        }
        val vm = NativeRouteViewModel(engine, SavedStateHandle(), repository)
        vm.prepareDestination(end, stationUuid = "a")
        vm.buildFromCurrentLocation("pt") { start }
        runCurrent()
        assertNull(vm.ui.value.externalStationUri())
        vm.prepareDestination(stationB, stationUuid = "b", community = true)
        vm.buildFromCurrentLocation("pt") { start }
        delayed.complete(end)
        runCurrent()
        verify(exactly = 0) { engine.buildRoute(any(), any()) }
        advanceTimeBy(151)
        assertEquals(listOf(start, entrance), request.captured.points)
        assertEquals("geo:-25.425,-49.261?q=-25.425,-49.261", vm.ui.value.externalStationUri())
        verify(exactly = 1) { engine.buildRoute(any(), any()) }
        vm.point(RouteInputSlot.DESTINATION, end)
        assertNull(vm.ui.value.externalStationUri())
        vm.cancel()
    }

    @Test fun `offline station routes still work and private destinations never query geometry`() = runTest {
        val engine = mockk<MapEngine>(relaxed = true)
        val repository = mockk<RouteEntranceRepository>()
        val request = slot<NativeRouteRequest>()
        every { engine.buildRoute(capture(request), any()) } returns true
        coEvery { repository.find("a", end, false) } returns null
        val vm = NativeRouteViewModel(engine, SavedStateHandle(), repository)
        vm.prepareDestination(end, stationUuid = "a")
        vm.buildFromCurrentLocation("pt") { start }
        runCurrent()
        assertEquals(listOf(start, end), request.captured.points)
        assertTrue(vm.ui.value.destination!!.approximateEntrance)
        vm.prepareDestination(end, tripAvoid = emptySet(), stationUuid = "a")
        runCurrent()
        assertNull(vm.ui.value.externalStationUri())
        vm.prepareDestination(end)
        runCurrent()
        assertNull(vm.ui.value.externalStationUri())
        coVerify(exactly = 1) { repository.find(any(), any(), any()) }
        vm.cancel()
    }

    @Test fun `returning to a recreated map keeps the public entrance without a fix or an invented preview`() = runTest {
        val engine = mockk<MapEngine>(relaxed = true)
        val saved = SavedStateHandle()
        val original = NativeRouteViewModel(engine, saved)
        val entrance = end.copy(approximateEntrance = false)
        original.prepareDestination(entrance, stationUuid = "a")
        original.fail("no-permission")
        val restored = NativeRouteViewModel(engine, saved)
        assertEquals(entrance, restored.ui.value.destination)
        assertNull(restored.ui.value.origin)
        assertNull(restored.ui.value.preview)
        assertEquals("geo:-25.42,-49.26?q=-25.42,-49.26", restored.ui.value.externalStationUri())
        verify(exactly = 0) { engine.buildRoute(any(), any()) }
        restored.point(RouteInputSlot.DESTINATION, start)
        assertNull(NativeRouteViewModel(engine, saved).ui.value.externalStationUri())
    }

    @Test fun `an address search that finds nothing says so until the next search`()=runTest {
        val engine=mockk<MapEngine>(relaxed=true);val callbacks=mutableListOf<(List<com.anpfuel.maps.engine.MapSearchResult>)->Unit>()
        every {engine.search(any(),any(),any())} answers {callbacks+=thirdArg<(List<com.anpfuel.maps.engine.MapSearchResult>)->Unit>();true}
        val vm=NativeRouteViewModel(engine,SavedStateHandle());val context=mockk<android.content.Context>()
        vm.search(context,"Rua XV");assertEquals(false,vm.ui.value.noResults)
        callbacks.last()(emptyList());assertEquals(true,vm.ui.value.noResults)
        vm.search(context,"Rua XV, 100");assertEquals(false,vm.ui.value.noResults)
        callbacks.last()(listOf(com.anpfuel.maps.engine.MapSearchResult("Rua XV",-25.42,-49.26)));assertEquals(false,vm.ui.value.noResults)
        vm.stopSearch();assertEquals(false,vm.ui.value.noResults)
    }
}
