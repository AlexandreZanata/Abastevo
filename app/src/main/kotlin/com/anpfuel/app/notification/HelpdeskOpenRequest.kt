package com.anpfuel.app.notification

import android.content.Context
import android.content.Intent
import com.anpfuel.app.navigation.Routes
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow

/**
 * A tap on a helpdesk reply (B-BR-HELP-07) or on a recording notification asks the app to open that
 * report, or the new report screen, once. The value is a route the app itself builds.
 */
object HelpdeskOpenRequest {
    private const val EXTRA_TARGET = "com.anpfuel.app.OPEN_HELPDESK"

    private val pending = MutableStateFlow<String?>(null)
    val requested: StateFlow<String?> = pending.asStateFlow()

    /** [target] is a report identifier, or anything else for a new report. */
    fun intent(context: Context, target: String): Intent =
        (context.packageManager.getLaunchIntentForPackage(context.packageName) ?: Intent())
            .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_CLEAR_TOP or Intent.FLAG_ACTIVITY_SINGLE_TOP)
            .putExtra(EXTRA_TARGET, target)

    /** The activity is exported, so the extra only ever selects one of the helpdesk screens. */
    fun routeFor(target: String): String = Routes.helpdeskReportOrNull(target) ?: Routes.HELPDESK_NEW

    fun from(intent: Intent?) {
        val target = intent?.getStringExtra(EXTRA_TARGET) ?: return
        pending.value = routeFor(target)
        intent.removeExtra(EXTRA_TARGET)
    }

    fun consume() {
        pending.value = null
    }
}
