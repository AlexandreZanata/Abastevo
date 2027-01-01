package com.anpfuel.maps.engine

import android.content.Context
import android.view.View
import androidx.compose.ui.unit.IntRect
import androidx.compose.ui.unit.IntSize

/** A transient device fix, never an SDK or platform location. */
class MapPosition(
    val latitude: Double,
    val longitude: Double,
    val accuracy: Float?,
    val elapsedRealtimeNanos: Long,
) {
    override fun toString() = "MapPosition(redacted)"
}

data class MapSearchResult(
    val name: String,
    val latitude: Double,
    val longitude: Double,
    val region: String? = null,
) {
    /** The SDK may omit the address for suggestions and some offline features. */
    val displayName: String
        get() {
            val locality = region.orEmpty().trim()
            return if (locality.isEmpty() || locality.equals(name.trim(), ignoreCase = true)) name
            else "$name · $locality"
        }
}

data class MapRouteInfo(val distance: Double, val unit: String, val seconds: Int)

data class MapCenter(val latitude: Double, val longitude: Double) {
    /**
     * A point that the map can show (B-BR-MAP-OPEN-01). Web Mercator ends at
     * 85.06°. Before its first frame the native view is centred outside of it,
     * at 88.26, 320.
     */
    val isOnMap: Boolean get() = latitude in -MAX_LATITUDE..MAX_LATITUDE && longitude in -180.0..180.0

    private companion object {
        const val MAX_LATITUDE = 85.06
    }
}

data class MapCamera(val latitude: Double, val longitude: Double, val zoom: Int) {
    val isOnMap: Boolean get() = MapCenter(latitude, longitude).isOnMap
}

/** The centre in an engine answer, or null while the engine has no real view. */
internal fun readableCenter(answer: DoubleArray?): MapCenter? {
    if (answer == null || answer.size != 2) return null
    val center = MapCenter(answer[0], answer[1])
    val unset = kotlin.math.abs(center.latitude) <= 1e-6 && kotlin.math.abs(center.longitude) <= 1e-6
    return center.takeIf { it.isOnMap && !unset }
}

enum class GuidanceCameraAction { RECENTER, ORIENTATION, OVERVIEW, ZOOM_IN, ZOOM_OUT }

/** Explicit foreground guidance feed result; poor fixes never advance progress. */
data class GuidanceFeed(
    val progress: com.anpfuel.domain.routing.NavigationProgress?,
    val notifications: List<String> = emptyList(),
    val rerouteRecoverable: Boolean = false,
    val arrived: Boolean = false,
    val directionAfterTurn: String? = null,
    val streetAfterTurn: String? = null,
    val routeRevision: Long = 0,
    val matchingRoad: Boolean = false,
    val cameraZoom: Int? = null,
    val deviation: Boolean = false,
    val unreliableFix: Boolean = false,
)

/** Narrow Abastevo-owned surface over the pinned native map core. */
interface MapEngine : com.anpfuel.domain.routing.NativeRoutePlanner {
    /** Only a fresh process can replace a partially constructed native singleton. */
    val canRetryStartup: Boolean get() = true

    override fun buildRoute(request: com.anpfuel.domain.routing.NativeRouteRequest, onResult: (com.anpfuel.domain.routing.NativeRouteResult) -> Unit): Boolean = false
    fun initialize(context: Context, onReady: () -> Unit): Boolean
    /** Initial rejection returns false. A later error belongs to the requesting host only. */
    fun initialize(context: Context, onFailure: () -> Unit, onReady: () -> Unit): Boolean =
        initialize(context, onReady)
    fun newMapView(context: Context): View

    /** Both signals belong to this specific surface. A rejected attachment can be retried. */
    fun newMapView(context: Context, onRendered: () -> Unit, onFailure: () -> Unit): View =
        newMapView(context).also { if (isRenderingReady()) onRendered() }
    fun setViewport(latitude: Double, longitude: Double, zoom: Int)
    /** Pan to a search target without resetting the driver's current zoom. */
    fun focusStation(latitude: Double, longitude: Double) {
        if (latitude in -90.0..90.0 && longitude in -180.0..180.0) {
            setViewport(latitude, longitude, currentCamera()?.zoom ?: 13)
        }
    }

