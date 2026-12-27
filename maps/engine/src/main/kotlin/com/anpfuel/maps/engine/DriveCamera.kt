package com.anpfuel.maps.engine

import com.anpfuel.domain.routing.NavigationFix

/** Zoom for a guided car without a road matcher. */
private const val UNMATCHED_ZOOM = 16

/** Look ahead on the matched road, or centre on the observed position. Both use the zoom of the speed. */
internal fun guidanceFrame(fix: NavigationFix, match: RoadGuidance?, onRoad: Boolean): MapCamera =
    if (match != null && onRoad) {
        MapCamera(match.cameraLatitude, match.cameraLongitude, match.zoom)
    } else {
        MapCamera(fix.latitude, fix.longitude, match?.zoom ?: UNMATCHED_ZOOM)
    }

/**
 * The native route preview can finish fitting the world after follow starts.
 * Use the current road look-ahead at acquisition and when the driver returns.
 * SDK follow owns ordinary motion. Never persist this camera or retry a past fix.
 */
internal class DriveCamera {
    var latest: MapCamera? = null
        private set
    private var manual = false

    fun update(frame: MapCamera, scale: Int): Boolean {
        val previous = latest
        latest = frame
        if (manual) return false
        return previous == null || scale < 14 || previous.zoom != frame.zoom
    }

    fun manual() { manual = true }
    fun recenter() { manual = false }

    fun invalidate() { latest = null }

    fun clear() {
        invalidate()
        manual = false
    }
}
