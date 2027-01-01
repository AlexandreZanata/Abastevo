package com.anpfuel.app.ui.map

import android.content.Context
import androidx.compose.runtime.mutableStateOf
import androidx.compose.ui.unit.IntRect
import androidx.compose.ui.unit.IntSize
import androidx.lifecycle.SavedStateHandle
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.anpfuel.application.usecase.map.ResolveRouteEntrance
import com.anpfuel.domain.routing.*
import com.anpfuel.maps.engine.GuidanceCameraAction
import com.anpfuel.maps.engine.MapEngine
import com.anpfuel.maps.engine.DirectedRoadLeg
import com.anpfuel.maps.engine.DirectedRoadRouter
import com.anpfuel.maps.engine.MapSearchResult
import dagger.hilt.android.lifecycle.HiltViewModel
import javax.inject.Inject
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update

enum class RouteInputSlot { ORIGIN, DESTINATION, STOP }
class PreviousRoute(val preview: NativeRoutePreview, val avoid: Set<RoadAvoidance>, val extra: RoadAvoidance)

data class NativeRouteUi(
    val origin: RoutePoint? = null, val destination: RoutePoint? = null,
    val stops: List<RoutePoint> = emptyList(), val avoid: Set<RoadAvoidance> = emptySet(),
    val building: Boolean = false, val preview: NativeRoutePreview? = null,
    val findingOrigin: Boolean = false,
    val error: String? = null, val missingMaps: List<String> = emptyList(),
    val searching: Boolean = false, val results: List<MapSearchResult> = emptyList(),
    val noResults: Boolean = false,
    val tripPreview: Boolean = false,
    val privateLeg: PrivateRouteLeg? = null,
    val stationSelected: Boolean = false,
    val checkingEntrance: Boolean = false,
    val previousRoute: PreviousRoute? = null,
    val suggestedRoute: Int? = null,
) {
    val extraAvoidance: RoadAvoidance? get() = when {
        tripPreview || preview == null || previousRoute != null -> null
        RoadAvoidance.TOLL !in avoid -> RoadAvoidance.TOLL
        RoadAvoidance.MOTORWAY !in avoid -> RoadAvoidance.MOTORWAY
        else -> null
    }
}

