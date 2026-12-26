package com.anpfuel.app.ui.enterprise

import androidx.lifecycle.ViewModelStore
import com.anpfuel.app.ui.enterprise.notice.CompanyNoticeViewModel
import com.anpfuel.application.enterprise.*
import com.anpfuel.application.enterprise.notice.CompanyNoticeFlow
import com.anpfuel.application.enterprise.notice.CompanyNoticeGateway
import com.anpfuel.application.port.NetworkConnectivityGateway
import com.anpfuel.domain.enterprise.EnterprisePartition
import com.anpfuel.domain.enterprise.notice.CompanyNotice
import com.anpfuel.domain.enterprise.notice.CompanyNoticePage
import com.anpfuel.domain.enterprise.notice.CompanyNoticeSubject
import java.time.Instant
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.test.*
import org.junit.jupiter.api.AfterEach
import org.junit.jupiter.api.Assertions.*
import org.junit.jupiter.api.BeforeEach
import org.junit.jupiter.api.Test

/** B-BR-EMP-844: the real flow behind the screen owner; no request without a connection and nothing after a lock. */
@OptIn(ExperimentalCoroutinesApi::class)
class CompanyNoticeViewModelTest {
    private val dispatcher = StandardTestDispatcher()
    private val holder = ViewModelStore()
    private val fence = EnterpriseSessionFence()
    private val online = MutableStateFlow(false)
    private fun id(n: Int) = "10000000-0000-4000-8000-" + n.toString().padStart(12, '0')
    private val context = EnterpriseContextSummary(EnterprisePartition.of(id(1), "https://example.invalid", id(2)), id(3), "Synthetic company", id(5))
    private var asked = 0
    private var marked = 0
    private val created = Instant.parse("2026-12-20T12:00:00Z")
    private fun notice(read: Instant?) = CompanyNotice(id(7), CompanyNoticeSubject.Findings(2), created, read)
    private val gateway = object : CompanyNoticeGateway {
        override suspend fun list(context: EnterpriseContextSummary, unreadOnly: Boolean, cursor: String?): EnterpriseAccessResult<CompanyNoticePage> {
            asked++
            return EnterpriseAccessResult.Ok(CompanyNoticePage(listOf(notice(null)), null))
        }
        override suspend fun markRead(context: EnterpriseContextSummary, notice: String, operation: String): EnterpriseAccessResult<CompanyNotice> {
            marked++
            return EnterpriseAccessResult.Ok(notice(created.plusSeconds(60)))
        }
    }

    @BeforeEach fun setup() { Dispatchers.setMain(dispatcher) }
    @AfterEach fun cleanup() { holder.clear(); Dispatchers.resetMain() }

    @Test fun `the notices are asked only with a connection and disappear with the session`(): Unit = runTest(dispatcher) {
        val model = CompanyNoticeViewModel(CompanyNoticeFlow(gateway, fence), object : NetworkConnectivityGateway {
            override fun observeIsConnected() = online
        }, fence).also { holder.put("notices", it) }
        advanceUntilIdle()
        model.open(context, fence.epoch); advanceUntilIdle()
        model.refresh(false, fence.epoch, model.state.value.generation); advanceUntilIdle()
        assertEquals(0, asked)
        assertNull(model.state.value.page)
        online.value = true; advanceUntilIdle()
        model.refresh(false, fence.epoch, model.state.value.generation - 1); advanceUntilIdle()
        assertEquals(0, asked)
        model.refresh(false, fence.epoch, model.state.value.generation); advanceUntilIdle()
        assertEquals(1, asked)
        val generation = model.state.value.generation
        online.value = false; advanceUntilIdle()
        model.markRead(id(7), fence.epoch, generation); advanceUntilIdle()
        assertEquals(0, marked)
        online.value = true; advanceUntilIdle()
        model.markRead(id(7), fence.epoch, generation); advanceUntilIdle()
        assertEquals(1, marked)
        assertEquals(false, model.state.value.page?.items?.single()?.unread)
        online.value = false; advanceUntilIdle()
        assertNotNull(model.state.value.page, "the consultation on the screen stays, with its time")
        fence.lock(); advanceUntilIdle()
        assertNull(model.state.value.page)
        assertEquals(EnterpriseAccessError.STALE, model.state.value.error)
    }

    @Test fun `a pending connectivity answer cannot reopen a withdrawn or background company`(): Unit = runTest(dispatcher) {
        val signal = MutableSharedFlow<Boolean>(extraBufferCapacity = 1)
        val model = CompanyNoticeViewModel(CompanyNoticeFlow(gateway, fence), object : NetworkConnectivityGateway {
            override fun observeIsConnected() = signal
        }, fence).also { holder.put("notices", it) }
        for (leave in listOf<() -> Unit>({ model.withdraw() }, { fence.markBackground() })) {
            model.open(context, fence.epoch)
            runCurrent()
            leave()
            signal.emit(true)
            advanceUntilIdle()
            assertEquals(0, asked)
            assertNull(model.state.value.context)
        }
    }
}
