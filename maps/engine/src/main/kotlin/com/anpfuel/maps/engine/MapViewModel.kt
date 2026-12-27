package com.anpfuel.maps.engine

import android.content.Context
import android.view.View
import androidx.lifecycle.ViewModel
import dagger.hilt.android.lifecycle.HiltViewModel
import javax.inject.Inject
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update

/** Native overlay station names render from this street zoom up; below it only pins show. */
internal const val OVERLAY_LABELS_MIN_ZOOM = 15

data class MapUiState(
    val ready: Boolean = false,
    val rendered: Boolean = false,
    val hasLocationPermission: Boolean = false,
    val approximateLocation: Boolean = false,
    val deniedForever: Boolean = false,
    val gpsEnabled: Boolean = true,
    val recenterError: String? = null,
    val initError: String? = null,
    val camera: MapCamera? = null,
)

@HiltViewModel
class MapViewModel @Inject constructor(
    private val engine: MapEngine,
    private val cameraStore: MapCameraStore,
) : ViewModel() {
    private var defaultCamera: MapCamera = MapCamera(-25.42, -49.27, 13)
    private var disposed = false
    private var initializing = false
    private var startupAttempt = 0L
    private var surfaceAttempt = 0L
    private val hostToken = java.lang.ref.WeakReference(this)
    /** Native bookmark labels render above this zoom only; the SDK default is shown. */
    private var overlayLabelsVisible = true
    private val _state = MutableStateFlow(MapUiState())
    val state: StateFlow<MapUiState> = _state.asStateFlow()

    /**
     * Single owner of native initialization. Safe to call on every
     * composition: the first call starts the engine once on the application
     * context (never a retained Activity), later calls are no-ops, and a
     * synchronous failure surfaces [MapUiState.initError] with retry.
     */
    fun ensureInitialized(context: Context) {
        if (disposed || _state.value.ready || initializing) return
        initializing = true
        _state.update { it.copy(initError = null) }
        val attempt = ++startupAttempt
        // A shared constructor can outlive this Activity. Capture the token only.
        val owner = hostToken
        engine.attachHost(owner)
        fun failed() {
            val host = owner.get() ?: return
            if (!host.initializing || attempt != host.startupAttempt) return
            host.initializing = false
            host._state.update { it.copy(initError = "map-init-failed") }
        }
        val started = try {
            engine.initialize(context.applicationContext, ::failed) {
                val host = owner.get()
                if (host != null && host.initializing && attempt == host.startupAttempt) host.onEngineReady()
            }
        } catch (_: Exception) {
            false
        }
        if (!started) failed()
    }

    val canRetryStartup: Boolean get() = engine.canRetryStartup

    fun retryInit(context: Context) {
        if (canRetryStartup) ensureInitialized(context)
    }

    /** Test-only secondary constructor preserves the frozen default camera. */
    constructor(
        engine: MapEngine,
        cameraStore: MapCameraStore,
        defaultCamera: MapCamera,
    ) : this(engine, cameraStore) {
        this.defaultCamera = defaultCamera
    }

    fun newMapView(context: Context): View {
        val owner = hostToken
        val attempt = ++surfaceAttempt
        _state.update { it.copy(rendered = false) }
        return engine.newMapView(context, onRendered = {
            val host = owner.get()
            if (host != null && host.surfaceAttempt == attempt) {
                host._state.update { it.copy(rendered = it.ready) }
            }
        }, onFailure = { owner.get()?.onSurfaceFailed(attempt) })
    }

    private fun onSurfaceFailed(attempt: Long) {
        if (surfaceAttempt != attempt) return
        surfaceAttempt++
        _state.update { it.copy(ready = false, rendered = false, initError = "map-surface-failed") }
    }

    /** B-BR-MAP-SURFACE-02: the system gave the current view no surface to draw on. */
    fun onSurfaceMissing() {
        if (!disposed && _state.value.ready && !_state.value.rendered) onSurfaceFailed(surfaceAttempt)
    }

    fun onEngineReady() {
        if (disposed || _state.value.ready) return
        initializing = false
        val camera = cameraStore.load() ?: defaultCamera
        _state.update { it.copy(ready = true, camera = camera, recenterError = null, initError = null) }
        engine.setViewport(camera.latitude, camera.longitude, camera.zoom)
    }

    fun onPermissionState(fine: Boolean, coarse: Boolean, deniedForever: Boolean) {
        if (disposed) return
        _state.update {
            it.copy(
                hasLocationPermission = fine || coarse,
                approximateLocation = !fine && coarse,
                deniedForever = deniedForever,
                recenterError = null,
            )
        }
    }

    fun onGpsState(enabled: Boolean) {
        if (disposed) return
        _state.update { it.copy(gpsEnabled = enabled, recenterError = null) }
    }

    fun onRecenter() {
        if (disposed || engine.isGuiding()) return
        if (!_state.value.hasLocationPermission) {
            _state.update { it.copy(recenterError = "no-permission") }
            return
        }
        if (!_state.value.gpsEnabled) {
            _state.update { it.copy(recenterError = "gps-off") }
            return
        }
        if (engine.recenter()) {
            val centered = engine.currentCenter()?.takeIf { it.isOnMap }
            _state.update {
                val base = it.camera ?: defaultCamera
                it.copy(
                    recenterError = null,
                    camera = base.copy(
                        latitude = centered?.latitude ?: base.latitude,
                        longitude = centered?.longitude ?: base.longitude,
                        zoom = 15,
                    ),
                )
            }
            // Keep the my-position marker live while the map is on screen.
            engine.startMyLocation { }
        } else {
            // First fix not yet available; browsing stays usable and the
            // camera centers on the user as soon as the fix arrives.
            _state.update { it.copy(recenterError = "no-fix") }
            engine.startMyLocation { fix ->
                if (disposed || engine.isGuiding()) return@startMyLocation
                _state.update {
                    val base = it.camera ?: defaultCamera
                    it.copy(recenterError = null, camera = base.copy(latitude = fix.latitude, longitude = fix.longitude, zoom = 15))
                }
            }
        }
    }

    fun setViewport(latitude: Double, longitude: Double, zoom: Int = 13) {
        if (disposed || engine.isGuiding()) return
        val next = MapCamera(latitude, longitude, zoom.coerceIn(1, 20))
        cameraStore.save(next)
        _state.update { it.copy(camera = next) }
        if (_state.value.ready) {
            engine.setViewport(next.latitude, next.longitude, next.zoom)
        }
    }

    fun syncCameraFromEngine(): MapCamera? {
        // Guidance owns a transient camera. Polling and ON_STOP only sample browsing.
        if (disposed || !_state.value.ready || engine.isGuiding()) return null
        val current = _state.value.camera ?: defaultCamera
        // Never adopt what is not a place: the next surface would be sent there.
        val native = engine.currentCamera()?.takeIf { it.isOnMap }
            ?: engine.currentCenter()?.takeIf { it.isOnMap }?.let {
                current.copy(latitude = it.latitude, longitude = it.longitude)
            }
            ?: return _state.value.camera
        applyOverlayLabelsVisibility(native.zoom)
        val dLat = kotlin.math.abs(native.latitude - current.latitude)
        val dLon = kotlin.math.abs(native.longitude - current.longitude)
        if (dLat >= 0.0005 || dLon >= 0.0005 || native.zoom != current.zoom) {
            val updated = native.copy(zoom = native.zoom.coerceIn(1, 20))
            _state.update { it.copy(camera = updated) }
            return updated
        }
        return current
    }

    fun radiusForZoom(zoom: Int): Int = when {
        zoom >= 16 -> 2_000
        zoom == 15 -> 4_000
        zoom == 14 -> 7_000
        zoom == 13 -> 10_000
        else -> 15_000
    }

    fun onHostStop() {
        if (disposed) return
        // No background location: the explicit recenter session ends with the screen.
        engine.stopMyLocation()
        val camera = syncCameraFromEngine() ?: return
        cameraStore.save(camera)
        _state.update { it.copy(camera = camera) }
    }

    /**
     * Station-name clutter: native bookmark labels render from street zoom up.
     * Per-pin text color, size, halo and min-zoom are owned by the pinned map
     * style, so visibility is the only supported lever; pins stay tappable.
     */
    private fun applyOverlayLabelsVisibility(zoom: Int) {
        val visible = zoom >= OVERLAY_LABELS_MIN_ZOOM
        if (visible != overlayLabelsVisible) {
            overlayLabelsVisible = visible
            engine.setOverlayLabelsVisible(visible)
        }
    }

    fun dispose() {
        if (disposed) return
        disposed = true
        hostToken.clear()
        if (!engine.detachHost(hostToken)) return
        // Navigation owns its session in the foreground service; leaving a tab or
        // recreating an Activity must not destroy guidance, preview cancellation
        // must not stop it, and only explicit stop releases native following.
        if (engine.isGuiding()) {
            engine.cancelSearch()
            engine.cancelRoute()
            return
        }
        engine.release()
    }

    override fun onCleared() {
        dispose()
        super.onCleared()
    }
}
