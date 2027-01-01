package com.anpfuel.maps.engine

import android.annotation.SuppressLint
import android.content.Context
import android.os.Handler
import android.os.Looper
import android.os.SystemClock
import android.util.Log
import android.view.Choreographer
import android.view.MotionEvent
import android.view.View
import androidx.compose.ui.unit.IntRect
import androidx.compose.ui.unit.IntSize
import app.organicmaps.sdk.util.Config
import app.organicmaps.sdk.Framework
import app.organicmaps.sdk.Map as NativeMap
import app.organicmaps.sdk.MapViewHelper
import app.organicmaps.sdk.OrganicMaps
import app.organicmaps.sdk.PlacePageActivationListener
import app.organicmaps.sdk.location.LocationState
import app.organicmaps.sdk.location.LocationListener
import android.location.Location
import app.organicmaps.sdk.bookmarks.data.BookmarkCategory
import app.organicmaps.sdk.bookmarks.data.BookmarkManager
import app.organicmaps.sdk.bookmarks.data.DataChangedListener
import app.organicmaps.sdk.bookmarks.data.FeatureId
import app.organicmaps.sdk.bookmarks.data.MapObject
import app.organicmaps.sdk.location.AndroidNativeProvider
import app.organicmaps.sdk.location.BaseLocationProvider
import app.organicmaps.sdk.location.LocationProviderFactory
import app.organicmaps.sdk.search.SearchEngine
import app.organicmaps.sdk.search.SearchListener
import app.organicmaps.sdk.search.SearchResult
import app.organicmaps.sdk.sound.TtsPlayer
import app.organicmaps.sdk.location.NavigationFixBridge
import app.organicmaps.sdk.location.TrackRecorder
import app.organicmaps.sdk.routing.RoutingInfo
import app.organicmaps.sdk.util.ConnectionState
import app.organicmaps.sdk.widget.placepage.PlacePageData
import com.anpfuel.domain.routing.GuidancePolicy
import com.anpfuel.domain.routing.NativeRouteRequest
import com.anpfuel.domain.routing.NativeRoutePreview
import com.anpfuel.domain.routing.RoutePoint
import com.anpfuel.domain.routing.NativeRouteResult
import com.anpfuel.domain.routing.NavigationFix
import com.anpfuel.domain.routing.NavigationProgress
import com.anpfuel.domain.routing.RouteManeuver
import kotlin.math.atan
import kotlin.math.exp
import kotlin.math.floor
import kotlin.math.ln
import kotlin.math.log2
import kotlin.math.tan
import java.io.File

/**
 * Real CoMaps-derived adapter. It owns initialization, the map surface, search,
 * car routing and a bookmarked Abastevo overlay; no app.organicmaps type is
 * exposed to callers.
 */
private const val OVERLAY_IMPORT_TIMEOUT_MS = 5_000L

