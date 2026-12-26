package com.anpfuel.app.diagnostics

import android.app.ActivityManager
import android.app.ApplicationExitInfo
import android.content.Context
import android.os.Build
import com.anpfuel.app.BuildConfig
import com.anpfuel.app.navigation.Routes
import java.io.File
import java.util.concurrent.atomic.AtomicBoolean
import org.json.JSONArray
import org.json.JSONObject

/** A single one-shot diagnostic, never a retry queue. */
internal object CrashRecorder {
    @Volatile private var screen = "startup"
    private val offered = AtomicBoolean()
    private val recording = AtomicBoolean()
    private val model = Regex("[A-Za-z0-9][A-Za-z0-9 _.()+-]{0,47}")

    fun screen(route: String?) {
        screen = when (route) {
            Routes.HOME -> "home"
            Routes.STATIONS, Routes.STATIONS_WITH_FUEL -> "stations"
            Routes.MAP, Routes.MAP_PLAN -> "map"
            else -> "other"
        }
    }

    private fun report(frames: List<String>, category: String) = JSONObject()
        .put("version", BuildConfig.VERSION_NAME.substringBefore('-'))
        .put("android", Build.VERSION.SDK_INT)
        .put("model", Build.MODEL.takeIf(model::matches) ?: "unknown")
        .put("screen", category)
        .put("frames", JSONArray(frames))

    private fun pending(context: Context) = File(context.noBackupFilesDir, "crash-pending")

    fun cleanBeforeConsent(context: Context) {
        runCatching {
            cleanPending(pending(context), System.currentTimeMillis(), BuildConfig.CRASH_REPORTS_ENABLED)
        }
    }

    fun install(context: Context) {
        if (!BuildConfig.CRASH_REPORTS_ENABLED) return
        val system = Thread.getDefaultUncaughtExceptionHandler() ?: return
        Thread.setDefaultUncaughtExceptionHandler { thread, error ->
            try {
                if (recording.compareAndSet(false, true)) {
                    runCatching {
                        val safe = report(crashFrames(error), screen).toString()
                        pending(context).writeText(safe)
                    }
                }
            } finally {
                system.uncaughtException(thread, error)
            }
        }
    }

    /** Called on IO after the terms gate. Do not inspect the OS trace or description. */
    fun take(context: Context): String? {
        if (!BuildConfig.CRASH_REPORTS_ENABLED || !offered.compareAndSet(false, true)) return null
        return runCatching {
            val now = System.currentTimeMillis()
            val last = File(context.noBackupFilesDir, "crash-offered")
            val previous = if (last.exists()) last.readText().toLong() else 0L
            val file = pending(context)
            val written = file.lastModified()
            val local = try {
                if (file.length() in 1..8192L) JSONObject(file.readText()) else null
            } finally {
                if (file.exists()) check(file.delete())
            }
            val exit = if (Build.VERSION.SDK_INT >= 30) runCatching {
                val lastUpdate = context.packageManager.getPackageInfo(context.packageName, 0).lastUpdateTime
                context.getSystemService(ActivityManager::class.java)
                    ?.getHistoricalProcessExitReasons(context.packageName, 0, 8)
                    ?.firstOrNull { it.processName == context.packageName }
                    ?.takeIf { currentInstallExit(it.timestamp, lastUpdate) }
                    ?.takeIf { it.reason == ApplicationExitInfo.REASON_CRASH ||
                        it.reason == ApplicationExitInfo.REASON_CRASH_NATIVE }
                    ?.let { it.timestamp to (it.reason == ApplicationExitInfo.REASON_CRASH_NATIVE) }
            }.getOrNull() else null
            val instant = maxOf(written, exit?.first ?: 0L)
            if (!offerCrash(now, instant, previous)) return null
            // A native exit must not inherit an older managed stack.
            val safe = if (local != null && matchesManagedExit(written, exit?.first, exit?.second == true)) local
                else if (exit != null) report(emptyList(), "other") else return null
            last.writeText(now.toString())
            safe.toString()
        }.getOrNull()
    }
}
