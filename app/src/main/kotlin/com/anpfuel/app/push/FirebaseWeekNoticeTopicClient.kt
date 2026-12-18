package com.anpfuel.app.push

import android.content.Context
import com.anpfuel.app.BuildConfig
import com.google.android.gms.tasks.Task
import com.google.firebase.FirebaseApp
import com.google.firebase.FirebaseOptions
import com.google.firebase.messaging.FirebaseMessaging
import kotlin.coroutines.resume
import kotlin.coroutines.resumeWithException
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.withTimeout

/**
 * ADR-029: Firebase is started by hand from build values, only in the Play
 * build, with messaging auto-init off. No other Firebase product is used.
 */
object FirebaseSetup {
    val options: FirebaseOptions? by lazy {
        if (!BuildConfig.PLAY_STORE_BUILD || BuildConfig.FIREBASE_APP_ID.isEmpty()) return@lazy null
        FirebaseOptions.Builder()
            .setApplicationId(BuildConfig.FIREBASE_APP_ID)
            .setProjectId(BuildConfig.FIREBASE_PROJECT_ID)
            .setApiKey(BuildConfig.FIREBASE_API_KEY)
            .setGcmSenderId(BuildConfig.FIREBASE_SENDER_ID)
            .build()
    }

    /** Starts the default app once; false when this build has no Firebase values. */
    @Synchronized
    fun ensureStarted(context: Context): Boolean {
        val options = options ?: return false
        if (FirebaseApp.getApps(context).isEmpty()) FirebaseApp.initializeApp(context.applicationContext, options)
        return true
    }
}

class FirebaseWeekNoticeTopicClient(private val context: Context) : WeekNoticeTopicClient {

    override suspend fun join() {
        check(FirebaseSetup.ensureStarted(context))
        val messaging = FirebaseMessaging.getInstance()
        messaging.isAutoInitEnabled = true
        withTimeout(CALL_TIMEOUT_MILLIS) { messaging.subscribeToTopic(WeekNotice.TOPIC).await() }
    }

    override suspend fun leave() {
        check(FirebaseSetup.ensureStarted(context))
        val messaging = FirebaseMessaging.getInstance()
        messaging.isAutoInitEnabled = false
        withTimeout(CALL_TIMEOUT_MILLIS) {
            messaging.unsubscribeFromTopic(WeekNotice.TOPIC).await()
            messaging.deleteToken().await()
        }
    }

    private companion object {
        const val CALL_TIMEOUT_MILLIS = 30_000L
    }
}

private suspend fun <T> Task<T>.await(): T = suspendCancellableCoroutine { continuation ->
    addOnCompleteListener { task ->
        val error = task.exception
        when {
            error != null -> continuation.resumeWithException(error)
            task.isCanceled -> continuation.cancel()
            else -> continuation.resume(task.result)
        }
    }
}
