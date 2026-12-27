package com.anpfuel.app.community

import com.anpfuel.application.port.FeedbackFlagProvider
import com.anpfuel.application.usecase.feedback.FeedbackStatsOutcome
import com.anpfuel.application.usecase.feedback.FeedbackWriteOutcome
import com.anpfuel.application.usecase.feedback.FeedbackPageOutcome
import com.anpfuel.application.usecase.feedback.GetFeedbackPageUseCase
import com.anpfuel.application.usecase.feedback.SubmitFeedbackUseCase
import com.anpfuel.domain.repository.CommentWriteReceipt
import com.anpfuel.domain.repository.FeedbackException
import com.anpfuel.domain.repository.FeedbackPage
import com.anpfuel.domain.repository.FeedbackRejectKind
import com.anpfuel.domain.repository.RatingStatsSnapshot
import com.anpfuel.domain.repository.RatingWriteReceipt
import io.mockk.coEvery
import io.mockk.coVerify
import io.mockk.mockk
import io.mockk.every
import io.mockk.verify
import kotlinx.coroutines.launch
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.test.setMain
import org.junit.jupiter.api.AfterEach
import kotlinx.coroutines.test.runCurrent
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNotNull
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.BeforeEach
import org.junit.jupiter.api.Test

/**
 * P17-T02 RED: Android social flows through the shared use cases;
 * P22-T02 wires the 1–5 personal stars the same way; P22-T03 locks
 * the report journey (received without touching content, quota
 * retry, blank-reason guard).
 *
 * Flag OFF performs no IO; blank sessions surface sign-in without
 * IO; over-280 text, out-of-range stars and blank report reasons are
 * rejected locally without IO; stale revisions and denied self-votes
 * surface typed rejections for rollback; outages queue with the same
 * op id on retry (no fake success, no amplification). Rating
 * aggregates land as exact counts through the public read, which
 * needs no login.
 */
@OptIn(ExperimentalCoroutinesApi::class)
class FeedbackViewModelTest {

    private val dispatcher = StandardTestDispatcher()

    private val writes = mockk<SubmitFeedbackUseCase>()
    private val reads = mockk<GetFeedbackPageUseCase>()
    private var enabled = false
    private val flags = object : FeedbackFlagProvider {
        override fun isEnabled(): Boolean = enabled
    }

    @BeforeEach
    fun setUp() {
        Dispatchers.setMain(dispatcher)
    }

    @AfterEach
    fun tearDown() {
        Dispatchers.resetMain()
    }

    private fun preparedVm(accountId: String = "acc-1"): FeedbackViewModel {
        val vm = FeedbackViewModel(writes, reads, flags).also { it.ioDispatcher = dispatcher }
        vm.prepare(stationId = "s-1", product = "GASOLINE", accountId = accountId)
        return vm
    }

    @Test
    fun `disabled flag performs no io`() = runTest {
        enabled = false
        val vm = FeedbackViewModel(writes, reads, flags).also { it.ioDispatcher = dispatcher }

        vm.prepare(stationId = "s-1", product = "GASOLINE", accountId = "acc-1")
        vm.submitComment("hello")
        vm.loadFirstPage()
        advanceUntilIdle()

        assertTrue(vm.state.value is FeedbackUiState.Disabled)
        coVerify(exactly = 0) { writes.comment(any(), any(), any(), any(), any()) }
        coVerify(exactly = 0) { reads.comments(any(), any(), any(), any()) }
    }

    @Test
    fun `blank session requires sign in without io`() = runTest {
        enabled = true
        val vm = preparedVm(accountId = "  ")

        vm.submitComment("hello")
        vm.submitVote("c-1", "VALID")
        vm.report("c-1", "spam")
        vm.rate(5)
        advanceUntilIdle()

        assertTrue(vm.state.value is FeedbackUiState.SignInRequired)
        coVerify(exactly = 0) { writes.comment(any(), any(), any(), any(), any()) }
        coVerify(exactly = 0) { writes.vote(any(), any(), any(), any()) }
        coVerify(exactly = 0) { writes.report(any(), any(), any(), any()) }
        coVerify(exactly = 0) { writes.rate(any(), any(), any(), any(), any()) }
    }

