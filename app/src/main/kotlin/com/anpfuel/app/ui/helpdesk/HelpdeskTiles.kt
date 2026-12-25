package com.anpfuel.app.ui.helpdesk

import android.graphics.BitmapFactory
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxScope
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Close
import androidx.compose.material.icons.filled.PlayArrow
import androidx.compose.material.icons.outlined.Image as ImageIcon
import androidx.compose.material.icons.outlined.Videocam
import androidx.compose.material3.Icon
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.ReadOnlyComposable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.PathEffect
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.anpfuel.app.R
import com.anpfuel.domain.helpdesk.HelpdeskFile
import com.anpfuel.domain.helpdesk.HelpdeskFileKind
import com.anpfuel.domain.helpdesk.HelpdeskFileState
import com.anpfuel.domain.helpdesk.HelpdeskRules
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

private val TileShape = RoundedCornerShape(12.dp)

/** Tiles grow with large text, up to half as much again, so that the words in them are not broken. */
@Composable
@ReadOnlyComposable
private fun tileScale(): Float = LocalDensity.current.fontScale.coerceIn(1f, 1.5f)

/**
 * A file of a sent message. A ready picture shows its small copy; a recording a black tile with its
 * length; anything else, or a copy that did not come, a plain tile with the kind and the size. A tap on
 * a ready file opens the whole one.
 */
@Composable
internal fun HelpdeskFileTile(
    file: HelpdeskFile,
    load: suspend (HelpdeskFile) -> ByteArray?,
    onOpen: (HelpdeskFile) -> Unit,
    width: Dp,
    height: Dp,
    caption: Boolean,
) {
    val ready = file.state == HelpdeskFileState.READY
    val scale = tileScale()
    val kind = stringResource(kindText(file.kind))
    val size = if (file.bytes > 0) sizeText(file.bytes) else null
    val duration = if (file.durationMillis > 0) durationText(file.durationMillis) else null
    val state = fileStateText(file.state)?.let { stringResource(it) }
    val description = listOfNotNull(kind, size, duration, state).joinToString(" · ")
    var picture by remember(file.id) { mutableStateOf<ImageBitmap?>(null) }
    if (ready && file.kind == HelpdeskFileKind.PICTURE) {
        // The address changes on every read: the copy is asked again only while there is none.
        LaunchedEffect(file.id, file.thumbnailUrl) {
            if (picture == null) {
                picture = load(file)?.let { withContext(Dispatchers.Default) { decodeThumbnail(it) } }
            }
        }
    }
    val open = stringResource(R.string.helpdesk_view)
    Box(
        modifier = Modifier
            .size(width * scale, height * scale)
            .clip(TileShape)
            .then(if (ready) Modifier.clickable(onClickLabel = open, role = Role.Button) { onOpen(file) } else Modifier)
            .semantics(mergeDescendants = true) { contentDescription = description }
            .testTag("helpdesk-file-${file.id}"),
    ) {
        val shown = picture
        when {
            ready && file.kind == HelpdeskFileKind.RECORDING -> RecordingFace(duration.takeUnless { caption })
            ready && shown != null -> PictureFace(shown)
            else -> PlainFace(
                icon = if (file.kind == HelpdeskFileKind.PICTURE) Icons.Outlined.ImageIcon else Icons.Outlined.Videocam,
                first = state ?: kind,
                second = size,
            )
        }
        if (caption && ready) {
            TileCaption(listOfNotNull(kind, if (file.kind == HelpdeskFileKind.RECORDING) duration else size).joinToString(" · "))
        }
    }
}

/**
 * Room above and after a chosen file for the touch area of its cross, which so covers little more of
 * the file than the cross itself. The tiles beside it keep the same room above.
 */
internal val DRAFT_TILE_LIFT = 22.dp
private val DRAFT_TILE_END = 18.dp

/** A file chosen for the next message: its own copy, a way to take it out, and how far it got. */
@Composable
internal fun HelpdeskDraftTile(
    file: DraftFile,
    sending: Boolean,
    onView: () -> Unit,
    onRemove: () -> Unit,
    width: Dp,
    height: Dp,
    caption: Boolean,
) {
    val tileWidth = width * tileScale()
    val tileHeight = height * tileScale()
    val attachment = file.attachment
    val kind = stringResource(kindText(attachment.kind))
    val size = sizeText(attachment.bytes)
    val state = when (file.state) {
        DraftFileState.WAITING -> stringResource(R.string.helpdesk_file_waiting)
        DraftFileState.SENDING -> stringResource(R.string.helpdesk_file_sending, file.percent)
        DraftFileState.PROCESSING -> stringResource(R.string.helpdesk_file_processing)
        DraftFileState.SENT -> stringResource(R.string.helpdesk_file_sent)
        DraftFileState.REFUSED -> stringResource(R.string.helpdesk_file_refused)
    }
    val duration = if (attachment.durationMillis > 0) durationText(attachment.durationMillis) else null
    val picture by produceState<ImageBitmap?>(null, attachment.path) {
        if (attachment.kind == HelpdeskFileKind.PICTURE) value = withContext(Dispatchers.IO) { smallBitmap(attachment.path) }
    }
    // As wide as the tile, or as a word under it that is longer.
    Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
        Box(Modifier.size(tileWidth + DRAFT_TILE_END, tileHeight + DRAFT_TILE_LIFT)) {
            val description = listOf(kind, size, state).joinToString(" · ")
            val open = stringResource(R.string.helpdesk_view)
            Box(
                Modifier.align(Alignment.BottomStart).size(tileWidth, tileHeight).clip(TileShape)
                    .clickable(onClickLabel = open, role = Role.Button, onClick = onView)
                    .semantics(mergeDescendants = true) { contentDescription = description },
            ) {
                val shown = picture
                when {
                    attachment.kind == HelpdeskFileKind.RECORDING -> RecordingFace(duration.takeUnless { caption })
                    shown != null -> PictureFace(shown)
                    else -> PlainFace(Icons.Outlined.ImageIcon, kind, size)
                }
                if (caption) {
                    TileCaption(if (attachment.kind == HelpdeskFileKind.RECORDING) duration ?: size else size)
                }
            }
            RemoveMark(enabled = !sending, onRemove = onRemove)
        }
        if (file.state != DraftFileState.WAITING) {
            Text(
                state,
                style = MaterialTheme.typography.labelSmall,
                color = if (file.state == DraftFileState.REFUSED) MaterialTheme.colorScheme.error
                else MaterialTheme.colorScheme.onSurfaceVariant,
                textAlign = TextAlign.Center,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.widthIn(min = tileWidth),
            )
        }
        if (file.state == DraftFileState.SENDING) {
            LinearProgressIndicator(
                progress = { file.percent / 100f },
                modifier = Modifier.width(tileWidth),
                trackColor = Color.Transparent,
                gapSize = 0.dp,
                drawStopIndicator = {},
            )
        }
    }
}

