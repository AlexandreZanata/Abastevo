package com.anpfuel.application.enterprise.tracking

import com.anpfuel.application.enterprise.EnterpriseAccessError
import com.anpfuel.application.enterprise.EnterpriseAccessResult
import com.anpfuel.application.enterprise.EnterpriseContextGateway
import com.anpfuel.application.enterprise.EnterpriseContextSummary
import com.anpfuel.domain.enterprise.EnterpriseDataMode
import java.time.Instant
import kotlinx.coroutines.CancellationException

/** Never persisted or passed in an Intent. Both clocks must remain inside the last server grant. */
class FieldGpsLease(
    val selected: EnterpriseContextSummary,
    private val gateway: EnterpriseContextGateway,
    private val elapsed: () -> Long,
    private val now: () -> Instant = Instant::now,
) {
    private class Deadline(val end: Instant, val readAt: Long, val duration: Long)
    @Volatile private var deadline: Deadline? = null

    fun remaining(): Long {
        val current = deadline ?: return 0
        val delta = elapsed() - current.readAt
        if (delta !in 0 until current.duration) return 0
        return minOf(current.duration - delta, current.end.toEpochMilli() - now().toEpochMilli()).coerceAtLeast(0L)
    }

    private fun unavailable(error: EnterpriseAccessError): Boolean {
        if (error != EnterpriseAccessError.UNAVAILABLE && error != EnterpriseAccessError.RATE_LIMITED) deadline = null
        return remaining() > 0
    }

    suspend fun renew(): Boolean {
        if (!selected.offersNewWork || selected.dataMode != EnterpriseDataMode.SYNTHETIC || selected.fieldGpsUntil == null)
            return false
        return try {
            val binding = when (val result = gateway.open()) {
                is EnterpriseAccessResult.Err -> return unavailable(result.error)
                is EnterpriseAccessResult.Ok -> result.value
            }
            val fresh = when (val result = gateway.read(binding, selected)) {
                is EnterpriseAccessResult.Err -> return unavailable(result.error)
                is EnterpriseAccessResult.Ok -> result.value
            }
            // A late response never revives a lease after its previous deadline.
            if (deadline != null && remaining() <= 0) return false
            val end = fresh.fieldGpsUntil
            val wall = now()
            deadline = if (fresh.offersNewWork && fresh.dataMode == EnterpriseDataMode.SYNTHETIC &&
                fresh.partition == selected.partition && fresh.membershipId == selected.membershipId &&
                fresh.employeeId == selected.employeeId && end != null && end > wall && end <= wall.plusSeconds(300))
                Deadline(end, elapsed(), end.toEpochMilli() - wall.toEpochMilli()) else null
            remaining() > 0
        } catch (cancelled: CancellationException) {
            throw cancelled
        } catch (_: Exception) {
            deadline = null
            false
        }
    }

    override fun toString() = "FieldGpsLease(redacted)"
}
