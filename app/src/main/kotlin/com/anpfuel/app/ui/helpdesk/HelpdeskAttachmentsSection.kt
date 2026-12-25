package com.anpfuel.app.ui.helpdesk

import android.Manifest
import android.app.Activity
import android.content.Context
import android.content.pm.PackageManager
import android.media.projection.MediaProjectionManager
import android.net.Uri
import android.os.Build
import android.text.format.Formatter
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.PickVisualMediaRequest
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.core.app.NotificationManagerCompat
import androidx.core.content.ContextCompat
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.anpfuel.app.R
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.OutlinedButton
import com.anpfuel.app.ui.designsystem.TextButton
import com.anpfuel.app.ui.helpdesk.recording.ScreenRecordingService
import com.anpfuel.app.ui.helpdesk.recording.ScreenRecordingState
import com.anpfuel.app.ui.helpdesk.recording.ScreenRecordingStatus
import com.anpfuel.app.ui.helpdesk.recording.screenRecorderDeclared
import com.anpfuel.app.ui.theme.AbastevoSpacing
import com.anpfuel.domain.helpdesk.HelpdeskFileKind
import com.anpfuel.domain.helpdesk.HelpdeskRules

/** The files of the next message: the system photo picker, the screen recorder and what was chosen. */
@Composable
internal fun HelpdeskAttachmentsSection(
    target: String,
    draft: HelpdeskDraftState,
    composer: HelpdeskComposer,
) {
    var preview by remember { mutableStateOf<HelpdeskViewing?>(null) }
    val picker = rememberLauncherForActivityResult(
        ActivityResultContracts.PickMultipleVisualMedia(HelpdeskRules.MAX_FILES_PER_MESSAGE),
    ) { uris: List<Uri> -> composer.add(uris.map(Uri::toString)) }
    val full = composer.room() == 0

    HelpdeskCard {
        Text(stringResource(R.string.helpdesk_attachments), style = MaterialTheme.typography.titleMedium)
        Text(
            stringResource(R.string.helpdesk_limits, HelpdeskRules.MAX_FILES_PER_MESSAGE),
            style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
        draft.files.forEach { file ->
            DraftFileRow(
                file = file,
                sending = draft.sending,
                onView = { preview = HelpdeskViewing(file.attachment.kind, file.attachment.path) },
                onRemove = { composer.remove(file.token) },
            )
        }
        if (draft.preparing) {
            Text(stringResource(R.string.helpdesk_file_preparing), style = MaterialTheme.typography.bodySmall)
            LinearProgressIndicator(modifier = Modifier.fillMaxWidth())
        }
        OutlinedButton(
            onClick = { picker.launch(PickVisualMediaRequest(ActivityResultContracts.PickVisualMedia.ImageAndVideo)) },
            enabled = !draft.busy && !full,
            modifier = Modifier.fillMaxWidth().testTag("helpdesk-pick"),
        ) { Text(stringResource(R.string.helpdesk_add_files)) }
        ScreenRecorderControls(target, draft, composer, full)
    }

    preview?.let { HelpdeskViewerDialog(it, onDismiss = { preview = null }) }
}

@Composable
private fun DraftFileRow(file: DraftFile, sending: Boolean, onView: () -> Unit, onRemove: () -> Unit) {
    val context = LocalContext.current
    Column(verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.xs)) {
        Text(
            "${stringResource(kindText(file.attachment.kind))} · " +
                Formatter.formatShortFileSize(context, file.attachment.bytes),
            style = MaterialTheme.typography.bodyMedium,
        )
        Text(
            when (file.state) {
                DraftFileState.WAITING -> stringResource(R.string.helpdesk_file_waiting)
                DraftFileState.SENDING -> stringResource(R.string.helpdesk_file_sending, file.percent)
                DraftFileState.PROCESSING -> stringResource(R.string.helpdesk_file_processing)
                DraftFileState.SENT -> stringResource(R.string.helpdesk_file_sent)
                DraftFileState.REFUSED -> stringResource(R.string.helpdesk_file_refused)
            },
            style = MaterialTheme.typography.bodySmall,
            color = if (file.state == DraftFileState.REFUSED) MaterialTheme.colorScheme.error
            else MaterialTheme.colorScheme.onSurfaceVariant,
        )
        if (file.state == DraftFileState.SENDING) {
            LinearProgressIndicator(progress = { file.percent / 100f }, modifier = Modifier.fillMaxWidth())
        }
        Row {
            TextButton(onClick = onView) { Text(stringResource(R.string.helpdesk_view)) }
            TextButton(onClick = onRemove, enabled = !sending) { Text(stringResource(R.string.helpdesk_remove)) }
        }
    }
}

internal fun kindText(kind: HelpdeskFileKind): Int =
    if (kind == HelpdeskFileKind.PICTURE) R.string.helpdesk_picture else R.string.helpdesk_video

/**
 * B-BR-HELP-09: the person is told what will be captured before the system asks, and watches the
 * result before it can be attached. Where the manifest declares no recorder, the system's one is
 * explained instead.
 */
