package com.anpfuel.domain.games

import kotlin.math.abs

/** B-BR-GAME-07: the approved page of 2048 in units of a table 412 wide. Every y counts from the top of the title. */
object TilesTable {
    /** The part of the lettering. Without it everything below goes up by this height. */
    const val TITLE = 91f

    /** From the air above the line of instruction to the air below the tray. */
    const val BOARD = 484f

    const val LETTERING_Y = 51f
    const val LETTERING_HEIGHT = 50f
    const val LETTERING_SIZE = 46f
    const val LINE_Y = 103f
    const val LINE_SIZE = 17f

    /** The picture of the tray is as wide as the table and has the frame, the empty places and the shadow. */
    const val TRAY_PICTURE_Y = 157f
    const val TRAY_PICTURE_HEIGHT = 440f
    const val TRAY_X = 14f
    const val TRAY_Y = 169f
    const val TRAY_SIZE = 384f

    /** The picture of a plate is larger than its place of 91 units, because it has the shadow. */
    const val PLATE_SIZE = 98.6f
    const val NUMBER_RISE = 3f
    private const val PLACE = 91f
    private const val FIRST_PLATE = 10f - (PLATE_SIZE - PLACE) / 2

    /** How far a finger goes, anywhere on the table, before it is a move. */
    const val SHORTEST_SWIPE = 24f

    fun plateX(cell: Int): Float = TRAY_X + FIRST_PLATE + cell % TilesRules.SIDE * PLACE

    fun plateY(cell: Int): Float = TRAY_Y + FIRST_PLATE + cell / TilesRules.SIDE * PLACE

    fun numberSize(value: Int): Float = when {
        value < 100 -> 46f
        value < 1_000 -> 35f
        value < 10_000 -> 28f
        value < 100_000 -> 22f
        else -> 18f
    }

    /** The lettering has more air before a 1, so such a number goes a little to the left. */
    fun numberShift(value: Int): Float = if ("$value".startsWith("1")) -2.5f else -0.5f

    /** The move of a finger that went this far, or null while it is short or exactly diagonal. */
    fun swipe(dx: Float, dy: Float): TilesMove? = when {
        maxOf(abs(dx), abs(dy)) < SHORTEST_SWIPE || abs(dx) == abs(dy) -> null
        abs(dx) > abs(dy) -> if (dx > 0) TilesMove.RIGHT else TilesMove.LEFT
        else -> if (dy > 0) TilesMove.DOWN else TilesMove.UP
    }
}
