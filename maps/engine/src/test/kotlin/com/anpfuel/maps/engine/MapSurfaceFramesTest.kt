package com.anpfuel.maps.engine

import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.currentTime
import kotlinx.coroutines.test.runTest
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

/** B-BR-MAP-SURFACE-02. The missing frame itself only shows on a device. */
@OptIn(ExperimentalCoroutinesApi::class)
class MapSurfaceFramesTest {
    @Test fun `a view that already has its surface asks for nothing`() = runTest {
        var frames = 0
        assertTrue(awaitMapSurface({ true }, { frames++ }))
        assertEquals(0, frames)
        assertEquals(0, currentTime)
    }

    @Test fun `frames are requested at once and stop when the surface exists`() = runTest {
        var frames = 0
        assertTrue(awaitMapSurface({ frames == 3 }, { frames++ }))
        assertEquals(3, frames)
        assertEquals(750, currentTime)
    }

    @Test fun `a surface that never comes ends the wait after ten seconds`() = runTest {
        var frames = 0
        assertFalse(awaitMapSurface({ false }, { frames++ }))
        assertEquals(40, frames)
        assertEquals(10_000, currentTime)
    }

    @Test fun `leaving the screen stops the requests and the count`() = runTest {
        var frames = 0
        var ended = false
        val waiting = launch { awaitMapSurface({ false }, { frames++ }); ended = true }
        advanceTimeBy(9_900)
        waiting.cancel()
        advanceTimeBy(60_000)
        assertEquals(40, frames)
        assertFalse(ended)
    }
}
