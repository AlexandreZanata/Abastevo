package com.anpfuel.data.repository

import com.anpfuel.application.usecase.driver.DriverPayoutRecord
import com.anpfuel.data.local.dao.DriverLocalDao
import com.anpfuel.data.local.entity.DriverPayoutEntity
import io.mockk.coEvery
import io.mockk.coVerify
import io.mockk.mockk
import io.mockk.slot
import kotlinx.coroutines.test.runTest
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class LocalDriverWorkTest {
    @Test fun payoutKeepsEveryFieldAndReadsOnlyItsRequestedScope() = runTest {
        val dao = mockk<DriverLocalDao>()
        val stored = slot<DriverPayoutEntity>()
        val work = LocalDriverWork(DriverLocalStore(dao))
        val record = DriverPayoutRecord(
            "owner-a", "test-origin", "payment-1", "vehicle-a", 10L, 504L, "transfer", "manual", "private", 17L,
        )
        coEvery { dao.upsertPayout(capture(stored)) } returns Unit
        coEvery { dao.listPayouts("owner-a", "test-origin") } answers { listOf(stored.captured) }
        coEvery { dao.listPayouts("owner-b", "test-origin") } returns emptyList()
        work.savePayout(record)
        assertEquals(504L, stored.captured.amountCentavos)
        assertEquals(10L, stored.captured.occurredAtMillis)
        assertEquals(record, work.listPayouts("owner-a", "test-origin").single())
        assertTrue(work.listPayouts("owner-b", "test-origin").isEmpty())
        assertFalse(record.toString().contains("private"))
        coVerify(exactly = 1) { dao.upsertPayout(any()) }
    }
}
