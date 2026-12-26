package com.anpfuel.app.ui.map

import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class GuidanceStartTest {
    @Test fun foregroundPrerequisites() {
        assertTrue(guidanceOwnerReady("anonymous", "anonymous"))
        assertTrue(guidanceOwnerReady("one", "one"))
        assertFalse(guidanceOwnerReady("one", "two"))
        assertFalse(guidanceOwnerReady(null, "one"))
        assertFalse(guidanceOwnerReady("", ""))
        assertTrue(guidanceVisible(true, 2))
        assertFalse(guidanceVisible(false, 2))
        assertFalse(guidanceVisible(true, null))
        assertFalse(guidanceVisible(true, 0))
    }
}
