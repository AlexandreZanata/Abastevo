package com.anpfuel.app.ui.enterprise

import android.Manifest
import android.app.NotificationManager
import android.content.ComponentName
import android.content.Context
import android.content.ContextWrapper
import android.content.Intent
import android.content.pm.PackageManager
import android.os.ParcelFileDescriptor
import android.provider.Settings
import androidx.activity.ComponentActivity
import androidx.core.content.ContextCompat
import androidx.test.core.app.ActivityScenario
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import com.anpfuel.app.R
import com.anpfuel.app.ui.enterprise.tracking.AndroidTrackingServiceLauncher
import com.anpfuel.app.ui.enterprise.tracking.OrganizationTrackingHost
import com.anpfuel.app.ui.enterprise.tracking.OrganizationTrackingNotifications
import com.anpfuel.app.ui.enterprise.tracking.OrganizationTrackingService
import com.anpfuel.application.enterprise.EnterpriseAccessResult
import com.anpfuel.application.enterprise.EnterpriseContextSummary
import com.anpfuel.application.enterprise.EnterpriseDeviceTarget
import com.anpfuel.application.enterprise.EnterpriseEnrollmentBinding
import com.anpfuel.application.enterprise.EnterpriseLocalIdentity
import com.anpfuel.application.enterprise.queue.EnterpriseQueueAccountLease
import com.anpfuel.application.enterprise.queue.EnterpriseQueueAttempt
import com.anpfuel.application.enterprise.queue.EnterpriseQueueProducer
import com.anpfuel.application.enterprise.queue.EnterpriseQueueSource
import com.anpfuel.application.enterprise.queue.EnterpriseQueueTransaction
import com.anpfuel.application.enterprise.tracking.EnterpriseTrackingProducers
import com.anpfuel.application.enterprise.tracking.EnterpriseTrackingService
import com.anpfuel.application.enterprise.tracking.EnterpriseTrackingSnapshot
import com.anpfuel.application.enterprise.tracking.EnterpriseTrackingStore
import com.anpfuel.application.enterprise.tracking.TrackingRuntime
import com.anpfuel.application.enterprise.tracking.TrackingStartGate
import com.anpfuel.application.enterprise.trip.EnterpriseTripProducers
import com.anpfuel.application.enterprise.trip.EnterpriseTripService
import com.anpfuel.application.enterprise.trip.EnterpriseTripSnapshot
import com.anpfuel.application.enterprise.trip.EnterpriseTripStartHints
import com.anpfuel.application.enterprise.trip.TripCapture
import com.anpfuel.domain.enterprise.EnterpriseDeviceClock
import com.anpfuel.domain.enterprise.EnterpriseLocalRecord
import com.anpfuel.domain.enterprise.EnterprisePartition
import com.anpfuel.domain.enterprise.fleet.AssetKind
import com.anpfuel.domain.enterprise.fleet.EnterpriseAssetChoice
import com.anpfuel.domain.enterprise.fleet.UsageBasis
import com.anpfuel.domain.enterprise.sync.EnterpriseOperation
import com.anpfuel.domain.enterprise.sync.EnterpriseQueueEntry
import com.anpfuel.domain.enterprise.tracking.LocationPermission
import com.anpfuel.domain.enterprise.tracking.SessionBuffer
import com.anpfuel.domain.enterprise.tracking.TrackingBook
import com.anpfuel.domain.enterprise.tracking.TrackingBufferBook
import com.anpfuel.domain.enterprise.tracking.TrackingCause
import com.anpfuel.domain.enterprise.tracking.TrackingCheckpoint
import com.anpfuel.domain.enterprise.tracking.TrackingDevice
import com.anpfuel.domain.enterprise.tracking.TrackingGapReason
import com.anpfuel.domain.enterprise.tracking.TrackingPolicy
import com.anpfuel.domain.enterprise.tracking.TrackingPolicyRead
import com.anpfuel.domain.enterprise.tracking.TrackingSessionState
import com.anpfuel.domain.enterprise.trip.TripAssetLabel
import com.anpfuel.domain.enterprise.trip.TripBook
import com.anpfuel.domain.enterprise.trip.TripCommand
import java.time.Instant
import java.time.ZoneId
import java.util.UUID
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking
import org.junit.After
import org.junit.Assert.*
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith

/**
 * EMP-GPS-010 on the owned API 36 emulator (B-BR-EMP-544/547): the shipped OrganizationTrackingService over the real
 * tracking service and producers with an in-memory protected queue. Its ongoing notification says when location is off and
 * returns to normal when fixes come back; a session the screen granted while the service already listens for another one is
 * interrupted at once instead of being shown recording. Positions are the emulator's simulated route; the location setting
 * is a synthetic emulator setting changed through the instrumentation shell.
 */
@RunWith(AndroidJUnit4::class)
class EnterpriseTrackingInterruptionDeviceTest {
    private val context: Context get() = InstrumentationRegistry.getInstrumentation().targetContext
    private var scenario: ActivityScenario<ComponentActivity>? = null
    private fun id() = UUID.randomUUID().toString()
    private val partition = EnterprisePartition.of(id(), "https://api.example.invalid", id())
    private val summary = EnterpriseContextSummary(partition, id(), "Transportes Sintéticos", id())
    private val enrollment = EnterpriseEnrollmentBinding(EnterpriseDeviceTarget(partition, summary.membershipId), id(), 1)
    private val identity = EnterpriseLocalIdentity(partition.ownerAccount, partition.origin, id())
    private val records = linkedMapOf<String, EnterpriseLocalRecord>()
    private val entries = linkedMapOf<String, EnterpriseQueueEntry>()
    private val source = object : EnterpriseQueueSource {
        override suspend fun account(): EnterpriseQueueAccountLease = EnterpriseQueueAccountLease.capture(identity, 0, 0, id()) { true }
        override suspend fun attempt(account: EnterpriseQueueAccountLease, partition: EnterprisePartition): EnterpriseQueueAttempt =
            account.forEnrollment(enrollment)
    }
    private val hints = EnterpriseTripStartHints()
    private val producers: Map<String, EnterpriseQueueProducer> =
        (EnterpriseTripProducers.all(hints).toList() + EnterpriseTrackingProducers.all().toList()).associateBy { it.descriptor().type }
    /** The protected write in memory: the operation and its producer's projection together or not at all. */
    private val save: suspend (EnterprisePartition, EnterpriseOperation) -> Boolean = { _, operation ->
        synchronized(records) {
            val attempt = runBlocking { source.attempt(source.account(), partition) }
            val changed = records.toMutableMap()
            producers.getValue(operation.type).save(object : EnterpriseQueueTransaction {
                override fun record(id: String) = changed[id]
                override fun put(record: EnterpriseLocalRecord) { changed[record.id] = record }
            }, attempt, operation)
            entries[operation.operationId] = EnterpriseQueueEntry(operation)
            records.clear(); records.putAll(changed); true
        }
    }
    private fun book() = records[EnterpriseTrackingProducers.BOOK_RECORD_ID]?.let { TrackingBook.decode(it.envelope) }
    private fun buffers() = records[EnterpriseTrackingProducers.BUFFER_RECORD_ID]?.let { TrackingBufferBook.decode(it.envelope) }
    private fun put(id: String, bytes: ByteArray) { records[id] = EnterpriseLocalRecord(partition, id, bytes) }
    private val store = object : EnterpriseTrackingStore {
        override suspend fun read(attempt: EnterpriseQueueAttempt): EnterpriseTrackingSnapshot = synchronized(records) {
            val trips = records[EnterpriseTripProducers.BOOK_RECORD_ID]?.let { TripBook.decode(it.envelope) }
            EnterpriseTrackingSnapshot(book(), trips, entries.toMap(), buffers())
        }
        override suspend fun replacePolicy(attempt: EnterpriseQueueAttempt, read: TrackingPolicyRead) = synchronized(records) {
            put(EnterpriseTrackingProducers.BOOK_RECORD_ID, (book() ?: TrackingBook.empty(summary.membershipId, enrollment.enrollmentId)).withPolicy(read).canonicalBytes)
        }
        override suspend fun checkpoint(attempt: EnterpriseQueueAttempt, sessionId: String, checkpoint: TrackingCheckpoint): Boolean = synchronized(records) {
            val current = book()?.takeIf { it.sessionById(sessionId) != null } ?: return false
            put(EnterpriseTrackingProducers.BOOK_RECORD_ID, current.withCheckpoint(sessionId, checkpoint).canonicalBytes); true
        }
        override suspend fun updateBuffer(attempt: EnterpriseQueueAttempt, sessionId: String, change: (SessionBuffer?) -> SessionBuffer?): SessionBuffer? =
            synchronized(records) {
                if (book()?.sessionById(sessionId) == null) return null
                val current = buffers() ?: TrackingBufferBook.empty(summary.membershipId, enrollment.enrollmentId)
                val next = change(current.session(sessionId)) ?: return current.session(sessionId)
                put(EnterpriseTrackingProducers.BUFFER_RECORD_ID, current.with(next).canonicalBytes); next
            }
    }
    private val tripStore = com.anpfuel.application.enterprise.trip.EnterpriseTripStore {
        synchronized(records) {
            val trips = records[EnterpriseTripProducers.BOOK_RECORD_ID]?.let { TripBook.decode(it.envelope) }
            EnterpriseTripSnapshot(trips, trips?.trips?.flatMap { it.operationIds }?.associateWith { entries.getValue(it) } ?: emptyMap())
        }
    }
    private val tracking = EnterpriseTrackingService(source, save, store, { _, at ->
        EnterpriseAccessResult.Ok(TrackingPolicyRead(TrackingPolicy.EXPECTED, 1, "aviso-2026.11", Instant.parse("2026-11-01T00:00:00Z"), at))
    }, { ZoneId.systemDefault() })
    private val trips = EnterpriseTripService(source, save, tripStore, hints, { EnterpriseDeviceClock("boot-1", 1, System.currentTimeMillis()) },
        { ZoneId.systemDefault() })
    private val runtime = TrackingRuntime(TrackingStartGate { android.os.SystemClock.elapsedRealtime() })
    private val notifications get() = context.getSystemService(NotificationManager::class.java)