@Composable
private fun ScreenRecorderControls(
    target: String,
    draft: HelpdeskDraftState,
    composer: HelpdeskComposer,
    full: Boolean,
) {
    val context = LocalContext.current
    val declared = remember(context) { screenRecorderDeclared(context) }
    if (!declared) {
        Text(
            stringResource(R.string.helpdesk_record_system),
            style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            modifier = Modifier.testTag("helpdesk-record-system"),
        )
        return
    }
    val status by ScreenRecordingState.status.collectAsStateWithLifecycle()
    var explaining by rememberSaveable { mutableStateOf(false) }
    var blocked by rememberSaveable { mutableStateOf(false) }
    var watching by remember { mutableStateOf<String?>(null) }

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
        // The stop button lives in a notification, so recording needs notifications.
        if (NotificationManagerCompat.from(context).areNotificationsEnabled()) {
            blocked = false
            capture.launch(context.getSystemService(MediaProjectionManager::class.java).createScreenCaptureIntent())
        } else {
            blocked = true
        }
    }
    val permission = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { askSystem() }

    when (val current = status) {
        is ScreenRecordingStatus.Recording -> {
            Text(stringResource(R.string.helpdesk_record_active), style = MaterialTheme.typography.bodyMedium)
            Button(
                onClick = { context.startService(ScreenRecordingService.stopIntent(context)) },
                modifier = Modifier.fillMaxWidth().testTag("helpdesk-record-stop"),
            ) { Text(stringResource(R.string.helpdesk_record_stop)) }
        }
        is ScreenRecordingStatus.Finished -> if (current.target == target) {
            Text(stringResource(R.string.helpdesk_record_ready), style = MaterialTheme.typography.bodyMedium)
            Button(
                onClick = { watching = current.path },
                modifier = Modifier.fillMaxWidth().testTag("helpdesk-record-watch"),
            ) { Text(stringResource(R.string.helpdesk_record_watch)) }
            TextButton(onClick = { discardRecording(composer, current.path) }) {
                Text(stringResource(R.string.helpdesk_record_discard))
            }
        } else {
            RecordButton(enabled = !draft.busy && !full) { explaining = true }
        }
        else -> {
            if (current is ScreenRecordingStatus.Failed && current.target == target) {
                HelpdeskErrorText(stringResource(R.string.helpdesk_record_failed))
            }
            RecordButton(enabled = !draft.busy && !full) { explaining = true }
        }
    }
    if (blocked) HelpdeskErrorText(stringResource(R.string.helpdesk_record_notifications_needed))

    if (explaining) {
        AlertDialog(
            onDismissRequest = { explaining = false },
            title = { Text(stringResource(R.string.helpdesk_record_title)) },
            text = { Text(stringResource(R.string.helpdesk_record_explanation)) },
            confirmButton = {
                TextButton(
                    onClick = {
                        explaining = false
                        // A recording left unreviewed for another draft is replaced.
                        (ScreenRecordingState.status.value as? ScreenRecordingStatus.Finished)
                            ?.let { discardRecording(composer, it.path) }
                        if (needsNotificationPermission(context)) {
                            permission.launch(Manifest.permission.POST_NOTIFICATIONS)
                        } else {
                            askSystem()
                        }
                    },
                    modifier = Modifier.testTag("helpdesk-record-continue"),
                ) { Text(stringResource(R.string.helpdesk_record_continue)) }
            },
            dismissButton = {
                TextButton(onClick = { explaining = false }) { Text(stringResource(R.string.action_cancel)) }
            },
        )
    }

    watching?.let { path ->
        HelpdeskViewerDialog(HelpdeskViewing(HelpdeskFileKind.RECORDING, path), onDismiss = { watching = null }) {
            TextButton(
                onClick = {
                    watching = null
                    discardRecording(composer, path)
                },
            ) { Text(stringResource(R.string.helpdesk_record_discard)) }
            Button(
                onClick = {
                    watching = null
                    composer.addRecording(path)
                    ScreenRecordingState.set(ScreenRecordingStatus.Idle)
                },
                enabled = !draft.busy && !full,
                modifier = Modifier.testTag("helpdesk-record-attach"),
            ) { Text(stringResource(R.string.helpdesk_record_attach)) }
        }
    }
}

@Composable
private fun RecordButton(enabled: Boolean, onClick: () -> Unit) {
    OutlinedButton(onClick = onClick, enabled = enabled, modifier = Modifier.fillMaxWidth().testTag("helpdesk-record")) {
        Text(stringResource(R.string.helpdesk_record))
    }
}

private fun discardRecording(composer: HelpdeskComposer, path: String) {
    composer.discard(path)
    ScreenRecordingState.set(ScreenRecordingStatus.Idle)
}

private fun needsNotificationPermission(context: Context): Boolean =
    Build.VERSION.SDK_INT >= 33 &&
        ContextCompat.checkSelfPermission(context, Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED
