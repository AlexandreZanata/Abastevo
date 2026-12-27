package com.anpfuel.app.diagnostics

import android.app.ActivityManager
import android.app.ApplicationExitInfo
import android.content.Context
import android.os.Build
import androidx.test.core.app.ApplicationProvider
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import com.anpfuel.app.BuildConfig
import java.io.File
import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith

/** Run in a separate process after the system closes the disposable debug app. */
@RunWith(AndroidJUnit4::class)
class CrashAfterExitTest {
    @Test
    fun previousExitIsConsumedWithoutUploadingOrRepeating() {
        val context = ApplicationProvider.getApplicationContext<Context>()
        val mode = InstrumentationRegistry.getArguments().getString("checkExit")
        if (mode == null) {
            assertFalse(BuildConfig.CRASH_REPORTS_ENABLED)
            assertNull(CrashRecorder.take(context))
            return
        }
        check(mode == "first" || mode == "repeat")
        check(BuildConfig.DEBUG && BuildConfig.CRASH_REPORTS_ENABLED)
        val pending = File(context.noBackupFilesDir, "crash-pending")
        assertTrue("managed handler wrote a bounded report", pending.length() in 1..8192L)
        if (Build.VERSION.SDK_INT >= 30) {
            // Instrumentation may force-stop an interim process. Require the exact
            // process killed by the scenario, including its exit reason and time.
            val crashedPid = requireNotNull(InstrumentationRegistry.getArguments().getString("crashedPid")).toInt()
            require(crashedPid > 0 && crashedPid != android.os.Process.myPid())
            val exits = requireNotNull(context.getSystemService(ActivityManager::class.java))
                .getHistoricalProcessExitReasons(context.packageName, crashedPid, 8)
            val crash = exits.first { it.pid == crashedPid && it.processName == context.packageName }
            assertTrue(kotlin.math.abs(pending.lastModified() - crash.timestamp) < 60_000L)
            assertEquals(ApplicationExitInfo.REASON_CRASH, crash.reason)
            assertTrue(matchesManagedExit(pending.lastModified(), crash.timestamp, false))
        }
        val body = CrashRecorder.take(context)
        assertFalse(pending.exists())
        assertNull(CrashRecorder.take(context))
        if (mode == "repeat") {
            assertNull(body)
            return
        }
        val report = JSONObject(requireNotNull(body))
        assertEquals(setOf("version", "android", "model", "screen", "frames"), report.keys().asSequence().toSet())
        assertEquals(Build.VERSION.SDK_INT, report.getInt("android"))
        val frames = report.getJSONArray("frames")
        assertTrue(frames.length() in 1..24)
        val format = Regex("""[A-Za-z_$][A-Za-z0-9_$.]{0,127}\.(?:[A-Za-z_$][A-Za-z0-9_$-]{0,79}|<init>|<clinit>):[0-9]{1,6}""")
        for (index in 0 until frames.length()) assertTrue("stack symbol only", format.matches(frames.getString(index)))
    }
}
