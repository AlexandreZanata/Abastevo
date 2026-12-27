package com.anpfuel.maps.engine

import com.anpfuel.domain.routing.NavigationFix
import org.junit.jupiter.api.Assertions.*
import org.junit.jupiter.api.Test

class DriveCameraTest {
    @Test fun aLateOverviewCannotStrandGuidanceAtCountryScale() {
        val camera = DriveCamera()
        val frame = MapCamera(1.0, 1.0, 17)
        assertTrue(camera.update(frame, 16))
        assertFalse(camera.update(frame, 17))
        assertTrue(camera.update(frame, 6))
        assertFalse(camera.update(frame, 17))
        assertTrue(camera.update(frame.copy(zoom = 15), 17))
        camera.manual()
        val moved = frame.copy(longitude = 1.01)
        assertFalse(camera.update(moved, 6))
        assertSame(moved, camera.latest)
        camera.recenter()
        assertTrue(camera.update(moved, 6))
        camera.clear()
        assertNull(camera.latest)
        assertTrue(camera.update(frame, 17))
    }

    @Test fun drivingBesideTheLineKeepsTheZoomOfTheSpeed() {
        val fix = NavigationFix(1.0, 2.0, 5f, 1L, 1L)
        fun road(zoom: Int) = RoadGuidance(DoubleArray(15).also { it[9] = 3.0; it[10] = 4.0; it[11] = zoom.toDouble() })
        val camera = DriveCamera()
        assertTrue(camera.update(guidanceFrame(fix, road(17), onRoad = true), 17))
        for (onRoad in listOf(false, true, false, true)) {
            val frame = guidanceFrame(fix, road(17), onRoad)
            assertEquals(if (onRoad) MapCamera(3.0, 4.0, 17) else MapCamera(1.0, 2.0, 17), frame)
            assertFalse(camera.update(frame, 17))
        }
        // A new speed changes the zoom away from the line too.
        assertTrue(camera.update(guidanceFrame(fix, road(15), onRoad = false), 17))
        assertEquals(MapCamera(1.0, 2.0, 16), guidanceFrame(fix, null, onRoad = false))
    }

    @Test fun staleFramesAreDiscardedWithoutTakingBackManualCameraControl() {
        val camera = DriveCamera()
        val frame = MapCamera(1.0, 1.0, 17)
        camera.update(frame, 17)
        camera.manual()
        camera.invalidate()
        assertNull(camera.latest)
        assertFalse(camera.update(frame, 6))
        camera.recenter()
        camera.invalidate()
        assertTrue(camera.update(frame, 17))
    }
}
