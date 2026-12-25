package com.anpfuel.app.ui.helpdesk

import androidx.compose.ui.unit.dp
import com.anpfuel.app.R
import com.anpfuel.domain.helpdesk.HelpdeskAttachment
import com.anpfuel.domain.helpdesk.HelpdeskAuthor
import com.anpfuel.domain.helpdesk.HelpdeskError
import com.anpfuel.domain.helpdesk.HelpdeskFileKind
import com.anpfuel.domain.helpdesk.HelpdeskMessage
import com.anpfuel.domain.helpdesk.HelpdeskStatus
import java.util.Calendar
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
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
    fun `the inbox writes the hour of today and otherwise a date in figures`() {
        val now = at(24, 12)
        assertNull(inboxDateSkeleton(at(24, 1), now))
        assertEquals("ddMM", inboxDateSkeleton(at(22, 9), now))
        val lastYear = Calendar.getInstance().apply {
            clear()
            set(2025, Calendar.NOVEMBER, 4, 9, 0)
        }.timeInMillis
        assertEquals("ddMMyy", inboxDateSkeleton(lastYear, now))
    }

    @Test
    fun `only a send says that what was written is kept when there is no connection`() {
        assertEquals(R.string.helpdesk_error_offline_read, errorText(HelpdeskError.OFFLINE))
        assertEquals(R.string.helpdesk_error_offline, problemTextId(DraftProblem.Server(HelpdeskError.OFFLINE)))
        assertEquals(
            errorText(HelpdeskError.RATE_LIMITED),
            problemTextId(DraftProblem.Server(HelpdeskError.RATE_LIMITED)),
        )
    }

    @Test
    fun `a reply that the end of its report caught is offered to be copied`() {
        val written = HelpdeskDraftState(body = "Still there")
        assertTrue(written.unsentOn(closed = true))
        assertFalse(written.unsentOn(closed = false))
        assertFalse(written.copy(sending = true).unsentOn(closed = true))
        assertFalse(HelpdeskDraftState(body = "  ").unsentOn(closed = true))
    }

    @Test
    fun `a composer at the bottom takes under half, and leaves some of the form with the keyboard open`() {
        assertEquals(270f, composerCap(600.dp).value, 0.01f)
        assertEquals(248.dp, composerCap(400.dp))
        assertEquals(154.dp, composerCap(250.dp))
        assertEquals(304.dp, composerCap(400.dp, largeText = true))
    }

    @Test
    fun `in a small room the composer takes what the field needs before what is above it`() {
        assertEquals(152.dp, composerCap(200.dp))
        assertEquals(100.dp, composerCap(100.dp))
        assertEquals(63.dp, composerCap(63.dp, largeText = true))
    }

    @Test
    fun `only a phone on its side is too low for the bars with the keyboard open`() {
        assertTrue(shortScreen(411))
        assertFalse(shortScreen(480))
        assertFalse(shortScreen(640))
    }

    @Test
    fun `a field scrolls inside before it grows below the keyboard, sooner on a low screen or with large text`() {
        assertEquals(3, composerLines(largeText = false, short = false))
        assertEquals(2, composerLines(largeText = true, short = false))
        assertEquals(2, composerLines(largeText = false, short = true))
        assertEquals(1, composerLines(largeText = true, short = true))
        assertEquals(3..5, protocolLines(largeText = false, short = false))
        assertEquals(2..3, protocolLines(largeText = true, short = false))
        assertEquals(1..2, protocolLines(largeText = false, short = true))
        assertEquals(1..1, protocolLines(largeText = true, short = true))
    }

    @Test
    fun `the buttons of a protocol follow the reply only where they would leave it no room`() {
        assertTrue(protocolActionsPinned(100.dp, keyboard = false, largeText = false))
        assertTrue(protocolActionsPinned(630.dp, keyboard = false, largeText = true))
        // A phone on its side with large text, also without the keyboard.
        assertFalse(protocolActionsPinned(142.dp, keyboard = false, largeText = true))
        assertTrue(protocolActionsPinned(330.dp, keyboard = true, largeText = false))
        assertFalse(protocolActionsPinned(120.dp, keyboard = true, largeText = false))
        assertTrue(protocolActionsPinned(390.dp, keyboard = true, largeText = true))
        assertFalse(protocolActionsPinned(330.dp, keyboard = true, largeText = true))
    }

    @Test
    fun `opening a protocol scrolls with the form where its note and button would take it over`() {
        assertTrue(protocolSubmitPinned(520.dp, largeText = false, fontScale = 1f))
        assertTrue(protocolSubmitPinned(668.dp, largeText = false, fontScale = 1.3f))
        assertFalse(protocolSubmitPinned(519.dp, largeText = false, fontScale = 1f))
        assertFalse(protocolSubmitPinned(633.dp, largeText = true, fontScale = 2f))
        assertTrue(protocolSubmitPinned(1100.dp, largeText = true, fontScale = 2f))
    }

    @Test
    fun `the viewer of a draft shows the chosen file only while the draft has it`() {
        val picture = HelpdeskAttachment("/private/a.jpg", HelpdeskFileKind.PICTURE, 100, "sha", 10, 10, 0)
        val draft = HelpdeskDraftState(files = listOf(DraftFile("t1", picture)))

        assertEquals(HelpdeskViewing(HelpdeskFileKind.PICTURE, "/private/a.jpg"), viewedDraftFile(draft, "/private/a.jpg"))
        assertNull(viewedDraftFile(draft, null))
        // Removed, sent, or dropped with its account while the screen was being made again.
        assertNull(viewedDraftFile(HelpdeskDraftState(), "/private/a.jpg"))
    }

    @Test
    fun `a recording length is written as minutes and seconds`() {
        assertEquals("0:18", durationText(18_400))
        assertEquals("1:30", durationText(90_000))
    }
}
