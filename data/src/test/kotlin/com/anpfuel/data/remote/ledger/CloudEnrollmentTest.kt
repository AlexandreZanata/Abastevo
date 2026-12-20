package com.anpfuel.data.remote.ledger

import com.anpfuel.application.portable.AuthApiResult
import com.anpfuel.application.portable.AuthFlow
import com.anpfuel.application.portable.AuthSessionStore
import com.anpfuel.application.usecase.premium.GetPremiumStatusUseCase
import com.anpfuel.data.local.AnpFuelDatabase
import com.anpfuel.data.mapper.VehicleMapper
import com.anpfuel.data.remote.ApiEnvironment
import com.anpfuel.data.remote.PhotoProofTransport
import com.anpfuel.domain.model.Vehicle
import com.anpfuel.domain.portable.PortableAuth
import com.anpfuel.domain.premium.PremiumState
import com.anpfuel.domain.premium.PremiumStatus
import com.anpfuel.domain.premium.PremiumStatusSnapshot
import com.anpfuel.domain.valueobject.*
import io.mockk.*
import java.io.IOException
import java.util.UUID
import kotlinx.coroutines.runBlocking
import org.json.JSONArray
import org.json.JSONObject
import org.junit.jupiter.api.Assertions.*
import org.junit.jupiter.api.Test

class CloudEnrollmentTest {
    private val account = "owner"
    private var session = PortableAuth.Session("family", account, "access", "refresh", 1, 2)
    private val vehicle = Vehicle.create(
        displayName = "Car", tankCapacity = TankCapacity.of(50.0),
        fuelProduct = FuelProduct.ETHANOL, priceSource = VehiclePriceSource.cheapest(),
    )
    private val local = VehicleMapper.toEntity(vehicle)
    private val sessions = mockk<AuthSessionStore>()
    private val premium = mockk<GetPremiumStatusUseCase>()
    private val auth = mockk<AuthFlow>()
    private val proof = mockk<PhotoProofTransport>()
    private val db = mockk<AnpFuelDatabase>()
    private val cloud = CloudVehicles(sessions, premium, auth, proof, db, ApiEnvironment.PREVIEW)
    private val device = UUID.randomUUID().toString()
    private var enabled = false
    private var paid = true
    private var exists = false
    private var loseReply = false
    private var epoch = 2
    private val commands = mutableListOf<String>()

    init {
        every { sessions.load() } answers { session }
        every { auth.refreshSession() } answers { AuthApiResult.Ok(session) }
        coEvery { proof.localScope() } returns "account:owner:key"
        coEvery { db.vehicleDao().listAll() } returns listOf(local)
        coEvery { db.vehicleDao().findById(local.id) } returns local
        coEvery { premium.invoke() } answers {
            PremiumStatusSnapshot(account, PremiumStatus(1, if (paid) PremiumState.ACTIVE else PremiumState.EXPIRED,
                "test", setOf("cloud.sync", "cloud.backup"), "2099-01-01T00:00:00Z", true, true, ""))
        }
        coEvery { proof.post(any(), any(), any(), any()) } coAnswers {
            val path = firstArg<String>().substringAfterLast('/')
            val doc = thirdArg<JSONObject>()
            assertEquals(session.familyId, doc.getString("family_id"))
            when (path) {
                "status", "consent" -> {
                    if (path == "consent") enabled = doc.getBoolean("enabled")
                    JSONObject().put("epoch", epoch).put("consent_revision", if (enabled) 2 else 1)
                        .put("enabled_datasets", if (enabled) JSONArray().put("vehicles") else JSONArray())
                }
                "records" -> {
                    val rows = JSONArray()
                    if (exists) rows.put(JSONObject().put("dataset", "vehicles").put("id", local.id)
                        .put("deleted", false).put("revision", 1).put("payload", CloudCar.encode(vehicle)))
                    JSONObject().put("items", rows).put("next_cursor", "")
                }
                "devices" -> JSONObject().put("id", device).put("revoked", false)
                "commands" -> {
                    val row = doc.getJSONArray("commands").getJSONObject(0)
                    assertTrue(enabled)
                    assertEquals(0, row.getInt("expected_revision"))
                    assertFalse(row.getBoolean("delete"))
                    assertEquals(secondArg<String>(), row.getString("operation_id"))
                    commands.add(secondArg())
                    if (loseReply) throw IOException("reply lost")
                    JSONObject().put("epoch", epoch).put("results", JSONArray().put(
                        row.put("status", "accepted").put("revision", 1)))
                }
                else -> error("unexpected path")
            }
        }
    }

    @Test fun lostReplyReusesCreateOnlyOperationAndRevocationIsFree() = runBlocking {
        val choice = cloud.preview(account).single()
        assertFalse(enabled)
        loseReply = true
        assertTrue(runCatching { cloud.confirm(account, choice) }.exceptionOrNull() is IOException)
        loseReply = false
        cloud.confirm(account, cloud.preview(account).single())
        assertEquals(2, commands.size)
        assertEquals(1, commands.distinct().size)
        paid = false
        cloud.revoke(account)
        assertFalse(enabled)
    }

    @Test fun changedEpochLapseConcurrentEnrollmentAndSessionRotationRefuseBeforeUpload() = runBlocking {
        val choice = cloud.preview(account).single()
        suspend fun refused() = assertTrue(runCatching { cloud.confirm(account, choice) }.isFailure)
        epoch++
        refused()
        epoch--
        paid = false
        refused()
        paid = true
        exists = true
        refused()
        exists = false
        session = session.copy(familyId = "other")
        refused()
        assertTrue(commands.isEmpty())
        assertFalse(enabled)
    }
}
