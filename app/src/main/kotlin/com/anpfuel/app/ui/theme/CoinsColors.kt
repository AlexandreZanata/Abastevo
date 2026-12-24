package com.anpfuel.app.ui.theme

import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.ui.graphics.Color

/**
 * Fixed gold of Abastevo Coins. The coin itself is a drawing with its own
 * colors; these are only the progress bar and the coins that wait.
 */
@Immutable
data class CoinsPalette(
    /** Fill of the progress to the next exchange. The number beside it says the same. */
    val progress: Color,
    /** Text and icon of coins that are not in the balance yet, on a card. */
    val pending: Color,
    /** The same on the black balance card. */
    val pendingOnBlack: Color,
)

object CoinsColors {
    internal val Light = CoinsPalette(Color(0xFFE8A622), Color(0xFF8A5A00), Color(0xFFF7C545))
    internal val Dark = CoinsPalette(Color(0xFFE8A622), Color(0xFFF5C56B), Color(0xFFF7C545))

    fun palette(darkTheme: Boolean): CoinsPalette = if (darkTheme) Dark else Light

    @Composable
    fun current(): CoinsPalette = palette(LocalAnpDarkTheme.current)
}
