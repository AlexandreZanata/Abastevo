package com.anpfuel.app.ui.stations

import androidx.lifecycle.SavedStateHandle
import com.anpfuel.app.R
import com.anpfuel.application.portable.AuthSessionStore
import com.anpfuel.domain.portable.PortableAuth
import com.anpfuel.domain.rule.DiscountPayment
import com.anpfuel.domain.valueobject.FuelProduct
import io.mockk.every
import io.mockk.mockk
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.emptyFlow
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.setMain
import org.junit.jupiter.api.AfterEach
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNotSame
import org.junit.jupiter.api.Assertions.assertSame
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.BeforeEach
import org.junit.jupiter.api.Test

/** B-BR-HOME-SAVINGS-03: typed discounts stay while the list is open, for one account only. */
@OptIn(ExperimentalCoroutinesApi::class)
class DiscountDraftTest {
    @BeforeEach
    fun setup() = Dispatchers.setMain(UnconfinedTestDispatcher())

    @AfterEach
    fun teardown() = Dispatchers.resetMain()

    @Test
    fun `closing the sheet keeps the text of each fuel and station`() {
        val draft = DiscountDraft()
        val form = draft.of(FuelProduct.ETHANOL)
        form.open = true
        form.near = "4,10"
        form.litres = "40"
        form.editing = "one"
        form.offer("one").run { amount = "15"; expiry = "2026-12-31"; extra = "3" }
        form.close()

        assertFalse(form.open)
        assertEquals(null, form.editing)
        assertSame(form, draft.of(FuelProduct.ETHANOL))
        assertEquals(listOf("4,10", "40"), listOf(form.near, form.litres))
        assertEquals(listOf("15", "2026-12-31", "3"), form.offer("one").run { listOf(amount, expiry, extra) })
        assertEquals("", form.offer("two").amount)
        assertEquals("", draft.of(FuelProduct.GASOLINE_REGULAR).near)
    }

    @Test
    fun `a price or discount typed for one condition is not read under another`() {
        val form = DiscountForm()
        form.near = "5,90"
        form.offer("one").amount = "20"
        form.choose(DiscountPayment.CASH)
        assertEquals("5,90", form.near)
        form.choose(DiscountPayment.PIX)
        assertEquals("", form.near)
        assertEquals("", form.offer("one").amount)
        form.choose(DiscountPayment.CASH)
        val offer = form.offer("one")
        assertEquals("20", offer.amount)
        offer.choosePercent(true)
        assertEquals("", offer.amount)
    }

    @Test
    fun `the detour distance of a station is the same under every payment condition`() {
        val form = DiscountForm()
        form.offer("one").extra = "5"
        form.choose(DiscountPayment.PIX)
        assertEquals("5", form.offer("one").extra)
        form.offer("one").extra = "7"
        form.choose(DiscountPayment.CASH)
        assertEquals("7", form.offer("one").extra)
        assertEquals("", form.offer("two").extra)
    }

    @Test
    fun `another account starts with an empty sheet`() = runBlocking {
        var signedIn: String? = null
        val sessions = mockk<AuthSessionStore> {
            every { load() } answers { signedIn?.let { PortableAuth.Session("family", it, "synthetic", "synthetic", 0, 0) } }
        }
        val list = StationsViewModel(
            mockk(relaxed = true), mockk(relaxed = true), mockk(relaxed = true), mockk(relaxed = true), mockk(relaxed = true),
            mockk(relaxed = true), mockk { every { this@mockk.invoke() } returns emptyFlow() }, SavedStateHandle(), sessionStore = sessions,
        )
        val guest = list.discountDraft()
        guest.of(FuelProduct.ETHANOL).near = "4,10"
        assertSame(guest, list.discountDraft())

        signedIn = "ana"
        val ana = list.discountDraft()
        assertNotSame(guest, ana)
        assertEquals("", ana.of(FuelProduct.ETHANOL).near)
        ana.of(FuelProduct.ETHANOL).near = "3,99"
        assertSame(ana, list.discountDraft())

        signedIn = "bia"
        assertEquals("", list.discountDraft().of(FuelProduct.ETHANOL).near)
        every { sessions.load() } throws IllegalStateException("key store")
        assertEquals("", list.discountDraft().account)
        assertTrue(list.discountDraft() !== ana)
    }

    @Test
    fun `the result after the detour is named by its sign`() {
        assertEquals(R.string.detour_net_saving_suffix, netSuffix(1))
        assertEquals(R.string.detour_net_loss_suffix, netSuffix(-1))
        assertEquals(R.string.detour_net_tie_suffix, netSuffix(0))
    }
}
