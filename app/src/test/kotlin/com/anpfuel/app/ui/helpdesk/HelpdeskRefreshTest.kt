package com.anpfuel.app.ui.helpdesk

import androidx.lifecycle.SavedStateHandle
import com.anpfuel.app.navigation.Routes
import com.anpfuel.application.usecase.helpdesk.UploadHelpdeskAttachment
import com.anpfuel.domain.helpdesk.HelpdeskError
import com.anpfuel.domain.helpdesk.HelpdeskException
import com.anpfuel.domain.helpdesk.HelpdeskGateway
import com.anpfuel.domain.helpdesk.HelpdeskReport
import com.anpfuel.domain.helpdesk.HelpdeskStatus
import io.mockk.coEvery
import io.mockk.coJustRun
import io.mockk.mockk
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.currentTime
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.test.setMain
import org.junit.jupiter.api.AfterEach
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.BeforeEach
import org.junit.jupiter.api.Test

/** An open report on screen is kept current. */
@OptIn(ExperimentalCoroutinesApi::class)
class HelpdeskRefreshTest {

    private val dispatcher = StandardTestDispatcher()
    private val files = FakeFiles()
    private val sessions = FakeSessions()
    private val reportId = report().summary.id

    /** When each read happened, and what the next ones answer; the last answer repeats. */
    private val reads = mutableListOf<Long>()
    private val answers = ArrayDeque<suspend () -> HelpdeskReport>()
    private var now: () -> Long = { 0 }
    private val gateway = mockk<HelpdeskGateway> {
        coEvery { read(reportId) } coAnswers {
            reads += now()
            val answer = if (answers.size > 1) answers.removeFirst() else answers.firstOrNull()
            answer?.invoke() ?: report()
        }
        coJustRun { download(any(), any()) }
    }

    @BeforeEach
    fun setUp() = Dispatchers.setMain(dispatcher)

    @AfterEach
    fun tearDown() = Dispatchers.resetMain()

    private fun offline(): suspend () -> HelpdeskReport = { throw HelpdeskException(HelpdeskError.OFFLINE) }

    private fun answer(value: HelpdeskReport): suspend () -> HelpdeskReport = { value }

    private var opened: HelpdeskThreadViewModel? = null

    /** The watcher never ends by itself, so it is stopped even when an assertion fails. */
    private fun watching(block: suspend TestScope.() -> Unit) = runTest(dispatcher) {
        try {
            block()
        } finally {
            opened?.unwatch()
        }
    }

    private fun TestScope.shown(): HelpdeskThreadViewModel {
        now = { currentTime }
        val viewModel = HelpdeskThreadViewModel(
            SavedStateHandle(mapOf(Routes.HELPDESK_REPORT_ARG to reportId)),
            gateway,
            files,
            UploadHelpdeskAttachment(gateway, files),
            HelpdeskDrafts(sessions, files, FakeRecorder(), dispatcher),
            HelpdeskThumbnails(gateway),
        )
        opened = viewModel
        viewModel.refresh()
        viewModel.watch()
        runCurrent()
        return viewModel
    }

    private fun TestScope.after(millis: Long) {
        advanceTimeBy(millis)
        runCurrent()
    }

    @Test
    fun `the report is read again every 30 seconds, only once however often it is shown`() = watching {
        val viewModel = shown()
        viewModel.watch()

        after(29_999)
        assertEquals(listOf(0L), reads)
        after(1)
        after(30_000)

        assertEquals(listOf(0L, 30_000L, 60_000L), reads)
    }

    @Test
    fun `nothing is read while the screen is hidden`() = watching {
        val viewModel = shown()
        after(30_000)

        viewModel.unwatch()
        after(600_000)
        assertEquals(2, reads.size)

        viewModel.watch()
        after(30_000)

        assertEquals(listOf(0L, 30_000L, 660_000L), reads)
        viewModel.unwatch()
    }

    @Test
    fun `after failures it waits 60 and then 120 seconds, and 30 again after an answer`() = watching {
        answers += listOf(answer(report()), offline(), offline(), offline(), answer(report()))
        val viewModel = shown()

        after(30_000)
        after(60_000)
        after(120_000)
        after(120_000)
        after(30_000)

        assertEquals(listOf(0L, 30_000L, 90_000L, 210_000L, 330_000L, 360_000L), reads)
        // A read that failed leaves what was on screen, without a message.
        assertEquals(reportId, viewModel.state.value.report?.summary?.id)
        assertNull(viewModel.state.value.error)
        viewModel.unwatch()
    }

    @Test
    fun `a new answer arrives while what was typed and chosen stays`() = watching {
        answers += listOf(answer(report()), answer(report(status = HelpdeskStatus.WAITING_USER)))
        val viewModel = shown()
        viewModel.editReply("Half a sentence")
        viewModel.composer.add(listOf("content://media/1"))
        runCurrent()
        val chosen = viewModel.draft.value.files

        after(30_000)

        assertEquals(HelpdeskStatus.WAITING_USER, viewModel.state.value.report?.summary?.status)
        assertEquals("Half a sentence", viewModel.draft.value.body)
        assertEquals(chosen, viewModel.draft.value.files)
        viewModel.unwatch()
    }

    @Test
    fun `a closed report is not read again`() = watching {
        answers += listOf(answer(report()), answer(report(status = HelpdeskStatus.CLOSED)))
        shown()

        after(30_000)
        after(600_000)

        assertEquals(2, reads.size)
    }

    @Test
    fun `an ended session takes the report down and ends the reading`() = watching {
        answers += listOf(answer(report()), { throw HelpdeskException(HelpdeskError.SIGNED_OUT) })
        val viewModel = shown()

        after(30_000)
        after(600_000)

        assertNull(viewModel.state.value.report)
        assertEquals(HelpdeskError.SIGNED_OUT, viewModel.state.value.error)
        assertEquals(2, reads.size)
    }

    @Test
    fun `an older answer that arrives late does not replace a newer one`() = watching {
        val slow = CompletableDeferred<HelpdeskReport>()
        answers += listOf(answer(report()), { slow.await() }, answer(report(status = HelpdeskStatus.RESOLVED)))
        val viewModel = shown()
        after(30_000)

        viewModel.refresh()
        runCurrent()
        slow.complete(report(status = HelpdeskStatus.WAITING_USER))
        runCurrent()

        assertEquals(HelpdeskStatus.RESOLVED, viewModel.state.value.report?.summary?.status)
        viewModel.unwatch()
    }
}
