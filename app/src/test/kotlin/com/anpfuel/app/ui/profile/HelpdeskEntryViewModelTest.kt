package com.anpfuel.app.ui.profile

import com.anpfuel.app.ui.helpdesk.FakeSessions
import com.anpfuel.domain.helpdesk.HelpdeskError
import com.anpfuel.domain.helpdesk.HelpdeskException
import com.anpfuel.domain.helpdesk.HelpdeskGateway
import com.anpfuel.domain.helpdesk.HelpdeskReportPage
import io.mockk.coEvery
import io.mockk.coVerify
import io.mockk.mockk
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.test.setMain
import org.junit.jupiter.api.AfterEach
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.BeforeEach
import org.junit.jupiter.api.Test

/** B-BR-HELP-01: the entry exists only where a report can really be sent. */
@OptIn(ExperimentalCoroutinesApi::class)
class HelpdeskEntryViewModelTest {

    private val dispatcher = StandardTestDispatcher()
    private val gateway = mockk<HelpdeskGateway>()
    private val sessions = FakeSessions()
    private val page = HelpdeskReportPage(emptyList(), null, 0, 3)
    private val minute = 60_000L

    @BeforeEach
    fun setUp() = Dispatchers.setMain(dispatcher)

    @AfterEach
    fun tearDown() = Dispatchers.resetMain()

    @Test
    fun `an operator who turned the reports off leaves no entry and is asked again only later`() = runTest(dispatcher) {
        coEvery { gateway.reports(null) } throws HelpdeskException(HelpdeskError.UNAVAILABLE)
        val entry = HelpdeskEntryViewModel(gateway, sessions)
        listOf(0L, 1L, 9L).forEach {
            entry.refresh(it * minute)
            advanceUntilIdle()
            assertFalse(entry.open.value)
        }
        coVerify(exactly = 1) { gateway.reports(null) }

        coEvery { gateway.reports(null) } returns page
        entry.refresh(10 * minute)
        advanceUntilIdle()
        assertTrue(entry.open.value)
    }

    @Test
    fun `one answer is enough for the account`() = runTest(dispatcher) {
        coEvery { gateway.reports(null) } returns page
        val entry = HelpdeskEntryViewModel(gateway, sessions)
        repeat(3) {
            entry.refresh(it * 60 * minute)
            advanceUntilIdle()
        }
        assertTrue(entry.open.value)
        coVerify(exactly = 1) { gateway.reports(null) }
    }

    @Test
    fun `without an account nothing is asked and nothing is offered`() = runTest(dispatcher) {
        sessions.account = null
        val entry = HelpdeskEntryViewModel(gateway, sessions)
        entry.refresh()
        advanceUntilIdle()
        assertFalse(entry.open.value)
        coVerify(exactly = 0) { gateway.reports(any()) }
    }

    @Test
    fun `an answer for one account never opens the entry of another`() = runTest(dispatcher) {
        val late = CompletableDeferred<HelpdeskReportPage>()
        coEvery { gateway.reports(null) } coAnswers { late.await() }
        val entry = HelpdeskEntryViewModel(gateway, sessions)
        entry.refresh(0)
        testScheduler.runCurrent()

        sessions.account = "account-2"
        coEvery { gateway.reports(null) } throws HelpdeskException(HelpdeskError.UNAVAILABLE)
        late.complete(page)
        entry.refresh(0)
        advanceUntilIdle()
        assertFalse(entry.open.value)

        sessions.account = null
        entry.refresh(0)
        assertFalse(entry.open.value)
    }
}
