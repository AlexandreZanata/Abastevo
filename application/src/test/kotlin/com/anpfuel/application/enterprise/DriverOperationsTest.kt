package com.anpfuel.application.enterprise

import com.anpfuel.domain.enterprise.EnterprisePartition
import kotlinx.coroutines.runBlocking
import org.junit.jupiter.api.Assertions.*
import org.junit.jupiter.api.Test
import java.time.Instant
import java.time.LocalDate

class DriverOperationsTest {
    private val uid = "eeee0000-0000-4000-8000-000000000003"
    private val ctx = EnterpriseContextSummary(EnterprisePartition.of(uid, "https://example.invalid", uid), uid, "Fleet", employeeId = uid)
    private val day = LocalDate.parse("2026-10-31")

    @Test fun `invalid times hidden asset identities and unsupported amounts are rejected`() {
        assertNull(DriverPeriod.parse("2026-02-29", "10:00", "10:30"))
        assertNull(DriverPeriod.parse(day.toString(), "10:00", "09:59"))
        assertThrows(IllegalArgumentException::class.java) { DriverTask.Workshop("../", false) }
        val bill = AdvanceBill(uid, day, "TOLL", 400, 2)
        assertNull(bill.cents("1,234", 500))
        assertNull(bill.cents("3.99", 398))
        assertEquals(123L, bill.cents("1,23", 350))
        assertNull(bill.cents("4.01", 500))
    }

    @Test fun `a dropped reply reuses the operation while epoch changes suppress late data`() = runBlocking {
        val fence = EnterpriseSessionFence()
        val calls = mutableListOf<String?>()
        val ops = DriverOperations(object : DriverGateway {
            override suspend fun execute(context: EnterpriseContextSummary, task: DriverTask, operation: String?): EnterpriseAccessResult<DriverReply> {
                calls += operation
                if (calls.size == 1) return EnterpriseAccessResult.Err(EnterpriseAccessError.UNAVAILABLE)
                fence.markBackground()
                return EnterpriseAccessResult.Ok(DriverReply.Order(uid, "REQUESTED", 1, false))
            }
            override fun invalidate() = Unit
        }, fence)
        val task = DriverTask.Workshop(uid, true)
        val epoch = fence.epoch
        ops.run(ctx, epoch, task)
        assertEquals(EnterpriseAccessError.UNAVAILABLE, ops.state.value.error)
        ops.run(ctx, epoch, task)
        assertEquals(2, calls.size)
        assertNotNull(calls.first())
        assertEquals(calls.first(), calls.last())
        assertNull(ops.state.value.result)
        ops.run(ctx, epoch, task)
        assertEquals(2, calls.size)
    }
}
