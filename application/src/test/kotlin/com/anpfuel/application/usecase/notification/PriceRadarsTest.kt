package com.anpfuel.application.usecase.notification

import com.anpfuel.domain.community.FeedCity
import com.anpfuel.domain.map.saved.SavedOwner
import com.anpfuel.domain.notification.AppNotification
import com.anpfuel.domain.notification.AppNotificationContent
import com.anpfuel.domain.notification.AppNotificationSource
import com.anpfuel.domain.radar.PriceRadar
import com.anpfuel.domain.radar.PriceRadarRule
import com.anpfuel.domain.radar.RadarFuelPrices
import com.anpfuel.domain.radar.RadarPrice
import com.anpfuel.domain.radar.ReportedPrice
import com.anpfuel.domain.radar.SurveyedPrice
import com.anpfuel.domain.valueobject.BrazilianState
import com.anpfuel.domain.valueobject.FuelProduct
import com.anpfuel.domain.valueobject.SurveyWeek
import java.time.Instant
import java.time.LocalDate
import kotlinx.coroutines.test.runTest
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

/** B-BR-NOTIF-11: who can keep a radar, and when the background check exists. */
class PriceRadarsTest {
    private val ana = SavedOwner("ana", "https://api.example.test")
    private val bia = SavedOwner("bia", "https://api.example.test")
    private val cuiaba = FeedCity("5103403", BrazilianState.MATO_GROSSO, "Cuiabá")
    private val ethanol = PriceRadar(cuiaba, FuelProduct.ETHANOL, 3_990)
    private val cng = PriceRadar(cuiaba, FuelProduct.CNG, 4_990)

    private val store = MemoryRadars()
    private val account = MemoryAccount(ana)
    private val work = RecordedWork()
    private val inbox = MemoryInbox()
    private val poster = MemoryPoster()
    private val radars = PriceRadars(store, account, work, inbox, poster)

    @Test
    fun `saving keeps the radar and starts the check, and the first one waits for the caller`() = runTest {
        radars.checkSoon()
        assertTrue(work.calls.isEmpty(), "nothing runs without a radar")
        assertEquals(RadarSave.SAVED, radars.save(ethanol))
        assertEquals(listOf(ethanol), radars.list())
        assertEquals(listOf("start"), work.calls)
        radars.checkSoon()
        assertEquals(listOf("start", "check"), work.calls)

        val cheaper = ethanol.copy(limitMilliBrl = 3_790)
        assertEquals(RadarSave.SAVED, radars.save(cheaper))
        assertEquals(RadarSave.SAVED, radars.save(cng, edited = cheaper))
        assertEquals(listOf(cng), radars.list())
    }

    @Test
    fun `nothing is saved without an account, Premium, its verification, room or storage`() = runTest {
        account.owner = null
        assertEquals(RadarSave.NOT_PERMITTED, radars.save(ethanol))
        assertEquals(0, account.checks)

        account.owner = ana
        account.permits = mutableListOf(false)
        assertEquals(RadarSave.NOT_PERMITTED, radars.save(ethanol))
        account.permits = mutableListOf(null)
        assertEquals(RadarSave.FAILED, radars.save(ethanol))

        account.permits = mutableListOf(true)
        store.writable = false
        assertEquals(RadarSave.FAILED, radars.save(ethanol))
        store.writable = true
        store.radars[ana] = FuelProduct.entries.take(PriceRadarRule.MOST_SAVED).map { PriceRadar(cuiaba, it, 1_000) }
        assertEquals(RadarSave.FULL, radars.save(PriceRadar(cuiaba, FuelProduct.GASOLINE_PREMIUM_GRADE, 7_000)))
        assertTrue(work.calls.isEmpty())
    }

    @Test
    fun `removing never asks for Premium and the last radar ends the check`() = runTest {
        store.radars[ana] = listOf(ethanol, cng)
        account.permits = mutableListOf(null)

        assertTrue(radars.remove(ethanol))
        assertEquals(listOf(cng), radars.list())
        assertTrue(radars.remove(cng.copy(limitMilliBrl = 1)))
        assertEquals(listOf("start", "stop"), work.calls)
        assertEquals(0, account.checks)

        store.writable = false
        assertFalse(radars.remove(cng))
    }

    @Test
    fun `the radars and the check follow the signed-in account`() = runTest {
        store.radars[ana] = listOf(ethanol)
        account.owner = bia
        assertTrue(radars.list().isEmpty())
        radars.accountChanged()
        account.owner = null
        radars.accountChanged()
        account.owner = ana
        radars.accountChanged()

        assertEquals(listOf(ethanol), radars.list())
        assertEquals(listOf("stop", "stop", "start"), work.calls)
    }

    @Test
    fun `the start of the app never stops the check, because the session may be unreadable`() {
        store.radars[ana] = listOf(ethanol)
        account.owner = null
        radars.ensureWork()
        assertTrue(work.calls.isEmpty())

        account.owner = ana
        radars.ensureWork()
        assertEquals(listOf("start"), work.calls)
    }

    @Test
    fun `the next account never reads the radar notices of the last one`() = runTest {
        val week = SurveyWeek.fromIsoDates("2026-12-13", "2026-12-19")
        val surveyed = SurveyedPrice("a", "Posto A", 3_790, LocalDate.parse("2026-12-15"))
        val reported = ReportedPrice("a", "Posto A", 3_790, Instant.EPOCH, Instant.MAX)
        fun <P : RadarPrice> fuels(price: P) = listOf(RadarFuelPrices(FuelProduct.ETHANOL, 3_990, listOf(price)))
        listOf(
            "radar" to AppNotificationContent.RadarSurveyPrices("Cuiabá", "MT", week, fuels(surveyed)),
            "community" to AppNotificationContent.RadarCommunityPrices("Cuiabá", "MT", fuels(reported)),
            "week" to AppNotificationContent.NewSurveyWeek("2026-12-13", "2026-12-19"),
        ).forEach { (id, content) ->
            val notice = AppNotification(id, AppNotificationSource.LOCAL, content, 1, read = false)
            inbox.add(notice)
            poster.postLocal(notice)
        }
        store.radars[ana] = listOf(ethanol)
        account.owner = bia

        radars.accountChanged()

        assertEquals(listOf("week"), inbox.items.map { it.id })
        assertEquals(listOf("week"), poster.posted.map { it.id })
        assertEquals(listOf("stop"), work.calls)
        assertEquals(listOf(ethanol), store.radars(ana))
    }
}