    @Before fun setUp() {
        val automation = InstrumentationRegistry.getInstrumentation().uiAutomation
        for (permission in listOf(Manifest.permission.ACCESS_COARSE_LOCATION, Manifest.permission.POST_NOTIFICATIONS))
            automation.grantRuntimePermission(context.packageName, permission)
        if (InstrumentationRegistry.getArguments().getString("enterpriseAccuracy") != "approximate")
            automation.grantRuntimePermission(context.packageName, Manifest.permission.ACCESS_FINE_LOCATION)
        OrganizationTrackingHost.installed = OrganizationTrackingHost.Installed(runtime, tracking, source, com.anpfuel.app.AppRecordingSource(context))
        scenario = ActivityScenario.launch(ComponentActivity::class.java)
    }

    @After fun tearDown() {
        context.stopService(Intent(context, OrganizationTrackingService::class.java))
        scenario?.close()
        OrganizationTrackingHost.installed = null
    }

    private fun waitFor(what: String, seconds: Int = 30, condition: () -> Boolean) {
        val deadline = System.currentTimeMillis() + seconds * 1000L
        while (!condition()) {
            assertTrue("Timed out waiting for $what", System.currentTimeMillis() < deadline)
            Thread.sleep(250)
        }
    }
    private fun trackingNotification() = notifications.activeNotifications.firstOrNull { it.id == OrganizationTrackingNotifications.NOTIFICATION_ID }

    private fun shell(command: String) {
        ParcelFileDescriptor.AutoCloseInputStream(InstrumentationRegistry.getInstrumentation().uiAutomation.executeShellCommand(command)).use { it.readBytes() }
    }
    private fun text() = trackingNotification()?.notification?.extras?.getCharSequence(android.app.Notification.EXTRA_TEXT)?.toString()
    private fun title() = trackingNotification()?.notification?.extras?.getCharSequence(android.app.Notification.EXTRA_TITLE)?.toString()

