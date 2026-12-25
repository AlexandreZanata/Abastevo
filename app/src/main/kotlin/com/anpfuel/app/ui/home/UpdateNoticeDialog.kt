package com.anpfuel.app.ui.home

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.systemBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.AutoAwesome
import androidx.compose.material.icons.filled.EvStation
import androidx.compose.material.icons.filled.FileDownload
import androidx.compose.material.icons.filled.Groups
import androidx.compose.material.icons.filled.LocalGasStation
import androidx.compose.material.icons.filled.Map
import androidx.compose.material.icons.filled.Savings
import androidx.compose.material.icons.filled.Toll
import androidx.compose.material.icons.filled.WbCloudy
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import com.anpfuel.app.R
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.OutlinedButton
import com.anpfuel.app.ui.designsystem.fitsDialogWindow
import com.anpfuel.domain.rule.UpdateHighlight
import com.anpfuel.domain.rule.UpdateHighlightIcon
import com.anpfuel.domain.rule.UpdateNotice
import kotlin.math.sin

/** B-BR-UPDATE-01: a newer version is out. Closing it is always possible and never blocks the app. */
@Composable
internal fun UpdateNoticeDialog(
    notice: UpdateNotice,
    languageTag: String,
    onUpdate: () -> Unit,
    onLater: () -> Unit,
) {
    Dialog(onDismissRequest = onLater, properties = DialogProperties(usePlatformDefaultWidth = false)) {
        Box(Modifier.fitsDialogWindow()) { UpdateNoticeCard(notice, languageTag, onUpdate, onLater) }
    }
}

@Composable
internal fun UpdateNoticeCard(
    notice: UpdateNotice,
    languageTag: String,
    onUpdate: () -> Unit,
    onLater: () -> Unit,
) {
    BoxWithConstraints(
        modifier = Modifier
            .systemBarsPadding()
            .padding(horizontal = 24.dp, vertical = 16.dp)
            .widthIn(max = 400.dp),
        contentAlignment = Alignment.TopCenter,
    ) {
        // On a short window, or with large text, the words matter more than the picture.
        val showArt = maxHeight >= MIN_HEIGHT_FOR_ART * LocalDensity.current.fontScale.coerceAtLeast(1f)
        val panelHeight = maxWidth * PANEL_RATIO
        val artHeight = maxWidth * ART_RATIO
        Surface(
            modifier = Modifier
                .fillMaxWidth()
                .padding(top = if (showArt) artHeight - panelHeight else 0.dp)
                .testTag("update-notice"),
            shape = MaterialTheme.shapes.extraLarge,
        ) {
            Column {
                if (showArt) ArtPanel(panelHeight)
                Column(
                    modifier = Modifier
                        .weight(1f, fill = false)
                        .verticalScroll(rememberScrollState())
                        .padding(start = 22.dp, end = 22.dp, top = 20.dp),
                    verticalArrangement = Arrangement.spacedBy(16.dp),
                ) {
                    Heading(notice)
                    Highlights(notice.highlights, languageTag)
                }
                Column(
                    modifier = Modifier.padding(start = 22.dp, end = 22.dp, top = 16.dp, bottom = 18.dp),
                    verticalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    Button(onClick = onUpdate, modifier = Modifier.fillMaxWidth().testTag("update-notice-action")) {
                        Icon(Icons.Filled.FileDownload, contentDescription = null, modifier = Modifier.size(20.dp))
                        Spacer(Modifier.width(8.dp))
                        Text(stringResource(R.string.update_notice_action))
                    }
                    OutlinedButton(onClick = onLater, modifier = Modifier.fillMaxWidth().testTag("update-notice-later")) {
                        Text(stringResource(R.string.update_notice_later))
                    }
                }
            }
        }
        if (showArt) {
            Image(
                painter = painterResource(R.drawable.update_notice_phone),
                contentDescription = null,
                contentScale = ContentScale.FillWidth,
                modifier = Modifier.fillMaxWidth().height(artHeight),
            )
        }
    }
}

