package com.anpfuel.maps.engine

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
}
