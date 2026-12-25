package com.anpfuel.data.local.helpdesk

import android.content.SharedPreferences
import com.anpfuel.domain.helpdesk.HelpdeskView
import io.mockk.every
import io.mockk.mockk
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Test

class HelpdeskViewPreferencesTest {

    private val stored = HashMap<String, String?>()
    private val editor = mockk<SharedPreferences.Editor>(relaxed = true) {
        every { putString(any(), any()) } answers {
            stored[firstArg()] = secondArg()
            self as SharedPreferences.Editor
        }
    }
    private val preferences = mockk<SharedPreferences> {
        every { getString(any(), any()) } answers { stored[firstArg()] ?: secondArg() }
        every { edit() } returns editor
    }

    @Test
    fun `the conversation is the view until another one is chosen`() {
        assertEquals(HelpdeskView.CONVERSA, HelpdeskViewPreferences(preferences).load())
    }

    @Test
    fun `the chosen view is read back and an unknown one falls back to the conversation`() {
        HelpdeskViewPreferences(preferences).save(HelpdeskView.PROTOCOLO)
        assertEquals(HelpdeskView.PROTOCOLO, HelpdeskViewPreferences(preferences).load())

        stored.keys.toList().forEach { stored[it] = "CARDS" }

        assertEquals(HelpdeskView.CONVERSA, HelpdeskViewPreferences(preferences).load())
    }
}
