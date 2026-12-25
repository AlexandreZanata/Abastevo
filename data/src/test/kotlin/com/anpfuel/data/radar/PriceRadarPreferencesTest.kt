package com.anpfuel.data.radar

import android.content.SharedPreferences
import com.anpfuel.domain.community.FeedCity
import com.anpfuel.domain.map.saved.SavedOwner
import com.anpfuel.domain.radar.AnnouncedReport
import com.anpfuel.domain.radar.PriceRadar
import com.anpfuel.domain.valueobject.BrazilianState
import com.anpfuel.domain.valueobject.FuelProduct
import io.mockk.every
import io.mockk.mockk
import java.time.Instant
import java.time.LocalDate
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

/** B-BR-NOTIF-11: the radars of each account stay on the device, under a key that names nobody. */
class PriceRadarPreferencesTest {
    private val stored = mutableMapOf<String, String>()
    private var writable = true
    private val prefs = mockk<SharedPreferences> {
        every { getString(any(), null) } answers { stored[firstArg()] }
        every { edit() } answers {
            val changes = mutableListOf<() -> Unit>()
            mockk<SharedPreferences.Editor> {
                val editor = this
                every { putString(any(), any()) } answers {
                    val (key, value) = firstArg<String>() to secondArg<String>()
                    changes += { stored[key] = value }
                    editor
                }
                every { remove(any()) } answers {
                    val key = firstArg<String>()
                    changes += { stored.remove(key) }
                    editor
                }
                every { commit() } answers { if (writable) changes.forEach { it() }; writable }
            }
        }
    }
    private val store = PriceRadarPreferences(prefs)

    private val ana = SavedOwner("ana-account", "https://api.example.test")
    private val cuiaba = FeedCity("5103403", BrazilianState.MATO_GROSSO, "Cuiabá")
    private val radars = listOf(PriceRadar(cuiaba, FuelProduct.GASOLINE_PREMIUM, 6_190), PriceRadar(cuiaba, FuelProduct.LPG_P13, 119_990))
    private val report = AnnouncedReport("station", FuelProduct.CNG, 4_990, Instant.parse("2026-12-24T12:00:00Z"))

    private fun fill(owner: SavedOwner) {
        assertTrue(store.saveRadars(owner, radars))
        store.rememberSurvey(owner, "5103403", LocalDate.parse("2026-12-19"))
        store.rememberSurvey(owner, "5107909", LocalDate.parse("2026-12-12"))
        store.saveAnnouncedReports(owner, listOf(report))
    }

    @Test
    fun `everything of an account survives a new process`() {
        fill(ana)
        val reopened = PriceRadarPreferences(prefs)

        assertEquals(radars, reopened.radars(ana))
        assertEquals(LocalDate.parse("2026-12-19"), reopened.announcedSurvey(ana, "5103403"))
        assertEquals(LocalDate.parse("2026-12-12"), reopened.announcedSurvey(ana, "5107909"))
        assertEquals(listOf(report), reopened.announcedReports(ana))
        assertTrue(stored.none { (key, value) -> "ana" in key + value || "example" in key + value })
    }

    @Test
    fun `another account and another server see nothing of it`() {
        fill(ana)
        for (other in listOf(ana.copy(owner = "bia"), ana.copy(origin = "https://other.example.test"))) {
            assertTrue(store.radars(other).isEmpty())
            assertNull(store.announcedSurvey(other, "5103403"))
            assertTrue(store.announcedReports(other).isEmpty())
        }
    }

    @Test
    fun `removing every radar still remembers the announced survey`() {
        fill(ana)
        assertTrue(store.saveRadars(ana, emptyList()))
        assertTrue(store.radars(ana).isEmpty())
        assertEquals(LocalDate.parse("2026-12-19"), store.announcedSurvey(ana, "5103403"))
    }

    @Test
    fun `an erased account leaves nothing and the others stay`() {
        val bia = ana.copy(owner = "bia")
        fill(ana)
        fill(bia)
        val withBoth = stored.size

        store.erase(ana)

        assertEquals(withBoth / 2, stored.size)
        assertTrue(store.radars(ana).isEmpty())
        assertNull(store.announcedSurvey(ana, "5103403"))
        assertTrue(store.announcedReports(ana).isEmpty())
        assertEquals(radars, store.radars(bia))
    }

    @Test
    fun `a failed write is reported and corrupt data reads as empty`() {
        writable = false
        assertFalse(store.saveRadars(ana, radars))
        writable = true
        fill(ana)
        val radarKey = stored.entries.single { "119990" in it.value }.key
        stored[radarKey] = stored.getValue(radarKey).replace("LPG_P13", "HYDROGEN")
        assertEquals(radars.take(1), store.radars(ana))

        stored.keys.toList().forEach { stored[it] = "{not json" }
        assertTrue(store.radars(ana).isEmpty())
        assertNull(store.announcedSurvey(ana, "5103403"))
        assertTrue(store.announcedReports(ana).isEmpty())
        fill(ana)
        assertEquals(LocalDate.parse("2026-12-19"), store.announcedSurvey(ana, "5103403"))
    }
}
