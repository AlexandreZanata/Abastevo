package com.anpfuel.application.usecase.contribution

import com.anpfuel.application.port.ContributionScopeProvider
import com.anpfuel.domain.contribution.ContributionState
import com.anpfuel.domain.exception.DomainException
import com.anpfuel.domain.model.ContributionDraft
import com.anpfuel.domain.model.ContributionScope
import com.anpfuel.domain.repository.ContributionOutboxRepository
import com.anpfuel.domain.repository.ContributionRemoteStatus
import com.anpfuel.domain.repository.OwnedContribution
import com.anpfuel.domain.repository.OwnedContributionPhase
import com.anpfuel.domain.repository.QueuedContribution
import kotlinx.coroutines.test.runTest
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertThrows
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

/**
 * P21-T03: private owner status maps durable phases to the frozen P21-T01
 * presentation states; cancellation delegates with blank-id rejection.
 */
class GetOwnedContributionsUseCaseTest {

    private class FakeOutbox(
        val owned: List<OwnedContribution> = emptyList(),
    ) : ContributionOutboxRepository {
        val cancelled = mutableListOf<String>()

        override suspend fun enqueue(
            draft: ContributionDraft,
            payloadJson: String,
        ): QueuedContribution = throw UnsupportedOperationException()

        override suspend fun findDispatchable(commandId: String, nowMillis: Long): QueuedContribution? = null

        override suspend fun listDispatchablePage(nowMillis: Long, limit: Int): List<QueuedContribution> =
            emptyList()

        override suspend fun findOwned(commandId: String): OwnedContribution? =
            owned.firstOrNull { it.commandId == commandId }

        override suspend fun purgeTerminalHistory(): Int = 0

        override suspend fun loadPayload(commandId: String): String? = null

        override suspend fun markDispatched(commandId: String, nonce: String) = Unit

        override suspend fun markAcknowledged(commandId: String, revision: Int) = Unit

        override suspend fun markFailed(commandId: String, nowMillis: Long) = Unit

        override suspend fun purgeOwned(ownerScope: String): Int = 0
        override suspend fun cancel(commandId: String) {
            cancelled.add(commandId)
        }

        override suspend fun listOwnedPage(limit: Int, offset: Int): List<OwnedContribution> =
            owned.drop(offset).take(limit)
    }

    private fun owned(
        commandId: String,
        phase: OwnedContributionPhase,
        revision: Int = 1,
        attempts: Int = 0,
    ) = OwnedContribution(commandId, revision, attempts, phase)

    @Test
    fun `durable phases map to presentation states`() = runTest {
        val outbox = FakeOutbox(
            owned = listOf(
                owned("cmd-queued", OwnedContributionPhase.QUEUED),
                owned("cmd-flight", OwnedContributionPhase.IN_FLIGHT),
                owned("cmd-failed", OwnedContributionPhase.FAILED, attempts = 2),
                owned("cmd-cancelled", OwnedContributionPhase.CANCELLED),
            ),
        )
        val statuses = GetOwnedContributionsUseCase(outbox).invoke()

        assertEquals(4, statuses.size)
        assertEquals(
            ContributionState.Queued(retryable = false),
            statuses.first { it.commandId == "cmd-queued" }.state,
        )
        assertEquals(
            ContributionState.Queued(retryable = false),
            statuses.first { it.commandId == "cmd-flight" }.state,
        )
        val failed = statuses.first { it.commandId == "cmd-failed" }
        assertEquals(ContributionState.Queued(retryable = true), failed.state)
        assertEquals(2, failed.attempts)
        assertNull(statuses.first { it.commandId == "cmd-cancelled" }.state)
    }

    // B-BR-C07: the outbox keeps a permanent refusal as FAILED with its reason and never sends it again.
    @Test
    fun `permanently refused price is not accepted instead of retrying`() = runTest {
        for (refusal in DispatchContributionUseCase.PERMANENT_REFUSALS) {
            val outbox = FakeOutbox(listOf(owned("refused", OwnedContributionPhase.FAILED, attempts = 25).copy(reason = refusal)))
            val status = GetOwnedContributionsUseCase(outbox).invoke().single()

            assertEquals(ContributionState.Rejected, status.state, refusal)
            assertEquals(refusal, status.reason)
        }
    }

    @Test
    fun `price the server already has stays under review when its status check is refused`() = runTest {
        val outbox = FakeOutbox(
            listOf(
                owned("received", OwnedContributionPhase.FAILED, attempts = 25).copy(
                    remoteStatus = ContributionRemoteStatus.RECEIVED,
                    reason = "contribution.owner-or-origin-changed",
                ),
            ),
        )

        assertEquals(ContributionState.Pending, GetOwnedContributionsUseCase(outbox).invoke().single().state)
    }

    // B-BR-C07: the list offers a cancel exactly where the cancel works.
    @Test
    fun `cancel is offered only while the price still waits to be sent`() = runTest {
        val scope = ContributionScope("synthetic-owner", "https://example.invalid")
        val waiting = listOf(
            owned("queued", OwnedContributionPhase.QUEUED),
            owned("retrying", OwnedContributionPhase.FAILED, attempts = 2),
        )
        val beyondCancel = listOf(
            owned("sending", OwnedContributionPhase.IN_FLIGHT),
            owned("refused", OwnedContributionPhase.FAILED).copy(reason = "contribution.invalid-dispatch-receipt"),
            owned("cancelled", OwnedContributionPhase.CANCELLED),
            owned("recheck-failed", OwnedContributionPhase.FAILED).copy(remoteStatus = ContributionRemoteStatus.RECEIVED),
        ) + ContributionRemoteStatus.entries.map { remote ->
            owned("server-$remote", OwnedContributionPhase.ACKNOWLEDGED).copy(remoteStatus = remote)
        }
        val outbox = FakeOutbox((waiting + beyondCancel).map { it.copy(scope = scope) })
        val provider = ContributionScopeProvider { scope }

        val offered = GetOwnedContributionsUseCase(outbox, provider).invoke().filter { it.canCancel }.map { it.commandId }
        assertEquals(waiting.map { it.commandId }, offered)

        val cancel = CancelOwnedContributionUseCase(outbox, provider)
        waiting.forEach { cancel.invoke(it.commandId) }
        beyondCancel.forEach { row ->
            assertThrows(DomainException::class.java) { kotlinx.coroutines.runBlocking { cancel.invoke(row.commandId) } }
        }
        assertEquals(waiting.map { it.commandId }, outbox.cancelled)
    }

