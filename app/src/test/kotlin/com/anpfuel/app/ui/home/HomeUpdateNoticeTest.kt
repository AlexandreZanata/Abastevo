package com.anpfuel.app.ui.home

import com.anpfuel.domain.rule.UpdateHighlight
import com.anpfuel.domain.rule.UpdateHighlightIcon
import java.io.IOException
import java.time.LocalDate
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.test.runTest
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import org.junit.jupiter.api.assertThrows

/** B-BR-UPDATE-01 on Explorar. */
class HomeUpdateNoticeTest {

    private val day = LocalDate.of(2026, 12, 22)
    private var shown: LocalDate? = null
    private var available: suspend () -> Int? = { 96 }
    private var published: suspend () -> List<UpdateHighlight> = {
        listOf(UpdateHighlight(95, UpdateHighlightIcon.TOLL, mapOf("en" to "Tolls")))
    }
    private var reads = 0

    private val notice = HomeUpdateNotice(
        lastShown = { shown },
        recordShown = { shown = it },
        availableCode = { reads++; available() },
        highlights = { published() },
        installedCode = 89,
        installedName = "3.1.85",
        today = { day },
    )

    @Test
    fun `a newer version is announced once and rests for a week`() = runTest {
        val first = notice.load()
        assertEquals("3.1.92", first?.versionName)
        assertEquals(1, first?.highlights?.size)
        assertEquals(day, shown)

        assertFalse(notice.mayBeDue())
        assertNull(notice.load())
        assertEquals(1, reads, "no request during the rest")
    }

    @Test
    fun `an up to date app says nothing and keeps the turn`() = runTest {
        for (code in listOf(null, 88, 89)) {
            available = { code }
            assertNull(notice.load())
        }
        assertNull(shown)
        assertTrue(notice.mayBeDue())
    }

    @Test
    fun `no answer about the version is silent`() = runTest {
        available = { throw IOException("offline") }
        assertNull(notice.load())
        assertNull(shown)
    }

    @Test
    fun `the notice shows without the list when the site does not answer`() = runTest {
        published = { throw IOException("offline") }
        assertTrue(notice.load()?.highlights?.isEmpty() == true)
        assertEquals(day, shown)
    }

    @Test
    fun `leaving the screen cancels instead of recording`() = runTest {
        published = { throw CancellationException("left") }
        assertThrows<CancellationException> { notice.load() }
        assertNull(shown)
    }
}
