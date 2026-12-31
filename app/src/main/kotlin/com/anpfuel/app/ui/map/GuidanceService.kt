package com.anpfuel.app.ui.map

import android.Manifest
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.location.Location
import android.location.LocationManager
import android.os.Build
import android.os.Handler
import android.os.IBinder
import android.os.Looper
import android.os.SystemClock
import androidx.core.app.NotificationCompat
import androidx.core.content.ContextCompat
import androidx.core.location.LocationListenerCompat
import androidx.core.location.LocationManagerCompat
import androidx.core.location.LocationRequestCompat
import com.anpfuel.app.R
import com.anpfuel.application.portable.AuthSessionStore
import com.anpfuel.application.usecase.guidance.GuidanceRun
import com.anpfuel.application.usecase.guidance.GuidanceRuntime
import com.anpfuel.domain.routing.GuidancePolicy
import com.anpfuel.domain.routing.NativeRouteRequest
import com.anpfuel.domain.routing.NavigationFix
import com.anpfuel.domain.routing.RoadAvoidance
import com.anpfuel.domain.routing.RoutePoint
import com.anpfuel.maps.engine.GuidanceFeed
import com.anpfuel.maps.engine.MapEngine
import dagger.hilt.android.AndroidEntryPoint
import javax.inject.Inject
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.cancel
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.launch

/**
 * Explicit foreground navigation: the single continuous GPS owner during
 * guidance. Browsing never starts this service. START_NOT_STICKY never
 * restarts GPS after process death; recovery requires explicit resume.
 */
@AndroidEntryPoint
class GuidanceService : Service() {
    @Inject lateinit var engine: MapEngine
    @Inject lateinit var sessions: AuthSessionStore
    @Inject lateinit var mapRepository: com.anpfuel.data.map.MapPackageRepository
    @Inject lateinit var mapStore: com.anpfuel.data.map.MapPackageStore

    private lateinit var recovery: GuidanceRecoveryStore
    private lateinit var voice: LocalGuidanceVoice
    private var run: GuidanceRun? = null
    private var activeOwner = ""
    private var activeRequest: NativeRouteRequest? = null
    private var leasedGeneration: String? = null
    private val leaseEpoch = java.util.concurrent.atomic.AtomicInteger()
    private var locationManager: LocationManager? = null
    private var listener: LocationListenerCompat? = null
    private var pendingFixNanos = 0L
    private var pendingFix: Job? = null
    private var lastFixNanos: Long = 0L
    // A provider can stay enabled while emitting no data (e.g. in a tunnel).
    private val watchSignal = object : Runnable {
        override fun run() {
            val current = this@GuidanceService.run ?: return
            if (!current.checkOwner()) {
                stopGuidance("owner-changed")
                stopSelf()
                return
            }
            if (!isChannelVisible()) {
                stopGuidance("notification-blocked")
                stopSelf()
                return
            }
            val pending = pendingFixNanos.takeIf { pendingFix?.isActive == true }
            if (guidanceSignalExpired(SystemClock.elapsedRealtimeNanos(), lastFixNanos, pending)) {
                signalLost()
            }
            mainHandler.postDelayed(this, 2_000L)
        }
    }

    private fun signalLost() {
        pendingFix?.cancel()
        if (run == null || GuidanceServiceState.current().gpsLost) return
        voice.pause()
        GuidanceServiceState.update { it.pauseSignal(lost = true) }
    }
    private val mainHandler = Handler(Looper.getMainLooper())
    private val ioScope = kotlinx.coroutines.CoroutineScope(kotlinx.coroutines.SupervisorJob() + kotlinx.coroutines.Dispatchers.IO)

    override fun onCreate() {
        super.onCreate()
        recovery = GuidanceRecoveryStore(this)
        voice = LocalGuidanceVoice(applicationContext)
    }