@Composable
private fun Heading(notice: UpdateNotice) {
    Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
        notice.versionName?.let {
            Text(
                text = stringResource(R.string.update_notice_version, it),
                style = MaterialTheme.typography.labelMedium.copy(fontWeight = FontWeight.Bold),
                color = MaterialTheme.colorScheme.secondary,
            )
        }
        Text(
            text = stringResource(R.string.update_notice_title),
            style = MaterialTheme.typography.headlineSmall.copy(fontWeight = FontWeight.ExtraBold),
            modifier = Modifier.semantics { heading() },
        )
    }
}

@Composable
private fun Highlights(highlights: List<UpdateHighlight>, languageTag: String) {
    // A language still without its text falls back to English, as the string resources do.
    val rows = highlights.mapNotNull { item -> (item.text[languageTag] ?: item.text["en"])?.let { item.icon to it } }
    if (rows.isEmpty()) {
        Text(stringResource(R.string.update_notice_body), style = MaterialTheme.typography.bodyMedium)
        return
    }
    Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
        rows.forEach { (icon, text) ->
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                Box(
                    modifier = Modifier
                        .size(34.dp)
                        .background(MaterialTheme.colorScheme.secondaryContainer, RoundedCornerShape(10.dp)),
                    contentAlignment = Alignment.Center,
                ) {
                    Icon(
                        imageVector = icon.vector(),
                        contentDescription = null,
                        tint = MaterialTheme.colorScheme.secondary,
                        modifier = Modifier.size(19.dp),
                    )
                }
                Text(text, style = MaterialTheme.typography.bodyMedium)
            }
        }
    }
}

private fun UpdateHighlightIcon.vector(): ImageVector = when (this) {
    UpdateHighlightIcon.FUEL -> Icons.Filled.LocalGasStation
    UpdateHighlightIcon.TOLL -> Icons.Filled.Toll
    UpdateHighlightIcon.WEATHER -> Icons.Filled.WbCloudy
    UpdateHighlightIcon.MAP -> Icons.Filled.Map
    UpdateHighlightIcon.CHARGING -> Icons.Filled.EvStation
    UpdateHighlightIcon.COMMUNITY -> Icons.Filled.Groups
    UpdateHighlightIcon.SAVINGS -> Icons.Filled.Savings
    UpdateHighlightIcon.OTHER -> Icons.Filled.AutoAwesome
}

/** Green field with contour lines behind the phone; the same in both themes, like the picture. */
@Composable
private fun ArtPanel(height: Dp) {
    Canvas(Modifier.fillMaxWidth().height(height).clipToBounds()) {
        drawRect(
            Brush.radialGradient(
                0f to PanelGlow,
                0.48f to PanelMiddle,
                1f to PanelEdge,
                center = Offset(size.width * 0.42f, size.height * 0.6f),
                radius = size.width * 0.8f,
            ),
        )
        val step = 12.dp.toPx()
        repeat(CONTOURS) { line ->
            val x = size.width * line / (CONTOURS - 1)
            val path = Path()
            var y = 0f
            while (y <= size.height + step) {
                val z = y / density
                val bend = (13 * sin(z / 44 + line * 0.55f) + 7 * sin(z / 21 + line * 1.3f)).dp.toPx()
                if (y == 0f) path.moveTo(x + bend, y) else path.lineTo(x + bend, y)
                y += step
            }
            drawPath(path, PanelLine, style = Stroke(1.dp.toPx()))
        }
    }
}

private val PanelGlow = Color(0xFF14804F)
private val PanelMiddle = Color(0xFF0B4A2E)
private val PanelEdge = Color(0xFF04200F)
private val PanelLine = Color(0x2B52F999)

private const val CONTOURS = 13

/** The picture is 1080 × 739 and stands on the bottom edge of the green panel, rising above the card. */
private const val ART_RATIO = 739f / 1080f
private const val PANEL_RATIO = 0.57f
private val MIN_HEIGHT_FOR_ART = 560.dp
