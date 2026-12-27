package com.anpfuel.app.enterprise

import android.app.job.JobScheduler
import android.content.Context
import android.net.ConnectivityManager
import android.os.Build
import android.os.ParcelFileDescriptor
import android.os.Process
import android.os.UserHandle
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import androidx.work.Constraints
import androidx.work.Data
import androidx.work.NetworkType
import androidx.work.OneTimeWorkRequestBuilder
import androidx.work.WorkInfo
import androidx.work.WorkManager
import com.anpfuel.app.AnpFuelApplication
import com.anpfuel.data.di.EnterpriseModule
import com.anpfuel.data.enterprise.AndroidEnterpriseVaultKeys
import com.anpfuel.data.worker.EnterpriseOperationWorker
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.delay
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import kotlinx.coroutines.withTimeoutOrNull
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith

/** Ordinary application/OS construction, without HiltTestApplication or a test factory.
 * The request has no scope or payload. Existing production jobs and their backoff
 * are preserved; only this fresh opaque acceptance request is cancelled afterward.
 */
@RunWith(AndroidJUnit4::class)
class EnterpriseOperationProductDeviceTest {
    @Test
    fun normalHiltFactoryExecutesFreshOpaqueRequest(): Unit = runBlocking {
        val context = InstrumentationRegistry.getInstrumentation().targetContext.applicationContext
        assertTrue("Product acceptance requires the ordinary application", context is AnpFuelApplication)
        assertEquals("Product acceptance requires the isolated debug target", "com.anpfuel.app.debug", context.packageName)
        assertTrue("Preserve existing enterprise data instead of running constructor acceptance",
            EnterpriseModule.vaultFiles(context).allTokens().isEmpty() &&
                AndroidEnterpriseVaultKeys().aliases("abastevo_enterprise_v2_").isEmpty() &&
                AndroidEnterpriseVaultKeys().aliases("abastevo_enterprise_v1_").isEmpty())
        val manager = WorkManager.getInstance(context)
        val request = OneTimeWorkRequestBuilder<EnterpriseOperationWorker>()
            .setInputData(Data.EMPTY)
            .setConstraints(Constraints.Builder().setRequiredNetworkType(NetworkType.CONNECTED).build())
            .addTag("enterprise-operation-product-acceptance")
            .build()
        try {
            manager.enqueue(request).result.get(10, TimeUnit.SECONDS)
            val initial = requireNotNull(manager.getWorkInfoById(request.id).get(5, TimeUnit.SECONDS))
            assertEquals(NetworkType.CONNECTED, initial.constraints.requiredNetworkType)
            assertTrue("enterprise-operation-product-acceptance" in initial.tags)
            dispatchOfflineProbeIfRequested(context, initial)
            val observed = withTimeout(30_000) {
                var result: WorkInfo? = null
                while (result == null) {
                    val info = manager.getWorkInfoById(request.id).get(5, TimeUnit.SECONDS)
                    assertTrue("The actual product worker could not be constructed", info?.state != WorkInfo.State.FAILED)
                    if (info != null && info.runAttemptCount > 0 &&
                        info.state in setOf(WorkInfo.State.ENQUEUED, WorkInfo.State.SUCCEEDED)) result = info
                    else delay(100)
                }
                result
            }
            assertTrue(observed.runAttemptCount > 0)
            assertTrue(observed.state in setOf(WorkInfo.State.ENQUEUED, WorkInfo.State.SUCCEEDED))
            assertEquals(WorkInfo.STOP_REASON_NOT_STOPPED, observed.stopReason)
            assertEquals(Data.EMPTY, observed.outputData)
        } finally {
            manager.cancelWorkById(request.id).result.get(10, TimeUnit.SECONDS)
        }
    }
}

/**
 * Optional emulator-only counterpart to normal connected acceptance. The app's own WorkManager
 * must first register the exact one-time job, with its network constraint intact and no attempts.
 * Only then simulate dispatch for this ID, without connecting the device, swapping Hilt's factory
 * or replacing the scheduler that already received the application's startup work.
 */
internal suspend fun dispatchOfflineProbeIfRequested(
    context: Context,
    work: WorkInfo,
    verifyIsolation: () -> Unit = {},
) {
    if (InstrumentationRegistry.getArguments().getString("offlineWorkerProbe") != "true") return
    check(context is AnpFuelApplication && context.packageName == "com.anpfuel.app.debug")
    check(Build.VERSION.SDK_INT >= 34 && Build.HARDWARE in setOf("ranchu", "goldfish")) {
        "Offline dispatch requires an isolated API 34+ emulator"
    }
    check(Process.myUserHandle() == UserHandle.getUserHandleForUid(0))
    verifyIsolation()
    assertEquals(NetworkType.CONNECTED, work.constraints.requiredNetworkType)
    assertEquals(WorkInfo.State.ENQUEUED, work.state)
    assertEquals(0, work.runAttemptCount)
    assertEquals(null, work.periodicityInfo)

    // WorkManager 2.10 uses its own JobScheduler namespace on API 34+.
    val namespace = "androidx.work.systemjobscheduler"
    val scheduler = requireNotNull(context.getSystemService(JobScheduler::class.java)).forNamespace(namespace)
    val job = withTimeoutOrNull(10_000) {
        var matching = scheduler.allPendingJobs.singleOrNull { it.extras.getString("EXTRA_WORK_SPEC_ID") == work.id.toString() }
        while (matching == null) {
            delay(100)
            matching = scheduler.allPendingJobs.singleOrNull { it.extras.getString("EXTRA_WORK_SPEC_ID") == work.id.toString() }
        }
        matching
    } ?: error("WorkManager did not register the expected one-time job")
    check(job.service.packageName == context.packageName)
    check(job.service.className == "androidx.work.impl.background.systemjob.SystemJobService")
    check(job.extras.getInt("EXTRA_WORK_SPEC_GENERATION", -1) == work.generation)
    check(!job.extras.getBoolean("EXTRA_IS_PERIODIC", true))
    val connectivity = requireNotNull(context.getSystemService(ConnectivityManager::class.java))
    check(connectivity.activeNetwork == null) { "Disconnect the emulator before offline dispatch" }
    val command = "cmd jobscheduler run -f -u 0 -n $namespace com.anpfuel.app.debug ${job.id}"
    val descriptor = InstrumentationRegistry.getInstrumentation().uiAutomation.executeShellCommand(command)
    val output = ParcelFileDescriptor.AutoCloseInputStream(descriptor).bufferedReader().use { it.readText() }
    check(output.contains("Running job")) { "The emulator did not dispatch the selected WorkManager job" }
}
