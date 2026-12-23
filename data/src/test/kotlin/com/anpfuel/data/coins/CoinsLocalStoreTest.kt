package com.anpfuel.data.coins

import com.anpfuel.domain.coins.CoinsExchange
import com.anpfuel.domain.coins.CoinsFailure
import com.anpfuel.domain.coins.CoinsResult
import com.anpfuel.domain.coins.CoinsSnapshot
import com.anpfuel.domain.coins.MissionQuery
import com.anpfuel.domain.community.DriverArea
import com.anpfuel.domain.community.DriverRanking
import com.anpfuel.domain.community.FeedCity
import com.anpfuel.domain.valueobject.BrazilianState
import java.time.Instant
import java.util.UUID
import kotlinx.coroutines.test.runTest
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNotEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Test

class CoinsLocalStoreTest {
    private var stored: String? = null
    private fun installation(write: (String) -> Boolean = { stored = it; true }) = CoinsInstallationStore({ stored }, write)

    @Test
    fun `the identifier is random, is made on the first join and stays for every account`() {
        val store = installation()
        assertNull(stored)
        val id = store.forJoining()
        assertEquals(4, UUID.fromString(id).version())
        assertEquals(id, stored)
        assertEquals(id, store.forJoining())
        assertEquals(id, installation().forJoining(), "a new process keeps it")
        stored = null
        assertNotEquals(id, store.forJoining(), "a new installation makes its own")
    }

    @Test
    fun `an identifier that cannot be kept is not used and a damaged one is replaced`() {
        assertNull(installation { false }.forJoining())
        assertNull(installation { error("disk") }.forJoining())
        listOf("", "not-a-uuid", "00000000").forEach {
            stored = it
            val id = installation().forJoining()
            assertEquals(id, UUID.fromString(id).toString())
            assertEquals(id, stored)
        }
    }

    @Test
    fun `the snapshot belongs to one account and damage loads as nothing`() {
        var value: String? = null
        val store = CoinsSnapshotPreferences({ value }, { value = it })
        assertNull(store.load("a"))
        val snapshot = CoinsSnapshot("a", true, true, 65, 20, Instant.ofEpochMilli(1_800_000_000_123))
        store.save(snapshot)
        assertEquals(snapshot, CoinsSnapshotPreferences({ value }, {}).load("a"))
        assertNull(store.load("b"))
        listOf("{", "{}", "[]", value!!.replace("65", "-1")).forEach { damaged ->
            assertNull(CoinsSnapshotPreferences({ damaged }, {}).load("a"))
        }
        assertNull(CoinsSnapshotPreferences({ error("disk") }, { error("disk") }).apply { save(snapshot); clear() }.load("a"))
        store.clear()
        assertNull(value)
    }

    @Test
    fun `the open exchange outlives the process and is only kept when it is on disk`() {
        var value: String? = null
        fun store(disk: Boolean = true) = CoinsExchangePreferences({ value }, { if (disk) value = it; disk })
        assertNull(store().load())
        val exchange = CoinsExchange("a", "premium-7d", "operation")
        assertEquals(false, store(disk = false).save(exchange))
        assertEquals(true, store().save(exchange))
        assertEquals(exchange, store().load())
        listOf("{", "{}", """{"account":"a","offer":"premium-7d","operation":""}""").forEach { damaged ->
            assertNull(CoinsExchangePreferences({ damaged }, { true }).load())
        }
        val broken = CoinsExchangePreferences({ error("disk") }, { error("disk") })
        assertEquals(false, broken.save(exchange))
        assertNull(broken.apply { clear() }.load())
        store().clear()
        assertNull(value)
    }

    @Test
    fun `without the client every route answers like an older server`() = runTest {
        val gateway = CoinsOffGateway()
        val city = FeedCity("5107925", BrazilianState.MATO_GROSSO, "Sorriso")
        listOf<CoinsResult<*>>(
            gateway.wallet("a"), gateway.ledger("a", null), gateway.join("a", "id", "terms"), gateway.leave("a"),
            gateway.showGuardian("a", true), gateway.redeem("a", "offer", "op"), gateway.missions(MissionQuery.InCity(city)),
            gateway.goal(city), gateway.monthlyRanking(DriverRanking(DriverArea.CITY, city)), gateway.guardian("s"), gateway.standing("a", city),
        ).forEach { assertEquals(CoinsResult.Failed(CoinsFailure.OFF), it) }
    }
}