    @Test
    fun `cancel delegates and blank id fails fast`() = runTest {
        val outbox = FakeOutbox()
        val cancel = CancelOwnedContributionUseCase(outbox)

        cancel.invoke("cmd-1")
        assertTrue(outbox.cancelled == listOf("cmd-1"))

        assertThrows(DomainException::class.java) {
            kotlinx.coroutines.runBlocking { cancel.invoke("  ") }
        }
        assertTrue(outbox.cancelled == listOf("cmd-1"))
    }
    @Test fun `owner and environment filtering preserves truthful pending accepted and expired receipts`() = runTest {
        val scope=com.anpfuel.domain.model.ContributionScope("synthetic-owner","https://example.invalid")
        val other=scope.copy(ownerScope="other")
        val outbox=FakeOutbox(listOf(
            owned("pending",OwnedContributionPhase.ACKNOWLEDGED).copy(scope=scope,remoteStatus=com.anpfuel.domain.repository.ContributionRemoteStatus.RECEIVED),
            owned("accepted",OwnedContributionPhase.ACKNOWLEDGED).copy(scope=scope,remoteStatus=com.anpfuel.domain.repository.ContributionRemoteStatus.VALIDATED),
            owned("expired",OwnedContributionPhase.ACKNOWLEDGED).copy(scope=scope,remoteStatus=com.anpfuel.domain.repository.ContributionRemoteStatus.EXPIRED,reason="contribution.photo-expired"),
            owned("foreign",OwnedContributionPhase.QUEUED).copy(scope=other),
            owned("unscoped",OwnedContributionPhase.QUEUED)))
        val provider=com.anpfuel.application.port.ContributionScopeProvider { scope }
        val result=GetOwnedContributionsUseCase(outbox,provider).invoke()
        assertEquals(3,result.size); assertEquals(ContributionState.Pending,result[0].state)
        assertEquals(ContributionState.Accepted,result[1].state); assertEquals(ContributionState.Rejected,result[2].state)
        val cancel=CancelOwnedContributionUseCase(outbox,provider)
        for(id in listOf("foreign","unscoped","accepted")) {
            assertThrows(DomainException::class.java) { kotlinx.coroutines.runBlocking { cancel.invoke(id) } }
        }
        assertTrue(outbox.cancelled.isEmpty())
    }

    @Test fun `unavailable owner proof cannot read or cancel local history`() = runTest {
        val outbox = FakeOutbox(listOf(owned("legacy", OwnedContributionPhase.QUEUED)))
        val scope = com.anpfuel.application.port.ContributionScopeProvider { throw DomainException("owner proof unavailable") }
        org.junit.jupiter.api.assertThrows<DomainException> { GetOwnedContributionsUseCase(outbox, scope).page() }
        org.junit.jupiter.api.assertThrows<DomainException> { CancelOwnedContributionUseCase(outbox, scope).invoke("legacy") }
        assertTrue(outbox.cancelled.isEmpty())
    }

    @Test fun `foreign rows do not strand own history beyond the first window`() = runTest {
        val own = com.anpfuel.domain.model.ContributionScope("owner-a", "https://synthetic.invalid")
        val foreign = com.anpfuel.domain.model.ContributionScope("owner-b", "https://synthetic.invalid")
        val outbox = FakeOutbox((0..19).map { owned("foreign-$it", OwnedContributionPhase.QUEUED).copy(scope = foreign) } +
            owned("mine", OwnedContributionPhase.QUEUED).copy(scope = own))
        val useCase = GetOwnedContributionsUseCase(outbox, com.anpfuel.application.port.ContributionScopeProvider { own })
        val first = useCase.page()
        assertTrue(first.items.isEmpty())
        assertEquals(20, first.nextOffset)
        assertEquals("mine", useCase.page(offset = first.nextOffset!!).items.single().commandId)
    }

    @Test
    fun findsTheRestoredBatchByExactIdsAndDropsItIfTheOwnerChanges() = runTest {
        val scope = ContributionScope("account:synthetic:key", "https://example.invalid")
        val foreign = scope.copy(origin = "https://another.invalid")
        val outbox = FakeOutbox(listOf(
            owned("older", OwnedContributionPhase.IN_FLIGHT).copy(scope = scope),
            owned("same-account-other-origin", OwnedContributionPhase.QUEUED).copy(scope = foreign),
        ) + List(101) { owned("later-$it", OwnedContributionPhase.QUEUED).copy(scope = scope) })
        val requested = listOf("unsubmitted", "older", "same-account-other-origin")
        val current = GetOwnedContributionsUseCase(outbox) { scope }
        assertEquals(listOf("older"), current.byCommands(requested, scope).map { it.commandId })
        var calls = 0
        val switched = GetOwnedContributionsUseCase(outbox) { if (calls++ == 0) scope else foreign }
        assertThrows(DomainException::class.java) {
            kotlinx.coroutines.runBlocking { switched.byCommands(requested, scope) }
        }
    }

}
