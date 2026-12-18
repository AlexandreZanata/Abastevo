package com.anpfuel.app.push

import com.anpfuel.data.worker.SyncWorkScheduler
import com.anpfuel.domain.notification.LocalAlertBaseline
import com.google.firebase.messaging.FirebaseMessagingService
import com.google.firebase.messaging.RemoteMessage
import dagger.hilt.android.AndroidEntryPoint
import javax.inject.Inject
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeoutOrNull

/**
 * B-BR-NOTIF-07: a new-week notice only schedules the usual import; the local
 * alerts of B-BR-NOTIF-05 decide what to show. The FCM token never leaves the
 * device through this app. FCM runs these callbacks on a background thread.
 */
@AndroidEntryPoint
class AnpWeekMessagingService : FirebaseMessagingService() {

    @Inject lateinit var topic: WeekNoticeTopic
    @Inject lateinit var syncWorkScheduler: SyncWorkScheduler
    @Inject lateinit var baseline: LocalAlertBaseline

    override fun onMessageReceived(message: RemoteMessage) {
        val notice = WeekNotice.parse(message.data) ?: return
        runBlocking(Dispatchers.IO) {
            withTimeoutOrNull(CALLBACK_BUDGET_MILLIS) {
                if (!topic.wanted()) {
                    topic.reconcile()
                } else if (notice.isNewerThan(baseline.newestWeekEnd())) {
                    syncWorkScheduler.enqueueWeekNoticeSync(WeekNotice.jitterMillis())
                }
            }
        }
    }

    override fun onNewToken(token: String) {
        runBlocking(Dispatchers.IO) { withTimeoutOrNull(CALLBACK_BUDGET_MILLIS) { topic.tokenChanged() } }
    }

    private companion object {
        // FCM allows a data message handler about 20 seconds.
        const val CALLBACK_BUDGET_MILLIS = 15_000L
    }
}
