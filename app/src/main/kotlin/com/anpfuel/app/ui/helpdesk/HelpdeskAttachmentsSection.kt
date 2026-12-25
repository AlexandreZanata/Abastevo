@file:OptIn(ExperimentalLayoutApi::class)

package com.anpfuel.app.ui.helpdesk

import android.Manifest
import android.app.Activity
import android.content.Context
import android.content.pm.PackageManager
import android.media.projection.MediaProjectionManager
import android.net.Uri
import android.os.Build
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.PickVisualMediaRequest
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.AddPhotoAlternate
import androidx.compose.material.icons.outlined.AttachFile
import androidx.compose.material.icons.outlined.Videocam
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.core.content.ContextCompat
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.anpfuel.app.R
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.TextButton
import com.anpfuel.app.ui.helpdesk.recording.ScreenRecordingService
import com.anpfuel.app.ui.helpdesk.recording.ScreenRecordingState
import com.anpfuel.app.ui.helpdesk.recording.ScreenRecordingStatus
import com.anpfuel.app.ui.helpdesk.recording.recordingNoticeShown
import com.anpfuel.app.ui.helpdesk.recording.recordingReviewed
import com.anpfuel.app.ui.helpdesk.recording.screenRecorderDeclared
import com.anpfuel.app.ui.theme.AbastevoSpacing
import com.anpfuel.domain.helpdesk.HelpdeskFileKind
import com.anpfuel.domain.helpdesk.HelpdeskRules

/**
 * The files of the next message, for both views: the system photo picker, the screen recorder and what
 * was chosen. It is held by the screen, above the view switch, so that changing the view never loses a
 * pick that is on its way or a recording to review.
 */
internal class HelpdeskAttachments(
    val target: String,
    val draft: HelpdeskDraftState,
    val composer: HelpdeskComposer,
    val status: ScreenRecordingStatus,
    /** The notification with the stop button cannot be shown, so nothing was recorded. */
    val blocked: Boolean,
    val pick: () -> Unit,
    val record: () -> Unit,
    val watch: (String) -> Unit,
    val view: (DraftFile) -> Unit,
    val stop: () -> Unit,
    /** Drops a recording that waits for review. */
    val discard: (String) -> Unit,
) {
    val canAdd: Boolean get() = !draft.busy && composer.room() > 0

    /** No second recording while one runs or one of this draft waits for review. */
    val offersRecording: Boolean
        get() = status !is ScreenRecordingStatus.Recording &&
            !(status is ScreenRecordingStatus.Finished && status.target == target)

    /** Something about a recording has to be said for this draft. */
    val recordingToShow: Boolean
        get() = blocked || status is ScreenRecordingStatus.Recording ||
            (status is ScreenRecordingStatus.Finished && status.target == target) ||
            (status is ScreenRecordingStatus.Failed && status.target == target)
}

/**
 * B-BR-HELP-09: the person is told what will be captured before the system asks, and watches the
 * result before it can be attached. Where the manifest declares no recorder, the system's one is
 * explained instead. Also shows the sheets and viewers that these steps open.
 */