    @Test
    fun `over 280 chars rejected locally without io`() = runTest {
        enabled = true
        coEvery { writes.comment(any(), any(), any(), any(), any()) } returns
            FeedbackWriteOutcome.Commented(CommentWriteReceipt("c-1", 1))
        val vm = preparedVm()

        vm.submitComment("x".repeat(281))
        advanceUntilIdle()

        val state = vm.state.value
        assertTrue(state is FeedbackUiState.Rejected)
        assertEquals("INVALID", (state as FeedbackUiState.Rejected).kindLabel)
        coVerify(exactly = 0) { writes.comment(any(), any(), any(), any(), any()) }
    }

    @Test
    fun `stale revision surfaces typed rejection`() = runTest {
        enabled = true
        coEvery { writes.edit(any(), any(), any(), any(), any()) } returns
            FeedbackWriteOutcome.Rejected(FeedbackRejectKind.STALE_REVISION, "stale")
        val vm = preparedVm()

        vm.editComment("c-1", "new text", 1)
        advanceUntilIdle()

        val state = vm.state.value
        assertTrue(state is FeedbackUiState.Rejected)
        assertEquals("STALE", (state as FeedbackUiState.Rejected).kindLabel)
    }

    @Test
    fun `denied self vote surfaces rejection`() = runTest {
        enabled = true
        coEvery { writes.vote(any(), any(), any(), any()) } returns
            FeedbackWriteOutcome.Rejected(FeedbackRejectKind.SELF_VOTE, "own comment")
        val vm = preparedVm()

        vm.submitVote("c-1", "VALID")
        advanceUntilIdle()

        val state = vm.state.value
        assertTrue(state is FeedbackUiState.Rejected)
        assertEquals("SELF_VOTE", (state as FeedbackUiState.Rejected).kindLabel)
    }

    @Test
    fun `outage queues and retry reuses the op id`() = runTest {
        enabled = true
        val seen = mutableListOf<String>()
        coEvery { writes.comment(any(), any(), any(), any(), capture(seen)) } answers {
            FeedbackWriteOutcome.Queued(
                com.anpfuel.domain.repository.PendingFeedbackOp(seen.last(), "comment", "s-1|GASOLINE"),
            )
        }
        val vm = preparedVm()

        vm.submitComment("hello")
        advanceUntilIdle()
        assertTrue(vm.state.value is FeedbackUiState.Queued)

        vm.retry()
        advanceUntilIdle()
        assertTrue(vm.state.value is FeedbackUiState.Queued)
        assertEquals(2, seen.size)
        assertEquals(seen[0], seen[1])
    }

    private fun comment(id: String, text: String = "comment $id") =
        com.anpfuel.domain.repository.FeedbackCommentView(
            id = id,
            alias = "anon",
            stationId = "s-1",
            product = "GASOLINE",
            parentId = "",
            depth = 0,
            text = text,
            revision = 1,
            createdAt = 1L,
            updatedAt = 1L,
        )

    @Test
    fun `continuation appends deduplicated comments and advances`() = runTest {
        enabled = true
        coEvery { reads.comments(any(), any(), eq(""), any()) } returns
            FeedbackPageOutcome.Fresh(
                com.anpfuel.domain.repository.FeedbackPage(listOf(comment("c-1"), comment("c-2")), "next-1"),
            )
        coEvery { reads.comments(any(), any(), eq("next-1"), any()) } returns
            FeedbackPageOutcome.Fresh(
                com.anpfuel.domain.repository.FeedbackPage(listOf(comment("c-2"), comment("c-3")), null),
            )
        val vm = preparedVm()

        vm.loadFirstPage()
        advanceUntilIdle()
        vm.loadMore()
        advanceUntilIdle()

        val state = vm.state.value
        assertTrue(state is FeedbackUiState.Loaded)
        assertEquals(listOf("c-1", "c-2", "c-3"), (state as FeedbackUiState.Loaded).items.map { it.id })
        assertNull(state.nextCursor)
        assertFalse(state.isLoadingMore)
        assertNull(state.moreError)
    }