    private suspend fun startTrip(asset: String = id()): String {
        val choice = EnterpriseAssetChoice(partition.organizationId, asset, 1, AssetKind.VEHICLE, UsageBasis.DISTANCE, emptyList(), Instant.now(), false)
        val before = trips.trips(source.account(), partition).map { it.trip.tripId }.toSet()
        trips.start(source.account(), summary, choice, TripAssetLabel("Caminhão sintético", "F-1", ""), TripCapture.Absent("Painel apagado"))
        return trips.trips(source.account(), partition).map { it.trip.tripId }.single { it !in before }
    }

    private suspend fun listen(trip: String, permission: LocationPermission = LocationPermission.PRECISE): String {
        tracking.refreshPolicy(source.account(), summary)
        val started = tracking.start(source.account(), summary, trip, TrackingDevice(permission, OrganizationTrackingNotifications.visible(context)))
        assertEquals(TrackingSessionState.RECORDING, started.state)
        launchSimulatedTracking(context, runtime, summary, started.sessionId)
        waitFor("the ongoing notification") { trackingNotification() != null && runtime.collector != null }
        return started.sessionId
    }

    @Test fun theOngoingNotificationSaysWhenLocationIsOffAndReturnsToNormalWithTheNextFix(): Unit = runBlocking {
        val trip = startTrip()
        listen(trip)
        val collector = runtime.collector!!
        waitFor("recorded emulator fixes", 120) { collector.state.value.recorded >= 1 }
        assertEquals(context.getString(R.string.enterprise_tracking_notification_text), text())
        shell("settings put secure location_mode 0")
        try {
            // The 30-second watchdog opens PROVIDER_DISABLED at once and the notification says nothing is recorded.
            waitFor("the location-off notice", 45) { text() == context.getString(R.string.enterprise_tracking_notification_gap_provider) }
            assertEquals(TrackingGapReason.PROVIDER_DISABLED, collector.state.value.gap)
            assertEquals(TrackingGapReason.PROVIDER_DISABLED, tracking.screen(source.account(), partition).session(trip)!!.openGap?.reason)
            // A duplicate must keep the gap warning and stop action as well as the original title.
            val stop = trackingNotification()!!.notification.actions.single().actionIntent
            launchSimulatedTracking(context, runtime, summary.copy(organizationName = "Other display name"), collector.runningSessionId!!)
            Thread.sleep(2_000)
            assertEquals(context.getString(R.string.enterprise_tracking_notification_gap_provider), text())
            assertEquals(context.getString(R.string.enterprise_tracking_notification_title, summary.organizationName), title())
            assertEquals(stop, trackingNotification()!!.notification.actions.single().actionIntent)
        } finally { shell("settings put secure location_mode 3") }
        val recorded = collector.state.value.recorded
        waitFor("a fix after location returned", 120) { collector.state.value.gap == null && collector.state.value.recorded > recorded }
        waitFor("the normal notification text", 10) { text() == context.getString(R.string.enterprise_tracking_notification_text) }
        val view = tracking.screen(source.account(), partition).session(trip)!!
        assertNull(view.openGap); assertEquals(TrackingGapReason.PROVIDER_DISABLED, view.gaps.last().reason)
        assertFalse("No coordinate in the notification", trackingNotification()!!.notification.extras.toString().contains("-15."))
        trackingNotification()!!.notification.actions.single().actionIntent.send()
        waitFor("the stop from the notification") { trackingNotification() == null && runtime.collector == null }
    }

