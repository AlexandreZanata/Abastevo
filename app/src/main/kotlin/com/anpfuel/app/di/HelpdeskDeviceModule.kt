package com.anpfuel.app.di

import android.os.Build
import com.anpfuel.app.BuildConfig
import com.anpfuel.app.ui.helpdesk.HelpdeskDeviceInfo
import com.anpfuel.domain.helpdesk.HelpdeskDiagnostics
import dagger.Module
import dagger.Provides
import dagger.hilt.InstallIn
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
}