    @Test
    fun `continuation without cursor is a no-op`() = runTest {
        enabled = true
        coEvery { reads.comments(any(), any(), any(), any()) } returns
            FeedbackPageOutcome.Fresh(
                com.anpfuel.domain.repository.FeedbackPage(listOf(comment("c-1")), null),
            )
        val vm = preparedVm()

        vm.loadFirstPage()
        advanceUntilIdle()
        vm.loadMore()
        advanceUntilIdle()

        coVerify(exactly = 1) { reads.comments(any(), any(), any(), any()) }
    }

    @Test
    fun `failed continuation keeps comments and retries from the same cursor`() = runTest {
        enabled = true
        coEvery { reads.comments(any(), any(), eq(""), any()) } returns
            FeedbackPageOutcome.Fresh(
                com.anpfuel.domain.repository.FeedbackPage(listOf(comment("c-1")), "next-1"),
            )
        coEvery { reads.comments(any(), any(), eq("next-1"), any()) } throws
            java.io.IOException("down") andThen
            FeedbackPageOutcome.Fresh(
                com.anpfuel.domain.repository.FeedbackPage(listOf(comment("c-2")), null),
            )
        val vm = preparedVm()

        vm.loadFirstPage()
        advanceUntilIdle()
        vm.loadMore()
        advanceUntilIdle()

        var state = vm.state.value
        assertTrue(state is FeedbackUiState.Loaded)
        assertEquals(listOf("c-1"), (state as FeedbackUiState.Loaded).items.map { it.id })
        assertEquals("next-1", state.nextCursor)
        assertNotNull(state.moreError)

        vm.loadMore()
        advanceUntilIdle()

        state = vm.state.value
        assertTrue(state is FeedbackUiState.Loaded)
        assertEquals(listOf("c-1", "c-2"), (state as FeedbackUiState.Loaded).items.map { it.id })
        assertNull((state as FeedbackUiState.Loaded).moreError)
    }

    @Test
    fun `late response from a previous target never lands`() = runTest {
        enabled = true
        val release = kotlinx.coroutines.CompletableDeferred<Unit>()
        coEvery { reads.comments(eq("s-1"), any(), any(), any()) } coAnswers {
            kotlinx.coroutines.withContext(kotlinx.coroutines.NonCancellable) { release.await() }
            FeedbackPageOutcome.Fresh(
                com.anpfuel.domain.repository.FeedbackPage(listOf(comment("c-1")), null),
            )
        }
        coEvery { reads.comments(eq("s-2"), any(), any(), any()) } returns
            FeedbackPageOutcome.Fresh(
                com.anpfuel.domain.repository.FeedbackPage(listOf(comment("c-9")), null),
            )
        val vm = preparedVm()

        vm.loadFirstPage()
        runCurrent()
        vm.prepare(stationId = "s-2", product = "GASOLINE", accountId = "acc-1")
        vm.loadFirstPage()
        release.complete(Unit)
        advanceUntilIdle()

        val state = vm.state.value
        assertTrue(state is FeedbackUiState.Loaded)
        assertEquals(listOf("c-9"), (state as FeedbackUiState.Loaded).items.map { it.id })
    }

    @Test
    fun `reads land fresh items`() = runTest {
        enabled = true
        coEvery { reads.comments(any(), any(), any(), any()) } returns
            FeedbackPageOutcome.Fresh(FeedbackPage(emptyList(), null))
        val vm = preparedVm()

        vm.loadFirstPage()
        advanceUntilIdle()

        val state = vm.state.value
        assertTrue(state is FeedbackUiState.Loaded)
        assertEquals(0, (state as FeedbackUiState.Loaded).items.size)
    }

    @Test
    fun `gateway transport failure maps from exception`() = runTest {
        enabled = true
        coEvery { writes.comment(any(), any(), any(), any(), any()) } throws
            FeedbackException(FeedbackRejectKind.TRANSPORT, "offline")
        val vm = preparedVm()

        vm.submitComment("hello")
        advanceUntilIdle()

        // The use case converts transport into Queued; a raw throw here
        // means the view model must not crash and reports transport.
        val state = vm.state.value
        assertTrue(state is FeedbackUiState.Rejected)
        assertEquals("TRANSPORT", (state as FeedbackUiState.Rejected).kindLabel)
    }

