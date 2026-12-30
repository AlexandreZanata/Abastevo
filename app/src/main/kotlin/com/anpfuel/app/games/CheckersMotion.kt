package com.anpfuel.app.games

import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.FastOutSlowInEasing
import androidx.compose.animation.core.LinearEasing
import androidx.compose.animation.core.tween
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.lerp
import com.anpfuel.domain.games.CheckersPiece
import com.anpfuel.domain.games.CheckersTable

/**
 * A piece on its way over [squares]. When it is there, the [taken] pieces fade and a man that [became] a king gets its
 * crown. The game is already the new one; only the drawing reads the time.
 */
internal class CheckersSlide(
    val squares: List<Int>,
    val piece: CheckersPiece,
    val became: CheckersPiece = piece,
    val taken: Map<Int, CheckersPiece> = emptyMap(),
) {
    private val hops = squares.size - 1
    private val walk = (hops * HOP_MILLIS).coerceAtMost(LONGEST_MILLIS)
    private val whole = walk + if (taken.isEmpty() && became == piece) 0 else FADE_MILLIS
    private val time = Animatable(0f)

    suspend fun run() {
        time.animateTo(whole.toFloat(), tween(whole, easing = LinearEasing))
    }

    /** The middle of the piece, in units of the table. */
    val place: Offset
        get() {
            val way = time.value / walk * hops
            val hop = way.toInt().coerceAtMost(hops - 1)
            return lerp(center(squares[hop]), center(squares[hop + 1]), FastOutSlowInEasing.transform((way - hop).coerceAtMost(1f)))
        }

    /** 0 while the piece walks, then up to 1. */
    val end: Float get() = ((time.value - walk) / FADE_MILLIS).coerceIn(0f, 1f)

    private companion object {
        const val HOP_MILLIS = 200

        /** The whole motion ends before the phone answers. */
        const val LONGEST_MILLIS = 440
        const val FADE_MILLIS = 140
    }
}

internal fun center(square: Int) = Offset(CheckersTable.centerX(square), CheckersTable.centerY(square))
