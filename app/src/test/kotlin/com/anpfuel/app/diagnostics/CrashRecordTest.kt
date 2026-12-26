package com.anpfuel.app.diagnostics

import org.junit.jupiter.api.Assertions.*
import org.junit.jupiter.api.Test

class CrashRecordTest {
    @Test fun `native startup failure does not inherit an earlier managed exception`() {
        assertFalse(matchesManagedExit(10L, 20L, native = true))
        assertTrue(matchesManagedExit(10L, 20L, native = false))
        assertTrue(matchesManagedExit(10L, null, native = false))
        assertFalse(matchesManagedExit(10L, 90_000L, native = false))
    }

    @Test fun `only symbols and line numbers survive planted messages files and input`() {
        val error = RuntimeException("private@example.invalid")
        error.stackTrace = arrayOf(
            StackTraceElement("com.anpfuel.Map", "open", "private@example.invalid", 11),
            StackTraceElement("user@example.invalid", "read", "file", 4),
            StackTraceElement("com.anpfuel.Map", "read input", "file", 4),
        )
        assertEquals(listOf("com.anpfuel.Map.open:11"), crashFrames(error))
        error.stackTrace = Array(80) { StackTraceElement("app.Screen", "show", null, -1) }
        assertEquals(List(24) { "app.Screen.show:0" }, crashFrames(error))
    }

    @Test fun `startup loop offers once then discards stale or repeated crashes`() {
        val day = 86_400_000L
        val now = day * 3
        assertTrue(offerCrash(now, now - 20, 0))
        assertFalse(offerCrash(now, now - 10, now - 15))
        assertFalse(offerCrash(now, now - day, 0))
        assertFalse(offerCrash(now, now + 1, 0))
        assertFalse(offerCrash(now, now - 1, now + 10))
    }
}