    @Test
    fun `out of range stars rejected locally without io`() = runTest {
        enabled = true
        val vm = preparedVm()

        vm.rate(0)
        advanceUntilIdle()
        var state = vm.state.value
        assertTrue(state is FeedbackUiState.Rejected)
        assertEquals("INVALID", (state as FeedbackUiState.Rejected).kindLabel)

        vm.rate(6)
        advanceUntilIdle()
        state = vm.state.value
        assertTrue(state is FeedbackUiState.Rejected)
        assertEquals("INVALID", (state as FeedbackUiState.Rejected).kindLabel)

        coVerify(exactly = 0) { writes.rate(any(), any(), any(), any(), any()) }
    }

    @Test
    fun `rate success lands exact aggregate`() = runTest {
        enabled = true
        coEvery { writes.rate(any(), any(), any(), any(), any()) } returns
            FeedbackWriteOutcome.Rated(
                RatingWriteReceipt("local:s-1|GASOLINE", true, RatingStatsSnapshot("s-1", "GASOLINE", 1L, 5L)),
                RatingStatsSnapshot("s-1", "GASOLINE", 1L, 5L),
            )
        val vm = preparedVm()

        vm.rate(5)
        advanceUntilIdle()

        val state = vm.state.value
        assertTrue(state is FeedbackUiState.Rated)
        assertEquals(1L, (state as FeedbackUiState.Rated).count)
        assertEquals(5L, state.sum)
    }

    @Test
    fun `delete rating lands deleted`() = runTest {
        enabled = true
        coEvery { writes.deleteRating(any(), any(), any(), any()) } returns
            FeedbackWriteOutcome.RatingDeleted
        val vm = preparedVm()

        vm.deleteRating()
        advanceUntilIdle()

        assertTrue(vm.state.value is FeedbackUiState.RatingDeleted)
    }

    @Test
    fun `stats load lands counts without login`() = runTest {
        enabled = true
        coEvery { reads.stats(any(), any()) } returns
            FeedbackStatsOutcome.Fresh(RatingStatsSnapshot("s-1", "GASOLINE", 5L, 21L))
        val vm = preparedVm(accountId = "  ")

        vm.loadStats()
        advanceUntilIdle()

        val state = vm.state.value
        assertTrue(state is FeedbackUiState.StatsLoaded)
        assertEquals(5L, (state as FeedbackUiState.StatsLoaded).count)
        assertEquals(21L, state.sum)
    }

    @Test
    fun `disabled flag performs no rating io`() = runTest {        enabled = false
        val vm = FeedbackViewModel(writes, reads, flags).also { it.ioDispatcher = dispatcher }

        vm.prepare(stationId = "s-1", product = "GASOLINE", accountId = "acc-1")
        vm.rate(5)
        vm.deleteRating()
        vm.loadStats()
        advanceUntilIdle()

        assertTrue(vm.state.value is FeedbackUiState.Disabled)
        coVerify(exactly = 0) { writes.rate(any(), any(), any(), any(), any()) }
        coVerify(exactly = 0) { writes.deleteRating(any(), any(), any(), any()) }
        coVerify(exactly = 0) { reads.stats(any(), any()) }
    }

    @Test
    fun `report success lands reported without touching content`() = runTest {
        enabled = true
        coEvery { writes.report(any(), any(), any(), any()) } returns
            FeedbackWriteOutcome.Reported
        val vm = preparedVm()

        vm.report("c-1", "spam")
        advanceUntilIdle()

        assertTrue(vm.state.value is FeedbackUiState.Reported)
        coVerify(exactly = 0) { writes.deleteComment(any(), any(), any()) }
        coVerify(exactly = 0) { writes.deleteRating(any(), any(), any(), any()) }
    }

    @Test
    fun `report quota surfaces retryable rejection`() = runTest {
        enabled = true
        coEvery { writes.report(any(), any(), any(), any()) } returns
            FeedbackWriteOutcome.Rejected(FeedbackRejectKind.QUOTA_EXCEEDED, "slow down")
        val vm = preparedVm()

        vm.report("c-1", "spam")
        advanceUntilIdle()

        val state = vm.state.value
        assertTrue(state is FeedbackUiState.Rejected)
        assertEquals("QUOTA", (state as FeedbackUiState.Rejected).kindLabel)
    }

