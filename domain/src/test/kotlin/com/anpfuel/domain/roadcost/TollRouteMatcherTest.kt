package com.anpfuel.domain.roadcost

import com.anpfuel.domain.routing.RoutePoint
import kotlin.math.cos
import kotlin.math.sin
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

/** B-BR-ROAD-03. */
class TollRouteMatcherTest {
    /** Northbound along the -49 meridian; 0.01 degree of latitude is about 1,112 m. */
    private val north = line(-25.0 to -49.0, -24.8 to -49.0, steps = 200)

    @Test
    fun `a toll within sixty metres and along the bearing is on the route`() {
        val near = toll("near", points = listOf(at(-24.9, 50.0, bearing = 10)))
        val far = toll("far", points = listOf(at(-24.9, 75.0, bearing = 0)))

        assertEquals(listOf("near"), ids(listOf(near, far), north))
    }

    @Test
    fun `bearing further than sixty degrees does not match`() {
        val tolls = listOf(
            toll("aligned", points = listOf(at(-24.95, 5.0, bearing = 300))),
            toll("crossing", points = listOf(at(-24.90, 5.0, bearing = 90))),
            toll("opposite", points = listOf(at(-24.85, 5.0, bearing = 180))),
        )

        assertEquals(listOf("aligned"), ids(tolls, north))
        assertEquals(listOf("opposite"), ids(tolls, north.reversed()))
    }

    @Test
    fun `a point without bearing charges both directions`() {
        val tolls = listOf(toll("both", points = listOf(at(-24.9, 0.0, bearing = null))))

        assertEquals(listOf("both"), ids(tolls, north))
        assertEquals(listOf("both"), ids(tolls, north.reversed()))
    }

    @Test
    fun `several points of one toll are one pass and come in travel order`() {
        val tolls = listOf(
            toll("second", points = listOf(at(-24.85, 0.0, 0), at(-24.8497, 20.0, 5), at(-24.85, 30.0, 180))),
            toll("first", points = listOf(at(-24.95, 0.0, 0))),
        )

        assertEquals(listOf("first", "second"), ids(tolls, north))
        assertEquals(listOf("second"), ids(tolls, north.reversed()))
    }

    @Test
    fun `booths of one toll far apart on the same road are one pass`() {
        // B-BR-ROAD-01: a plaza being replaced by gantries can have both, 1.4 km apart here.
        val apart = 1_400 / 111_195.0
        val tolls = listOf(toll("one", points = listOf(at(-24.9, 0.0, 0), at(-24.9 + apart, 0.0, 0))))

        assertEquals(listOf("one"), ids(tolls, north))
    }

    @Test
    fun `turning back soon after a toll keeps the charge of the first direction`() {
        // The way back runs 10 m east, closer to the point, but against its bearing.
        val east = -49.0 + 10.0 / (111_195.0 * cos(Math.toRadians(-24.9)))
        val route = line(-24.92 to -49.0, -24.89 to -49.0, steps = 30) + line(-24.89 to east, -24.92 to east, steps = 30)
        val tolls = listOf(toll("north", points = listOf(at(-24.9, 10.0, 0))))

        assertEquals(listOf("north"), ids(tolls, route))
    }

    @Test
    fun `driving through the same toll again is a second pass`() {
        val there = line(-25.0 to -49.0, -24.8 to -49.0, steps = 50)
        val tolls = listOf(toll("both", points = listOf(at(-24.9, 0.0, 0), at(-24.9, 15.0, 180))))

        assertEquals(listOf("both", "both"), ids(tolls, there + there.reversed()))
    }

    @Test
    fun `a long straight segment still finds the toll in its middle`() {
        val sparse = listOf(RoutePoint(-25.0, -49.0, ""), RoutePoint(-23.0, -49.0, ""))
        val tolls = listOf(toll("middle", points = listOf(at(-24.0, 10.0, 0))))

        assertEquals(listOf("middle"), ids(tolls, sparse))
    }

    @Test
    fun `degenerate routes match nothing`() {
        val tolls = listOf(toll("both", points = listOf(at(-25.0, 0.0, null))))
        val point = RoutePoint(-25.0, -49.0, "")

        assertTrue(ids(tolls, emptyList()).isEmpty())
        assertTrue(ids(tolls, listOf(point)).isEmpty())
        assertTrue(ids(tolls, listOf(point, point)).isEmpty())
        assertTrue(ids(emptyList(), north).isEmpty())
    }

    @Test
    fun `a three thousand kilometre route against the whole catalog is fast`() {
        val route = ArrayList<RoutePoint>()
        repeat(60_000) { i ->
            val t = i / 60_000.0
            route += RoutePoint(-30.0 + 22.0 * t + 0.05 * sin(t * 90), -52.0 + 14.0 * t + 0.05 * cos(t * 70), "")
        }
        val tolls = (0 until 1_500).map { i ->
            val on = route[(i * 37) % route.size]
            val shift = if (i % 3 == 0) 0.0 else 0.5
            toll("t$i", points = List(6) { TollPoint(on.latitude + it * 0.0001 + shift, on.longitude, null) })
        }
        val matcher = TollRouteMatcher(tolls)
        matcher.match(route)

        val best = (1..5).minOf {
            val start = System.nanoTime()
            assertTrue(matcher.match(route).size >= 400)
            (System.nanoTime() - start) / 1_000_000
        }

        // Comparing every point with every plaza takes seconds. The bound leaves room for a busy build server.
        assertTrue(best < 500, "matching took $best ms")
    }

    private fun ids(tolls: List<Toll>, route: List<RoutePoint>) = TollRouteMatcher(tolls).match(route).map { it.toll.id }

    /** A point [offsetMeters] east of the -49 meridian. */
    private fun at(latitude: Double, offsetMeters: Double, bearing: Int?): TollPoint =
        TollPoint(latitude, -49.0 + offsetMeters / (111_195.0 * cos(Math.toRadians(latitude))), bearing)
}

internal fun line(from: Pair<Double, Double>, to: Pair<Double, Double>, steps: Int): List<RoutePoint> =
    (0..steps).map { i ->
        val t = i.toDouble() / steps
        RoutePoint(from.first + (to.first - from.first) * t, from.second + (to.second - from.second) * t, "")
    }