    /** EMP-GPS-015 (B-BR-EMP-548): the indicator's source follows the shipped service from its listener to its stop. */
    @Test fun theIndicatorSourceFollowsTheShippedServiceFromItsListenerToItsStop(): Unit = runBlocking {
        assertNull(runtime.activity.first())
        val trip = startTrip()
        val session = listen(trip)
        val active = runtime.activity.first()!!
        assertEquals(session, active.sessionId); assertEquals(trip, active.tripId); assertEquals(partition, active.partition)
        assertEquals(summary.organizationName, active.organizationName); assertEquals(LocationPermission.PRECISE, active.precision)
        trackingNotification()!!.notification.actions.single().actionIntent.send()
        waitFor("the stop from the notification") { trackingNotification() == null && runtime.collector == null }
        assertNull("hidden at once when the listener is released", runtime.activity.first())
    }

    @Test fun recoveryRequiresAnotherTapAndTheIndicatorShowsOnlyTheGrantedPrecision(): Unit = runBlocking {
        val approximate = InstrumentationRegistry.getArguments().getString("enterpriseAccuracy") == "approximate"
        val permission = if (approximate) LocationPermission.APPROXIMATE else LocationPermission.PRECISE
        assertEquals(!approximate, ContextCompat.checkSelfPermission(context, Manifest.permission.ACCESS_FINE_LOCATION) == PackageManager.PERMISSION_GRANTED)
        val trip = startTrip()
        val session = listen(trip, permission)
        assertEquals(permission, runtime.activity.first()!!.precision)
        // Stop the Android component without a tracking transition, preserving the protected test queue.
        assertTrue(context.stopService(Intent(context, OrganizationTrackingService::class.java)))
        waitFor("the listener to disappear") { runtime.collector == null && trackingNotification() == null }
        val boot = "boot-" + Settings.Global.getInt(context.contentResolver, Settings.Global.BOOT_COUNT, 0)
        assertEquals(1, tracking.recover(source.account(), partition, runtime::running, boot, TrackingDevice(permission, true)))
        val interrupted = tracking.screen(source.account(), partition).session(trip)!!
        assertEquals(TrackingSessionState.INTERRUPTED, interrupted.state)
        assertEquals(TrackingCause.PROCESS_STOPPED, interrupted.cause)
        assertNull(runtime.activity.first())
        assertNull(trackingNotification())
        assertEquals(session, listen(trip, permission))
        assertEquals(permission, runtime.activity.first()!!.precision)
        assertEquals(approximate, tracking.screen(source.account(), partition).session(trip)!!.coarse)
        trackingNotification()!!.notification.actions.single().actionIntent.send()
        waitFor("the driver's stop") { runtime.collector == null && trackingNotification() == null }
    }

    @Test fun anUnarmedStartFromAnotherCompanyCannotRelabelTheActiveNotification(): Unit = runBlocking {
        val session = listen(startTrip())
        val active = requireNotNull(runtime.collector)
        val expectedTitle = context.getString(R.string.enterprise_tracking_notification_title, summary.organizationName)
        assertEquals(expectedTitle, title())
        val foreign = EnterprisePartition.of(partition.ownerAccount, partition.origin, id())
        val before = active.state.value.recorded
        ContextCompat.startForegroundService(context, OrganizationTrackingService.startIntent(context, foreign, id(), "Other company"))
        waitFor("a new fix from the original listener", 120) { active.state.value.recorded > before }
        assertSame(active, runtime.collector)
        assertEquals(session, active.runningSessionId)
        assertEquals(partition, runtime.activity.first()?.partition)
        assertEquals(expectedTitle, title())
        trackingNotification()!!.notification.actions.single().actionIntent.send()
        waitFor("the original stop action") { runtime.collector == null && trackingNotification() == null }
    }

    @Test fun aLateReleaseCannotStopADifferentTrip(): Unit = runBlocking {
        val previous = listen(startTrip())
        lateinit var delayed: Intent
        val holding = object : ContextWrapper(context) {
            override fun startService(service: Intent): ComponentName? {
                delayed = service
                return null
            }
        }
        AndroidTrackingServiceLauncher(holding, runtime, SimulatedGpsContext(summary)).release(previous)
        val oldStop = trackingNotification()!!.notification.actions.single().actionIntent
        oldStop.send()
        waitFor("the previous listener to stop") { runtime.collector == null && trackingNotification() == null }
        val current = listen(startTrip())
        val active = requireNotNull(runtime.collector)
        val currentStop = trackingNotification()!!.notification.actions.single().actionIntent
        assertNotEquals(oldStop, currentStop)
        val before = active.state.value.recorded
        context.startService(delayed)
        waitFor("the new listener to continue", 120) { active.state.value.recorded > before || runtime.collector == null }
        assertSame(active, runtime.collector)
        assertEquals(current, active.runningSessionId)
        currentStop.send()
        waitFor("the new stop action") { runtime.collector == null && trackingNotification() == null }
    }