    /** Center a selected pin in the area above the sheet. Null restores the whole surface. */
    fun setStationViewport(marker: MapOverlayMarker?, visible: IntRect, surface: IntSize) = Unit

    /** B-BR-MAP-FOCUS-02: the exact camera, cheap enough to read every frame. */
    fun liveView(): MapLiveView? = null

    /** Sees every touch the map surface receives, before the engine handles it. */
    fun setSurfaceTouchObserver(observer: ((MapSurfaceTouch) -> Unit)?) = Unit

    /** [LiveMapCamera.scrollDown]; it also ends the following of the position. */
    fun scrollDown(pixels: Double) = Unit
    fun currentCenter(): MapCenter?
    fun currentCamera(): MapCamera? = null
    fun recenter(): Boolean
    /**
     * Foreground-only location after an explicit recenter tap: shows the
     * my-position marker and reports the first fix once. Never started by
     * browsing; [stopMyLocation] ends it when the map leaves the screen.
     */
    fun startMyLocation(onFix: (MapCenter) -> Unit): Boolean = false
    fun stopMyLocation() = Unit
    /** The foreground map’s last sample, including its original time and accuracy. */
    fun lastMapLocation(): MapPosition? = null
    fun isRenderingReady(): Boolean = isInitialized()
    fun isInitialized(): Boolean
    fun reloadMaps(): Boolean = false
    fun suspendMapReads(): Boolean = false
    /**
     * B-BR-MAP-NATIVE-SYNC-01. Reserve the entire interval of a package swap, including a cold engine.
     * Refuse while constructing or guiding. An opening requested during a swap waits asynchronously
     * for the restored storage. The publisher pairs these calls in a non-cancellable finally block.
     */
    fun beginMapPublication(): Boolean = !isInitialized() || suspendMapReads()
    fun finishMapPublication(): Boolean = !isInitialized() || reloadMaps()
    fun writableDir(): String? = null
    fun isDownloadedMapAtScreenCenter(): Boolean = false
    fun downloadedMapsCount(): Int = 0

    fun search(context: Context, query: String, onResult: (List<MapSearchResult>) -> Unit): Boolean
    fun buildCarRoute(
        startLatitude: Double,
        startLongitude: Double,
        endLatitude: Double,
        endLongitude: Double,
        onResult: (MapRouteInfo?) -> Unit,
    ): Boolean
    fun setOverlayMarkers(markers: List<MapOverlayMarker>): Boolean
    fun overlayClusters(): List<MapOverlayCluster>
    /** Global bookmark-label visibility; hides clutter when zoomed out. Defaults to shown. */
    fun setOverlayLabelsVisible(visible: Boolean) = Unit
    fun setOnOverlaySelected(listener: (MapOverlaySelection) -> Unit)
    fun setOnMapBackgroundTap(listener: () -> Unit) = Unit
    /** Draws the selected pin enlarged in place of the SDK selection circle; null clears it. */
    fun setHighlightedMarker(marker: MapOverlayMarker?) = Unit
    fun cancelSearch()
    override fun cancelRoute()
    fun startGuidance(request: com.anpfuel.domain.routing.NativeRouteRequest): Boolean = false
    /** Call on Main. Cancel a pending update on loss of signal, stop or a newer fix. */
    suspend fun feedGuidanceFix(
        fix: com.anpfuel.domain.routing.NavigationFix,
        nowNanos: Long,
    ): GuidanceFeed? = null
    fun guidanceProgress(): com.anpfuel.domain.routing.NavigationProgress? = null
    fun setGuidanceViewport(visible: IntRect, surface: IntSize) = Unit
    fun controlGuidanceCamera(action: GuidanceCameraAction) = Unit
    fun guidanceManeuvers(language: String): List<com.anpfuel.domain.routing.RouteManeuver> = emptyList()
    fun stopGuidance() = Unit
    fun isGuiding(): Boolean = false
    /** A host token is stable across retries and never holds an Activity. */
    fun attachHost(token: Any) = Unit
    /** True only when disposing this host owns the final teardown. */
    fun detachHost(token: Any): Boolean = true
    fun release()
}
