package com.anpfuel.app.ui.map

import androidx.compose.ui.unit.IntRect
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Test

class DrivingViewportTest {
    @Test fun shortLandscapeWithCutoutKeepsTheEntireMapBesideGuidance() {
        assertEquals(
            IntRect(292, 32, 640, 232),
            drivingViewport(IntRect(32, 24, 640, 296), 8, 160, 56, 94, 15, 240, false),
        )
    }

    @Test fun leadingPanelMirrorsWithoutMirroringTheMapOrIgnoringInsets() {
        assertEquals(
            IntRect(0, 32, 348, 232),
            drivingViewport(IntRect(0, 24, 608, 296), 8, 160, 56, 94, 15, 240, true),
        )
    }

    @Test fun theRendererOnlySeesMeasuredAndLargeEnoughRectangles() {
        val safe = IntRect(10, 20, 390, 450)
        assertNull(drivingViewport(safe, 8, 0, 56, 94, 15, 0, false))
        assertNull(drivingViewport(safe, 8, 160, 0, 94, 15, 0, false))
        assertNull(drivingViewport(safe, 8, 160, 56, 0, 15, 0, false))
        assertNull(drivingViewport(safe, 8, 160, 56, 135, 15, 0, false))
        assertNull(drivingViewport(safe, 8, 160, 56, 94, 15, 261, false))
    }

    @Test fun portraitPreservesClearanceForTheCarAndScalesLookAheadWithZoom() {
        val safe = IntRect(12, 40, 732, 1480)
        assertEquals(IntRect(12, 306, 732, 1056), drivingViewport(safe, 16, 250, 108, 300, 15, 0, false))
        assertEquals(IntRect(12, 306, 732, 981), drivingViewport(safe, 16, 250, 108, 300, 18, 0, false))
    }

    @Test fun aMeasuredTinyWindowClearsTheOldFrameWithoutPublishingPartialBounds() {
        val safe = IntRect(20, 24, 340, 300)
        assertEquals(safe, measuredDrivingViewport(safe, 8, 120, 56, 115, 16, 0, false))
        assertNull(measuredDrivingViewport(safe, 8, 0, 56, 115, 16, 0, false))
        assertNull(measuredDrivingViewport(IntRect(0, 0, 99, 300), 8, 120, 56, 115, 16, 0, false))
        assertEquals(IntRect(20, 72, 340, 180), measuredDrivingViewport(safe, 8, 40, 56, 56, 15, 0, false))
    }
}
