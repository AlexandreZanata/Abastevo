package com.anpfuel.data.local.preferences

import com.anpfuel.domain.rule.DiscountPayment
import com.anpfuel.domain.rule.PersonalDiscount
import com.anpfuel.domain.valueobject.FuelProduct
import java.time.LocalDate
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.runBlocking
import org.junit.jupiter.api.Assertions.*
import org.junit.jupiter.api.Test

class PersonalDiscountStoreTest {
    private var disk = emptySet<String>()
    private val offer = PersonalDiscount(
        "Example", true, FuelProduct.ETHANOL, DiscountPayment.DEBIT,
        LocalDate.of(2027, 1, 1), 625, true,
    )
    private fun open() = PersonalDiscountStore({ disk }, { disk = it; true })

    @Test fun survivesRestartAndDealsWithCorruptRowsAndFullStorage() = runBlocking {
        assertTrue(open().save(emptySet(), setOf(offer)))
        disk = disk + "corrupt"
        assertEquals(setOf(offer), open().load())
        assertTrue(disk.none { "detour" in it || "price" in it })
        val full = PersonalDiscountStore({ disk }, { false })
        assertFalse(full.save(setOf(offer), emptySet()))
        assertEquals(setOf(offer), open().load())
        assertTrue(open().save(setOf(offer), emptySet()))
        assertTrue(open().load().isEmpty())
    }

    @Test fun staleEditorsCannotOverwriteAnotherSave() = runBlocking {
        val writes = listOf(offer, offer.copy(amount = 325)).map {
            async { open().save(emptySet(), setOf(it)) }
        }.awaitAll()
        assertEquals(1, writes.count { it })
        assertEquals(1, open().load().size)
    }
}