@HiltViewModel
class NativeRouteViewModel @Inject constructor(
    private val engine: MapEngine,
    private val saved: SavedStateHandle,
    private val entrances: ResolveRouteEntrance? = null,
    private val routePlanner: NativeRoutePlanner = engine,
) : ViewModel() {
    private val state = MutableStateFlow(NativeRouteUi())
    val ui = state.asStateFlow()
    private var generation = 0L
    private var searchGeneration = 0L
    private var transientAddress = false
    private var deadline: Job? = null
    private var originJob: Job? = null
    private var entranceJob: Job? = null
    private var searchDeadline: Job? = null
    private val heldAddress = mutableStateOf<MapRouteTarget?>(null)
    private var lostPrivateRoute = saved.get<Boolean>(PRIVATE_ROUTE) == true

    /** The company address of the open planner, in memory only. The saved state learns that there is one, never which. */
    internal var privateAddress: MapRouteTarget?
        get() = heldAddress.value
        set(target) {
            heldAddress.value = target
            markPrivateRoute()
        }

    /** True once after the process ended with a company address or a trip open. None of it can come back. */
    internal fun takeLostPrivateRoute(): Boolean = lostPrivateRoute.also { lostPrivateRoute = false }

    private fun markPrivateRoute() {
        saved[PRIVATE_ROUTE] = heldAddress.value != null || transientAddress || state.value.tripPreview
    }

    init {
        saved[PRIVATE_ROUTE] = false
        val coordinates = saved.get<ArrayList<String>>("route-coordinates").orEmpty()
        val labels = saved.get<ArrayList<String>>("route-labels").orEmpty()
        val points = coordinates.mapIndexedNotNull { index, raw -> runCatching {
            val parts=raw.split(','); RoutePoint(parts[0].toDouble(),parts[1].toDouble(),labels.getOrElse(index){""})
        }.getOrNull() }
        val rawAvoid = saved.get<ArrayList<String>>("route-avoid").orEmpty()
        val avoid = rawAvoid.mapNotNull { raw -> RoadAvoidance.entries.firstOrNull { it.name == raw } }
        val station = saved.get<Boolean>("route-station") == true
        val target = points.lastOrNull()?.copy(approximateEntrance = saved.get<Boolean>("route-approximate") != false)
        if (target != null && points.size == coordinates.size && avoid.size == rawAvoid.size) {
            if (points.size == 1 && target.hasValidPosition() && target.label.length <= 512) {
                // The Home handoff can predate the first fix. Do not grant external navigation.
                state.value = NativeRouteUi(destination = target, stationSelected = station, avoid = avoid.toSet())
            } else if (points.size >= 2 && runCatching { NativeRouteRequest(points).validate() }.isSuccess) {
                state.value = NativeRouteUi(
                    origin = points.first(), destination = target, stops = points.drop(1).dropLast(1),
                    avoid = avoid.toSet(), stationSelected = station,
                )
            }
        }
    }
    fun setGuidanceViewport(visible: IntRect, surface: IntSize) = engine.setGuidanceViewport(visible, surface)

    fun controlGuidanceCamera(action: GuidanceCameraAction) = engine.controlGuidanceCamera(action)

    fun guidanceManeuvers(language: String) = engine.guidanceManeuvers(language)

    fun prepareDestination(
        destination: RoutePoint?,
        tripAvoid: Set<RoadAvoidance>? = null,
        stationUuid: String? = null,
        community: Boolean = false,
        transientAddress: Boolean = false,
        privateLeg: PrivateRouteLeg? = null,
    ) {
        this.transientAddress = transientAddress
        invalidate()
        stopSearch()
        val target = destination?.takeIf { it.hasValidPosition() }
        val station = target != null && !stationUuid.isNullOrBlank() && tripAvoid == null
        val repository = entrances
        state.update {
            it.copy(
                origin = null, destination = target, stops = emptyList(),
                avoid = tripAvoid ?: if (it.tripPreview) emptySet() else it.avoid,
                tripPreview = tripAvoid != null,
                privateLeg = privateLeg?.takeIf { tripAvoid != null && target != null },
                stationSelected = station,
                checkingEntrance = station && repository != null,
                error = if (destination != null && target == null) "invalid" else null,
            )
        }
        markPrivateRoute()
        persist()
        if (station && target != null && stationUuid != null && repository != null) {
            entranceJob = viewModelScope.launch {
                val entrance = repository.find(stationUuid, target, community)
                if (!isActive) return@launch
                state.update { it.copy(destination = entrance ?: target, checkingEntrance = false) }
                persist()
            }
        }
    }

    suspend fun currentRoutePoint(context: Context, label: String): RoutePoint? =
        try {
            findCurrentRoutePoint(context, label, engine::lastMapLocation)
        } catch (_: SecurityException) {
            // The user may revoke a grant between provider checks.
            null
        }

    fun buildFromCurrentLocation(language: String, context: Context, label: String) {
        val app = context.applicationContext
        buildFromCurrentLocation(language, failureReason = { routeLocationError(app) }) {
            currentRoutePoint(app, label)
        }
    }

    fun buildFromCurrentLocation(
        language: String,
        failureReason: () -> String = { "no-fix" },
        findOrigin: suspend () -> RoutePoint?,
    ) {
        if (state.value.destination == null) return
        invalidate(keepEntrance = true)
        val token = generation
        state.update { it.copy(findingOrigin = true) }
        originJob = viewModelScope.launch {
            val fix = findOrigin()
            if (token != generation) return@launch
            if (fix != null) entranceJob?.join()
            if (token != generation) return@launch
            originJob = null
            state.update { it.copy(findingOrigin = false) }
            if (fix == null) {
                fail(failureReason())
            } else {
                point(RouteInputSlot.ORIGIN, fix)
                build(language)
            }
        }
    }

    fun point(slot:RouteInputSlot, point:RoutePoint) {
        invalidate()
        state.update { when(slot) {
            RouteInputSlot.ORIGIN -> it.copy(origin=point)
            RouteInputSlot.DESTINATION -> it.copy(destination = point, stationSelected = false)
            RouteInputSlot.STOP -> if (it.stops.size < 100) it.copy(stops=it.stops+point) else it.copy(error="too-many-stops")
        }}
        persist()
    }
    fun mapPoint(slot:RouteInputSlot, label:String) {
        val center=engine.currentCenter() ?: return fail("not-ready")
        point(slot,RoutePoint(center.latitude,center.longitude,label))
    }
    fun manual(slot:RouteInputSlot, latitude:String, longitude:String, label:String) {
        val p=runCatching { RoutePoint(latitude.trim().toDouble(),longitude.trim().toDouble(),label).also {
            require(it.latitude.isFinite() && it.longitude.isFinite() && it.latitude in -90.0..90.0 && it.longitude in -180.0..180.0)
        }}.getOrNull() ?: return fail("invalid")
        point(slot,p)
    }
    fun removeStop(index:Int) { invalidate(); state.update { it.copy(stops=it.stops.filterIndexed { i,_ -> i != index }) };persist() }
    fun moveStop(index:Int, offset:Int) {
        val list=state.value.stops.toMutableList();val other=index+offset
        if(index !in list.indices || other !in list.indices) return
        invalidate();val item=list.removeAt(index);list.add(other,item);state.update { it.copy(stops=list) };persist()
    }
    fun avoidance(option:RoadAvoidance) {
        // The chips show the restrictions on screen, which can be those of a comparison.
        val shown = state.value.avoid
        invalidate()
        state.update { it.copy(avoid = if (option in shown) shown - option else shown + option) }
        persist()
    }
    fun search(context:Context, query:String) {
        stopSearch(); val token=searchGeneration
        if(query.trim().length !in 2..256) { state.update { it.copy(results=emptyList(),searching=false) };return }
        state.update { it.copy(searching=true,results=emptyList(),noResults=false) }
        searchDeadline=viewModelScope.launch { delay(30_000); if(token==searchGeneration && state.value.searching) {stopSearch();fail("timeout")} }
        if (!engine.search(context,query.trim()) { results -> if(token==searchGeneration) {searchDeadline?.cancel();state.update { it.copy(searching=false,results=results.take(50),noResults=results.isEmpty()) }} }) {
            searchDeadline?.cancel();state.update { it.copy(searching=false,error="not-ready") }
        }
    }
    fun request(language:String):NativeRouteRequest? {
        val current=state.value
        return runCatching { NativeRouteRequest(listOf(checkNotNull(current.origin))+current.stops+checkNotNull(current.destination),current.avoid,language).also { it.validate() } }.getOrNull()
    }
    fun compareRoute(language: String) {
        val original = state.value
        val extra = original.extraAvoidance ?: return
        buildPlan(language, PreviousRoute(original.preview ?: return, original.avoid, extra))
    }

    fun restorePrevious(language: String) {
        val original = state.value.previousRoute ?: return
        invalidate()
        state.update { it.copy(avoid = original.avoid) }
        persist()
        build(language)
    }

    fun build(language: String) = buildPlan(language, null)

    private fun buildPlan(language: String, previous: PreviousRoute?) {
        if (engine.isGuiding()) return
        invalidate()
        if (previous != null) {
            state.update { it.copy(previousRoute = previous, avoid = previous.avoid + previous.extra) }
        }
        val request=request(language) ?: return fail("invalid")
        val token=generation
        state.update { it.copy(building=true) }
        deadline=viewModelScope.launch { delay(90_000);if(token==generation && state.value.building) { invalidate(); fail("timeout") } }
        val accepted=routePlanner.buildRoute(request) { result ->
            if(token!=generation) return@buildRoute
            deadline?.cancel()
            when(result) {
                is NativeRouteResult.Ready -> {
                    val preview = result.preview
                    if (!preview.distanceMeters.isFinite() || preview.distanceMeters < 0.0 || preview.seconds < 0) {
                        invalidate()
                        fail("invalid-estimate")
                    } else {
                        val suggested = previous?.let {
                            DirectedRoadRouter.fastest(
                                2, 0, 1, listOf(DirectedRoadLeg(0, 1, it.preview), DirectedRoadLeg(0, 1, preview)),
                            )?.singleOrNull()
                        }
                        state.update {
                            it.copy(building = false, preview = preview, error = null, missingMaps = emptyList(), suggestedRoute = suggested)
                        }
                    }
                }
                is NativeRouteResult.Failed -> {
                    ++generation
                    state.update {
                        it.copy(
                            building = false, preview = null, error = "native-${result.code}",
                            missingMaps = result.missingMaps, avoid = previous?.avoid ?: it.avoid,
                        )
                    }
                }
            }
        }
        if (!accepted && token == generation) {
            invalidate()
            fail("not-ready")
        }
    }
    fun restorePlan(points: List<RoutePoint>, avoid: Set<RoadAvoidance>) {
        val cleaned = points.distinctBy { it.latitude to it.longitude }
        if (cleaned.size < 2) return
        transientAddress = false
        invalidate()
        state.value = NativeRouteUi(
            origin = cleaned.first(),
            destination = cleaned.last(),
            stops = cleaned.drop(1).dropLast(1),
            avoid = avoid,
        )
        markPrivateRoute()
        persist()
    }
    fun cancelOriginLookup() {
        if (state.value.findingOrigin) invalidate()
    }

    fun fail(reason:String) { state.update { it.copy(error=reason) } }
    fun stopSearch() { ++searchGeneration;searchDeadline?.cancel();engine.cancelSearch();state.update { it.copy(searching=false,results=emptyList(),noResults=false) } }
    /** Ends the calculation and the search. The points stay, also those of a company address or a trip. */
    fun stopCalculation() {
        invalidate()
        stopSearch()
    }

    /** The stop button. A comparison goes back to the route it started from, which the engine has to build again. */
    fun stopOrRestore(language: String) {
        if (state.value.previousRoute == null) stopCalculation()
        else {
            stopSearch()
            restorePrevious(language)
        }
    }

    /** Leaves the planner: a company address or a trip is forgotten. */
    fun cancel() {
        invalidate()
        stopSearch()
        if (state.value.tripPreview || transientAddress) state.value = NativeRouteUi()
        transientAddress = false
        markPrivateRoute()
    }
    private fun invalidate(keepEntrance: Boolean = false) {
        ++generation
        deadline?.cancel()
        originJob?.cancel()
        originJob = null
        if (!keepEntrance) {
            entranceJob?.cancel()
            entranceJob = null
        }
        if (!engine.isGuiding()) routePlanner.cancelRoute()
        state.update {
            it.copy(
                building = false, findingOrigin = false, preview = null, error = null, missingMaps = emptyList(),
                checkingEntrance = keepEntrance && it.checkingEntrance,
                avoid = it.previousRoute?.avoid ?: it.avoid,
                previousRoute = null, suggestedRoute = null,
            )
        }
    }
    private fun persist() {
        val s=state.value
        if (s.tripPreview || transientAddress) return
        val points = when {
            s.origin != null && s.destination != null -> listOf(s.origin) + s.stops + s.destination
            s.destination != null -> listOf(s.destination)
            else -> emptyList()
        }
        saved["route-station"] = s.stationSelected
        saved["route-approximate"] = s.destination?.approximateEntrance != false
        saved["route-avoid"]=ArrayList(s.avoid.map { it.name })
        saved["route-coordinates"]=ArrayList(points.map { "${it.latitude},${it.longitude}" })
        saved["route-labels"]=ArrayList(points.map { it.label })
    }
    override fun onCleared() { cancel();super.onCleared() }

    private companion object {
        const val PRIVATE_ROUTE = "route-private"
    }
}
