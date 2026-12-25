package com.anpfuel.app.ui.helpdesk.recording

import android.content.ComponentName
import android.content.Context
import android.content.pm.PackageManager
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

    fun set(status: ScreenRecordingStatus) {
        current.value = status
    }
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
