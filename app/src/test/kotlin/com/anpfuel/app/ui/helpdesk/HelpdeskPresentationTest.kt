package com.anpfuel.app.ui.helpdesk

import com.anpfuel.app.R
import com.anpfuel.domain.helpdesk.HelpdeskAuthor
import com.anpfuel.domain.helpdesk.HelpdeskMessage
import com.anpfuel.domain.helpdesk.HelpdeskStatus
import java.util.Calendar
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Test

/** What the two views derive from the same report. */
class HelpdeskPresentationTest {

    private fun preview(author: HelpdeskAuthor?, line: String?) =
        inboxPreview(summary().copy(lastMessageAuthor = author, lastMessagePreview = line))

    private fun at(day: Int, hour: Int): Long = Calendar.getInstance().apply {
        clear()
        set(2026, Calendar.DECEMBER, day, hour, 0)
    }.timeInMillis

    private fun message(id: String, millis: Long) =
        HelpdeskMessage(id, HelpdeskAuthor.OWNER, id, millis, emptyList())

    @Test
    fun `the inbox line says who wrote it when the server does`() {
        assertEquals(InboxPreview(HelpdeskAuthor.SUPPORT, "Try again"), preview(HelpdeskAuthor.SUPPORT, "Try again"))
        assertEquals(InboxPreview(null, "Try again"), preview(null, "Try again"))
        assertEquals(InboxPreview(HelpdeskAuthor.OWNER, "one two"), preview(HelpdeskAuthor.OWNER, "one\ntwo "))
    }

    @Test
    fun `there is no inbox line without text`() {
        assertNull(preview(HelpdeskAuthor.OWNER, null))
        assertNull(preview(HelpdeskAuthor.OWNER, ""))
        assertNull(preview(null, "  "))
    }

    @Test
    fun `the step bar has three steps and names the end it reached`() {
        assertEquals(listOf(0, 1, 2, 2), HelpdeskStatus.entries.map(::protocolStep))
        assertEquals(R.string.helpdesk_status_resolved, protocolStepTexts(HelpdeskStatus.RESOLVED).last())
        assertEquals(R.string.helpdesk_status_resolved, protocolStepTexts(HelpdeskStatus.WAITING_SUPPORT).last())
        assertEquals(R.string.helpdesk_status_closed, protocolStepTexts(HelpdeskStatus.CLOSED).last())
        assertEquals(3, protocolStepTexts(HelpdeskStatus.CLOSED).size)
    }

    @Test
    fun `the conversation starts at the newest message and marks each day once`() {
        val first = message("m1", at(23, 9))
        val second = message("m2", at(23, 18))
        val third = message("m3", at(24, 8))

        assertEquals(
            listOf(
                ThreadRow.Message(third), ThreadRow.Day(third.createdAtMillis),
                ThreadRow.Message(second), ThreadRow.Message(first), ThreadRow.Day(first.createdAtMillis),
            ),
            conversationRows(listOf(first, second, third)),
        )
        assertEquals(emptyList<ThreadRow>(), conversationRows(emptyList()))
    }

    @Test
    fun `the timeline tells who did what`() {
        assertEquals(R.string.helpdesk_timeline_opened, timelineText(0, HelpdeskAuthor.OWNER))
        assertEquals(R.string.helpdesk_timeline_you, timelineText(2, HelpdeskAuthor.OWNER))
        assertEquals(R.string.helpdesk_timeline_support, timelineText(1, HelpdeskAuthor.SUPPORT))
    }

    @Test
    fun `a recording length is written as minutes and seconds`() {
        assertEquals("0:18", durationText(18_400))
        assertEquals("1:30", durationText(90_000))
    }
}
