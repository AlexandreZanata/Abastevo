package com.anpfuel.domain.enterprise.expense

import java.math.BigInteger
import java.time.LocalDate
import org.junit.jupiter.api.Assertions.*
import org.junit.jupiter.api.Test

/** B-BR-EMP-780: the balance of a cost paid out of pocket follows from two exact amounts and nothing else. */
class OwnReimbursementTest {
    private fun id(n: Int) = "7e000000-0000-4000-8000-" + n.toString().padStart(12, '0')
    private fun cost(n: Int, due: Long, paid: Long, category: String = "TOLL") =
        OwnReimbursement(id(n), category, LocalDate.parse("2026-11-15"), 1, due, paid)

    @Test fun `state and rest follow from the amount owed and the amount paid`() {
        val expected = listOf(
            Triple(cost(1, 3_250, 0), ReimbursementState.OPEN, 3_250L),
            Triple(cost(2, 3_250, 1), ReimbursementState.PARTIALLY_SETTLED, 3_249L),
            Triple(cost(3, 3_250, 3_250), ReimbursementState.SETTLED, 0L),
            Triple(cost(4, 0, 2_000), ReimbursementState.OVERPAID, 0L),
            Triple(cost(5, 1_000_000_000_000, 999_999_999_999), ReimbursementState.PARTIALLY_SETTLED, 1L),
        )
        for ((value, state, rest) in expected) {
            assertEquals(state, value.state)
            assertEquals(rest, value.remaining)
        }
        assertEquals(2_000L, cost(4, 0, 2_000).toReturn)
        assertEquals(0L, cost(1, 3_250, 0).toReturn)
    }

    @Test fun `a cost out of the money range, of an unknown type or without a revision is refused`() {
        assertThrows(IllegalArgumentException::class.java) { cost(1, -1, 0) }
        assertThrows(IllegalArgumentException::class.java) { cost(1, 1_000_000_000_001, 0) }
        assertThrows(IllegalArgumentException::class.java) { cost(1, 1, 1, "PEDAGIO") }
        assertThrows(IllegalArgumentException::class.java) { OwnReimbursement(id(1), "TOLL", LocalDate.EPOCH, 0, 1, 0) }
        assertEquals("FUEL", cost(1, 1, 0, "FUEL").category)
    }

    @Test fun `a page joins only the page that follows it and never repeats a cost`() {
        val first = OwnReimbursementPage(listOf(cost(1, 100, 0), cost(2, 100, 50)), 3, BigInteger("250"), "next-1")
        val second = OwnReimbursementPage(listOf(cost(3, 100, 0)), 3, BigInteger("250"), null)
        val whole = first.followedBy(second)
        assertEquals(listOf(id(1), id(2), id(3)), whole.items.map { it.expenseId })
        assertNull(whole.next)
        assertThrows(IllegalArgumentException::class.java) { first.followedBy(first) }
        assertThrows(IllegalArgumentException::class.java) { second.followedBy(first) }
        assertThrows(IllegalArgumentException::class.java) { OwnReimbursementPage(emptyList(), 0, BigInteger.ZERO, "next") }
        assertThrows(IllegalArgumentException::class.java) { OwnReimbursementPage(emptyList(), -1, BigInteger.ZERO, null) }
        assertFalse(whole.toString().contains(id(1)))
        assertFalse(whole.items.first().toString().contains("100"))
    }
}
