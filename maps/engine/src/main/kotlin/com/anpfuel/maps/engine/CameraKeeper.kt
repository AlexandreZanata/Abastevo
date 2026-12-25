package com.anpfuel.maps.engine

import kotlin.math.abs

/**
 * Holds the camera the app asked for until the engine is seen showing it
 * (B-BR-MAP-OPEN-01). While it starts, the engine reports views of its own on
 * the way there; none of them is the person's camera. Android Main only.
 */
internal class CameraKeeper(
    private val send: (MapCamera) -> Unit,
    private val shown: () -> MapCamera?,
    private val later: (delayMillis: Long, run: () -> Unit) -> Unit,
    private val follows: () -> Boolean = { false },
) {
    private var wanted: MapCamera? = null
    private var round = 0

    /** The camera still owed to the person, or null once the engine shows it. */
    val pending: MapCamera? get() = wanted

    fun ask(camera: MapCamera) {
        wanted = camera
        send(camera)
        watch(camera, ++round, 0)
    }

    /** A touch, a station or a route now decides where the map is. */
    fun release() {
        wanted = null
        round++
    }

    /** What to believe when the engine reports [report]. */
    fun believe(report: MapCamera?): MapCamera? {
        val target = wanted ?: return report
        // A map that follows the person moves on its own; sending would fight it.
        if (follows()) return report.also { release() }
        if (report == null || !report.shows(target)) return target
        release()
        return report
    }

    private fun watch(target: MapCamera, mine: Int, step: Int) {
        later(CHECKS_MILLIS[step]) {
            if (mine != round) return@later
            believe(shown())
            if (wanted == null) return@later
            // Giving up hands the camera back to the engine; a new surface asks again.
            if (step == CHECKS_MILLIS.lastIndex) {
                release()
            } else {
                send(target)
                watch(target, mine, step + 1)
            }
        }
    }

    /** Within one tile of the asked point, at the asked zoom or its neighbour. */
    private fun MapCamera.shows(asked: MapCamera): Boolean {
        val tile = 360.0 / (1 shl asked.zoom)
        return abs(zoom - asked.zoom) <= 1 &&
            abs(latitude - asked.latitude) <= tile &&
            abs(longitude - asked.longitude) <= tile
    }

    private companion object {
        val CHECKS_MILLIS = longArrayOf(250, 500, 1_000, 2_000, 4_000)
    }
}