    override fun onBind(intent: Intent?): IBinder? = null

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        when (intent?.action) {
            ACTION_STOP -> {
                stopGuidance("explicit-stop")
                stopSelf()
                return START_NOT_STICKY
            }
            ACTION_VOICE -> {
                if (run == null) stopSelf()
                else {
                    val muted = intent.getBooleanExtra("muted", false)
                    if (muted) voice.pause()
                    GuidanceServiceState.update { it.copy(voiceMuted = muted) }
                }
                return START_NOT_STICKY
            }
            ACTION_START -> {
                if (run != null) return START_NOT_STICKY
                val owner = currentOwner()
                if (!guidanceOwnerReady(intent.getStringExtra("owner"), owner)) {
                    GuidanceServiceState.update { GuidanceUiState(error = "start-refused") }
                    stopSelf(startId)
                    return START_NOT_STICKY
                }
                val request = intent.toRouteRequest() ?: run {
                    GuidanceServiceState.update { it.copy(active = false, starting = false, error = "invalid") }
                    stopSelf()
                    return START_NOT_STICKY
                }
                startGuidance(owner, request)
                return START_NOT_STICKY
            }
            else -> {
                stopSelf()
                return START_NOT_STICKY
            }
        }
    }

    private fun currentOwner(): String {
        return try {
            sessions.load()?.accountId ?: "anonymous"
        } catch (_: Exception) {
            ""
        }
    }

    private fun startGuidance(owner: String, request: NativeRouteRequest) {
        // Foreground must be entered immediately; failures below stop explicitly.
        val foreground = runCatching { startForegroundWithAction(request) }.isSuccess
        // Fence 1: precise foreground location, enabled GPS, visible notifications.
        if (ContextCompat.checkSelfPermission(this, Manifest.permission.ACCESS_FINE_LOCATION) != PackageManager.PERMISSION_GRANTED) {
            GuidanceServiceState.update { it.copy(active = false, starting = false, error = "no-permission") }
            runCatching { stopForeground(STOP_FOREGROUND_REMOVE) }
            stopSelf()
            return
        }
        val manager = getSystemService(LocationManager::class.java) ?: run {
            GuidanceServiceState.update { it.copy(active = false, starting = false, error = "gps-off") }
            runCatching { stopForeground(STOP_FOREGROUND_REMOVE) }
            stopSelf()
            return
        }
        if (!runCatching { manager.isProviderEnabled(LocationManager.GPS_PROVIDER) }.getOrDefault(false)) {
            GuidanceServiceState.update { it.copy(active = false, starting = false, error = "gps-off") }
            runCatching { stopForeground(STOP_FOREGROUND_REMOVE) }
            stopSelf()
            return
        }
        if (Build.VERSION.SDK_INT >= 33) {
            if (ContextCompat.checkSelfPermission(this, Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED) {
                GuidanceServiceState.update { it.copy(active = false, starting = false, error = "notification-blocked") }
                runCatching { stopForeground(STOP_FOREGROUND_REMOVE) }
                stopSelf()
                return
            }
        }
        if (!foreground || !isChannelVisible()) {
            GuidanceServiceState.update { it.copy(active = false, starting = false, error = "notification-blocked") }
            runCatching { stopForeground(STOP_FOREGROUND_REMOVE) }
            stopSelf()
            return
        }
        // The service owns the single continuous subscription; the engine owns native following.
        // onStartCommand already runs on Main, so call directly there to avoid self-deadlock.
        val runtime = object : GuidanceRuntime {
            override fun startNative(): Boolean {
                if (android.os.Looper.myLooper() == android.os.Looper.getMainLooper()) {
                    return try {
                        engine.startGuidance(request)
                    } catch (_: Exception) {
                        false
                    }
                }
                var ok = false
                val latch = java.util.concurrent.CountDownLatch(1)
                mainHandler.post {
                    try {
                        ok = engine.startGuidance(request)
                    } finally {
                        latch.countDown()
                    }
                }
                latch.await(5, java.util.concurrent.TimeUnit.SECONDS)
                return ok
            }
            override fun stopNative() {
                if (android.os.Looper.myLooper() == android.os.Looper.getMainLooper()) {
                    runCatching { engine.stopGuidance() }
                    return
                }
                val latch = java.util.concurrent.CountDownLatch(1)
                mainHandler.post {
                    try {
                        engine.stopGuidance()
                    } finally {
                        latch.countDown()
                    }
                }
                latch.await(5, java.util.concurrent.TimeUnit.SECONDS)
            }
            override fun startLocation() = startLocationUpdates()
            override fun stopLocation() = stopLocationUpdates()
            override fun startVoice() {
                voice.start(request.language) { available ->
                    GuidanceServiceState.update { it.copy(voiceUnavailable = !available) }
                }
            }
            override fun pauseVoice() = voice.pause()
            override fun stopVoice() = voice.stop()
        }
        val next = GuidanceRun(owner, ::currentOwner, runtime)
        if (!next.start()) {
            GuidanceServiceState.update { it.copy(active = false, starting = false, error = "start-refused") }
            runCatching { stopForeground(STOP_FOREGROUND_REMOVE) }
            stopSelf()
            return
        }
        run = next
        activeOwner = owner
        activeRequest = request
        lastFixNanos = SystemClock.elapsedRealtimeNanos()
        // Hold the active map generation while navigating: deletion/update must
        // refuse or postpone instead of unmapping files under native readers.
        val epoch = leaseEpoch.incrementAndGet()
        ioScope.launch {
            try {
                val active = mapStore.activeGeneration()?.generation
                if (active != null) {
                    // Acquire, attach and release on Main. A late lookup cannot
                    // strand a generation lease after Stop or an owner change.
                    mainHandler.post {
                        if (run === next && leaseEpoch.get() == epoch) {
                            mapRepository.acquireGenerationLease(active)
                            leasedGeneration = active
                        }
                    }
                }
            } catch (_: Exception) {
            }
        }
        if (!next.checkOwner()) {
            stopGuidance("owner-changed")
            stopSelf()
            return
        }
        if (!recovery.save(owner, request)) {
            stopGuidance("storage-failed")
            GuidanceServiceState.update { it.copy(active = false, starting = false, error = "storage-failed") }
            runCatching { stopForeground(STOP_FOREGROUND_REMOVE) }
            stopSelf()
            return
        }
        mainHandler.postDelayed(watchSignal, 2_000L)
        GuidanceServiceState.update {
            it.copy(
                active = true, starting = false, arrived = false, owner = owner,
                destinationLabel = request.points.last().label, error = null,
                rerouteFailed = false, resumeAvailable = false,
            )
        }
    }

    private fun isChannelVisible(): Boolean = runCatching {
        val manager = getSystemService(NotificationManager::class.java) ?: return false
        guidanceVisible(manager.areNotificationsEnabled(), manager.getNotificationChannel(CHANNEL_ID)?.importance)
    }.getOrDefault(false)

    private fun startForegroundWithAction(request: NativeRouteRequest) {
        val manager = getSystemService(NotificationManager::class.java)
        if (Build.VERSION.SDK_INT >= 26) {
            runCatching {
                manager?.createNotificationChannel(
                    NotificationChannel(CHANNEL_ID, getString(R.string.map23_notification_title), NotificationManager.IMPORTANCE_LOW),
                )
            }
        }
        val stopIntent = Intent(this, GuidanceService::class.java).setAction(ACTION_STOP)
        val stopPending = PendingIntent.getService(this, 0, stopIntent, PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE)
        val notification: Notification = NotificationCompat.Builder(this, CHANNEL_ID)
            .setContentTitle(getString(R.string.map23_notification_title))
            .setContentText(request.points.lastOrNull()?.label ?: "")
            .setSmallIcon(android.R.drawable.ic_menu_mylocation)
            .setOngoing(true)
            .addAction(android.R.drawable.ic_menu_close_clear_cancel, getString(R.string.map23_stop_action), stopPending)
            .build()
        if (Build.VERSION.SDK_INT >= 29) {
            startForeground(NOTIFICATION_ID, notification, android.content.pm.ServiceInfo.FOREGROUND_SERVICE_TYPE_LOCATION)
        } else {
            startForeground(NOTIFICATION_ID, notification)
        }
    }

    private fun startLocationUpdates() {
        val manager = getSystemService(LocationManager::class.java) ?: throw SecurityException("location unavailable")
        locationManager = manager
        val active = object : LocationListenerCompat {
            override fun onLocationChanged(location: Location) {
                if (listener === this) onFix(location)
            }
            override fun onProviderDisabled(provider: String) {
                if (listener === this) signalLost()
            }
            // Only a fresh sample may end the lost state.
            override fun onProviderEnabled(provider: String) = Unit
        }
        val request = LocationRequestCompat.Builder(1_000L)
            .setQuality(LocationRequestCompat.QUALITY_HIGH_ACCURACY)
            .build()
        listener = active
        if (Build.VERSION.SDK_INT >= 31 && manager.isProviderEnabled(LocationManager.FUSED_PROVIDER)) {
            try {
                LocationManagerCompat.requestLocationUpdates(manager, LocationManager.FUSED_PROVIDER, request, active, Looper.getMainLooper())
                return
            } catch (_: IllegalArgumentException) {
                // The provider can disappear between enumeration and registration.
            }
        }
        LocationManagerCompat.requestLocationUpdates(manager, LocationManager.GPS_PROVIDER, request, active, Looper.getMainLooper())
    }

    private fun stopLocationUpdates() {
        pendingFix?.cancel()
        pendingFix = null
        val previous = listener ?: return
        listener = null
        val manager = locationManager ?: return
        locationManager = null
        runCatching { LocationManagerCompat.removeUpdates(manager, previous) }
    }

    private fun onFix(location: Location) {
        val current = run ?: return
        pendingFix?.cancel()
        val nowNanos = SystemClock.elapsedRealtimeNanos()
        val fix = NavigationFix(
            latitude = location.latitude,
            longitude = location.longitude,
            accuracyMeters = if (location.hasAccuracy()) location.accuracy else Float.NaN,
            timeMillis = location.time,
            elapsedRealtimeNanos = location.elapsedRealtimeNanos,
            altitudeMeters = if (location.hasAltitude()) location.altitude else 0.0,
            speedMetersPerSecond = if (location.hasSpeed()) location.speed else 0f,
            bearingDegrees = if (location.hasBearing()) location.bearing else 0f,
            hasBearing = location.hasBearing(),
        )
        // accept() checks the owner before validating the sample and releases
        // all resources synchronously if the session no longer matches.
        if (!current.accept(fix, nowNanos)) {
            if (!current.active) {
                stopGuidance("owner-changed")
                stopSelf()
            } else {
                GuidanceServiceState.update { it.pauseSignal(lost = false) }
            }
            return
        }
        // Submit immediately on Main, then let the SDK deliver the position
        // back to Main. Only this run's latest live fix may publish or speak.
        pendingFixNanos = fix.elapsedRealtimeNanos
        pendingFix = ioScope.launch(Dispatchers.Main.immediate) {
            val feed = try {
                engine.feedGuidanceFix(fix, SystemClock.elapsedRealtimeNanos())
            } catch (cancelled: CancellationException) {
                throw cancelled
            } catch (_: Exception) {
                null
            }
            ensureActive()
            if (run !== current) return@launch
            if (!current.checkOwner()) {
                stopGuidance("owner-changed")
                stopSelf()
                return@launch
            }
            if (guidanceSignalExpired(SystemClock.elapsedRealtimeNanos(), fix.elapsedRealtimeNanos)) {
                signalLost()
                return@launch
            }
            applyFeed(fix, feed, location.hasSpeed())
        }
    }

    private fun applyFeed(fix: NavigationFix, feed: GuidanceFeed?, hasSpeed: Boolean) {
        if (feed == null || feed.unreliableFix) {
            voice.pause()
            GuidanceServiceState.update { it.pauseSignal(lost = false) }
            return
        }
        lastFixNanos = fix.elapsedRealtimeNanos
        if (feed.arrived) {
            stopGuidance("arrived")
            stopSelf()
            return
        }
        val previous = GuidanceServiceState.current()
        val next = previous.advance(feed, System.currentTimeMillis()).copy(
            speedCmPerSecond = fix.speedMetersPerSecond.takeIf { hasSpeed && it.isFinite() && it >= 0f }
                ?.let { (it * 100).toInt() },
        )
        if (next.instructionsPaused || next.routeRevision != previous.routeRevision) voice.pause()
        GuidanceServiceState.update { next }
        if (!next.instructionsPaused && !next.voiceMuted && GuidancePolicy.nativeLocaleFor(activeRequest?.language ?: "en") != null) {
            next.notifications.firstOrNull { it.isNotBlank() }?.let(voice::speak)
        }
    }

    private fun stopGuidance(reason: String) {
        mainHandler.removeCallbacks(watchSignal)
        val destination = activeRequest?.points?.lastOrNull()?.label.orEmpty()
        runCatching { voice.stop() }
        runCatching { stopLocationUpdates() }
        val current = run
        run = null
        if (current != null) runCatching { current.stop() }
        else if (engine.isGuiding()) runCatching { engine.stopGuidance() }
        activeRequest = null
        leaseEpoch.incrementAndGet()
        leasedGeneration?.let { leased ->
            leasedGeneration = null
            runCatching { mapRepository.releaseGenerationLease(leased) }
        }
        // Explicit stop invalidates callbacks, audio, location, native and recovery.
        recovery.clear()
        GuidanceServiceState.update {
            GuidanceUiState(
                arrived = reason == "arrived",
                destinationLabel = destination.takeIf { reason == "arrived" }.orEmpty(),
                error = reason.takeUnless { it in setOf("explicit-stop", "owner-changed", "arrived") },
            )
        }
        runCatching { stopForeground(STOP_FOREGROUND_REMOVE) }
    }

    override fun onDestroy() {
        mainHandler.removeCallbacks(watchSignal)
        // Process death never restarts GPS: keep saved recovery for explicit resume.
        runCatching { voice.stop() }
        runCatching { stopLocationUpdates() }
        runCatching { run?.stop() }
        run = null
        leaseEpoch.incrementAndGet()
        leasedGeneration?.let { leased ->
            leasedGeneration = null
            runCatching { mapRepository.releaseGenerationLease(leased) }
        }
        ioScope.cancel()
        GuidanceServiceState.update { if (it.active) GuidanceUiState() else it }
        super.onDestroy()
    }

    companion object {
        const val ACTION_START = "com.anpfuel.action.GUIDANCE_START"
        const val ACTION_STOP = "com.anpfuel.action.GUIDANCE_STOP"
        private const val ACTION_VOICE = "com.anpfuel.action.GUIDANCE_VOICE"
        const val CHANNEL_ID = "guidance"
        const val NOTIFICATION_ID = 4201

        fun startIntent(context: Context, owner: String, request: NativeRouteRequest): Intent {
            return Intent(context, GuidanceService::class.java).setAction(ACTION_START)
                .putExtra("owner", owner)
                .putExtra("language", request.language)
                .putExtra("avoid", ArrayList(request.avoid.map { it.name }))
                .putExtra("lat", request.points.map { it.latitude }.toDoubleArray())
                .putExtra("lon", request.points.map { it.longitude }.toDoubleArray())
                .putExtra("label", ArrayList(request.points.map { it.label.take(512) }))
        }

        fun voiceIntent(context: Context, muted: Boolean): Intent =
            Intent(context, GuidanceService::class.java).setAction(ACTION_VOICE).putExtra("muted", muted)

        fun stopIntent(context: Context): Intent {
            return Intent(context, GuidanceService::class.java).setAction(ACTION_STOP)
        }

        private fun Intent.toRouteRequest(): NativeRouteRequest? {
            return try {
                val lat = getDoubleArrayExtra("lat") ?: return null
                val lon = getDoubleArrayExtra("lon") ?: return null
                val labels = getStringArrayListExtra("label") ?: ArrayList()
                val avoidNames = getStringArrayListExtra("avoid") ?: ArrayList()
                if (lat.size != lon.size || lat.size !in 2..102) return null
                val points = lat.indices.map { index ->
                    RoutePoint(lat[index], lon[index], labels.getOrElse(index) { "" })
                }
                val avoid = avoidNames.mapNotNull { runCatching { RoadAvoidance.valueOf(it) }.getOrNull() }.toSet()
                val language = getStringExtra("language") ?: "en"
                NativeRouteRequest(points, avoid, language).also { it.validate() }
            } catch (_: Exception) {
                null
            }
        }
    }
}
