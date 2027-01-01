package com.anpfuel.app.ui.map

import com.anpfuel.domain.routing.NavigationFixPolicy
import com.anpfuel.domain.routing.NavigationProgress
import com.anpfuel.maps.engine.GuidanceFeed
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow

internal fun guidanceSignalExpired(now: Long, accepted: Long, pending: Long? = null): Boolean =
    now - accepted !in 0..NavigationFixPolicy.MAX_AGE_NANOS &&
        (pending == null || now - pending !in 0..NavigationFixPolicy.MAX_AGE_NANOS)

data class GuidanceUiState(
    val active: Boolean = false,
    val starting: Boolean = false,
    val arrived: Boolean = false,
    val destinationLabel: String = "",
    val owner: String = "",
    val progress: NavigationProgress? = null,
    val notifications: List<String> = emptyList(),
    val recalculating: Boolean = false,
    val rerouteFailed: Boolean = false,
    val gpsPoor: Boolean = false,
    val gpsLost: Boolean = false,
    val voiceUnavailable: Boolean = false,
    val voiceMuted: Boolean = false,
    val error: String? = null,
    val resumeAvailable: Boolean = false,
    val directionAfterTurn: String? = null,
    val streetAfterTurn: String? = null,
    val routeRevision: Long = 0,
    val etaEpochMillis: Long? = null,
    val matchingRoad: Boolean = false,
    val cameraZoom: Int = 15,
    /** Device-only interaction hint. Never persisted or sent with an organization event. */
    val speedCmPerSecond: Int? = null,
    val privateLegId: String? = null,
) {
    val instructionsPaused: Boolean get() = gpsLost || gpsPoor || recalculating || rerouteFailed
}

/** Process-visible guidance state; the service is the single owner. */
object GuidanceServiceState {
    private val mutable = MutableStateFlow(GuidanceUiState())
    val flow: StateFlow<GuidanceUiState> = mutable.asStateFlow()
    fun update(transform: (GuidanceUiState) -> GuidanceUiState) {
        mutable.value = transform(mutable.value)
    }
    fun current(): GuidanceUiState = mutable.value
}

/** A paused route exposes no old maneuver, speech queue or estimated arrival. */
internal fun GuidanceUiState.pauseSignal(lost: Boolean) = copy(
    gpsLost = gpsLost || lost,
    gpsPoor = !lost && !gpsLost,
    speedCmPerSecond = null,
    progress = null,
    notifications = emptyList(),
    matchingRoad = false,
    directionAfterTurn = null,
    streetAfterTurn = null,
    etaEpochMillis = null,
)

internal fun GuidanceUiState.advance(feed: GuidanceFeed, nowMillis: Long): GuidanceUiState {
    if (feed.unreliableFix) return pauseSignal(lost = false)
    val rebuilding = feed.deviation || feed.progress?.let { it.nativeState != "OnRoute" } == true
    val next = feed.progress?.takeUnless { rebuilding || feed.rerouteRecoverable }
    return copy(
        progress = next?.copy(notifications = emptyList()),
        // Each cue belongs to the position and the road of this feed. An earlier pause cannot make it stale.
        notifications = if (next != null) feed.notifications else emptyList(),
        recalculating = rebuilding && !feed.rerouteRecoverable,
        rerouteFailed = feed.rerouteRecoverable,
        gpsPoor = next == null && !rebuilding && !feed.rerouteRecoverable,
        gpsLost = false,
        routeRevision = feed.routeRevision,
        directionAfterTurn = feed.directionAfterTurn.takeIf { next != null },
        streetAfterTurn = feed.streetAfterTurn.takeIf { next != null },
        etaEpochMillis = next?.seconds?.takeIf { it >= 0 }?.let { nowMillis + it * 1_000L },
        matchingRoad = next != null && feed.matchingRoad,
        cameraZoom = feed.cameraZoom ?: cameraZoom,
    )
}
