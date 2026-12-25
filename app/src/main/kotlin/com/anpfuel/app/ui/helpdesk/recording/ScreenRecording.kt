package com.anpfuel.app.ui.helpdesk.recording

import android.content.ComponentName
import android.content.Context
import android.content.pm.PackageManager
import androidx.core.app.NotificationChannelCompat
import androidx.core.app.NotificationManagerCompat
import com.anpfuel.app.R
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow

/** [target] is the draft that asked for the recording: a new report or a report's identifier. */
sealed interface ScreenRecordingStatus {
    data object Idle : ScreenRecordingStatus
    data class Recording(val target: String) : ScreenRecordingStatus
    data class Finished(val target: String, val path: String) : ScreenRecordingStatus
    data class Failed(val target: String) : ScreenRecordingStatus
}

/** What the recording service is doing, for the screens. */
object ScreenRecordingState {
    private val current = MutableStateFlow<ScreenRecordingStatus>(ScreenRecordingStatus.Idle)
    val status: StateFlow<ScreenRecordingStatus> = current.asStateFlow()

    /** Changes when the recordings are forgotten; the service reports only for the round it started in. */
    @Volatile
    var round = 0
        private set

    /** For the screens, after a recording was attached or discarded. */
    fun set(status: ScreenRecordingStatus) {
        current.value = status
    }

    /** False when the recording of the round [since] was forgotten meanwhile: its file has to go. */
    @Synchronized
    fun report(since: Int, status: ScreenRecordingStatus): Boolean {
        if (since != round) return false
        current.value = status
        return true
    }

    /** Drops what was recorded or is being recorded, so that another account never gets it. Returns it. */
    @Synchronized
    fun forget(): ScreenRecordingStatus {
        val was = current.value
        round++
        current.value = ScreenRecordingStatus.Idle
        return was
    }
}

/** Ends the recording service, when [running], and takes its "ready" notification down. */
fun interface ScreenRecorderControl {
    fun end(running: Boolean)
}

/**
 * The recording that waited for review was attached, discarded or replaced: neither the screens nor
 * its notification say any more that it waits.
 */
internal fun recordingReviewed(context: Context) {
    ScreenRecordingState.set(ScreenRecordingStatus.Idle)
    NotificationManagerCompat.from(context).cancel(ScreenRecordingService.READY_NOTIFICATION_ID)
}

internal const val RECORDING_CHANNEL_ID = "helpdesk-recording"

/** Creating it again never undoes what the person chose for it. */
internal fun createRecordingChannel(context: Context) {
    NotificationManagerCompat.from(context).createNotificationChannel(
        NotificationChannelCompat.Builder(RECORDING_CHANNEL_ID, NotificationManagerCompat.IMPORTANCE_LOW)
            .setName(context.getString(R.string.helpdesk_record_channel))
            .build(),
    )
}

/**
 * B-BR-HELP-09: the stop button lives in a notification, so the app records only where it is shown:
 * neither the app's notifications nor the recording channel may be turned off.
 */
fun recordingNoticeShown(context: Context): Boolean {
    val notifications = NotificationManagerCompat.from(context)
    if (!notifications.areNotificationsEnabled()) return false
    // Created before asking, so that a channel the person silenced is seen.
    createRecordingChannel(context)
    return notifications.getNotificationChannelCompat(RECORDING_CHANNEL_ID)?.importance != NotificationManagerCompat.IMPORTANCE_NONE
}

/**
 * B-BR-HELP-09: recording is offered only where the manifest declares the service. The released
 * manifest does not until the Play declaration is accepted.
 */
fun screenRecorderDeclared(context: Context): Boolean = try {
    context.packageManager.getServiceInfo(ComponentName(context, ScreenRecordingService::class.java), 0)
    true
} catch (_: PackageManager.NameNotFoundException) {
    false
}