/** The tile that adds a file or starts a recording; dashed in the Protocolo view. */
@Composable
internal fun HelpdeskActionTile(
    icon: ImageVector,
    label: String,
    enabled: Boolean,
    onClick: () -> Unit,
    width: Dp,
    height: Dp,
    dashed: Boolean,
    modifier: Modifier = Modifier,
) {
    val ink = if (enabled) MaterialTheme.colorScheme.onSurface else MaterialTheme.colorScheme.outline
    val scale = tileScale()
    Box(
        // Large text makes the tile taller and wider, so that its name is not cut.
        modifier = modifier
            .widthIn(min = width * scale)
            .heightIn(min = height * scale)
            .clip(TileShape)
            .background(MaterialTheme.colorScheme.surface)
            .then(
                if (dashed) {
                    Modifier.drawBehind {
                        drawRoundRect(
                            ink,
                            cornerRadius = CornerRadius(12.dp.toPx()),
                            style = Stroke(2.dp.toPx(), pathEffect = PathEffect.dashPathEffect(floatArrayOf(6.dp.toPx(), 4.dp.toPx()))),
                        )
                    }
                } else {
                    Modifier.border(BorderStroke(1.5.dp, ink), TileShape)
                },
            )
            .clickable(enabled = enabled, role = Role.Button, onClick = onClick),
        contentAlignment = Alignment.Center,
    ) {
        Column(Modifier.padding(horizontal = 2.dp, vertical = 4.dp), horizontalAlignment = Alignment.CenterHorizontally) {
            Icon(icon, contentDescription = null, tint = ink)
            Text(
                label,
                style = MaterialTheme.typography.labelSmall,
                color = ink,
                textAlign = TextAlign.Center,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
}

@Composable
private fun PictureFace(picture: ImageBitmap) {
    Image(
        bitmap = picture,
        contentDescription = null,
        contentScale = ContentScale.Crop,
        modifier = Modifier.fillMaxSize().border(1.dp, MaterialTheme.colorScheme.outline, TileShape),
    )
}

/** Recordings have no small copy: black, the play mark and the length. */
@Composable
private fun BoxScope.RecordingFace(duration: String?) {
    Box(
        Modifier.fillMaxSize().background(Color.Black).border(1.dp, Color.White, TileShape),
        contentAlignment = Alignment.Center,
    ) {
        Box(Modifier.size(32.dp).clip(CircleShape).background(Color.White), contentAlignment = Alignment.Center) {
            Icon(Icons.Filled.PlayArrow, contentDescription = null, tint = Color.Black)
        }
    }
    if (duration != null) TileCaption(duration)
}

@Composable
private fun PlainFace(icon: ImageVector, first: String, second: String?) {
    Column(
        modifier = Modifier
            .fillMaxSize()
            .background(MaterialTheme.colorScheme.surface)
            .border(1.dp, MaterialTheme.colorScheme.outline, TileShape)
            .padding(4.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.Center,
    ) {
        Icon(icon, contentDescription = null, tint = MaterialTheme.colorScheme.onSurface, modifier = Modifier.size(20.dp))
        listOfNotNull(first, second).forEach {
            Text(
                it,
                style = MaterialTheme.typography.labelSmall,
                color = MaterialTheme.colorScheme.onSurface,
                textAlign = TextAlign.Center,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
}

@Composable
private fun BoxScope.TileCaption(text: String) {
    Text(
        text,
        style = MaterialTheme.typography.labelSmall,
        color = Color.White,
        maxLines = 1,
        overflow = TextOverflow.Ellipsis,
        modifier = Modifier
            .align(Alignment.BottomStart)
            .padding(4.dp)
            .clip(RoundedCornerShape(6.dp))
            .background(Color.Black)
            .padding(horizontal = 5.dp),
    )
}

/** A small black cross with a full-size touch area in the corner of a chosen file. */
@Composable
private fun BoxScope.RemoveMark(enabled: Boolean, onRemove: () -> Unit) {
    val label = stringResource(R.string.helpdesk_remove)
    Box(
        modifier = Modifier
            .align(Alignment.TopEnd)
            .size(48.dp)
            .clickable(enabled = enabled, role = Role.Button, onClick = onRemove)
            .semantics { contentDescription = label },
        contentAlignment = Alignment.TopEnd,
    ) {
        if (enabled) {
            Box(
                Modifier.padding(top = DRAFT_TILE_LIFT + 4.dp, end = DRAFT_TILE_END + 4.dp).size(22.dp).clip(CircleShape)
                    .background(Color.Black)
                    .border(1.dp, Color.White, CircleShape),
                contentAlignment = Alignment.Center,
            ) {
                Icon(Icons.Filled.Close, contentDescription = null, tint = Color.White, modifier = Modifier.size(14.dp))
            }
        }
    }
}

/** A downloaded small copy; anything larger than the contract promises is not decoded. */
private fun decodeThumbnail(bytes: ByteArray): ImageBitmap? {
    val bounds = BitmapFactory.Options().apply { inJustDecodeBounds = true }
    BitmapFactory.decodeByteArray(bytes, 0, bytes.size, bounds)
    if (maxOf(bounds.outWidth, bounds.outHeight) !in 1..2 * HelpdeskRules.MAX_THUMBNAIL_SIDE) return null
    return BitmapFactory.decodeByteArray(bytes, 0, bytes.size)?.asImageBitmap()
}

/** The chosen picture, sampled down to tile size. */
private fun smallBitmap(path: String): ImageBitmap? {
    val bounds = BitmapFactory.Options().apply { inJustDecodeBounds = true }
    BitmapFactory.decodeFile(path, bounds)
    var sample = 1
    while (maxOf(bounds.outWidth, bounds.outHeight) / sample > 2 * HelpdeskRules.MAX_THUMBNAIL_SIDE) sample *= 2
    return BitmapFactory.decodeFile(path, BitmapFactory.Options().apply { inSampleSize = sample })?.asImageBitmap()
}
