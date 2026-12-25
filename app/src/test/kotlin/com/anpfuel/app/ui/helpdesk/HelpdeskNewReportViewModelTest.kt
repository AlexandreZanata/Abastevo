package com.anpfuel.app.ui.helpdesk

import com.anpfuel.application.usecase.helpdesk.UploadHelpdeskAttachment
import com.anpfuel.domain.helpdesk.HelpdeskCategory
import com.anpfuel.domain.helpdesk.HelpdeskError
import com.anpfuel.domain.helpdesk.HelpdeskException
import com.anpfuel.domain.helpdesk.HelpdeskFileState
import com.anpfuel.domain.helpdesk.HelpdeskGateway
import com.anpfuel.domain.helpdesk.HelpdeskNewReport
import com.anpfuel.domain.helpdesk.HelpdeskRefusal
import io.mockk.coEvery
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
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNotEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.BeforeEach
import org.junit.jupiter.api.Test

@OptIn(ExperimentalCoroutinesApi::class)
class HelpdeskNewReportViewModelTest {

    private val dispatcher = StandardTestDispatcher()
    private val files = FakeFiles()
    private val uploads = ReadyUploads()
    private val sessions = FakeSessions()
    private val opened = mutableListOf<HelpdeskNewReport>()
    private val gateway = mockk<HelpdeskGateway> {
        coEvery { reserve(any()) } answers { uploads.reserve(firstArg()) }
        coEvery { status(any()) } answers { uploads.status(firstArg()) }
        coEvery { open(any()) } answers {
            opened += firstArg<HelpdeskNewReport>()
            report()
        }
    }
    private val drafts = HelpdeskDrafts(sessions, files, FakeRecorder(), dispatcher)

    @BeforeEach
    fun setUp() = Dispatchers.setMain(dispatcher)

    @AfterEach
    fun tearDown() = Dispatchers.resetMain()

    private fun viewModel() = HelpdeskNewReportViewModel(
        gateway, files, UploadHelpdeskAttachment(gateway, files), drafts, { DEVICE },
    )

    private fun HelpdeskNewReportViewModel.fill() {
        choose(HelpdeskCategory.MAP)
        editSubject("  The map\tstays blank ")
        editBody("It stays blank\u202e after I open it.\n")
    }

    @Test
    fun `B-BR-HELP-02 asks for category, title and description before sending`() = runTest(dispatcher) {
        val viewModel = viewModel()

        viewModel.editSubject("abc")
        viewModel.editBody("text")
        viewModel.send()
        advanceUntilIdle()
        assertFalse(viewModel.draft.value.readyToOpen())
        viewModel.choose(HelpdeskCategory.OTHER)
        assertFalse(viewModel.draft.value.readyToOpen())
        viewModel.editSubject("abcd")
        assertTrue(viewModel.draft.value.readyToOpen())
        coVerify(exactly = 0) { gateway.open(any()) }
    }

    @Test
    fun `uploads the files, then sends cleaned text and the diagnostics shown`() = runTest(dispatcher) {
        val viewModel = viewModel()
        viewModel.fill()
        viewModel.composer.add(listOf("content://media/1", "content://media/2"))
        advanceUntilIdle()

        viewModel.send()
        advanceUntilIdle()

        val sent = opened.single()
        assertEquals(HelpdeskCategory.MAP, sent.category)
        assertEquals("The map stays blank", sent.subject)
        assertEquals("It stays blank after I open it.", sent.body)
        assertEquals(DEVICE, sent.diagnostics)
        assertEquals(viewModel.diagnostics, sent.diagnostics)
        assertEquals(uploads.declarations.map { "server-${it.sha256}" }, sent.fileIds)
        assertEquals(report().summary.id, viewModel.opened.value)
        assertEquals(HelpdeskDraftState(), viewModel.draft.value)
        assertEquals(listOf("/private/1.jpg", "/private/2.jpg"), files.discarded)
    }

    @Test
    fun `nothing is sent before the person taps send`() = runTest(dispatcher) {
        val viewModel = viewModel()
        viewModel.fill()
        viewModel.composer.add(listOf("content://media/1"))
        advanceUntilIdle()

        coVerify(exactly = 0) { gateway.reserve(any()) }
    }

    @Test
    fun `B-BR-HELP-01 a repeated send keeps its tokens, a changed one does not`() = runTest(dispatcher) {
        val tokens = mutableListOf<String>()
        coEvery { gateway.open(any()) } answers {
            tokens += firstArg<HelpdeskNewReport>().clientToken
            throw HelpdeskException(HelpdeskError.OFFLINE)
        }
        val viewModel = viewModel()
        viewModel.fill()
        viewModel.composer.add(listOf("content://media/1"))
        advanceUntilIdle()

        viewModel.send()
        advanceUntilIdle()
        assertEquals(DraftProblem.Server(HelpdeskError.OFFLINE), viewModel.draft.value.problem)
        assertFalse(viewModel.draft.value.sending)
        viewModel.send()
        advanceUntilIdle()
        viewModel.editBody("Another description.")
        viewModel.send()
        advanceUntilIdle()

        assertEquals(tokens[0], tokens[1])
        assertNotEquals(tokens[1], tokens[2])
        // The file was uploaded once and kept for the retries.
        assertEquals(1, uploads.declarations.size)
    }