@Composable
internal fun rememberHelpdeskAttachments(
    target: String,
    draft: HelpdeskDraftState,
    composer: HelpdeskComposer,
): HelpdeskAttachments {
    val context = LocalContext.current
    val declared = remember(context) { screenRecorderDeclared(context) }
    val status by ScreenRecordingState.status.collectAsStateWithLifecycle()
    // What is being looked at is kept by its path, so that turning the phone keeps the viewer open.
    var previewing by rememberSaveable { mutableStateOf<String?>(null) }
    var watching by rememberSaveable { mutableStateOf<String?>(null) }
    var explaining by rememberSaveable { mutableStateOf(false) }
    var explainingSystem by rememberSaveable { mutableStateOf(false) }
    var blocked by rememberSaveable { mutableStateOf(false) }

    val picker = rememberLauncherForActivityResult(
        ActivityResultContracts.PickMultipleVisualMedia(HelpdeskRules.MAX_FILES_PER_MESSAGE),
    ) { uris: List<Uri> -> composer.add(uris.map(Uri::toString)) }
    val capture = rememberLauncherForActivityResult(ActivityResultContracts.StartActivityForResult()) { result ->
        val grant = result.data
        if (result.resultCode == Activity.RESULT_OK && grant != null) {
            ContextCompat.startForegroundService(
                context,
                ScreenRecordingService.startIntent(context, target, composer.newRecording(), result.resultCode, grant),
            )
        }
    }
    fun askSystem() {
        // The stop button lives in a notification, so recording needs it shown.
        blocked = !recordingNoticeShown(context)
        if (!blocked) capture.launch(context.getSystemService(MediaProjectionManager::class.java).createScreenCaptureIntent())
    }
    val permission = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { askSystem() }

    val attachments = HelpdeskAttachments(
        target = target,
        draft = draft,
        composer = composer,
        status = status,
        blocked = blocked,
        pick = { picker.launch(PickVisualMediaRequest(ActivityResultContracts.PickVisualMedia.ImageAndVideo)) },
        record = { if (declared) explaining = true else explainingSystem = true },
        watch = { watching = it },
        view = { previewing = it.attachment.path },
        stop = { context.startService(ScreenRecordingService.stopIntent(context)) },
        discard = { discardRecording(context, composer, it) },
    )

    viewedDraftFile(draft, previewing)?.let { HelpdeskViewerDialog(it, onDismiss = { previewing = null }) }
    if (explaining) {
        RecordExplanationSheet(
            onStart = {
                explaining = false
                // A recording left unreviewed for another draft is replaced.
                (ScreenRecordingState.status.value as? ScreenRecordingStatus.Finished)
                    ?.let { attachments.discard(it.path) }
                if (needsNotificationPermission(context)) {
                    permission.launch(Manifest.permission.POST_NOTIFICATIONS)
                } else {
                    askSystem()
                }
            },
            onDismiss = { explaining = false },
        )
    }
    if (explainingSystem) {
        SystemRecorderSheet(
            canPick = attachments.canAdd,
            onPick = {
                explainingSystem = false
                attachments.pick()
            },
            onDismiss = { explainingSystem = false },
        )
    }
    reviewedRecording(status, target, watching)?.let { path ->
        HelpdeskViewerDialog(HelpdeskViewing(HelpdeskFileKind.RECORDING, path), onDismiss = { watching = null }) {
            TextButton(
                onClick = {
                    watching = null
                    attachments.discard(path)
                },
            ) { Text(stringResource(R.string.helpdesk_record_discard)) }
            Button(
                onClick = {
                    watching = null
                    composer.addRecording(path)
                    recordingReviewed(context)
                },
                enabled = attachments.canAdd,
                modifier = Modifier.testTag("helpdesk-record-attach"),
            ) { Text(stringResource(R.string.helpdesk_record_attach)) }
        }
    }
    return attachments
}

/** The file of the next message at [path], to be shown; nothing once the draft no longer has it. */
internal fun viewedDraftFile(draft: HelpdeskDraftState, path: String?): HelpdeskViewing? =
    draft.files.firstOrNull { it.attachment.path == path }
        ?.let { HelpdeskViewing(it.attachment.kind, it.attachment.path) }

/** The recording at [path] while it still waits for the review of the draft [target]. */
internal fun reviewedRecording(status: ScreenRecordingStatus, target: String, path: String?): String? =
    (status as? ScreenRecordingStatus.Finished)?.takeIf { it.target == target && it.path == path }?.path

/** The recording that runs, waits for review or failed. */
@Composable
internal fun HelpdeskRecordingNotice(attachments: HelpdeskAttachments) {
    if (!attachments.recordingToShow) return
    Column(verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.sm)) {
        when (val status = attachments.status) {
            is ScreenRecordingStatus.Recording -> {
                Text(stringResource(R.string.helpdesk_record_active), style = MaterialTheme.typography.bodyMedium)
                HelpdeskPrimaryButton(
                    onClick = attachments.stop,
                    modifier = Modifier.fillMaxWidth().testTag("helpdesk-record-stop"),
                ) { Text(stringResource(R.string.helpdesk_record_stop)) }
            }
            is ScreenRecordingStatus.Finished -> if (status.target == attachments.target) {
                Text(stringResource(R.string.helpdesk_record_ready), style = MaterialTheme.typography.bodyMedium)
                FlowRow(horizontalArrangement = Arrangement.spacedBy(AbastevoSpacing.sm)) {
                    HelpdeskPrimaryButton(
                        onClick = { attachments.watch(status.path) },
                        modifier = Modifier.testTag("helpdesk-record-watch"),
                    ) { Text(stringResource(R.string.helpdesk_record_watch)) }
                    TextButton(onClick = { attachments.discard(status.path) }) {
                        Text(stringResource(R.string.helpdesk_record_discard))
                    }
                }
            }
            is ScreenRecordingStatus.Failed -> if (status.target == attachments.target) {
                HelpdeskErrorText(stringResource(R.string.helpdesk_record_failed))
            }
            ScreenRecordingStatus.Idle -> Unit
        }
        if (attachments.blocked) HelpdeskErrorText(stringResource(R.string.helpdesk_record_notifications_needed))
    }
}

