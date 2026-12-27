package com.anpfuel.domain.routing

import org.junit.jupiter.api.Test
import org.junit.jupiter.api.Assertions.*

class NavigationFixTest {
    private val now=100_000_000_000L
    private fun fix(age:Long=0, accuracy:Float=5f,lat:Double=-25.43,lon:Double=-49.27,time:Long=1)=NavigationFix(lat,lon,accuracy,time,now-age)
    @Test fun `only fresh finite accurate samples may advance route and speech`() {
        listOf(fix(age=15_000_000_001),fix(age=-1),fix(accuracy=50.001f),fix(accuracy=Float.NaN),fix(accuracy=0f),
            fix(lat=Double.NaN),fix(lon=181.0),fix(lat=91.0),fix(lon=Double.POSITIVE_INFINITY),fix(time=0)).forEach {
            assertFalse(NavigationFixPolicy.accepts(it,now))
        }
        assertTrue(NavigationFixPolicy.accepts(fix(age=15_000_000_000,accuracy=50f),now))
        assertTrue(NavigationFixPolicy.accepts(fix(),now))
    }
    @Test fun `diagnostic representation does not serialize private position`() {
        assertFalse(fix().toString().contains("25.43"))
    }

    @Test fun northAndAnUnavailableCourseAreDistinctForMatchingOnly() {
        val north = NavigationFix(0.0, 0.0, 5f, 1L, now, bearingDegrees = 0f, hasBearing = true)
        val missing = NavigationFix(0.0, 0.0, 5f, 1L, now)
        val east = NavigationFix(0.0, 0.0, 5f, 1L, now, bearingDegrees = 90f)
        assertEquals(0f, north.bearingDegrees)
        assertEquals(360.0, north.matchingCourseDegrees)
        assertEquals(0.0, missing.matchingCourseDegrees)
        assertEquals(90.0, east.matchingCourseDegrees)
        assertTrue(NavigationFixPolicy.acceptsGuidance(north, now, null))
    }

    @Test fun guidanceKeepsTheSamePhysicalBoundsWithOrWithoutNativeMatching() {
        fun sample(lon: Double, t: Long, speed: Float = 0f) =
            NavigationFix(0.0, lon, 5f, 1L, t, speedMetersPerSecond = speed)
        val previous = sample(0.0, now - 1_000_000_000L)
        assertTrue(NavigationFixPolicy.acceptsGuidance(sample(0.0, now, 90f), now, null))
        assertFalse(NavigationFixPolicy.acceptsGuidance(sample(0.0, now, 90.01f), now, null))
        assertFalse(NavigationFixPolicy.acceptsGuidance(previous, now, previous))
        assertFalse(NavigationFixPolicy.acceptsGuidance(sample(0.0, previous.elapsedRealtimeNanos - 1L), now, previous))
        assertTrue(NavigationFixPolicy.acceptsGuidance(sample(104 / 111195.0, now), now, previous))
        assertFalse(NavigationFixPolicy.acceptsGuidance(sample(106 / 111195.0, now), now, previous))
        val dateLine = sample(179.9999, previous.elapsedRealtimeNanos)
        assertTrue(NavigationFixPolicy.acceptsGuidance(sample(-179.9999, now), now, dateLine))
    }
}
