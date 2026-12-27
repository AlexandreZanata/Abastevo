package com.anpfuel.data.local.saved

import com.anpfuel.data.local.preferences.MemoryPreferences
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

/** B-BR-MAP25-01: the plan of an interrupted trip goes away with the account that it belongs to. */
class InterruptedRoutePlanTest {
    private val kept = MemoryPreferences()

    private fun plan(owner: String) {
        kept.stored[InterruptedRoutePlan.KEY] = """{"owner":"$owner","language":"pt-BR","points":[{"label":"ana"}]}"""
    }

    @Test
    fun `the plan of the erased account is removed`() {
        plan("ana")
        assertTrue(InterruptedRoutePlan.erase(kept.prefs, "ana"))
        assertEquals(emptyMap<String, Any?>(), kept.stored)
    }

    @Test
    fun `the plan of another account stays, also when it names the erased one`() {
        plan("bia")
        assertTrue(InterruptedRoutePlan.erase(kept.prefs, "ana"))
        assertEquals(1, kept.stored.size)
    }

    @Test
    fun `a plan that nobody can read is removed`() {
        kept.stored[InterruptedRoutePlan.KEY] = "{"
        assertTrue(InterruptedRoutePlan.erase(kept.prefs, "ana"))
        assertEquals(emptyMap<String, Any?>(), kept.stored)
    }

    @Test
    fun `a device that refuses the change is told, so the erasure is tried again`() {
        plan("ana")
        kept.writable = false
        assertFalse(InterruptedRoutePlan.erase(kept.prefs, "ana"))
    }

    @Test
    fun `without a plan there is nothing to do`() {
        kept.writable = false
        assertTrue(InterruptedRoutePlan.erase(kept.prefs, "ana"))
    }
}