class ComapsMapEngine(
    private val flavor: String = "fdroid",
    private val versionCode: Int = 1,
    private val versionName: String = "1",
    private val startupWorker: java.util.concurrent.Executor = java.util.concurrent.Executor {
        Thread(it, "MapFramework").start()
    },
) : MapEngine {
    private var organicMaps: OrganicMaps? = null
    @Volatile private var initializing = false
    @Volatile private var initialized = false
    private var startupFailed = false
    override val canRetryStartup: Boolean get() = !startupFailed
    private var surfaceGeneration = 0L
    @Volatile private var renderingReady = false
    private var appContext: Context? = null
    private var stationFrame: StationViewport? = null
    private var backgroundTap: (() -> Unit)? = null
    private var overlayListener: ((MapOverlaySelection) -> Unit)? = null
    private var placePageListener: PlacePageActivationListener? = null
    private var searchSession: OfflineSearchSession? = null
    private val routePlanner = ComapsRoutePlanner { initialized }
    private var overlayCategory = -1L
    /** Bumped by camera commands that may zoom or rotate (B-BR-MAP-FOCUS-02). */
    @Volatile private var cameraEpoch = 0L
    private var surfaceTouchObserver: ((MapSurfaceTouch) -> Unit)? = null
    /** Pins on the map now, by their placemark text, and their bookmark ids. */
    private val overlayPinIds = HashMap<String, Long>()
    /** One import at a time; the newest request waits for it (B-BR-MAP-OVERLAY-01). */
    private var overlayImporting = false
    private var queuedOverlay: List<MapOverlayMarker>? = null
    private var overlayImportFailures = 0
    private var overlayClusters: List<MapOverlayCluster> = emptyList()
    private var overlayLoadingListener: BookmarkManager.BookmarksLoadingListener? = null
    private var overlayCategoriesListener: DataChangedListener? = null
    private var overlayGeneration = System.currentTimeMillis()
    // Seeded per process: highlight categories persist in the bookmark store,
    // so a category left by an earlier process can never match the current one.
    private var highlightGeneration = System.currentTimeMillis()
    private var highlightedMarker: MapOverlayMarker? = null

    /** Last pins sent by discovery, redrawn without the focused one when the focus moves. */
    private var lastOverlayMarkers: List<MapOverlayMarker> = emptyList()
    private var highlightListener: DataChangedListener? = null
    private var firstFixListener: LocationListener? = null
    private var firstFixCenters = false
    private val hostTokens = mutableSetOf<Any>()
    private val readyCallbacks = MapReadyCallbacks()
    private val publication = MapPublicationGate()
    private var searchGeneration = 0L
    @Volatile
    private var lastViewport: MapCamera? = null
    private val cameraKeeper = CameraKeeper(
        send = ::sendCamera,
        shown = ::shownCamera,
        later = { delayMillis, run -> Handler(Looper.getMainLooper()).postDelayed({ run() }, delayMillis) },
        follows = ::followsPerson,
    )
    private var lastReadyRequest: NativeRouteRequest? = null
    private var readyPreview: NativeRoutePreview? = null
    private val navigator = DynamicRoadNavigator()
    private var routeRevision = 0L
    private var guidanceRequest: NativeRouteRequest? = null
    private var guiding = false
    private var guidanceGeneration = 0L
    private val reroute = RerouteClock()
    private val continuity = GuidanceContinuity()
    private val receivedGuidanceFix: Boolean
        get() = driveCamera.latest != null && continuity.hasFreshFix(SystemClock.elapsedRealtimeNanos())
    private var recenterAfterFirstFix = false
    private val driveCamera = DriveCamera()
    private var guidanceSurfaceSize: IntSize? = null

    override fun initialize(context: Context, onReady: () -> Unit): Boolean =
        initialize(context, {}, onReady)

    @Synchronized
    override fun initialize(context: Context, onFailure: () -> Unit, onReady: () -> Unit): Boolean {
        if (Looper.myLooper() != Looper.getMainLooper() || startupFailed) return false
        if (publication.publishing) {
            val app = context.applicationContext
            return publication.defer(onFailure) {
                if (!initialize(app, onFailure, onReady)) onFailure()
            }
        }
        readyCallbacks.add(onFailure, onReady)
        if (initialized) {
            appContext?.let { syncStorageAndReloadOnMain(it, forceReload = false) }
            installPlacePageListener()
            readyCallbacks.take().forEach { it() }
            return true
        }
        if (initializing) return true
        initializing = true
        val accepted = try {
            start(context.applicationContext)
        } catch (_: Exception) {
            false
        } catch (_: LinkageError) {
            false
        }
        if (!accepted) {
            initializing = false
            readyCallbacks.invalidate()
        }
        return accepted
    }

    private fun start(app: Context): Boolean {
        appContext = app
        ConnectionState.INSTANCE.initialize(app)
        val locationFactory = object : LocationProviderFactory {
            override fun isGoogleLocationAvailable(context: Context) = false
            override fun getProvider(
                context: Context,
                listener: BaseLocationProvider.Listener,
            ): BaseLocationProvider = AndroidNativeProvider(context, listener)
        }
        val engine = createMapPlatform {
            OrganicMaps(
                app,
                flavor,
                app.packageName,
                versionCode,
                versionName,
                "${app.packageName}.mapfileprovider",
                locationFactory,
            )
        } ?: return false
        runCatching { Config.setStoragePath(canonicalStorageRoot(app)) }
        organicMaps = engine
        return engine.init({
            initialized = true
            initializing = false
            syncStorageAndReloadOnMain(app, forceReload = false)
            val callbacks = readyCallbacks.take()
            if (callbacks.isNotEmpty()) installPlacePageListener()
            callbacks.forEach { it() }
        }, {
            // A partially published native singleton may not be constructed twice.
            startupFailed = true
            initializing = false
            readyCallbacks.take(success = false).forEach { it() }
        }, ::submitStartup)
    }

    internal fun submitStartup(task: Runnable) {
        try {
            startupWorker.execute(task)
        } catch (error: RuntimeException) {
            startupFailed = true
            throw error
        } catch (error: LinkageError) {
            // The SDK aborts the JNI queue for either kind of submission failure.
            startupFailed = true
            throw error
        }
    }

    override fun newMapView(context: Context): View = newMapView(context, {}, {})

    @SuppressLint("ClickableViewAccessibility") // Observes only. MapView handles and announces touches.
    override fun newMapView(context: Context, onRendered: () -> Unit, onFailure: () -> Unit): View {
        check(initialized) { "Map surface requested before native initialization" }
        renderingReady = false
        val surface = ++surfaceGeneration
        return MapViewHelper.create(context, checkNotNull(organicMaps).locationHelper, {
            lastViewport?.let { vp ->
                if (initialized && surface == surfaceGeneration && !guiding) {
                    cameraEpoch++
                    cameraKeeper.ask(vp)
                }
            }
        }, {
            if (surface == surfaceGeneration) {
                renderingReady = true
                stationFrame?.let(::applyStationFrame)
            }
            onRendered()
        }, {
            if (surface == surfaceGeneration) renderingReady = false
            onFailure()
        }).also { view ->
            view.setOnTouchListener { _, event ->
                if (event.actionMasked == MotionEvent.ACTION_DOWN) {
                    cameraKeeper.release()
                    if (guiding) driveCamera.manual()
                }
                surfaceTouchObserver?.let { observer -> event.toSurfaceTouch()?.let(observer) }
                false
            }
        }
    }

    override fun liveView(): MapLiveView? {
        val center = liveScreenCenter() ?: return null
        return try {
            val mode = LocationState.getMode()
            MapLiveView(
                center,
                Framework.nativeGetDrawScale(),
                cameraEpoch,
                follows = mode == LocationState.FOLLOW || mode == LocationState.FOLLOW_AND_ROTATE,
                waits = mode == LocationState.PENDING_POSITION,
            )
        } catch (_: Exception) {
            null
        }
    }

    override fun setSurfaceTouchObserver(observer: ((MapSurfaceTouch) -> Unit)?) {
        surfaceTouchObserver = observer
    }

    override fun isRenderingReady(): Boolean = renderingReady


    override fun setViewport(latitude: Double, longitude: Double, zoom: Int) {
        if (guiding || !MapCenter(latitude, longitude).isOnMap) return
        val clampedZoom = zoom.coerceIn(1, 20)
        val camera = MapCamera(latitude, longitude, clampedZoom)
        lastViewport = camera
        cameraEpoch++
        if (initialized) cameraKeeper.ask(camera)
    }

    private fun followsPerson(): Boolean {
        val mode = runCatching { LocationState.getMode() }.getOrNull()
        return mode == LocationState.FOLLOW || mode == LocationState.FOLLOW_AND_ROTATE
    }

    private fun sendCamera(camera: MapCamera) {
        if (!initialized || guiding) return
        Framework.nativeZoomToPoint(camera.latitude, camera.longitude, camera.zoom, false)
        Framework.nativeSetViewportCenter(camera.latitude, camera.longitude, camera.zoom)
        Framework.nativeSetSearchViewport(camera.latitude, camera.longitude, camera.zoom)
    }

    private fun shownCamera(): MapCamera? {
        val center = liveScreenCenter() ?: return null
        val scale = runCatching { Framework.nativeGetDrawScale() }.getOrDefault(0)
        return MapCamera(center.latitude, center.longitude, scale)
    }

    override fun focusStation(latitude: Double, longitude: Double) {
        if (!initialized || guiding || latitude !in -90.0..90.0 || longitude !in -180.0..180.0) return
        cameraKeeper.release()
        Framework.nativeStopLocationFollow()
        Framework.nativeZoomToPoint(latitude, longitude, KEEP_STATION_ZOOM, false)
    }

    override fun setStationViewport(marker: MapOverlayMarker?, visible: IntRect, surface: IntSize) {
        if (guiding) return
        val frame = stationViewport(marker, visible, surface) ?: return
        if (stationFrame == null && frame.center == null) return
        stationFrame = frame.takeIf { it.center != null }
        if (initialized && renderingReady) applyStationFrame(frame)
    }

    override fun scrollDown(pixels: Double) {
        if (guiding || !initialized || !renderingReady) return
        cameraKeeper.release()
        NativeMap.onScroll(0.0, pixels)
        // A scroll that arrives as the render thread goes to sleep waits there; a message always wakes it.
        Framework.nativeStopLocationFollow()
    }

    private fun applyStationFrame(frame: StationViewport) {
        if (guiding) return
        // A station chosen after the recenter tap keeps the camera; the late first fix only shows where the person is.
        if (frame.center != null) firstFixCenters = false
        val rect = frame.bounds
        Framework.nativeSetVisibleRect(rect.left, rect.top, rect.right, rect.bottom)
        // CoMaps matches the requested point to the visible rectangle's
        // center, including when the surface is rotated. Never fit the pins.
        frame.center?.let {
            cameraKeeper.release()
            Framework.nativeStopLocationFollow()
            Framework.nativeZoomToPoint(it.latitude, it.longitude, frame.zoom, false)
        }
    }

    private fun liveScreenCenter(): MapCenter? {
        if (!initialized) return null
        return readableCenter(runCatching { Framework.nativeGetScreenRectCenter() }.getOrNull())
    }

    override fun currentCenter(): MapCenter? {
        if (!initialized) return null
        cameraKeeper.pending?.let { return MapCenter(it.latitude, it.longitude) }
        return liveScreenCenter()
            ?: readableCenter(runCatching { Framework.nativeGetParsedCenterLatLon() }.getOrNull())
            ?: lastViewport?.let { MapCenter(it.latitude, it.longitude) }
    }

    override fun currentCamera(): MapCamera? {
        if (!initialized) return null
        val shown = shownCamera()?.let {
            if (it.zoom in 1..20) it else it.copy(zoom = lastViewport?.zoom ?: 13)
        }
        // While a camera is owed, the engine's report is neither believed nor kept.
        val believed = cameraKeeper.believe(shown)?.also { if (!guiding) lastViewport = it }
        return believed ?: lastViewport ?: currentCenter()?.let { MapCamera(it.latitude, it.longitude, 13) }
    }

    override fun lastMapLocation(): MapPosition? =
        organicMaps?.locationHelper?.savedLocation?.let {
            MapPosition(it.latitude, it.longitude, it.accuracy.takeIf { _ -> it.hasAccuracy() }, it.elapsedRealtimeNanos)
        }

    override fun recenter(): Boolean {
        if (!initialized) return false
        val position = organicMaps?.locationHelper?.myPosition ?: return false
        firstFixCenters = true
        showPerson(position.lat, position.lon)
        return true
    }

    /**
     * Goes to where the person is, unless a station was chosen meanwhile. The new
     * epoch takes the markers that the app draws off the screen
     * (B-BR-MAP-MISSION-01); the map jumps after they left.
     */
    private fun showPerson(latitude: Double, longitude: Double) {
        cameraEpoch++
        afterFrames(if (surfaceTouchObserver == null) 0 else MARKERS_LEAVE_FRAMES) {
            if (firstFixCenters) setViewport(latitude, longitude, 15)
        }
    }

    private fun afterFrames(frames: Int, run: () -> Unit) {
        if (frames == 0) run() else Choreographer.getInstance().postFrameCallback { afterFrames(frames - 1, run) }
    }

    override fun startMyLocation(onFix: (MapCenter) -> Unit): Boolean {
        cameraEpoch++
        if (!initialized || guiding) return false
        val helper = organicMaps?.locationHelper ?: return false
        callOnMain {
            try {
                // Pending mode makes the core draw the my-position marker on the first fix.
                if (LocationState.getMode() == LocationState.NOT_FOLLOW_NO_POSITION) {
                    LocationState.nativeStartPendingPositionMode()
                }
                firstFixListener?.let(helper::removeListener)
                val listener = object : LocationListener {
                    override fun onLocationUpdated(location: Location) {
                        helper.removeListener(this)
                        if (firstFixListener === this) firstFixListener = null
                        if (firstFixCenters) showPerson(location.latitude, location.longitude)
                        onFix(MapCenter(location.latitude, location.longitude))
                    }
                }
                firstFixListener = listener
                firstFixCenters = true
                helper.addListener(listener)
                if (!helper.isActive) helper.start()
            } catch (_: SecurityException) {
                // Permission may have been revoked after the recenter control checked it.
                // Do not let a future fix move the map for an abandoned request.
                firstFixListener?.let(helper::removeListener)
                firstFixListener = null
            } catch (error: Exception) {
                Log.e("ComapsMapEngine", "my-location start failed", error)
            }
        }
        return true
    }

    override fun stopMyLocation() {
        if (!initialized) return
        val helper = organicMaps?.locationHelper ?: return
        callOnMain {
            firstFixListener?.let(helper::removeListener)
            firstFixListener = null
            if (helper.isActive) helper.stop()
        }
    }

    override fun isInitialized(): Boolean = initialized

    override fun beginMapPublication(): Boolean {
        check(Looper.myLooper() == Looper.getMainLooper()) { "Native map storage requires Main" }
        return publication.begin(guiding || initializing || startupFailed) { suspendMapReads() }
            .also { accepted -> if (accepted) searchSession?.pause() }
    }

    override fun finishMapPublication(): Boolean {
        check(Looper.myLooper() == Looper.getMainLooper()) { "Native map storage requires Main" }
        return publication.finish {
            !initialized || syncStorageAndReloadOnMain(checkNotNull(appContext), forceReload = true)
        }.also { restored -> if (restored) searchSession?.resume() }
    }

    override fun suspendMapReads(): Boolean {
        if (guiding || initializing || startupFailed) return false
        if (!initialized) return true
        check(Looper.myLooper() == Looper.getMainLooper()) { "Native map storage requires Main" }
        val empty = File(checkNotNull(appContext).filesDir, "map-publication-idle").apply { mkdirs() }
        Framework.nativeChangeWritableDir(empty.canonicalPath + File.separator)
        return true
    }

    override fun reloadMaps(): Boolean {
        if (guiding || publication.publishing) return false
        if (!initialized) return false
        val app = appContext ?: return false
        if (Looper.myLooper() == Looper.getMainLooper()) {
            return syncStorageAndReloadOnMain(app, forceReload = true)
        }
        val latch = java.util.concurrent.CountDownLatch(1)
        var ok = false
        Handler(Looper.getMainLooper()).post {
            try {
                ok = !guiding && !publication.publishing && syncStorageAndReloadOnMain(app, forceReload = true)
            } finally {
                latch.countDown()
            }
        }
        latch.await(5, java.util.concurrent.TimeUnit.SECONDS)
        return ok
    }

    override fun writableDir(): String? {
        if (!initialized) return null
        return try {
            Framework.nativeGetWritableDir()
        } catch (_: Exception) {
            null
        }
    }

    private fun <T> callOnMain(block: () -> T): T {
        if (Looper.myLooper() == Looper.getMainLooper()) return block()
        val task = java.util.concurrent.FutureTask(java.util.concurrent.Callable { block() })
        Handler(Looper.getMainLooper()).post(task)
        return try {
            task.get(5, java.util.concurrent.TimeUnit.SECONDS)
        } catch (error: Exception) {
            task.cancel(false)
            throw error
        }
    }

    override fun isDownloadedMapAtScreenCenter(): Boolean =
        initialized && callOnMain { Framework.nativeIsDownloadedMapAtScreenCenter() }

    override fun downloadedMapsCount(): Int =
        if (!initialized) 0 else callOnMain {
            app.organicmaps.sdk.downloader.MapManager.nativeGetDownloadedCount()
        }

    private fun canonicalStorageRoot(app: Context): String {
        val canonical = runCatching { app.filesDir.canonicalFile }.getOrElse { app.filesDir.absoluteFile }
        val path = canonical.path
        return if (path.endsWith(File.separator)) path else "$path${File.separator}"
    }

    private fun syncStorageAndReloadOnMain(app: Context, forceReload: Boolean): Boolean {
        if (!initialized) return false
        return try {
            val desiredRoot = canonicalStorageRoot(app)
            Config.setStoragePath(desiredRoot)
            val currentDir = Framework.nativeGetWritableDir().orEmpty()
            val currentCanonical = runCatching { File(currentDir).canonicalFile.path }
                .getOrElse { File(currentDir).absolutePath }
            val desiredCanonical = desiredRoot.trimEnd(File.separatorChar)
            if (currentCanonical != desiredCanonical || forceReload) {
                // This JNI call removes/re-registers ALL local maps. ReloadWorldMaps
                // only reloads world overview files and misses regional packages.
                Framework.nativeChangeWritableDir(desiredRoot)
                // Re-registering maps does not invalidate tiles the renderer
                // already drew without them (the native downloader does), so a
                // just-activated region stayed blank until restart. Re-applying
                // the unchanged transliteration setting is the SDK's public
                // call that invalidates the current viewport.
                Config.setTransliteration(Config.isTransliteration())
            }
            lastViewport?.let { vp ->
                Framework.nativeSetSearchViewport(vp.latitude, vp.longitude, vp.zoom)
            }
            true
        } catch (error: Exception) {
            Log.e("ComapsMapEngine", "failed to synchronize storage root and reload maps", error)
            false
        }
    }

    override fun search(
        context: Context,
        query: String,
        onResult: (List<MapSearchResult>) -> Unit,
    ): Boolean {
        if (!initialized || publication.publishing) return false
        cancelSearch()
        val center = currentCenter()
        val zoom = lastViewport?.zoom ?: 13
        val searchContext = context.applicationContext
        val handler = Handler(Looper.getMainLooper())
        val sdk = SearchEngine.INSTANCE
        lateinit var session: OfflineSearchSession
        val listener = object : SearchListener {
            override fun onResultsUpdate(results: Array<SearchResult>, resultTimestamp: Long) {
                if (searchSession !== session || resultTimestamp != searchGeneration) return
                session.update(resultTimestamp, results.mapNotNull { result ->
                    if (result.lat == 0.0 && result.lon == 0.0) null
                    else MapSearchResult(result.name, result.lat, result.lon, result.description?.region)
                })
            }

            override fun onResultsEnd(resultTimestamp: Long) {
                if (searchSession === session) session.end(resultTimestamp)
            }
        }
        session = OfflineSearchSession(
            now = SystemClock::elapsedRealtime,
            nextTicket = { ++searchGeneration },
            launch = { ticket ->
                initialized && !publication.publishing && launchOfflineLookup(
                    setViewport = {
                        if (center != null) Framework.nativeSetSearchViewport(center.latitude, center.longitude, zoom)
                    },
                    submit = {
                        sdk.search(
                            searchContext, query, false, ticket, center != null,
                            center?.latitude ?: 0.0, center?.longitude ?: 0.0,
                        )
                    },
                )
            },
            schedule = { delay, task -> handler.postDelayed(task, delay) },
            unschedule = { handler.removeCallbacks(it) },
            detach = { cancelNative ->
                searchSession = null
                sdk.removeListener(listener)
                if (cancelNative) sdk.cancel()
            },
            deliver = onResult,
        )
        searchSession = session
        sdk.addListener(listener)
        return session.start()
    }

    override fun buildRoute(request: NativeRouteRequest, onResult: (NativeRouteResult) -> Unit): Boolean {
        if (guiding || publication.publishing) return false
        lastReadyRequest = null
        readyPreview = null
        cameraKeeper.release()
        var delivered = false
        return routePlanner.buildRoute(request) { result ->
            if (!guiding && !delivered) {
                delivered = true
                lastReadyRequest = request.takeIf { result is NativeRouteResult.Ready }
                readyPreview = (result as? NativeRouteResult.Ready)?.preview
                onResult(result)
            } else if (guiding && result is NativeRouteResult.Ready) {
                replaceGuidanceRoad(result.preview)
            }
        }
    }

    private fun replaceGuidanceRoad(preview: NativeRoutePreview?) {
        if (preview == null) navigator.clear() else navigator.bind(preview)
        continuity.replacement()
        reroute.replacementReceived()
        driveCamera.invalidate()
        routeRevision++
    }

    override fun startGuidance(request: NativeRouteRequest): Boolean {
        cameraEpoch++
        check(Looper.myLooper() == Looper.getMainLooper()) { "Guidance requires Main" }
        request.validate()
        if (!initialized || !renderingReady || guiding || publication.publishing || !Framework.nativeIsRouteBuilt()) return false
        val ready = lastReadyRequest ?: return false
        if (!GuidancePolicy.sameRoute(ready, request)) return false
        cameraKeeper.release()
        return try {
            stopMyLocation()
            // Never record a trace while guiding; the service owns no saved track.
            runCatching {
                if (TrackRecorder.nativeIsTrackRecordingEnabled()) {
                    TrackRecorder.nativeStopTrackRecording()
                }
            }
            readyPreview?.let { navigator.bind(it) }
            routeRevision++
            Framework.nativeFollowRoute()
            runCatching {
                if (TrackRecorder.nativeIsTrackRecordingEnabled()) {
                    TrackRecorder.nativeStopTrackRecording()
                }
            }
            val locale = GuidancePolicy.nativeLocaleFor(request.language) ?: "en"
            TtsPlayer.configureNativeNotifications(locale, true)
            guidanceRequest = request
            guiding = true
            guidanceGeneration++
            reroute.reset()
            continuity.reset()
            driveCamera.clear()
            recenterAfterFirstFix = false
            true
        } catch (_: Exception) {
            navigator.clear()
            guiding = false
            guidanceRequest = null
            false
        }
    }

    override suspend fun feedGuidanceFix(fix: NavigationFix, nowNanos: Long): GuidanceFeed? {
        check(Looper.myLooper() == Looper.getMainLooper()) { "Guidance requires Main" }
        if (!guiding) return null
        val receivedAt = SystemClock.elapsedRealtimeNanos()
        if (!continuity.hasFreshFix(nowNanos)) {
            reroute.interrupt()
            driveCamera.invalidate()
        }
        if (!continuity.accept(fix, nowNanos)) return rejectGuidanceFix()
        return try {
            runCatching {
                if (TrackRecorder.nativeIsTrackRecordingEnabled()) {
                    TrackRecorder.nativeStopTrackRecording()
                }
            }
            // The renderer owns the exact screen projection. Never move the raw
            // position onto the planned road before the SDK checks for a detour.
            val generation = guidanceGeneration
            val revision = routeRevision
            val match = navigator.update(fix, nowNanos, continuity.relocated)
            if (navigator.isBound && match == null) return rejectGuidanceFix()
            val heading = fix.sdkCourse(match, reroute.needsGeometry)
            val before = if (fix.speedMetersPerSecond > 0f && match?.snapped == true && !reroute.needsGeometry) {
                Framework.nativeGetRouteFollowingInfo()?.completionPercent
            } else null
            NavigationFixBridge.forward(
                fix.timeMillis,
                fix.latitude,
                fix.longitude,
                fix.accuracyMeters,
                fix.altitudeMeters,
                fix.speedMetersPerSecond,
                heading,
            )
            var latest: RoutingInfo? = null
            val valid = continuity.awaitNativeUpdate(
                fix,
                ready = {
                    val info = Framework.nativeGetRouteFollowingInfo()
                    latest = info
                    before == null || info?.routingSessionState != RoutingInfo.RoutingSessionState.OnRoute ||
                        info.completionPercent != before
                },
                clock = { nowNanos + (SystemClock.elapsedRealtimeNanos() - receivedAt) },
            )
            if (!guiding || generation != guidanceGeneration) return null
            if (revision != routeRevision) {
                return GuidanceFeed(null, routeRevision = routeRevision, deviation = true)
            }
            if (!valid) return null
            if (Framework.nativeIsRouteFinished()) {
                continuity.interrupt()
                return GuidanceFeed(null, arrived = true, routeRevision = routeRevision)
            }

            val info = latest
            if (info == null) {
                continuity.interrupt()
                updateGuidanceCamera(fix, match, onRoad = false)
                val expired = reroute.update(true, true, fix.elapsedRealtimeNanos)
                return GuidanceFeed(null, routeRevision = routeRevision, deviation = true, rerouteRecoverable = expired)
            }
            val progress = info.toNavigationProgress(emptyList())
            val state = info.routingSessionState
            val onRoute = state == RoutingInfo.RoutingSessionState.OnRoute
            val rebuilding = state == RoutingInfo.RoutingSessionState.RouteRebuilding ||
                state == RoutingInfo.RoutingSessionState.RouteNeedsRebuild ||
                state == RoutingInfo.RoutingSessionState.RouteBuilding ||
                state == RoutingInfo.RoutingSessionState.NoValidRoute
            if (onRoute && reroute.needsGeometry) {
                // Some SDK rebuilds complete without a planning callback.
                val geometry = Framework.nativeGetRouteJunctionPoints(Double.POSITIVE_INFINITY)
                    .orEmpty().map { RoutePoint(it.mLat, it.mLon, "") }
                val meters = progress.remainingMeters
                val replacement = if (geometry.size >= 2 && meters > 0 && meters.isFinite()) {
                    NativeRoutePreview(meters, info.totalTimeInSeconds, geometry, emptyList(), false)
                } else null
                replaceGuidanceRoad(replacement)
            }

            // A callback during forwarding or the fallback above invalidates this projection.
            val current = match?.takeIf { revision == routeRevision }
            val expired = reroute.update(
                rebuilding, !onRoute || current?.offRoute == true,
                fix.elapsedRealtimeNanos, onRoute, progress.completionPercent, fix.isStoppedBeside(current),
                continuity.relocated, current?.isElsewhere(progress.remainingMeters, continuity.relocated) == true,
            )
            val snapped = current?.takeIf { onRoute && it.snapped && !it.offRoute }
            updateGuidanceCamera(fix, match, onRoad = snapped != null)
            // The SDK gives each cue once, so ask only for the fix that may speak it. During a rebuild
            // the only answer is the recalculation notice, which would delay the first turn afterwards.
            val paused = !onRoute || reroute.pauseForDeviation
            val notifications = if (paused && !rebuilding) emptyList() else
                Framework.nativeGenerateNotifications(true).orEmpty().toList()
            if (paused) return continuity.pause(progress, routeRevision, expired)
            val visible = continuity.publish(progress.copy(notifications = notifications), snapped?.completionPercent)
                ?: return rejectGuidanceFix()
            GuidanceFeed(
                progress = visible,
                notifications = visible.notifications,
                directionAfterTurn = info.nextCarDirection?.name,
                streetAfterTurn = info.nextNextStreet?.takeIf { it.isNotBlank() },
                routeRevision = routeRevision,
                matchingRoad = snapped != null,
                cameraZoom = match?.zoom,
            )
        } catch (cancelled: kotlinx.coroutines.CancellationException) {
            throw cancelled
        } catch (_: Exception) {
            rejectGuidanceFix()
        }
    }

    private fun rejectGuidanceFix(): GuidanceFeed {
        continuity.interrupt()
        reroute.interrupt()
        driveCamera.invalidate()
        return GuidanceFeed(null, unreliableFix = true, routeRevision = routeRevision)
    }

    private fun updateGuidanceCamera(fix: NavigationFix, match: RoadGuidance?, onRoad: Boolean) {
        val frame = guidanceFrame(fix, match, onRoad)
        if (driveCamera.update(frame, runCatching { Framework.nativeGetDrawScale() }.getOrDefault(0))) {
            alignGuidanceCamera()
        }
        if (recenterAfterFirstFix) {
            recenterAfterFirstFix = false
            resumeGuidanceFollow()
        }
    }

    override fun guidanceProgress(): NavigationProgress? =
        if (guiding) continuity.read(SystemClock.elapsedRealtimeNanos()) else null

    override fun setGuidanceViewport(visible: IntRect, surface: IntSize) {
        cameraEpoch++
        if (!guiding || visible.width < 100 || visible.height < 100) return
        guidanceSurfaceSize = surface
        Framework.nativeSetVisibleRect(visible.left, visible.top, visible.right, visible.bottom)
    }

    private fun restoreGuidanceViewport() {
        val surface = guidanceSurfaceSize ?: return
        guidanceSurfaceSize = null
        Framework.nativeSetVisibleRect(0, 0, surface.width, surface.height)
    }

    override fun controlGuidanceCamera(action: GuidanceCameraAction) {
        cameraEpoch++
        if (!guiding || !renderingReady) return
        if (action != GuidanceCameraAction.RECENTER) driveCamera.manual()
        when (action) {
            GuidanceCameraAction.RECENTER -> {
                driveCamera.recenter()
                if (receivedGuidanceFix) {
                    resumeGuidanceFollow()
                    alignGuidanceCamera()
                } else recenterAfterFirstFix = true
            }
            GuidanceCameraAction.ORIENTATION -> if (receivedGuidanceFix) {
                val mode = LocationState.getMode()
                if (mode == LocationState.FOLLOW || mode == LocationState.FOLLOW_AND_ROTATE) {
                    LocationState.nativeSwitchToNextMode()
                } else {
                    resumeGuidanceFollow()
                }
            }
            GuidanceCameraAction.OVERVIEW -> showGuidanceOverview()
            GuidanceCameraAction.ZOOM_IN -> app.organicmaps.sdk.Map.zoomIn()
            GuidanceCameraAction.ZOOM_OUT -> app.organicmaps.sdk.Map.zoomOut()
        }
    }

    private fun alignGuidanceCamera() {
        // Use a non-animated street view to end an in-flight route overview.
        // Keep the browse camera and search viewport separate from guidance.
        val frame = driveCamera.latest ?: return
        cameraEpoch++
        Framework.nativeZoomToPoint(frame.latitude, frame.longitude, frame.zoom, false)
    }

    private fun resumeGuidanceFollow() {
        val mode = LocationState.getMode()
        if (mode == LocationState.NOT_FOLLOW || mode == LocationState.NOT_FOLLOW_NO_POSITION) {
            LocationState.nativeSwitchToNextMode()
        }
    }

    private fun showGuidanceOverview() {
        cameraEpoch++
        val points = Framework.nativeGetRouteJunctionPoints(Double.POSITIVE_INFINITY).orEmpty()
        if (points.size < 2) return
        // Match the native Mercator draw scale and reserve room for the guidance panels.
        fun mercatorY(latitude: Double): Double = Math.toDegrees(
            ln(tan(Math.PI / 4 + Math.toRadians(latitude.coerceIn(-85.0, 85.0)) / 2)),
        )
        val reference = points.first().mLon
        fun longitudeOffset(lon: Double): Double = (lon - reference + 540.0) % 360.0 - 180.0
        val west = points.minOf { longitudeOffset(it.mLon) }
        val east = points.maxOf { longitudeOffset(it.mLon) }
        val south = points.minOf { mercatorY(it.mLat) }
        val north = points.maxOf { mercatorY(it.mLat) }
        val latitude = Math.toDegrees(2 * atan(exp(Math.toRadians((south + north) / 2))) - Math.PI / 2)
        val longitude = (reference + (west + east) / 2 + 540.0) % 360.0 - 180.0
        val span = maxOf(east - west, north - south, 1e-6)
        val zoom = floor(log2(360.0 / (2.5 * span))).toInt().coerceIn(1, 18)
        recenterAfterFirstFix = false
        Framework.nativeStopLocationFollow()
        Framework.nativeZoomToPoint(latitude, longitude, zoom, false)
    }

    override fun guidanceManeuvers(language: String): List<RouteManeuver> =
        if (guidanceProgress() == null || Looper.myLooper() != Looper.getMainLooper()) emptyList()
        else Framework.nativeGetRouteSteps(language).orEmpty().map {
            RouteManeuver(it.textualInstruction, it.distMeters, it.toStreetName.orEmpty())
        }

    override fun stopGuidance() {
        cameraEpoch++
        lastReadyRequest = null
        readyPreview = null
        navigator.clear()
        guidanceGeneration++
        guiding = false
        guidanceRequest = null
        reroute.reset()
        continuity.reset()
        driveCamera.clear()
        recenterAfterFirstFix = false
        if (!initialized) return
        if (Looper.myLooper() == Looper.getMainLooper()) {
            runCatching { restoreGuidanceViewport() }
            runCatching { TtsPlayer.configureNativeNotifications("en", false) }
            runCatching { Framework.nativeDisableFollowing() }
            runCatching { Framework.nativeCloseRouting() }
            runCatching { Framework.nativeRemoveRoutePoints() }
        } else {
            val latch = java.util.concurrent.CountDownLatch(1)
            Handler(Looper.getMainLooper()).post {
                try {
                    runCatching { restoreGuidanceViewport() }
                    runCatching { TtsPlayer.configureNativeNotifications("en", false) }
                    runCatching { Framework.nativeDisableFollowing() }
                    runCatching { Framework.nativeCloseRouting() }
                    runCatching { Framework.nativeRemoveRoutePoints() }
                } finally {
                    latch.countDown()
                }
            }
            runCatching { latch.await(5, java.util.concurrent.TimeUnit.SECONDS) }
        }
    }

    override fun isGuiding(): Boolean = guiding

    private fun RoutingInfo.toNavigationProgress(notifications: List<String>): NavigationProgress {
        val remaining = try { distToTarget.meters() } catch (_: Exception) { 0.0 }
        val turn = try { distToTurn.meters() } catch (_: Exception) { 0.0 }
        return NavigationProgress(
            remainingMeters = remaining,
            seconds = totalTimeInSeconds,
            turnMeters = turn,
            completionPercent = completionPercent,
            direction = try { carDirection.name } catch (_: Exception) { "UNKNOWN" },
            nextStreet = nextStreet.orEmpty(),
            nativeState = try { routingSessionState.name } catch (_: Exception) { "UNKNOWN" },
            notifications = notifications,
        )
    }

    override fun buildCarRoute(startLatitude: Double, startLongitude: Double, endLatitude: Double, endLongitude: Double, onResult: (MapRouteInfo?) -> Unit): Boolean =
        buildRoute(com.anpfuel.domain.routing.NativeRouteRequest(listOf(
            com.anpfuel.domain.routing.RoutePoint(startLatitude,startLongitude,"Start"),
            com.anpfuel.domain.routing.RoutePoint(endLatitude,endLongitude,"Destination"),
        ))) { result ->
            onResult((result as? com.anpfuel.domain.routing.NativeRouteResult.Ready)?.preview?.let { MapRouteInfo(it.distanceMeters,"Meters",it.seconds) })
        }

    override fun setOverlayMarkers(markers: List<MapOverlayMarker>): Boolean {
        if (!initialized) return false
        val context = appContext ?: return false
        lastOverlayMarkers = markers
        if (overlayImporting) {
            queuedOverlay = markers
            return true
        }
        return try {
            installHighlightListener()
            if (markers.isEmpty()) {
                clearOverlayPins()
                return true
            }
            val preparation = prepareOverlay(markers, generation = overlayGeneration + 1)
            if (preparation.clusters.isEmpty()) {
                Log.w("ComapsMapEngine", "overlay rejected=${preparation.rejected} duplicates=${preparation.duplicates}")
                return false
            }
            // B-BR-MAP-OVERLAY-01: every bookmark the engine creates pops in, so
            // pins that stay are never recreated; only the difference changes.
            val delta = overlayDelta(overlayPinIds.keys, overlayPins(preparation.clusters, highlightedMarker?.uuid))
            val manager = BookmarkManager.INSTANCE
            delta.remove.forEach { key -> overlayPinIds.remove(key)?.let(manager::deleteBookmark) }
            overlayClusters = preparation.clusters
            if (delta.add.isNotEmpty()) importOverlayPins(context, delta.add)
            Log.i(
                "ComapsMapEngine",
                "overlay markers=${markers.size} clusters=${preparation.clusters.size} removed=${delta.remove.size} " +
                    "added=${delta.add.size} rejected=${preparation.rejected} duplicates=${preparation.duplicates}",
            )
            true
        } catch (error: Exception) {
            clearOverlayListeners()
            Log.e("ComapsMapEngine", "overlay update failed", error)
            false
        }
    }

    /** Imports only new pins, then moves them into the one overlay category. */
    private fun importOverlayPins(context: Context, pins: List<OverlayPin>) {
        val manager = BookmarkManager.INSTANCE
        clearOverlayListeners()
        val generation = ++overlayGeneration
        overlayImporting = true
        val oldIds = manager.getCategories().map { it.id }.toSet()
        val file = File(context.cacheDir, "abastevo-overlay-$generation.kml")
        file.writeText(overlayDocument(overlayCategoryName(generation), pins))
        var settled = false
        fun settle(category: BookmarkCategory?) {
            if (settled) return
            settled = true
            clearOverlayListeners()
            if (category == null) {
                Log.w("ComapsMapEngine", "overlay generation $generation not imported")
                finishOverlayImport(failed = true)
                return
            }
            Handler(Looper.getMainLooper()).postDelayed({
                if (!initialized || overlayGeneration != generation) return@postDelayed
                try {
                    commitOverlayImport(category, pins)
                } catch (error: Exception) {
                    Log.e("ComapsMapEngine", "overlay commit failed", error)
                    finishOverlayImport(failed = true)
                }
            }, 100L)
        }
        fun newCategory(): BookmarkCategory? =
            manager.getCategories().lastOrNull { it.id !in oldIds && isOverlayCategoryGeneration(it.name, generation) }

        val loadingListener = object : BookmarkManager.BookmarksLoadingListener {
            override fun onBookmarksFileImportSuccessful() {
                newCategory()?.let(::settle)
            }

            override fun onBookmarksFileImportFailed() {
                settle(null)
            }

            override fun onBookmarksFileUnsupported(uri: android.net.Uri) {
                settle(null)
            }

            override fun onBookmarksLoadingFinished() {
                newCategory()?.let(::settle)
            }
        }
        val categoriesListener = DataChangedListener {
            newCategory()?.let(::settle)
        }
        overlayLoadingListener = loadingListener
        overlayCategoriesListener = categoriesListener
        manager.addLoadingListener(loadingListener)
        manager.addCategoriesUpdatesListener(categoriesListener)
        manager.loadBookmarksFile(file.absolutePath, true)
        // An import that never reports back must not hold later refreshes.
        Handler(Looper.getMainLooper()).postDelayed({
            if (!settled && initialized && overlayImporting && overlayGeneration == generation) {
                settled = true
                clearOverlayListeners()
                Log.w("ComapsMapEngine", "overlay generation $generation timed out")
                finishOverlayImport(failed = true)
            }
        }, OVERLAY_IMPORT_TIMEOUT_MS)
    }

    private fun commitOverlayImport(settled: BookmarkCategory, pins: List<OverlayPin>) {
        val manager = BookmarkManager.INSTANCE
        val category = manager.getCategories().firstOrNull { it.id == settled.id }
        if (category == null) {
            finishOverlayImport(failed = true)
            return
        }
        val imported = (0 until category.bookmarksCount).map { position ->
            val id = manager.getBookmarkIdByPosition(category.id, position)
            val point = manager.getBookmarkXY(id)
            ImportedOverlayPin(id, manager.getBookmarkName(id), point.x, point.y)
        }
        val matched = matchImportedPins(pins, imported)
        if (matched == null) {
            manager.deleteCategory(category.id)
            Log.w("ComapsMapEngine", "overlay import did not match pins=${pins.size} imported=${imported.size}")
            finishOverlayImport(failed = true)
            return
        }
        // Never reframe here: showBookmarkCategoryOnMap fits the camera to the
        // category, which snaps back every user pan/zoom. setVisibility keeps
        // the pins in place.
        if (overlayCategory < 0 || manager.getCategories().none { it.id == overlayCategory }) {
            overlayCategory = category.id
            manager.setVisibility(category.id, true)
        } else {
            matched.values.forEach { manager.changeBookmarkCategory(category.id, overlayCategory, it) }
            manager.deleteCategory(category.id)
        }
        overlayPinIds.putAll(matched)
        finishOverlayImport(failed = false)
    }

    private fun finishOverlayImport(failed: Boolean) {
        overlayImporting = false
        discardSupersededOverlays()
        settleHighlightCategories(highlightGeneration)
        val next = queuedOverlay
        queuedOverlay = null
        when {
            next != null -> setOverlayMarkers(next)
            // An unmatched import leaves pins untracked: start the layer over once.
            failed && overlayImportFailures++ == 0 -> {
                clearOverlayPins()
                setOverlayMarkers(lastOverlayMarkers)
            }
        }
        if (!failed) overlayImportFailures = 0
    }

    private fun clearOverlayPins() {
        overlayPinIds.clear()
        overlayClusters = emptyList()
        overlayCategory = -1L
        discardSupersededOverlays()
    }

    // Owned overlay categories other than the current one and a pending
    // import are leftovers: delete them, so an empty refresh clears stale pins.
    private fun discardSupersededOverlays() {
        val manager = BookmarkManager.INSTANCE
        manager.getCategories().filter {
            isOwnedOverlayCategory(it.name) && it.id != overlayCategory &&
                !(overlayImporting && isOverlayCategoryGeneration(it.name, overlayGeneration))
        }.forEach { manager.deleteCategory(it.id) }
    }

    override fun overlayClusters(): List<MapOverlayCluster> = overlayClusters

    override fun setOverlayLabelsVisible(visible: Boolean) {
        if (!initialized) return
        callOnMain { Framework.nativeSetShowBookmarkLabels(visible) }
    }

    override fun setOnOverlaySelected(listener: (MapOverlaySelection) -> Unit) {
        overlayListener = listener
    }

    override fun setOnMapBackgroundTap(listener: () -> Unit) {
        backgroundTap = listener
    }

    override fun setHighlightedMarker(marker: MapOverlayMarker?) {
        if (!initialized) return
        val context = appContext ?: return
        val generation = ++highlightGeneration
        callOnMain {
            val hiddenBefore = highlightedMarker?.uuid
            highlightedMarker = marker?.takeIf { it.canRouteByCoordinates }
            try {
                installHighlightListener()
                settleHighlightCategories(generation)
                val focused = highlightedMarker
                if (focused != null) {
                    val file = File(context.cacheDir, "abastevo-highlight-$generation.kml")
                    file.writeText(buildHighlightKml(focused, highlightCategoryName(generation)))
                    BookmarkManager.INSTANCE.loadBookmarksFile(file.absolutePath, true)
                }
                // B-BR-MAP-FOCUS-01: the focused station's regular pin is hidden,
                // and the previous one comes back.
                if (focused?.uuid != hiddenBefore && lastOverlayMarkers.isNotEmpty()) {
                    setOverlayMarkers(lastOverlayMarkers)
                }
            } catch (error: Exception) {
                Log.e("ComapsMapEngine", "highlight generation $generation failed", error)
            }
        }
    }

    /** Keeps exactly the current highlight generation visible; older loads are dropped. */
    private fun settleHighlightCategories(generation: Long) {
        val manager = BookmarkManager.INSTANCE
        val current = highlightCategoryName(generation)
        manager.getCategories().filter { isOwnedHighlightCategory(it.name) }.forEach { category ->
            if (!category.name.startsWith(current)) {
                manager.deleteCategory(category.id)
            } else if (!category.isVisible) {
                // Only an already-committed category may change visibility; it
                // never runs inside a native bookmark callback (see listener).
                manager.setVisibility(category.id, true)
            }
        }
    }

    private fun installHighlightListener() {
        if (highlightListener != null) return
        val handler = Handler(Looper.getMainLooper())
        val listener = DataChangedListener {
            // Imports finish asynchronously: a late, superseded selection must
            // not linger. Mutating bookmarks inside this native callback aborts
            // the core, so settle on the next main-loop turn like the overlay.
            val generation = highlightGeneration
            handler.postDelayed({
                if (!initialized || highlightGeneration != generation) return@postDelayed
                try {
                    discardSupersededOverlays()
                    settleHighlightCategories(generation)
                } catch (error: Exception) {
                    Log.e("ComapsMapEngine", "highlight settle failed", error)
                }
            }, 100L)
        }
        highlightListener = listener
        BookmarkManager.INSTANCE.addCategoriesUpdatesListener(listener)
    }

    override fun cancelSearch() {
        val active = searchSession
        if (active != null) active.cancel()
        else if (initialized) SearchEngine.INSTANCE.cancel()
    }

    override fun cancelRoute() {
        if (guiding) return
        lastReadyRequest = null
        readyPreview = null
        navigator.clear()
        routePlanner.cancelRoute()
    }

    @Synchronized
    override fun attachHost(token: Any) {
        hostTokens.add(token)
    }

    @Synchronized
    override fun detachHost(token: Any): Boolean = hostTokens.remove(token) && hostTokens.isEmpty()

    @Synchronized
    override fun release() {
        hostTokens.clear()
        publication.detachHost()
        readyCallbacks.invalidate()
        cameraKeeper.release()
        if (initialized) organicMaps?.locationHelper?.stop()
        overlayGeneration++
        cancelSearch()
        cancelRoute()
        // Full teardown owns guidance too; ViewModel disposal must avoid this while guiding.
        runCatching { stopGuidance() }
        lastReadyRequest = null
        clearOverlayListeners()
        highlightGeneration++
        highlightedMarker = null
        lastOverlayMarkers = emptyList()
        overlayPinIds.clear()
        overlayImporting = false
        queuedOverlay = null
        overlayCategory = -1L
        highlightListener?.let { BookmarkManager.INSTANCE.removeCategoriesUpdatesListener(it) }
        highlightListener = null
        placePageListener?.let { Framework.nativeRemovePlacePageActivationListener(it) }
        placePageListener = null
        backgroundTap = null
        stationFrame = null
        overlayListener = null
        overlayClusters = emptyList()
    }

    private fun clearOverlayListeners() {
        overlayLoadingListener?.let { BookmarkManager.INSTANCE.removeLoadingListener(it) }
        overlayCategoriesListener?.let { BookmarkManager.INSTANCE.removeCategoriesUpdatesListener(it) }
        overlayLoadingListener = null
        overlayCategoriesListener = null
    }

    private fun installPlacePageListener() {
        if (placePageListener != null) return
        val listener = object : PlacePageActivationListener {
            override fun onPlacePageActivated(data: PlacePageData) {
                val selection = (data as? MapObject)?.let {
                    overlaySelectionFor(it.lat, it.lon, overlayClusters, highlightedMarker)
                }
                // Abastevo draws its own selection and no place page for
                // unrelated features. Never leave a second SDK circle behind.
                Framework.nativeDeactivateMapSelectionCircle(false)
                if (selection != null) overlayListener?.invoke(selection) else backgroundTap?.invoke()
            }

            override fun onPlacePageDeactivated() {
                if (!guiding) backgroundTap?.invoke()
            }

            override fun onSwitchFullScreenMode() {
                // Empty space when there is no SDK place page to deactivate.
                if (!guiding) backgroundTap?.invoke()
            }
        }
        placePageListener = listener
        Framework.nativePlacePageActivationListener(listener)
    }
}

