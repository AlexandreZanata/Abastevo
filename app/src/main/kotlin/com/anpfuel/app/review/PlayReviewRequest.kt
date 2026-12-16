package com.anpfuel.app.review

import android.app.Activity
import android.content.Context
import android.content.ContextWrapper
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleOwner
import com.anpfuel.app.BuildConfig
import com.google.android.play.core.review.ReviewManagerFactory

/**
 * B-BR-REVIEW-01 — asks Google Play to show its own rating card. Play applies
 * its quota and reports neither the card nor the answer, so a failure is silent.
 */
internal object PlayReviewRequest {

    /** Only an install from Play can rate; the GitHub build never asks. */
    val isAvailable: Boolean get() = BuildConfig.PLAY_STORE_BUILD

    fun launch(context: Context, onRequested: () -> Unit) {
        val activity = context.activity() ?: return
        try {
            val manager = ReviewManagerFactory.create(activity.applicationContext)
            manager.requestReviewFlow().addOnCompleteListener { info ->
                // The driver may have left Explorar while Play answered.
                if (!info.isSuccessful || !activity.isResumed()) return@addOnCompleteListener
                onRequested()
                manager.launchReviewFlow(activity, info.result)
            }
        } catch (_: RuntimeException) {
            // Devices without a working Play Store keep the normal flow.
        }
    }

    private fun Activity.isResumed(): Boolean =
        (this as? LifecycleOwner)?.lifecycle?.currentState?.isAtLeast(Lifecycle.State.RESUMED) == true

    private tailrec fun Context.activity(): Activity? = when (this) {
        is Activity -> this
        is ContextWrapper -> baseContext.activity()
        else -> null
    }
}
