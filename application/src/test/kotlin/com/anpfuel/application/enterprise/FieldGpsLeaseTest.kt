package com.anpfuel.application.enterprise

import com.anpfuel.application.enterprise.tracking.FieldGpsLease
import com.anpfuel.domain.enterprise.EnterpriseDataMode
import com.anpfuel.domain.enterprise.EnterprisePartition
import java.time.Instant
import kotlinx.coroutines.runBlocking
import org.junit.jupiter.api.Assertions.*
import org.junit.jupiter.api.Test

class FieldGpsLeaseTest {
    private val id = "ab000000-0000-4000-8000-000000000002"
    private val origin = "https://example.invalid"
    private val binding = EnterpriseAccessBinding(id, origin, id, 1)
    private val now = Instant.parse("2026-12-30T10:00:00Z")
    private val selected = EnterpriseContextSummary(EnterprisePartition.of(id, origin, id), id, "Test",
        fieldGpsUntil = now.plusSeconds(300))
    private var next: EnterpriseAccessResult<EnterpriseContextSummary> = EnterpriseAccessResult.Ok(selected)
    private val gateway = object : EnterpriseContextGateway {
        override fun currentBinding() = binding
        override suspend fun open() = EnterpriseAccessResult.Ok(binding)
        override suspend fun list(binding: EnterpriseAccessBinding, afterOrganizationId: String?) = error("unexpected")
        override suspend fun read(binding: EnterpriseAccessBinding, context: EnterpriseContextSummary) = next
        override fun invalidate() = Unit
    }

    @Test fun `cold and offline starts are denied and neither clock can extend a GPS grant`() = runBlocking {
        var elapsed = 0L
        var wall = now
        val lease = FieldGpsLease(selected, gateway, { elapsed }, { wall })
        assertEquals(0L, lease.remaining())
        next = EnterpriseAccessResult.Err(EnterpriseAccessError.UNAVAILABLE)
        assertFalse(lease.renew())
        next = EnterpriseAccessResult.Ok(selected)
        assertTrue(lease.renew())
        wall = now.minusSeconds(180)
        elapsed = 120_000
        next = EnterpriseAccessResult.Err(EnterpriseAccessError.UNAVAILABLE)
        assertTrue(lease.renew())
        assertEquals(180_000L, lease.remaining())
        elapsed = 300_000
        assertFalse(lease.renew())
    }

    @Test fun `an expired session cannot be revived by a late renewal`() = runBlocking {
        var elapsed = 0L
        val lease = FieldGpsLease(selected, gateway, { elapsed }, { now.plusMillis(elapsed) })
        assertTrue(lease.renew())
        elapsed += 301_000L
        next = EnterpriseAccessResult.Ok(selected.copy(fieldGpsUntil = now.plusSeconds(600)))
        assertFalse(lease.renew())
        assertEquals(0L, lease.remaining())
    }

    @Test fun `pilot expiry revocation and foreign membership end the grant`() = runBlocking {
        for (value in listOf(selected.copy(fieldGpsUntil = null), selected.copy(fieldGpsUntil = now),
            selected.copy(dataMode = EnterpriseDataMode.PILOT), selected.copy(fieldGpsUntil = now.plusSeconds(301)),
            selected.copy(membershipId = id.dropLast(1) + "9"))) {
            next = EnterpriseAccessResult.Ok(selected)
            val lease = FieldGpsLease(selected, gateway, { 0 }, { now })
            assertTrue(lease.renew())
            next = EnterpriseAccessResult.Ok(value)
            assertFalse(lease.renew())
            assertEquals(0L, lease.remaining())
        }
    }
}
