package com.anpfuel.application.usecase.contribution

import com.anpfuel.domain.repository.ContributionOutboxRepository
import com.anpfuel.domain.repository.ContributionReceipt
import com.anpfuel.domain.repository.ContributionRemoteStatus
import com.anpfuel.domain.repository.ContributionRemoteStatus.EXPIRED
import com.anpfuel.domain.repository.ContributionRemoteStatus.RECEIVED
import com.anpfuel.domain.repository.ContributionRemoteStatus.REJECTED
import com.anpfuel.domain.repository.ContributionRemoteStatus.VALIDATED
import com.anpfuel.domain.repository.ContributionRemoteStatus.VALIDATING
import com.anpfuel.domain.repository.ContributionSubmissionGateway
import io.mockk.coEvery
import io.mockk.coVerify
import io.mockk.confirmVerified
import io.mockk.mockk
import java.io.IOException
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.test.runTest
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import org.junit.jupiter.api.assertThrows

/** B-BR-COIN-08: the first validated price of a receipt makes the visit. */
class CheckContributionValidationUseCaseTest {
    private val outbox = mockk<ContributionOutboxRepository>()
    private val gateway = mockk<ContributionSubmissionGateway>()
    private val check = CheckContributionValidationUseCase(outbox, gateway)

    private fun queued(id: String, known: ContributionRemoteStatus?, server: ContributionRemoteStatus? = null) {
        val receipt = known?.let { ContributionReceipt(id, 1, it, "observation-$id") }
        coEvery { outbox.receipt(id) } returns receipt
        coEvery { outbox.loadPayload(id) } returns "payload-$id"
        if (receipt != null && server != null) coEvery { gateway.refresh(receipt, "payload-$id") } returns receipt.copy(status = server)
    }

    @Test
    fun `one validated price is enough and the answer is not stored`() = runTest {
        queued("a", RECEIVED, server = VALIDATED)
        assertTrue(check(listOf("a", "b")))
        queued("known", VALIDATED)
        assertTrue(check(listOf("known")))
        coVerify(exactly = 1) { gateway.refresh(any(), any()) }
        coVerify(exactly = 2) { outbox.receipt(any()) }
        coVerify(exactly = 1) { outbox.loadPayload("a") }
        confirmVerified(outbox, gateway)
    }

    @Test
    fun `a price that still waits asks no more and a refused one leaves the word to the next`() = runTest {
        queued("a", RECEIVED, server = VALIDATING)
        queued("b", RECEIVED, server = VALIDATED)
        assertFalse(check(listOf("a", "b")))
        coVerify(exactly = 1) { gateway.refresh(any(), any()) }
        queued("a", VALIDATING, server = REJECTED)
        assertTrue(check(listOf("a", "b")))
        queued("expired", EXPIRED)
        queued("on the phone", known = null)
        assertFalse(check(listOf("expired", "on the phone")))
        assertFalse(check(emptyList()))
    }

    @Test
    fun `a failure is no validation and a cancellation goes through`() = runTest {
        queued("a", RECEIVED)
        coEvery { gateway.refresh(any(), any()) } throws IOException()
        assertFalse(check(listOf("a")))
        coEvery { gateway.refresh(any(), any()) } throws CancellationException("left")
        assertEquals("left", assertThrows<CancellationException> { check(listOf("a")) }.message)
    }
}
