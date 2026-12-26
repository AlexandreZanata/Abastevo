package com.anpfuel.app

import android.app.Application
import androidx.hilt.work.HiltWorkerFactory
import androidx.work.Configuration
import com.anpfuel.app.locale.AppLocaleHolder
import com.anpfuel.app.locale.AppLocales
import com.anpfuel.data.worker.SyncWorkScheduler
import com.anpfuel.domain.repository.UserPreferencesRepository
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
    lateinit var userPreferencesRepository: UserPreferencesRepository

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
    lateinit var helpdeskFiles: com.anpfuel.data.local.helpdesk.HelpdeskFileStore

    private val applicationScope = CoroutineScope(SupervisorJob() + Dispatchers.Default)

    override fun onCreate() {
        super.onCreate()
        com.anpfuel.app.diagnostics.CrashRecorder.install(this)
        // B-BR-HELP-10: screenshots and recordings of a report that an earlier run never sent.
        helpdeskFiles.removeLeftovers()
        runBlocking(Dispatchers.IO) {
            com.anpfuel.app.diagnostics.CrashRecorder.cleanBeforeConsent(this@AnpFuelApplication)
            val preferences = userPreferencesRepository.getPreferences()
            val resolvedTag = if (!preferences.localeUserSelected) {
                val deviceTag = AppLocales.resolveDeviceLocaleTag(this@AnpFuelApplication)
                userPreferencesRepository.savePreferences(
                    preferences.copy(
                        localeTag = deviceTag,
                        localeUserSelected = true,
                    ),
                )
                deviceTag
            } else {
                AppLocales.normalizeLocaleTag(preferences.localeTag)
            }
            AppLocaleHolder.localeTag = resolvedTag
        }
        // EMP-GPS-002 (EDR-323): the tracking service is not a Hilt entry point; it reads these installed dependencies.
        com.anpfuel.app.ui.enterprise.tracking.OrganizationTrackingHost.installed =
            com.anpfuel.app.ui.enterprise.tracking.OrganizationTrackingHost.Installed(trackingRuntime, trackingService, enterpriseQueueSource) {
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