    @Test
    fun `blank report reason rejected locally without io`() = runTest {
        enabled = true
        val vm = preparedVm()

        vm.report("c-1", "   ")
        advanceUntilIdle()

        val state = vm.state.value
        assertTrue(state is FeedbackUiState.Rejected)
        assertEquals("INVALID", (state as FeedbackUiState.Rejected).kindLabel)
        coVerify(exactly = 0) { writes.report(any(), any(), any(), any()) }
    }
    @Test
    fun `public stats and comments leave the main dispatcher`() = runTest(dispatcher) {
        enabled = true
        val readIo = StandardTestDispatcher(testScheduler, "feedback-read-io")
        coEvery { reads.stats(any(), any()) } coAnswers {
            org.junit.jupiter.api.Assertions.assertSame(readIo,
                kotlinx.coroutines.currentCoroutineContext()[kotlin.coroutines.ContinuationInterceptor])
            FeedbackStatsOutcome.Fresh(RatingStatsSnapshot("s-1", "GASOLINE", 0, 0))
        }
        coEvery { reads.comments(any(), any(), any(), any()) } coAnswers {
            org.junit.jupiter.api.Assertions.assertSame(readIo,
                kotlinx.coroutines.currentCoroutineContext()[kotlin.coroutines.ContinuationInterceptor])
            FeedbackPageOutcome.Fresh(FeedbackPage(emptyList(), null))
        }
        val vm = preparedVm("").also { it.ioDispatcher = readIo }
        vm.loadStats(); advanceUntilIdle()
        assertTrue(vm.state.value is FeedbackUiState.StatsLoaded)
        vm.loadFirstPage(); advanceUntilIdle()
        assertTrue(vm.state.value is FeedbackUiState.Loaded)
    }


    @Test fun `vote and report retry use the revision originally displayed`() = runTest {
        enabled = true
        val original = comment("c-1").copy(revision = 7)
        coEvery { reads.comments(any(), any(), any(), any()) } returns FeedbackPageOutcome.Fresh(FeedbackPage(listOf(original), null))
        val queued = FeedbackWriteOutcome.Queued(com.anpfuel.domain.repository.PendingFeedbackOp("opaque", "vote", "", true))
        coEvery { writes.vote(any(), any(), any(), any(), eq(7)) } returns queued
        coEvery { writes.report(any(), any(), any(), any(), eq(7)) } returns queued
        val vm = preparedVm()
        vm.loadFirstPage()
        advanceUntilIdle()
        vm.submitVote("c-1", "VALID")
        advanceUntilIdle()
        vm.retry()
        advanceUntilIdle()
        vm.loadFirstPage()
        advanceUntilIdle()
        vm.report("c-1", "spam")
        advanceUntilIdle()
        vm.retry()
        advanceUntilIdle()
        coVerify(exactly = 2) { writes.vote("acc-1", "c-1", "VALID", any(), 7) }
        coVerify(exactly = 2) { writes.report("acc-1", "c-1", "spam", any(), 7) }
    }

    @Test fun `a visible offline copy is dated and replaced on reconnect`() = runTest(dispatcher) {
        enabled = true
        val online = kotlinx.coroutines.flow.MutableStateFlow(false)
        val network = object : com.anpfuel.application.port.NetworkConnectivityGateway {
            override fun observeIsConnected() = online
        }
        val page = FeedbackPage(listOf(comment("c-1")), null, cachedAtMillis = 100000L)
        every { writes.offlineEnabled } returns true
        every { reads.invalidate() } returns Unit
        coEvery { reads.comments(any(), any(), any(), any()) } returnsMany listOf(
            FeedbackPageOutcome.StaleCache(page, java.io.IOException("offline")),
            FeedbackPageOutcome.Fresh(FeedbackPage(emptyList(), null)),
        )
        val vm = FeedbackViewModel(writes, reads, flags, network).also { it.ioDispatcher = dispatcher }
        vm.prepare("s-1", "GASOLINE", "acc-1")
        val watch = launch { vm.observeReconnect() }
        vm.loadFirstPage()
        advanceUntilIdle()
        assertNotNull((vm.state.value as FeedbackUiState.Loaded).cachedDate)
        online.value = true
        advanceUntilIdle()
        assertTrue((vm.state.value as FeedbackUiState.Loaded).items.isEmpty())
        verify(exactly = 1) { reads.invalidate() }
        watch.cancel()
    }
}