    @Test
    fun `a refused file stops the send until it is removed`() = runTest(dispatcher) {
        uploads.fileState = HelpdeskFileState.REFUSED
        val viewModel = viewModel()
        viewModel.fill()
        viewModel.composer.add(listOf("content://media/1"))
        advanceUntilIdle()

        viewModel.send()
        advanceUntilIdle()
        assertEquals(DraftProblem.FileRefused, viewModel.draft.value.problem)
        assertEquals(DraftFileState.REFUSED, viewModel.draft.value.files.single().state)
        assertTrue(opened.isEmpty())

        viewModel.composer.remove(viewModel.draft.value.files.single().token)
        viewModel.send()
        advanceUntilIdle()

        assertEquals(emptyList<String>(), opened.single().fileIds)
    }

    @Test
    fun `a file still in processing is waited for and sent on the next tap`() = runTest(dispatcher) {
        uploads.fileState = HelpdeskFileState.UPLOADED
        val viewModel = viewModel()
        viewModel.fill()
        viewModel.composer.add(listOf("content://media/1"))
        advanceUntilIdle()

        viewModel.send()
        advanceUntilIdle()
        assertEquals(DraftProblem.StillProcessing, viewModel.draft.value.problem)
        assertTrue(opened.isEmpty())

        uploads.fileState = HelpdeskFileState.READY
        viewModel.send()
        advanceUntilIdle()

        assertEquals(1, opened.single().fileIds.size)
        assertEquals(1, uploads.declarations.map { it.clientToken }.distinct().size)
    }

    @Test
    fun `B-BR-HELP-03 takes at most five files and says why one was refused`() = runTest(dispatcher) {
        val viewModel = viewModel()
        viewModel.composer.add((1..7).map { "content://media/$it" })
        advanceUntilIdle()
        assertEquals(5, viewModel.draft.value.files.size)
        assertEquals(DraftProblem.TooManyFiles, viewModel.draft.value.problem)

        viewModel.composer.remove(viewModel.draft.value.files.first().token)
        files.refusal = HelpdeskRefusal.TOO_LONG
        viewModel.composer.add(listOf("content://media/video"))
        advanceUntilIdle()

        assertEquals(4, viewModel.draft.value.files.size)
        assertEquals(DraftProblem.Rejected(HelpdeskRefusal.TOO_LONG), viewModel.draft.value.problem)
        assertFalse(viewModel.draft.value.preparing)
    }

    @Test
    fun `B-BR-HELP-01 what one account wrote is never sent by the account that signs in next`() = runTest(dispatcher) {
        val viewModel = viewModel()
        viewModel.fill()
        viewModel.composer.add(listOf("content://media/1"))
        advanceUntilIdle()

        // The person signed in as somebody else and came back to the same screen.
        sessions.account = "account-2"
        viewModel.send()
        advanceUntilIdle()

        assertTrue(opened.isEmpty())
        assertTrue(uploads.declarations.isEmpty())
        assertEquals(HelpdeskDraftState(), viewModel.draft.value)
        assertEquals(listOf("/private/1.jpg"), files.discarded)
    }

    @Test
    fun `B-BR-HELP-01 an account that signs in during an upload receives neither the files nor the report`() =
        runTest(dispatcher) {
            coEvery { gateway.status(any()) } answers {
                sessions.account = "account-2"
                uploads.status(firstArg())
            }
            val viewModel = viewModel()
            viewModel.fill()
            viewModel.composer.add(listOf("content://media/1", "content://media/2"))
            advanceUntilIdle()

            viewModel.send()
            advanceUntilIdle()

            assertTrue(opened.isEmpty())
            assertEquals(1, uploads.declarations.size)
            assertEquals(HelpdeskDraftState(), viewModel.draft.value)
        }

    @Test
    fun `a session that only ended keeps the draft for the same account`() = runTest(dispatcher) {
        viewModel().fill()
        advanceUntilIdle()

        sessions.account = null
        viewModel()
        advanceUntilIdle()
        sessions.account = "account-1"
        val returned = viewModel()
        advanceUntilIdle()

        assertEquals(HelpdeskCategory.MAP, returned.draft.value.category)
    }

    @Test
    fun `B-BR-HELP-05 a file the server no longer keeps is uploaded again on the next send`() = runTest(dispatcher) {
        var expired = true
        coEvery { gateway.open(any()) } answers {
            opened += firstArg<HelpdeskNewReport>()
            if (expired) {
                expired = false
                throw HelpdeskException(HelpdeskError.NOT_FOUND)
            }
            report()
        }
        val viewModel = viewModel()
        viewModel.fill()
        viewModel.composer.add(listOf("content://media/1"))
        advanceUntilIdle()

        viewModel.send()
        advanceUntilIdle()
        assertEquals(DraftProblem.FilesExpired, viewModel.draft.value.problem)
        assertEquals(DraftFileState.WAITING, viewModel.draft.value.files.single().state)
        viewModel.send()
        advanceUntilIdle()

        assertEquals(2, uploads.declarations.map { it.clientToken }.distinct().size)
        assertEquals(report().summary.id, viewModel.opened.value)
    }

    @Test
    fun `the draft survives leaving the screen but not another account`() = runTest(dispatcher) {
        viewModel().apply { fill() }
        advanceUntilIdle()

        val returned = viewModel()
        advanceUntilIdle()
        assertEquals(HelpdeskCategory.MAP, returned.draft.value.category)

        sessions.account = "account-2"
        val other = viewModel()
        advanceUntilIdle()

        assertNull(other.draft.value.category)
        assertEquals("", other.draft.value.body)
    }
}
