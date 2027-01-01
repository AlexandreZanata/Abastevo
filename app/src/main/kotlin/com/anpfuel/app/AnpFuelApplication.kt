package com.anpfuel.app

import android.app.Application
import androidx.hilt.work.HiltWorkerFactory
import androidx.work.Configuration
import com.anpfuel.app.locale.AppLocaleHolder
import com.anpfuel.app.locale.AppLocales
import com.anpfuel.app.location.ForegroundLocations
import com.anpfuel.app.location.LocationConsumer
import com.anpfuel.app.ui.enterprise.tracking.OrganizationTrackingHost
import com.anpfuel.application.enterprise.tracking.TrackingFixSample
import com.anpfuel.domain.enterprise.route.LocationConsumer as LeaseOwner
import com.anpfuel.domain.enterprise.route.LocationLeaseCoordinator
import com.anpfuel.domain.enterprise.tracking.TrackingSamplingPolicy
import com.anpfuel.data.worker.SyncWorkScheduler
import dagger.hilt.android.HiltAndroidApp
import javax.inject.Inject
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.launch
import kotlinx.coroutines.runBlocking

@HiltAndroidApp
class AnpFuelApplication : Application(), Configuration.Provider {

    @Inject
    lateinit var workerFactory: HiltWorkerFactory

    @Inject
    lateinit var syncWorkScheduler: SyncWorkScheduler

    @Inject
    lateinit var preferenceStore: com.anpfuel.data.local.preferences.UserPreferencesDataStore

    @Inject
    lateinit var qualityReportScheduler:com.anpfuel.data.worker.QualityReportWorkScheduler

    @Inject
    lateinit var enterpriseVaultMaintenance: com.anpfuel.data.worker.EnterpriseVaultMaintenanceScheduler

    @Inject
    lateinit var enterpriseOperationDelivery: com.anpfuel.data.worker.EnterpriseOperationScheduler

    @Inject
    lateinit var chargingCommunity: com.anpfuel.application.usecase.charging.ChargingCommunityUseCase

    @Inject
    lateinit var trackingRuntime: com.anpfuel.application.enterprise.tracking.TrackingRuntime

    @Inject
    lateinit var trackingService: com.anpfuel.application.enterprise.tracking.EnterpriseTrackingService

    @Inject
    lateinit var enterpriseQueueSource: com.anpfuel.application.enterprise.queue.EnterpriseQueueSource

    @Inject
    lateinit var enterpriseQueueService: com.anpfuel.application.enterprise.queue.EnterpriseQueueService

    @Inject
    lateinit var weekNoticeTopic: com.anpfuel.app.push.WeekNoticeTopic

    @Inject
    lateinit var priceRadars: dagger.Lazy<com.anpfuel.application.usecase.notification.PriceRadars>

    @Inject
    lateinit var erasedAccounts: dagger.Lazy<com.anpfuel.data.repository.ErasedAccountData>

    @Inject
    lateinit var helpdeskFiles: com.anpfuel.data.local.helpdesk.HelpdeskFileStore

    private val applicationScope = CoroutineScope(SupervisorJob() + Dispatchers.Default)

