package com.anpfuel.app.ui.designsystem

import android.os.Build
import android.view.WindowInsets
import android.view.WindowManager
import androidx.compose.foundation.layout.sizeIn
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.unit.DpSize

/**
 * For the content of a dialog that sets `usePlatformDefaultWidth = false` and leaves the system bars to
 * its window. Compose 1.7 sizes such content by the whole screen, which since Android 15 includes the
 * system bars, while the window stays between them and cuts what passes: the bottom buttons, or the end
 * of the row beside a phone lying down. This keeps the content as large as the window can be. Before
 * Android 15 the two already agree.
 */
@Composable
fun Modifier.fitsDialogWindow(): Modifier {
    if (Build.VERSION.SDK_INT < Build.VERSION_CODES.VANILLA_ICE_CREAM) return this
    val context = LocalContext.current
    val configuration = LocalConfiguration.current
    val density = LocalDensity.current
    // Asked of the window manager: inside another dialog the composition sees no insets.
    val between = remember(context, configuration, density) {
        val screen = context.getSystemService(WindowManager::class.java).currentWindowMetrics
        val bars = screen.windowInsets.getInsetsIgnoringVisibility(
            WindowInsets.Type.systemBars() or WindowInsets.Type.displayCutout(),
        )
        with(density) {
            DpSize(
                (screen.bounds.width() - bars.left - bars.right).toDp(),
                (screen.bounds.height() - bars.top - bars.bottom).toDp(),
            )
        }
    }
    return sizeIn(maxWidth = between.width, maxHeight = between.height)
}
