package com.anpfuel.domain.roadcost

import com.anpfuel.domain.ev.EvRouteGeometry
import com.anpfuel.domain.routing.RoutePoint
import kotlin.math.abs
import kotlin.math.atan2
import kotlin.math.ceil
import kotlin.math.cos
import kotlin.math.floor
import kotlin.math.hypot
import kotlin.math.max
import kotlin.math.min

/** One pass through [toll], [alongMeters] after the start of the route. */
data class TollPass(val toll: Toll, val alongMeters: Long)

/**
 * Finds the tolls a route goes through, on the device (B-BR-ROAD-03). The
 * charging points are indexed once in a grid, so a match costs one lookup per
 * route segment instead of one scan of the catalog.
 */
class TollRouteMatcher(tolls: List<Toll>) {

    private class IndexedPoint(val toll: Toll, val point: TollPoint)

    /** Closest approach of the route to one point, within one pass. */
    private class Approach(val along: Double, val offset: Double, val aligned: Boolean)

    private val grid = HashMap<Long, MutableList<IndexedPoint>>()

    init {
        tolls.forEach { toll ->
            toll.points.forEach { point ->
                val key = cell(row(point.latitude), column(point.longitude))
                grid.getOrPut(key) { ArrayList(2) } += IndexedPoint(toll, point)
            }
        }
    }

    /** Passes in travel order. The return leg is `match(route.reversed())`. */
    fun match(route: List<RoutePoint>): List<TollPass> {
        if (route.size < 2 || grid.isEmpty()) return emptyList()
        val approaches = HashMap<IndexedPoint, MutableList<Approach>>()
        var travelled = 0.0
        for (index in 0 until route.lastIndex) {
            val a = route[index]
            val b = route[index + 1]
            val length = EvRouteGeometry.distanceMeters(a.latitude, a.longitude, b.latitude, b.longitude)
            if (length <= 0.0) continue
            // Long straight segments are walked in pieces so each looks at few cells.
            val pieces = ceil(length / PIECE_METERS).toInt().coerceAtLeast(1)
            for (piece in 0 until pieces) {
                val from = piece.toDouble() / pieces
                val to = (piece + 1.0) / pieces
                collect(
                    aLat = a.latitude + (b.latitude - a.latitude) * from,
                    aLon = a.longitude + (b.longitude - a.longitude) * from,
                    bLat = a.latitude + (b.latitude - a.latitude) * to,
                    bLon = a.longitude + (b.longitude - a.longitude) * to,
                    start = travelled + length * from,
                    length = length / pieces,
                    into = approaches,
                )
            }
            travelled += length
        }
        return passes(approaches)
    }

    private fun collect(
        aLat: Double,
        aLon: Double,
        bLat: Double,
        bLon: Double,
        start: Double,
        length: Double,
        into: HashMap<IndexedPoint, MutableList<Approach>>,
    ) {
        val latPad = REACH_METERS / METERS_PER_DEGREE
        val lonPad = latPad / max(MIN_COSINE, cos(Math.toRadians(max(abs(aLat), abs(bLat)))))
        for (row in row(min(aLat, bLat) - latPad)..row(max(aLat, bLat) + latPad)) {
            for (column in column(min(aLon, bLon) - lonPad)..column(max(aLon, bLon) + lonPad)) {
                grid[cell(row, column)]?.forEach { indexed ->
                    approach(indexed.point, aLat, aLon, bLat, bLon, start, length)
                        ?.let { into.getOrPut(indexed) { ArrayList(4) } += it }
                }
            }
        }
    }

    private fun approach(
        point: TollPoint,
        aLat: Double,
        aLon: Double,
        bLat: Double,
        bLon: Double,
        start: Double,
        length: Double,
    ): Approach? {
        val lonScale = METERS_PER_DEGREE * cos(Math.toRadians(point.latitude))
        val ax = (aLon - point.longitude) * lonScale
        val ay = (aLat - point.latitude) * METERS_PER_DEGREE
        val dx = (bLon - aLon) * lonScale
        val dy = (bLat - aLat) * METERS_PER_DEGREE
        val squared = dx * dx + dy * dy
        val t = if (squared <= 0.0) 0.0 else ((-ax * dx - ay * dy) / squared).coerceIn(0.0, 1.0)
        val offset = hypot(ax + t * dx, ay + t * dy)
        if (offset > REACH_METERS) return null
        return Approach(start + t * length, offset, aligned(point.bearing, dx, dy))
    }

    private fun aligned(bearing: Int?, dx: Double, dy: Double): Boolean {
        if (bearing == null) return true
        val difference = abs(Math.toDegrees(atan2(dx, dy)) - bearing).mod(FULL_TURN)
        return min(difference, FULL_TURN - difference) <= MAX_BEARING_DIFFERENCE
    }

    private fun passes(approaches: Map<IndexedPoint, List<Approach>>): List<TollPass> {
        val hits = HashMap<Toll, MutableList<Double>>()
        approaches.forEach { (indexed, found) ->
            found.splitByGap(SAME_APPROACH_METERS) { it.along }.forEach { near ->
                // The bearing that counts is the one where the route is closest.
                val closest = near.minOf { it.offset }
                near.firstOrNull { it.aligned && it.offset <= closest + SAME_PLACE_METERS }
                    ?.let { hits.getOrPut(indexed.toll) { ArrayList(4) } += it.along }
            }
        }
        return hits.flatMap { (toll, alongs) ->
            alongs.sorted().splitByGap(SAME_PASS_METERS) { it }.map { TollPass(toll, it.first().toLong()) }
        }.sortedWith(compareBy({ it.alongMeters }, { it.toll.id }))
    }

    /** Splits a list ordered along the route where the vehicle left and came back. */
    private fun <T> List<T>.splitByGap(gapMeters: Double, along: (T) -> Double): List<List<T>> {
        val groups = ArrayList<MutableList<T>>()
        forEach { item ->
            val last = groups.lastOrNull()
            if (last == null || along(item) - along(last.last()) > gapMeters) {
                groups += mutableListOf(item)
            } else {
                last += item
            }
        }
        return groups
    }

    private fun row(latitude: Double) = floor(latitude / CELL_DEGREES).toInt()

    private fun column(longitude: Double) = floor(longitude / CELL_DEGREES).toInt()

    private fun cell(row: Int, column: Int): Long = (row.toLong() shl Int.SIZE_BITS) xor (column.toLong() and 0xFFFFFFFFL)

    private companion object {
        const val REACH_METERS = 60.0
        const val MAX_BEARING_DIFFERENCE = 60.0
        const val FULL_TURN = 360.0

        /** Joints of the polyline this close to the nearest point count as the same place. */
        const val SAME_PLACE_METERS = 5.0

        /** Coming back to one point after this much road is another approach, with its own bearing. */
        const val SAME_APPROACH_METERS = 1_000.0

        /** Points of one toll are up to 2.5 km apart (B-BR-ROAD-01); further than this is another pass. */
        const val SAME_PASS_METERS = 3_000.0
        const val CELL_DEGREES = 0.02
        const val PIECE_METERS = 2_000.0
        const val METERS_PER_DEGREE = 111_195.0
        const val MIN_COSINE = 0.05
    }
}
