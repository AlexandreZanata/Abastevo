package com.anpfuel.app.community

import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Test

/**
 * B-BR-C07: the thumbs work like the forum's. A tap votes, a tap on the
 * chosen thumb removes the vote and a tap on the other thumb switches it.
 */
class CommunityHelpfulnessToggleTest {

    @Test
    fun `a tap without a vote casts the tapped choice`() {
        assertEquals(HELPFUL, helpfulnessToggle(null, HELPFUL))
        assertEquals(NOT_HELPFUL, helpfulnessToggle(null, NOT_HELPFUL))
    }

    @Test
    fun `a tap on the chosen thumb removes the vote`() {
        assertNull(helpfulnessToggle(HELPFUL, HELPFUL))
        assertNull(helpfulnessToggle(NOT_HELPFUL, NOT_HELPFUL))
    }

    @Test
    fun `a tap on the other thumb switches the vote`() {
        assertEquals(NOT_HELPFUL, helpfulnessToggle(HELPFUL, NOT_HELPFUL))
        assertEquals(HELPFUL, helpfulnessToggle(NOT_HELPFUL, HELPFUL))
    }
}
