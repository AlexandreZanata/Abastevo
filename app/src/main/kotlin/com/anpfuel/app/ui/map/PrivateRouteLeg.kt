package com.anpfuel.app.ui.map

import com.anpfuel.application.usecase.map.PrivateGuidancePermit
import com.anpfuel.domain.routing.NativeRouteRequest
import com.anpfuel.domain.routing.RoadAvoidance
import com.anpfuel.domain.routing.RoutePoint
import java.time.Instant
import java.util.UUID

/** Ephemeral stop controls. None of these values enter saved state or a recovery file. */
class PrivateRouteLeg(
    val permit: PrivateGuidancePermit,
    private val destination: RoutePoint,
    private val avoid: Set<RoadAvoidance>,
) {
    val id = UUID.randomUUID().toString()
    private var revision: Long? = null

    fun matches(request: NativeRouteRequest): Boolean =
        request.points.size == 2 && request.points.last() == destination && request.avoid == avoid

    suspend fun observe(state: GuidanceUiState, now: Instant): Boolean {
        if (state.privateLegId != id || !state.active) return true
        if (state.instructionsPaused) return true
        val progress = state.progress ?: return true
        if (!progress.remainingMeters.isFinite() || progress.remainingMeters < 0 || progress.seconds < 0) return true
        val previous = revision
        revision = state.routeRevision
        val recalculated = previous != null && state.routeRevision > previous
        return !recalculated || permit.recalculated(now, progress.remainingMeters.toLong(), progress.seconds)
    }

    override fun toString() = "PrivateRouteLeg(redacted)"
}

/** Single-use process handoff. Only a random, expiring reference goes in the private service intent. */
internal class PendingDirections(private val elapsed: () -> Long) {
    class Claim(val owner: String, val request: NativeRouteRequest, val legId: String, val valid: () -> Boolean)
    private class Token(val value: String, val at: Long, val claim: Claim)
    private var token: Token? = null

    @Synchronized fun issue(owner: String, request: NativeRouteRequest, leg: PrivateRouteLeg): String {
        require(owner.isNotBlank() && owner != "anonymous" && leg.matches(request) && leg.permit.current())
        val key = UUID.randomUUID().toString()
        token = Token(key, elapsed(), Claim(owner, request, leg.id, leg.permit::current))
        return key
    }

    @Synchronized fun consume(key: String, owner: String): Claim? {
        val next = token ?: return null
        token = null
        return next.claim.takeIf {
            key == next.value && it.owner == owner && elapsed() - next.at in 0L..15_000L && it.valid()
        }
    }

    @Synchronized fun clear(key: String) {
        if (token?.value == key) token = null
    }
}