/**
 * Identifies an Abastevo overlay object by its exact rendered point, never by
 * a technical label. The native place-page title is user-facing station text;
 * canonical UUIDs remain internal. Ambiguous/nearby points fail closed.
 */
internal fun overlaySelectionFor(
    latitude: Double,
    longitude: Double,
    clusters: List<MapOverlayCluster>,
    highlightedMarker: MapOverlayMarker? = null,
): MapOverlaySelection? {
    fun matches(lat: Double, lon: Double): Boolean =
        kotlin.math.abs(lat - latitude) < 1e-6 && kotlin.math.abs(lon - longitude) < 1e-6

    // A cluster's members have no independently rendered points. Only its
    // anchor and an explicit highlight can receive a tap. Where they overlap
    // keep every identity reachable through the chooser.
    val anchor = clusters.firstOrNull { matches(it.latitude, it.longitude) }
    val focus = highlightedMarker?.takeIf { matches(it.latitude, it.longitude) }
    val choices = (anchor?.markers.orEmpty() + listOfNotNull(focus)).distinctBy { it.uuid }
    return when (choices.size) {
        0 -> null
        1 -> MapOverlaySelection.Station(choices.single().uuid)
        else -> MapOverlaySelection.Cluster(choices)
    }
}

/** The touch as MapView forwards it to the engine: pointers 0 and 1, in view pixels. */
internal fun MotionEvent.toSurfaceTouch(): MapSurfaceTouch? {
    val action = when (actionMasked) {
        MotionEvent.ACTION_DOWN, MotionEvent.ACTION_POINTER_DOWN -> MapSurfaceTouch.Action.DOWN
        MotionEvent.ACTION_MOVE -> MapSurfaceTouch.Action.MOVE
        MotionEvent.ACTION_UP, MotionEvent.ACTION_POINTER_UP -> MapSurfaceTouch.Action.UP
        MotionEvent.ACTION_CANCEL -> MapSurfaceTouch.Action.CANCEL
        else -> return null
    }
    return MapSurfaceTouch(
        action,
        List(minOf(pointerCount, 2)) { MapPixel(getX(it).toDouble(), getY(it).toDouble()) },
        eventTime,
    )
}

/** The pinned SDK signals an unwritable settings directory before starting the native framework. */
internal inline fun <T> createMapPlatform(create: () -> T): T? = try {
    create()
} catch (failure: AssertionError) {
    if (failure.message?.startsWith("Can't create settingsDir ") != true) throw failure
    null
}