/** The chosen files, with the tiles that add more; how they look follows the view. */
@Composable
internal fun HelpdeskDraftStrip(
    attachments: HelpdeskAttachments,
    width: Dp,
    height: Dp,
    protocol: Boolean,
) {
    val draft = attachments.draft
    val lift = if (draft.files.isEmpty()) 0.dp else DRAFT_TILE_LIFT
    FlowRow(
        horizontalArrangement = Arrangement.spacedBy(AbastevoSpacing.sm),
        verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.sm),
    ) {
        draft.files.forEach { file ->
            key(file.token) {
                HelpdeskDraftTile(
                    file = file,
                    sending = draft.sending,
                    onView = { attachments.view(file) },
                    onRemove = { attachments.composer.remove(file.token) },
                    width = width,
                    height = height,
                    caption = protocol,
                )
            }
        }
        if (protocol) {
            HelpdeskActionTile(
                icon = Icons.Outlined.AddPhotoAlternate,
                label = stringResource(R.string.helpdesk_add_short),
                enabled = attachments.canAdd,
                onClick = attachments.pick,
                width = width,
                height = height,
                dashed = true,
                modifier = Modifier.padding(top = lift).testTag("helpdesk-pick"),
            )
        }
        if (attachments.offersRecording) {
            HelpdeskActionTile(
                icon = Icons.Outlined.Videocam,
                label = stringResource(R.string.helpdesk_record_short),
                enabled = attachments.canAdd,
                onClick = attachments.record,
                width = width,
                height = height,
                dashed = protocol,
                modifier = Modifier.padding(top = lift).testTag("helpdesk-record"),
            )
        }
        if (!protocol && draft.files.isNotEmpty()) {
            Column(Modifier.align(Alignment.CenterVertically)) {
                Text(
                    stringResource(R.string.helpdesk_file_count, draft.files.size, HelpdeskRules.MAX_FILES_PER_MESSAGE),
                    style = MaterialTheme.typography.titleSmall,
                )
                Text(
                    sizeText(draft.files.sumOf { it.attachment.bytes }),
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
        }
    }
}

/** A file is being copied into an accepted format. */
@Composable
internal fun HelpdeskPreparing() {
    Column(verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.xs)) {
        Text(stringResource(R.string.helpdesk_file_preparing), style = MaterialTheme.typography.bodySmall)
        LinearProgressIndicator(modifier = Modifier.fillMaxWidth(), trackColor = Color.Transparent)
    }
}

/** The clip of the composer: photos and videos, or a screen recording. */
@Composable
internal fun HelpdeskAttachButton(attachments: HelpdeskAttachments) {
    var open by rememberSaveable { mutableStateOf(false) }
    Box {
        IconButton(
            onClick = { open = true },
            enabled = !attachments.draft.busy,
            modifier = Modifier.size(48.dp).testTag("helpdesk-attach"),
        ) {
            Icon(Icons.Outlined.AttachFile, contentDescription = stringResource(R.string.helpdesk_attach))
        }
        DropdownMenu(
            expanded = open,
            onDismissRequest = { open = false },
            containerColor = MaterialTheme.colorScheme.surface,
        ) {
            DropdownMenuItem(
                text = { Text(stringResource(R.string.helpdesk_add_files)) },
                leadingIcon = { Icon(Icons.Outlined.AddPhotoAlternate, contentDescription = null) },
                enabled = attachments.canAdd,
                onClick = {
                    open = false
                    attachments.pick()
                },
                modifier = Modifier.testTag("helpdesk-menu-pick"),
            )
            DropdownMenuItem(
                text = { Text(stringResource(R.string.helpdesk_record)) },
                leadingIcon = { Icon(Icons.Outlined.Videocam, contentDescription = null) },
                enabled = attachments.canAdd && attachments.offersRecording,
                onClick = {
                    open = false
                    attachments.record()
                },
                modifier = Modifier.testTag("helpdesk-menu-record"),
            )
            // Said where a file is chosen, before one is refused for passing a limit.
            Text(
                stringResource(R.string.helpdesk_limits, HelpdeskRules.MAX_FILES_PER_MESSAGE),
                modifier = Modifier
                    .padding(horizontal = AbastevoSpacing.md, vertical = AbastevoSpacing.xs)
                    .widthIn(max = 248.dp),
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
    }
}

private fun discardRecording(context: Context, composer: HelpdeskComposer, path: String) {
    composer.discard(path)
    recordingReviewed(context)
}

private fun needsNotificationPermission(context: Context): Boolean =
    Build.VERSION.SDK_INT >= 33 &&
        ContextCompat.checkSelfPermission(context, Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED
