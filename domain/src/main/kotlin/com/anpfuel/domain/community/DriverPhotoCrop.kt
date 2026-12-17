package com.anpfuel.domain.community

import kotlin.math.roundToInt

/**
 * B-BR-DRIVER-PHOTO-05: the square the owner keeps from an upright image.
 *
 * [panX] and [panY] place the square's centre relative to the image centre, as a fraction of the
 * travel each axis allows. A frame stays valid at every zoom and for every image size, so the
 * screen and the encoder read the same square from the same values.
 */
data class DriverPhotoCrop(val zoom: Float = 1f, val panX: Float = 0f, val panY: Float = 0f) {
    init {
        require(zoom in 1f..MAX_ZOOM) { "drivers.crop-zoom" }
        require(panX in -1f..1f && panY in -1f..1f) { "drivers.crop-pan" }
    }

    /** Multiplies the zoom by a pinch [factor]. A factor that is not a finite positive number changes nothing. */
    fun zoomed(factor: Float, width: Int, height: Int): DriverPhotoCrop =
        if (!factor.isFinite() || factor <= 0f) this else zoomTo(zoom * factor, width, height)

    fun zoomTo(value: Float, width: Int, height: Int): DriverPhotoCrop =
        if (!value.isFinite()) this else copy(zoom = value.coerceIn(1f, maxZoom(width, height)))

    /** Follows a drag of ([dx], [dy]) pixels on a square viewport [viewport] pixels wide. */
    fun dragged(dx: Float, dy: Float, width: Int, height: Int, viewport: Float): DriverPhotoCrop {
        if (!dx.isFinite() || !dy.isFinite() || !viewport.isFinite() || viewport <= 0f) return this
        val side = side(width, height)
        val imagePerScreen = side / viewport
        fun moved(pan: Float, delta: Float, extent: Int): Float {
            val travel = (extent - side) / 2f
            // Moving the image right shows more of its left side.
            return if (travel <= 0f) 0f else (pan - delta * imagePerScreen / travel).coerceIn(-1f, 1f)
        }
        return copy(panX = moved(panX, dx, width), panY = moved(panY, dy, height))
    }

    /** The framed square in whole pixels of a [width] × [height] image. */
    fun pixels(width: Int, height: Int): PixelSquare {
        val side = side(width, height).roundToInt().coerceIn(1, minOf(width, height))
        val left = ((width - side) / 2f * (1f + panX)).roundToInt().coerceIn(0, width - side)
        val top = ((height - side) / 2f * (1f + panY)).roundToInt().coerceIn(0, height - side)
        return PixelSquare(left, top, side)
    }

    private fun side(width: Int, height: Int): Float = minOf(width, height) / zoom.coerceAtMost(maxZoom(width, height))

    companion object {
        const val MAX_ZOOM = 4f
        const val MIN_SIDE = 128

        /** The deepest zoom that still frames [MIN_SIDE] source pixels per side, never below 1. */
        fun maxZoom(width: Int, height: Int): Float {
            require(width > 0 && height > 0) { "drivers.crop-image" }
            return (minOf(width, height) / MIN_SIDE.toFloat()).coerceIn(1f, MAX_ZOOM)
        }
    }
}

data class PixelSquare(val left: Int, val top: Int, val side: Int)
