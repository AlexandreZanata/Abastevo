package com.anpfuel.app.ui.map

import com.anpfuel.domain.routing.NavigationProgress
import com.anpfuel.maps.engine.GuidanceFeed
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow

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

internal fun GuidanceUiState.advance(feed: GuidanceFeed, nowMillis: Long): GuidanceUiState {
    val rebuilding = feed.deviation || feed.progress?.nativeState in setOf(
        "RouteRebuilding", "OffRoute", "RouteNeedsRebuild", "RouteBuilding", "NoValidRoute",
    )
    val pause = rebuilding || feed.rerouteRecoverable || feed.unreliableFix || feed.progress == null
    return copy(
        progress = feed.progress,
        notifications = if (pause) emptyList() else feed.notifications,
        recalculating = rebuilding && !feed.rerouteRecoverable,
        rerouteFailed = feed.rerouteRecoverable,
        gpsPoor = feed.unreliableFix || (feed.progress == null && !rebuilding && !feed.rerouteRecoverable),
        gpsLost = false,
        routeRevision = feed.routeRevision,
        directionAfterTurn = feed.directionAfterTurn.takeUnless { pause },
        streetAfterTurn = feed.streetAfterTurn.takeUnless { pause },
        etaEpochMillis = feed.progress?.seconds?.takeIf { !pause && it >= 0 }?.let { nowMillis + it * 1_000L },
        matchingRoad = !pause && feed.matchingRoad,
        cameraZoom = feed.cameraZoom ?: cameraZoom,
    )
}