    override fun onCreate() {
        super.onCreate()
        com.anpfuel.app.diagnostics.CrashRecorder.install(this)
        // B-BR-HELP-10: screenshots and recordings of a report that an earlier run never sent.
        helpdeskFiles.removeLeftovers()
        runBlocking(Dispatchers.IO) {
            com.anpfuel.app.diagnostics.CrashRecorder.cleanBeforeConsent(this@AnpFuelApplication)
            val tag = preferenceStore.startupLocale { AppLocales.resolveDeviceLocaleTag(this@AnpFuelApplication) }
            AppLocaleHolder.localeTag = AppLocales.normalizeLocaleTag(tag)
        }
        // EMP-GPS-002 (EDR-323): the tracking service is not a Hilt entry point; it reads these installed dependencies.
        com.anpfuel.app.ui.enterprise.tracking.OrganizationTrackingHost.installed =
            OrganizationTrackingHost.Installed(trackingRuntime, trackingService, enterpriseQueueSource, AppRecordingSource(this)) {
                account, partition -> enterpriseQueueService.dispatch(account, partition)
            }
        com.anpfuel.data.worker.TrainingConsentRevocationWorker.schedule(this)
        applicationScope.launch {
            com.anpfuel.data.worker.DirectorySyncWorker.maintainSchedule(this@AnpFuelApplication, preferenceStore)
        }
        qualityReportScheduler.maintain()
        com.anpfuel.data.worker.StationFeedbackWorker.schedule(this)
        com.anpfuel.data.worker.AccountNotificationWorker.schedule(this)
        enterpriseVaultMaintenance.maintain()
        enterpriseOperationDelivery.schedule()
        applicationScope.launch {
            try { chargingCommunity.recoverPendingSchedule() }
            catch (cancelled: kotlinx.coroutines.CancellationException) { throw cancelled }
            catch (_: Exception) { /* Keep the queue intact; its screen exposes storage errors. */ }
        }

        applicationScope.launch {
            syncWorkScheduler.schedulePeriodicSync()
        }
        // B-BR-NOTIF-11: a saved radar whose check was never scheduled gets one.
        applicationScope.launch(Dispatchers.IO) { runCatching { priceRadars.get().ensureWork() } }
        applicationScope.launch(Dispatchers.IO) { runCatching { erasedAccounts.get().finishInterrupted() } }
        maintainWeekNoticeTopic()
    }

    /**
     * B-BR-NOTIF-07: a device on the topic needs Firebase running before a
     * notice can start this process; membership is rechecked on every start.
     */
    private fun maintainWeekNoticeTopic() {
        if (!weekNoticeTopic.configured) return
        if (weekNoticeTopic.mayReceive()) com.anpfuel.app.push.FirebaseSetup.ensureStarted(this)
        applicationScope.launch { weekNoticeTopic.reconcile() }
        registerActivityLifecycleCallbacks(object : ActivityLifecycleCallbacks {
            override fun onActivityStarted(activity: android.app.Activity) {
                applicationScope.launch { weekNoticeTopic.reconcile() }
            }
            override fun onActivityCreated(activity: android.app.Activity, state: android.os.Bundle?) = Unit
            override fun onActivityResumed(activity: android.app.Activity) = Unit
            override fun onActivityPaused(activity: android.app.Activity) = Unit
            override fun onActivityStopped(activity: android.app.Activity) = Unit
            override fun onActivitySaveInstanceState(activity: android.app.Activity, state: android.os.Bundle) = Unit
            override fun onActivityDestroyed(activity: android.app.Activity) = Unit
        })
    }

    override val workManagerConfiguration: Configuration
        get() = Configuration.Builder()
            .setWorkerFactory(workerFactory)
            .build()
}

/** The two services share a lease book. Its adapter exposes no company types to the map or device provider. */
internal class AppLocationLeases {
    private val book = LocationLeaseCoordinator()
    private val LocationConsumer.owner get() = when (this) {
        LocationConsumer.GUIDANCE -> LeaseOwner.GUIDANCE
        LocationConsumer.TRACKING -> LeaseOwner.TRACKING
    }
    val activeConsumers get() = book.activeConsumers.map {
        when (it) {
            LeaseOwner.GUIDANCE -> LocationConsumer.GUIDANCE
            LeaseOwner.TRACKING -> LocationConsumer.TRACKING
        }
    }
    fun acquire(consumer: LocationConsumer): List<LocationConsumer> {
        book.acquire(consumer.owner)
        return activeConsumers
    }
    fun release(consumer: LocationConsumer) = book.release(consumer.owner).stopHardwareSubscription

    companion object {
        const val RECORD_MILLIS = TrackingSamplingPolicy.REQUEST_MILLIS
    }
}

/** Install just the recording capability. It cannot request navigation, replay a fix or access a personal store. */
internal class AppRecordingSource(context: android.content.Context) : OrganizationTrackingHost.Positions {
    private val application = context.applicationContext
    private val positions by lazy { ForegroundLocations.forApp(application) }

    override fun canRecord(precise: Boolean) = positions.canRecord(precise)
    override fun record(precise: Boolean, accept: (TrackingFixSample) -> Unit): AutoCloseable? =
        positions.record(precise) { point ->
            accept(TrackingFixSample(
                point.latitude, point.longitude, point.accuracy, point.speed, point.bearing,
                point.time, point.elapsedRealtimeNanos / 1_000_000, point.mock,
            ))
        }
}
