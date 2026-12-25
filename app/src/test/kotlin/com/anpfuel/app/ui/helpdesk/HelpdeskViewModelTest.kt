package com.anpfuel.app.ui.helpdesk

import com.anpfuel.domain.helpdesk.HelpdeskError
import com.anpfuel.domain.helpdesk.HelpdeskException
import com.anpfuel.domain.helpdesk.HelpdeskGateway
import com.anpfuel.domain.helpdesk.HelpdeskReportPage
import com.anpfuel.domain.helpdesk.HelpdeskWebCode
import io.mockk.coEvery
import io.mockk.mockk
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.test.setMain
import org.junit.jupiter.api.AfterEach
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.BeforeEach
import org.junit.jupiter.api.Test

@OptIn(ExperimentalCoroutinesApi::class)
class HelpdeskViewModelTest {

    private val dispatcher = StandardTestDispatcher()
    private val gateway = mockk<HelpdeskGateway>()
    private val sessions = FakeSessions()

    @BeforeEach
    fun setUp() = Dispatchers.setMain(dispatcher)

    @AfterEach
    fun tearDown() = Dispatchers.resetMain()

    private val second = summary(id = "f0000000-0000-4000-8000-000000000002")

    private fun viewModel() =
        HelpdeskViewModel(gateway, HelpdeskDrafts(sessions, FakeFiles(), FakeRecorder(), dispatcher))

    @Test
    fun `B-BR-HELP-01 another account does not see the previous list or computer code while offline`() =
        runTest(dispatcher) {
            coEvery { gateway.reports(null) } returns HelpdeskReportPage(listOf(summary()), null, 1, 3) andThenThrows
                HelpdeskException(HelpdeskError.OFFLINE)
            coEvery { gateway.webCode() } returns HelpdeskWebCode("ABCD2345", 1_000)
            val viewModel = viewModel()
            viewModel.refresh()
            advanceUntilIdle()
            viewModel.requestComputerCode()
            advanceUntilIdle()

            sessions.account = "account-2"
            viewModel.refresh()
            advanceUntilIdle()

            assertTrue(viewModel.state.value.items.isEmpty())
            assertNull(viewModel.state.value.computer)
            assertEquals(HelpdeskError.OFFLINE, viewModel.state.value.error)
        }

    @Test
    fun `lists the reports and continues from the cursor`() = runTest(dispatcher) {
        coEvery { gateway.reports(null) } returns HelpdeskReportPage(listOf(summary()), "next", 1, 3)
        coEvery { gateway.reports("next") } returns HelpdeskReportPage(listOf(summary(), second), null, 2, 3)
        val viewModel = viewModel()

        viewModel.refresh()
        advanceUntilIdle()
        viewModel.loadMore()
        advanceUntilIdle()

        val state = viewModel.state.value
        assertEquals(listOf(summary().id, second.id), state.items.map { it.id })
        assertNull(state.nextCursor)
        assertFalse(state.loading)
        assertFalse(state.atOpenLimit)
    }

    @Test
    fun `B-BR-HELP-01 says when the limit of open reports is reached`() = runTest(dispatcher) {
        coEvery { gateway.reports(null) } returns HelpdeskReportPage(listOf(summary()), null, 3, 3)
        val viewModel = viewModel()

        viewModel.refresh()
        advanceUntilIdle()

        assertTrue(viewModel.state.value.atOpenLimit)
    }

    @Test
    fun `signing out drops the list of the previous account`() = runTest(dispatcher) {
        coEvery { gateway.reports(null) } returns HelpdeskReportPage(listOf(summary()), null, 1, 3) andThenThrows
            HelpdeskException(HelpdeskError.SIGNED_OUT)
        val viewModel = viewModel()

        viewModel.refresh()
        advanceUntilIdle()
        viewModel.refresh()
        advanceUntilIdle()

        assertTrue(viewModel.state.value.signedOut)
        assertTrue(viewModel.state.value.items.isEmpty())
    }

    @Test
    fun `a failed refresh keeps the list and says why`() = runTest(dispatcher) {
        coEvery { gateway.reports(null) } returns HelpdeskReportPage(listOf(summary()), null, 1, 3) andThenThrows
            HelpdeskException(HelpdeskError.OFFLINE)
        val viewModel = viewModel()

        viewModel.refresh()
        advanceUntilIdle()
        viewModel.refresh()
        advanceUntilIdle()

        assertEquals(HelpdeskError.OFFLINE, viewModel.state.value.error)
        assertEquals(1, viewModel.state.value.items.size)
    }

    @Test
    fun `a new report is offered only after the server has answered the list`() = runTest(dispatcher) {
        coEvery { gateway.reports(null) } throws HelpdeskException(HelpdeskError.UNAVAILABLE) andThen
            HelpdeskReportPage(emptyList(), null, 0, 3) andThenThrows HelpdeskException(HelpdeskError.OFFLINE)
        val viewModel = viewModel()
        assertFalse(viewModel.state.value.offersNewReport)

        viewModel.refresh()
        advanceUntilIdle()
        assertFalse(viewModel.state.value.offersNewReport)

        viewModel.refresh()
        advanceUntilIdle()
        assertTrue(viewModel.state.value.offersNewReport)

        viewModel.refresh()
        advanceUntilIdle()
        assertFalse(viewModel.state.value.offersNewReport)
    }

    @Test
    fun `B-BR-HELP-08 shows a computer code only while it is open`() = runTest(dispatcher) {
        coEvery { gateway.webCode() } returns HelpdeskWebCode("ABCD2345", 600_000)
        val viewModel = viewModel()

        viewModel.requestComputerCode()
        advanceUntilIdle()
        assertEquals("ABCD2345", viewModel.state.value.computer?.code?.code)

        viewModel.dismissComputerCode()
        assertNull(viewModel.state.value.computer)
    }

    @Test
    fun `a refused code request says why`() = runTest(dispatcher) {
        coEvery { gateway.webCode() } throws HelpdeskException(HelpdeskError.RATE_LIMITED)
        val viewModel = viewModel()

        viewModel.requestComputerCode()
        advanceUntilIdle()

        assertEquals(HelpdeskError.RATE_LIMITED, viewModel.state.value.computer?.error)
    }
}
