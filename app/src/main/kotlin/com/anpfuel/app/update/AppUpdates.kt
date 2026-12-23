package com.anpfuel.app.update

import android.app.Activity
import android.content.Context
import android.content.ContextWrapper
import android.content.Intent
import android.net.Uri
import com.anpfuel.app.BuildConfig
import com.anpfuel.data.remote.AppReleaseHttpClient
import com.google.android.play.core.appupdate.AppUpdateManagerFactory
import com.google.android.play.core.appupdate.AppUpdateOptions
import com.google.android.play.core.install.model.AppUpdateType
import com.google.android.play.core.install.model.UpdateAvailability
import dagger.hilt.android.qualifiers.ApplicationContext
import javax.inject.Inject
import kotlin.coroutines.resume
import kotlinx.coroutines.suspendCancellableCoroutine

/**
 * B-BR-UPDATE-01: where a newer version comes from and how it is installed.
 * The Play build uses Google Play; the GitHub build uses the release page.
 */
class AppUpdates @Inject constructor(
    @ApplicationContext private val context: Context,
    private val releases: AppReleaseHttpClient,
) {
    /** Version code this install can update to; null when there is none or nobody answers. */
    suspend fun availableVersionCode(): Int? = when {
        BuildConfig.DEBUG -> null
        BuildConfig.PLAY_STORE_BUILD -> playVersionCode()
        else -> releases.latestGithubVersionCode()
    }

    private suspend fun playVersionCode(): Int? = suspendCancellableCoroutine { continuation ->
        try {
            AppUpdateManagerFactory.create(context).appUpdateInfo.addOnCompleteListener { task ->
                val info = if (task.isSuccessful) task.result else null
                continuation.resume(
                    info?.takeIf { it.updateAvailability() == UpdateAvailability.UPDATE_AVAILABLE }?.availableVersionCode(),
                )
            }
        } catch (_: RuntimeException) {
            // Devices without a working Play Store never hear about updates.
            if (continuation.isActive) continuation.resume(null)
        }
    }

    companion object {
        private const val PLAY_PAGE = "https://play.google.com/store/apps/details?id="
        private const val RELEASES_PAGE = "https://github.com/AlexandreZanata/Abastevo/releases"

        /** Starts Play's own update screen, or opens the page where the new version is. */
        fun start(context: Context, versionName: String?) {
            if (!BuildConfig.PLAY_STORE_BUILD) {
                context.open(versionName?.let { "$RELEASES_PAGE/tag/android-v$it" } ?: RELEASES_PAGE)
                return
            }
            val storePage = PLAY_PAGE + context.packageName
            val activity = context.activity() ?: return context.open(storePage)
            try {
                val manager = AppUpdateManagerFactory.create(activity.applicationContext)
                val options = AppUpdateOptions.newBuilder(AppUpdateType.IMMEDIATE).build()
                // Play accepts each answer once, so the one that raised the notice is not reused.
                manager.appUpdateInfo.addOnCompleteListener { task ->
                    val info = if (task.isSuccessful) task.result else null
                    if (info?.isUpdateTypeAllowed(options) == true) manager.startUpdateFlow(info, activity, options)
                    else activity.open(storePage)
                }
            } catch (_: RuntimeException) {
                activity.open(storePage)
            }
        }

        private fun Context.open(url: String) {
            runCatching { startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(url)).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)) }
        }

        private tailrec fun Context.activity(): Activity? = when (this) {
            is Activity -> this
            is ContextWrapper -> baseContext.activity()
            else -> null
        }
    }
}
