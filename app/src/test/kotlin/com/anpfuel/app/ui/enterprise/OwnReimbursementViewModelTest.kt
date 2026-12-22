package com.anpfuel.app.ui.enterprise

import androidx.lifecycle.ViewModelStore
import com.anpfuel.app.ui.enterprise.expense.OwnReimbursementViewModel
import com.anpfuel.app.ui.enterprise.expense.reais
import com.anpfuel.application.enterprise.*
import com.anpfuel.application.enterprise.expense.OwnReimbursementFlow
import com.anpfuel.application.enterprise.expense.OwnReimbursementGateway
import com.anpfuel.application.port.NetworkConnectivityGateway
import com.anpfuel.domain.enterprise.EnterprisePartition
import com.anpfuel.domain.enterprise.expense.OwnReimbursement
import com.anpfuel.domain.enterprise.expense.OwnReimbursementPage
import java.math.BigInteger
import java.time.LocalDate
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.test.*
import org.junit.jupiter.api.AfterEach
import org.junit.jupiter.api.Assertions.*
import org.junit.jupiter.api.BeforeEach
import org.junit.jupiter.api.Test

/** B-BR-EMP-780: the real flow behind the screen owner; no request without a connection and nothing after a lock. */
@OptIn(ExperimentalCoroutinesApi::class)
class OwnReimbursementViewModelTest {
    private val dispatcher = StandardTestDispatcher()
    private val holder = ViewModelStore()
    private val fence = EnterpriseSessionFence()
    private val online = MutableStateFlow(false)
    private fun id(n: Int) = "10000000-0000-4000-8000-" + n.toString().padStart(12, '0')
    private val context = EnterpriseContextSummary(EnterprisePartition.of(id(1), "https://example.invalid", id(2)), id(3), "Synthetic company", id(5))
    private var asked = 0
    private val gateway = OwnReimbursementGateway { _, _, _ ->
        asked++
        EnterpriseAccessResult.Ok(OwnReimbursementPage(listOf(OwnReimbursement(id(7), "TOLL", LocalDate.parse("2026-11-15"), 1, 3_250, 2_000)), 1, BigInteger("1250"), null))
    }

    @BeforeEach fun setup() { Dispatchers.setMain(dispatcher) }
    @AfterEach fun cleanup() { holder.clear(); Dispatchers.resetMain() }

    @Test fun `the balance is asked only with a connection and disappears with the session`(): Unit = runTest(dispatcher) {
        val model = OwnReimbursementViewModel(OwnReimbursementFlow(gateway, fence), object : NetworkConnectivityGateway {
            override fun observeIsConnected() = online
        }, fence).also { holder.put("reimbursements", it) }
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
        assertEquals(BigInteger("1250"), model.state.value.page?.openTotal)
        online.value = false; advanceUntilIdle()
        assertNotNull(model.state.value.page, "the consultation on the screen stays, with its time")
        fence.lock(); advanceUntilIdle()
        assertNull(model.state.value.page)
        assertEquals(EnterpriseAccessError.STALE, model.state.value.error)
    }

    @Test fun `amounts are shown exactly, also above the range of a 64-bit number`() {
        assertEquals("0,00", reais(BigInteger.ZERO))
        assertEquals("30,50", reais(BigInteger("3050")))
        assertEquals("99999999999999999,99", reais(BigInteger("9999999999999999999")))
    }
}
