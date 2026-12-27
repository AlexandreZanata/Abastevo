package com.anpfuel.maps.engine

import kotlinx.coroutines.delay

private const val FRAME_REQUESTS = 40
private const val FRAME_REQUEST_INTERVAL_MS = 250L

/**
 * B-BR-MAP-SURFACE-02. A SurfaceView gets its surface just before a frame is drawn, and nothing else
 * may ask for one. Requests frames until [hasSurface]; false when 10 seconds of them brought none.
 */
internal suspend fun awaitMapSurface(hasSurface: () -> Boolean, requestFrame: () -> Unit): Boolean {
    repeat(FRAME_REQUESTS) {
        if (hasSurface()) return true
        requestFrame()
        delay(FRAME_REQUEST_INTERVAL_MS)
    }
    return hasSurface()
}
