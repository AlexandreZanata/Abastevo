package com.anpfuel.app.ui.helpdesk

import androidx.lifecycle.SavedStateHandle
import com.anpfuel.app.navigation.Routes
import com.anpfuel.application.usecase.helpdesk.UploadHelpdeskAttachment
import com.anpfuel.domain.helpdesk.HelpdeskError
import com.anpfuel.domain.helpdesk.HelpdeskException
import com.anpfuel.domain.helpdesk.HelpdeskFileState
import com.anpfuel.domain.helpdesk.HelpdeskGateway
import com.anpfuel.domain.helpdesk.HelpdeskReply
import com.anpfuel.domain.helpdesk.HelpdeskStatus
import io.mockk.coEvery
import io.mockk.coJustRun
import io.mockk.coVerify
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
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.BeforeEach
import org.junit.jupiter.api.Test

@OptIn(ExperimentalCoroutinesApi::class)
class HelpdeskThreadViewModelTest {

    private val dispatcher = StandardTestDispatcher()
    private val files = FakeFiles()
    private val uploads = ReadyUploads()
    private val reportId = report().summary.id
    private val gateway = mockk<HelpdeskGateway> {
        coEvery { read(reportId) } returns report()
        coEvery { reserve(any()) } answers { uploads.reserve(firstArg()) }
        coEvery { status(any()) } answers { uploads.status(firstArg()) }
        coJustRun { download(any(), any()) }
    }

    @BeforeEach
    fun setUp() = Dispatchers.setMain(dispatcher)

    @AfterEach
    fun tearDown() = Dispatchers.resetMain()

    private fun viewModel() = HelpdeskThreadViewModel(
        SavedStateHandle(mapOf(Routes.HELPDESK_REPORT_ARG to reportId)),
        gateway,
        files,
        UploadHelpdeskAttachment(gateway, files),
        HelpdeskDrafts(FakeSessions(), dispatcher),
    )

    @Test
    fun `replies with the uploaded files and shows the answer of the server`() = runTest(dispatcher) {
        val sent = mutableListOf<HelpdeskReply>()
        coEvery { gateway.reply(reportId, any()) } answers {
            sent += secondArg<HelpdeskReply>()
            report(status = HelpdeskStatus.WAITING_SUPPORT)
        }
        coEvery { gateway.read(reportId) } returns report(status = HelpdeskStatus.RESOLVED)
        val viewModel = viewModel()
        viewModel.refresh()
        advanceUntilIdle()

        viewModel.editReply(" Still there. ")
        viewModel.composer.add(listOf("content://media/1"))
        advanceUntilIdle()
        viewModel.send()
        advanceUntilIdle()

        assertEquals("Still there.", sent.single().body)
        assertEquals(1, sent.single().fileIds.size)
        assertEquals(HelpdeskStatus.WAITING_SUPPORT, viewModel.state.value.report?.summary?.status)
        assertEquals("", viewModel.draft.value.body)
        assertTrue(viewModel.draft.value.files.isEmpty())
    }

    @Test
    fun `an empty reply is not sent`() = runTest(dispatcher) {
        val viewModel = viewModel()
        viewModel.refresh()
        advanceUntilIdle()

        viewModel.editReply("   ")
        viewModel.send()
        advanceUntilIdle()

        coVerify(exactly = 0) { gateway.reply(any(), any()) }
    }

    @Test
    fun `B-BR-HELP-06 a closed report takes no reply`() = runTest(dispatcher) {
        coEvery { gateway.close(reportId) } returns report(status = HelpdeskStatus.CLOSED)
        val viewModel = viewModel()
        viewModel.refresh()
        advanceUntilIdle()

        viewModel.close()
        advanceUntilIdle()
        viewModel.editReply("One more thing")
        viewModel.send()
        advanceUntilIdle()

        assertTrue(viewModel.state.value.closed)
        coVerify(exactly = 0) { gateway.reply(any(), any()) }
    }

    @Test
    fun `a reply refused because the report closed shows it as closed and keeps the text`() = runTest(dispatcher) {
        coEvery { gateway.reply(reportId, any()) } throws HelpdeskException(HelpdeskError.CONFLICT)
        coEvery { gateway.read(reportId) } returns report() andThen report(status = HelpdeskStatus.CLOSED)
        val viewModel = viewModel()
        viewModel.refresh()
        advanceUntilIdle()

        viewModel.editReply("Too late?")
        viewModel.send()
        advanceUntilIdle()

        assertTrue(viewModel.state.value.closed)
        assertEquals("Too late?", viewModel.draft.value.body)
        assertEquals(DraftProblem.Server(HelpdeskError.CONFLICT), viewModel.draft.value.problem)
    }

    @Test
    fun `opens a processed file from a private copy and removes it afterwards`() = runTest(dispatcher) {
        val viewModel = viewModel()

        viewModel.open(serverFile("file-1"))
        advanceUntilIdle()
        val path = viewModel.state.value.viewing?.path
        viewModel.dismissViewer()
        advanceUntilIdle()

        assertEquals("/private/view-file-1", path)
        assertNull(viewModel.state.value.viewing)
        assertEquals(listOf("/private/view-file-1"), files.discarded)
    }

    @Test
    fun `a file that is not ready is not opened and a failed download says so`() = runTest(dispatcher) {
        coEvery { gateway.download(any(), any()) } throws HelpdeskException(HelpdeskError.NOT_FOUND)
        val viewModel = viewModel()

        viewModel.open(serverFile("file-1", HelpdeskFileState.REMOVED))
        advanceUntilIdle()
        assertNull(viewModel.state.value.viewing)

        viewModel.open(serverFile("file-2"))
        advanceUntilIdle()

        assertEquals(true, viewModel.state.value.viewing?.failed)
    }
}
