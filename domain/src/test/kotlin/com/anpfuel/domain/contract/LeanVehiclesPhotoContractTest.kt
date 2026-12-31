package com.anpfuel.domain.contract

import com.anpfuel.domain.community.DriverPhotoCrop
import org.junit.jupiter.api.Test

/** The square of a profile photo against Rules/VehiclesPhoto.lean, which counts zoom and place in 1/128. */
class LeanVehiclesPhotoContractTest {
    @Test
    fun theSquareThatTheOwnerKeeps() = LeanContract.replay("vehicles/photo-crop") { input ->
        fun number(name: String) = (input[name] as Long).toInt()
        val width = number("width")
        val height = number("height")
        val chosen = DriverPhotoCrop(number("zoom") / 128f, number("x") / 128f, number("y") / 128f)
        val frame = if (input["asked"] == null) chosen else chosen.zoomTo(number("asked") / 128f, width, height)
        val square = frame.pixels(width, height)
        mapOf(
            "zoom" to (frame.zoom * 128f).toLong(), "left" to square.left.toLong(), "top" to square.top.toLong(),
            "side" to square.side.toLong(),
        )
    }
}
