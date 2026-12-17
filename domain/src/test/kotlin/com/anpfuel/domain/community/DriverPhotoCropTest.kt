package com.anpfuel.domain.community

import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertSame
import org.junit.jupiter.api.Assertions.assertThrows
import org.junit.jupiter.api.Test

class DriverPhotoCropTest {
    @Test
    fun theFirstFrameIsTheLargestCentredSquare() {
        assertEquals(PixelSquare(100, 0, 600), DriverPhotoCrop().pixels(800, 600))
        assertEquals(PixelSquare(0, 150, 600), DriverPhotoCrop().pixels(600, 900))
        assertEquals(PixelSquare(0, 0, 300), DriverPhotoCrop().pixels(300, 300))
    }

    @Test
    fun panReachesEachEdgeAtEveryZoom() {
        assertEquals(PixelSquare(200, 0, 600), DriverPhotoCrop(panX = 1f).pixels(800, 600))
        assertEquals(PixelSquare(0, 0, 600), DriverPhotoCrop(panX = -1f).pixels(800, 600))
        assertEquals(PixelSquare(500, 300, 300), DriverPhotoCrop(zoom = 2f, panX = 1f, panY = 1f).pixels(800, 600))
        assertEquals(PixelSquare(0, 0, 300), DriverPhotoCrop(zoom = 2f, panX = -1f, panY = -1f).pixels(800, 600))
    }

    @Test
    fun aDragMovesTheImageWithTheFingerAndStopsAtTheEdge() {
        // A 400 px viewport shows 600 image pixels: 1 px of drag is 1.5 image pixels.
        val right = DriverPhotoCrop().dragged(40f, 0f, 800, 600, 400f)
        assertEquals(-0.6f, right.panX, 1e-5f)
        assertEquals(PixelSquare(40, 0, 600), right.pixels(800, 600))
        assertEquals(-1f, right.dragged(400f, 0f, 800, 600, 400f).panX)
        // The landscape frame already spans the full height, so a vertical drag is ignored.
        assertEquals(0f, DriverPhotoCrop().dragged(0f, 90f, 800, 600, 400f).panY)
        val zoomed = DriverPhotoCrop(zoom = 2f).dragged(0f, -100f, 800, 600, 400f)
        assertEquals(0.5f, zoomed.panY, 1e-5f)
    }

    @Test
    fun zoomStaysBetweenTheWholeSquareAndTheSmallestReadableSquare() {
        assertEquals(4f, DriverPhotoCrop().zoomed(10f, 2048, 1536).zoom)
        assertEquals(1f, DriverPhotoCrop(zoom = 2f).zoomed(0.1f, 2048, 1536).zoom)
        assertEquals(2f, DriverPhotoCrop().zoomed(3f, 400, 256).zoom)
        assertEquals(1f, DriverPhotoCrop().zoomed(3f, 100, 90).zoom)
        assertEquals(2.5f, DriverPhotoCrop().zoomTo(2.5f, 2048, 1536).zoom)
        val unchanged = DriverPhotoCrop(zoom = 2f)
        assertSame(unchanged, unchanged.zoomed(Float.NaN, 800, 600))
        assertSame(unchanged, unchanged.zoomed(0f, 800, 600))
        // A frame kept from a larger image never cuts fewer than 128 pixels from a smaller one.
        assertEquals(PixelSquare(36, 0, 128), DriverPhotoCrop(zoom = 4f).pixels(200, 128))
    }

    @Test
    fun outOfRangeFramesAreRejected() {
        assertThrows(IllegalArgumentException::class.java) { DriverPhotoCrop(zoom = 0.5f) }
        assertThrows(IllegalArgumentException::class.java) { DriverPhotoCrop(zoom = 5f) }
        assertThrows(IllegalArgumentException::class.java) { DriverPhotoCrop(panX = 1.5f) }
        assertThrows(IllegalArgumentException::class.java) { DriverPhotoCrop(panY = Float.NaN) }
        assertThrows(IllegalArgumentException::class.java) { DriverPhotoCrop().pixels(0, 10) }
    }
}
