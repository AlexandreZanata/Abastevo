package com.anpfuel.app.di

import android.content.Context
import android.content.Intent
import android.os.Build
import androidx.core.app.NotificationManagerCompat
import com.anpfuel.app.BuildConfig
import com.anpfuel.app.ui.helpdesk.HelpdeskDeviceInfo
import com.anpfuel.app.ui.helpdesk.HelpdeskDrafts
import com.anpfuel.app.ui.helpdesk.recording.ScreenRecorderControl
import com.anpfuel.app.ui.helpdesk.recording.ScreenRecordingService
import com.anpfuel.application.port.HelpdeskAttachmentFiles
import com.anpfuel.data.local.helpdesk.HelpdeskLocalErasure
import com.anpfuel.domain.helpdesk.HelpdeskDiagnostics
import dagger.Module
import dagger.Provides
import dagger.hilt.InstallIn
import dagger.hilt.android.qualifiers.ApplicationContext
import dagger.hilt.components.SingletonComponent

/** App version, Android version and phone model, cut to the lengths the server accepts (B-BR-HELP-02). */
@Module
@InstallIn(SingletonComponent::class)
object HelpdeskDeviceModule {

    @Provides
    fun helpdeskDeviceInfo(): HelpdeskDeviceInfo = HelpdeskDeviceInfo {
        HelpdeskDiagnostics(
            appVersion = BuildConfig.VERSION_NAME.take(40),
            osVersion = "Android ${Build.VERSION.RELEASE} (API ${Build.VERSION.SDK_INT})".take(40),
            deviceModel = "${Build.MANUFACTURER} ${Build.MODEL}".trim().take(80),
        )
    }

    @Provides
    fun screenRecorderControl(@ApplicationContext context: Context): ScreenRecorderControl = ScreenRecorderControl { running ->
        if (running) context.stopService(Intent(context, ScreenRecordingService::class.java))
        NotificationManagerCompat.from(context).cancel(ScreenRecordingService.READY_NOTIFICATION_ID)
    }

    /** Sign-out and account deletion take the drafts, any recording and every copy on disk. */
    @Provides
    fun helpdeskErasure(files: HelpdeskAttachmentFiles, drafts: HelpdeskDrafts): HelpdeskLocalErasure =
        HelpdeskLocalErasure {
            drafts.forget()
            files.clear()
        }
}