    @Test fun pausingAndFinishingReleaseTheRightListenerEvenAfterResumingTheSameSession(): Unit = runBlocking {
        val trip = startTrip()
        val first = listen(trip)
        val launcher = AndroidTrackingServiceLauncher(context, runtime, SimulatedGpsContext(summary))
        val original = requireNotNull(runtime.collector)
        waitFor("the first observation", 120) { original.state.value.recorded > 0 }
        val oldStop = trackingNotification()!!.notification.actions.single().actionIntent
        trips.lifecycle(source.account(), partition, trip, TripCommand.PAUSE, null)
        assertEquals(TrackingSessionState.SUSPENDED, tracking.follow(source.account(), partition, trip)!!.state)
        launcher.release(first)
        waitFor("the paused listener to stop") { runtime.collector == null && trackingNotification() == null }
        val paused = original.state.value.accepted
        Thread.sleep(4_000)
        assertEquals(paused, original.state.value.accepted)
        trips.lifecycle(source.account(), partition, trip, TripCommand.RESUME, null)
        assertNull(runtime.collector)
        val resumed = listen(trip)
        assertEquals(first, resumed)
        val active = requireNotNull(runtime.collector)
        assertNotEquals(oldStop, trackingNotification()!!.notification.actions.single().actionIntent)
        assertThrows(android.app.PendingIntent.CanceledException::class.java) { oldStop.send() }
        waitFor("a fix only after the driver's new tap", 120) { active.state.value.recorded > 0 }
        trips.finish(source.account(), partition, trip, TripCapture.Absent("Synthetic"))
        assertEquals(TrackingSessionState.ENDED, tracking.follow(source.account(), partition, trip)!!.state)
        launcher.release(resumed)
        waitFor("the ended listener to stop") { runtime.collector == null && trackingNotification() == null }
        val ended = active.state.value.accepted
        Thread.sleep(4_000)
        assertEquals(ended, active.state.value.accepted)
    }

    @Test fun aSessionGrantedWhileAnotherIsCollectedIsInterruptedNeverShownRecording(): Unit = runBlocking {
        val first = startTrip()
        val listening = listen(first)
        val collector = runtime.collector!!
        // A second trip's tracking tap (written before the screen knew) and its grant: the one listener stays with the first.
        val second = startTrip()
        val other = tracking.start(source.account(), summary, second, TrackingDevice(LocationPermission.PRECISE, true))
        assertEquals(TrackingSessionState.RECORDING, other.state)
        launchSimulatedTracking(context, runtime, summary.copy(organizationName = "Other display name"), other.sessionId)
        waitFor("the second session interrupted") {
            runBlocking { tracking.screen(source.account(), partition).session(second)!!.state } == TrackingSessionState.INTERRUPTED
        }
        val interrupted = tracking.screen(source.account(), partition).session(second)!!
        assertEquals(TrackingCause.PROCESS_STOPPED, interrupted.cause)
        assertSame(collector, runtime.collector)
        assertEquals(listening, collector.runningSessionId)
        assertEquals(TrackingSessionState.RECORDING, tracking.screen(source.account(), partition).session(first)!!.state)
        assertNotNull(trackingNotification())
        assertEquals(context.getString(R.string.enterprise_tracking_notification_title, summary.organizationName), title())
        trackingNotification()!!.notification.actions.single().actionIntent.send()
        waitFor("the stop from the notification") { trackingNotification() == null && runtime.collector == null }
    }
}
