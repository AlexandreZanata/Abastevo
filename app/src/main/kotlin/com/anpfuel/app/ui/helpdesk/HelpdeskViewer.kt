package com.anpfuel.app.ui.helpdesk

import android.graphics.BitmapFactory
import android.widget.MediaController
import android.widget.VideoView
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.rememberTransformableState
import androidx.compose.foundation.gestures.transformable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.asPaddingValues
import androidx.compose.foundation.layout.calculateEndPadding
import androidx.compose.foundation.layout.calculateStartPadding
import androidx.compose.foundation.layout.displayCutout
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.systemBars
import androidx.compose.foundation.layout.union
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.luminance
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalLayoutDirection
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import androidx.compose.ui.viewinterop.AndroidView
import com.anpfuel.app.R
import com.anpfuel.app.capture.FullScreenDialogBars
import com.anpfuel.app.ui.components.LoadingState
import com.anpfuel.app.ui.designsystem.TextButton
import com.anpfuel.app.ui.theme.AbastevoSpacing
import com.anpfuel.app.ui.theme.LocalAbastevoChromeColors
import com.anpfuel.domain.helpdesk.HelpdeskFileKind
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

private const val SHOWN_SIDE = 2048
private const val MAX_ZOOM = 5f

/** A picture or a video of a report, shown inside the app from a private copy. */
@OptIn(ExperimentalLayoutApi::class)
@Composable
internal fun HelpdeskViewerDialog(
    viewing: HelpdeskViewing,
    onDismiss: () -> Unit,
    actions: @Composable () -> Unit = {},
) {
    // Edge to edge, as the enlarged photo of a capture: since Android 15 a window placed below the status
    // bar keeps the full height and loses its end, where the buttons are. The dialog window is not
    // given the insets of the bars, so they are measured in the activity's.
    val bars = WindowInsets.systemBars.union(WindowInsets.displayCutout).asPaddingValues()
    val background = MaterialTheme.colorScheme.background
    val direction = LocalLayoutDirection.current
    Dialog(
        onDismissRequest = onDismiss,
        properties = DialogProperties(usePlatformDefaultWidth = false, decorFitsSystemWindows = false),
    ) {
        FullScreenDialogBars(lightBottom = background.luminance() > 0.5f)
        Surface(modifier = Modifier.fillMaxSize(), color = background) {
            Column(
                modifier = Modifier
                    .background(LocalAbastevoChromeColors.current.container)
                    .padding(top = bars.calculateTopPadding())
                    .background(background)
                    .padding(
                        start = bars.calculateStartPadding(direction),
                        end = bars.calculateEndPadding(direction),
                        bottom = bars.calculateBottomPadding(),
                    ),
            ) {
                Box(modifier = Modifier.weight(1f).fillMaxWidth().clipToBounds(), contentAlignment = Alignment.Center) {
                    when {
                        viewing.failed -> Text(stringResource(R.string.helpdesk_viewer_failed))
                        viewing.path == null -> LoadingState()
                        viewing.kind == HelpdeskFileKind.PICTURE -> Picture(viewing.path)
                        else -> Video(viewing.path)
                    }
                }
                // Long names or large text take a second line instead of squeezing the last button.
                FlowRow(
                    modifier = Modifier.fillMaxWidth().padding(AbastevoSpacing.sm),
                    horizontalArrangement = Arrangement.spacedBy(AbastevoSpacing.sm),
                    verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.xs),
                ) {
                    TextButton(onClick = onDismiss) { Text(stringResource(R.string.helpdesk_viewer_close)) }
                    Box(modifier = Modifier.weight(1f))
                    actions()
                }
            }
        }
    }
}

@Composable
private fun Picture(path: String) {
    val bitmap by produceState<ImageBitmap?>(null, path) {
        value = withContext(Dispatchers.IO) { shownBitmap(path) }
    }
    var zoom by remember(path) { mutableFloatStateOf(1f) }
    var pan by remember(path) { mutableStateOf(Offset.Zero) }
    val gestures = rememberTransformableState { change, move, _ ->
        zoom = (zoom * change).coerceIn(1f, MAX_ZOOM)
        pan = if (zoom == 1f) Offset.Zero else pan + move
    }
    val shown = bitmap
    if (shown == null) {
        LoadingState()
    } else {
        Image(
            bitmap = shown,
            contentDescription = stringResource(R.string.helpdesk_picture),
            contentScale = ContentScale.Fit,
            modifier = Modifier
                .fillMaxSize()
                .transformable(gestures)
                .graphicsLayer(scaleX = zoom, scaleY = zoom, translationX = pan.x, translationY = pan.y),
        )
    }
}

private fun shownBitmap(path: String): ImageBitmap? {
    val bounds = BitmapFactory.Options().apply { inJustDecodeBounds = true }
    BitmapFactory.decodeFile(path, bounds)
    var sample = 1
    while (maxOf(bounds.outWidth, bounds.outHeight) / sample > SHOWN_SIDE) sample *= 2
    return BitmapFactory.decodeFile(path, BitmapFactory.Options().apply { inSampleSize = sample })?.asImageBitmap()
}

@Composable
private fun Video(path: String) {
    AndroidView(
        modifier = Modifier.fillMaxSize(),
        factory = { context ->
            VideoView(context).apply {
                setMediaController(MediaController(context).also { it.setAnchorView(this) })
                setVideoPath(path)
                setOnPreparedListener { start() }
            }
        },
        onRelease = { it.stopPlayback() },
    )
}
