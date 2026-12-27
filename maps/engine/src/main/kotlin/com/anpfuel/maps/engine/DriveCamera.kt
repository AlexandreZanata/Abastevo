package com.anpfuel.maps.engine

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
