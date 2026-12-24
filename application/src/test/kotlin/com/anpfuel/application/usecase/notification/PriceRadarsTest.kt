package com.anpfuel.application.usecase.notification

import com.anpfuel.domain.community.FeedCity
import com.anpfuel.domain.map.saved.SavedOwner
import com.anpfuel.domain.radar.PriceRadar
import com.anpfuel.domain.radar.PriceRadarRule
import com.anpfuel.domain.valueobject.BrazilianState
import com.anpfuel.domain.valueobject.FuelProduct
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
    private val radars = PriceRadars(store, account, work)

    @Test
    fun `saving keeps the radar, starts the check and evaluates once soon`() = runTest {
        assertEquals(RadarSave.SAVED, radars.save(ethanol))
        assertEquals(listOf(ethanol), radars.list())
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
        assertEquals(RadarSave.FULL, radars.save(PriceRadar(cuiaba, FuelProduct.LPG_P13, 120_000)))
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
        radars.maintainWork()
        account.owner = null
        radars.maintainWork()
        account.owner = ana
        radars.maintainWork()

        assertEquals(listOf(ethanol), radars.list())
        assertEquals(listOf("stop", "stop", "start"), work.calls)
    }
}
