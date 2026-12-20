package com.anpfuel.app.ui.theme

import androidx.compose.runtime.Composable
import androidx.compose.runtime.ReadOnlyComposable
import androidx.compose.ui.graphics.Color

/** The company surface and its inverted action share the neutral chrome palette. */
data class AbastevoBusinessColors(
    val container: Color,
    val content: Color,
    val contentMuted: Color,
    val action: Color,
    val onAction: Color,
)

internal object AbastevoBusiness {
    val Light = AbastevoBusinessColors(
        container = AbastevoChrome.Light.container,
        content = AbastevoChrome.Light.content,
        contentMuted = AbastevoChrome.Light.contentMuted,
        action = AbastevoChrome.Light.selected,
        onAction = AbastevoChrome.Light.onSelected,
    )

    val Dark = Light.copy(container = EnergiaDarkTokens.SurfaceBright)
}

/** Business card colors for the current theme. */
val abastevoBusinessColors: AbastevoBusinessColors
    @Composable
    @ReadOnlyComposable
    get() = if (LocalAnpDarkTheme.current) AbastevoBusiness.Dark else AbastevoBusiness.Light
