package com.anpfuel.data.remote.ledger

import androidx.room.withTransaction
import com.anpfuel.application.portable.AuthApiResult
import com.anpfuel.application.portable.AuthFlow
import com.anpfuel.application.portable.AuthSessionStore
import com.anpfuel.application.usecase.premium.GetPremiumStatusUseCase
import com.anpfuel.data.local.AnpFuelDatabase
import com.anpfuel.data.mapper.VehicleMapper
import com.anpfuel.data.remote.ApiEnvironment
import com.anpfuel.data.remote.PhotoProofTransport
import com.anpfuel.domain.model.Vehicle
import com.anpfuel.domain.premium.PremiumStatusSnapshot
import com.anpfuel.domain.premium.VehicleAdmissionRule
import com.anpfuel.domain.premium.permits
import java.time.Instant
import java.util.UUID
import javax.inject.Inject
import javax.inject.Named
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import org.json.JSONArray
import org.json.JSONObject

/** In-memory, session-bound preview. Never persist it or retry a different selection. */
class CarTransfer internal constructor(
    internal val family: String,
    internal val epoch: Long,
    internal val consent: Long,
    internal val payload: String,
    val name: String,
    val download: Boolean,
)

class CloudVehicles @Inject constructor(
    private val sessions: AuthSessionStore,
    private val premium: GetPremiumStatusUseCase,
    private val auth: AuthFlow,
    private val proof: PhotoProofTransport,
    private val db: AnpFuelDatabase,
    @Named("apiOrigin") private val environment: ApiEnvironment,
) {
    private data class Status(val epoch: Long, val consent: Long, val enabled: Boolean)

    private inner class Request(val account: String, val family: String) {
        fun current() = sessions.load()?.let { it.accountId == account && it.familyId == family } == true

        suspend fun send(route: String, body: JSONObject = JSONObject(), key: String = UUID.randomUUID().toString()): JSONObject {
            check(current())
            val live = (auth.refreshSession() as? AuthApiResult.Ok)?.value ?: error("cloud.session")
            check(live.accountId == account && live.familyId == family)
            val scope = proof.localScope()
            check(scope.startsWith("account:$account:") && current())
            body.put("family_id", family).put("access_token", live.accessToken)
            return proof.post("/v1/cloud/$route", key, body, scope).also { check(current()) }
        }

        suspend fun status(enabled: Boolean? = null): Status {
            val reply = if (enabled == null) send("status") else send(
                "consent", JSONObject().put("datasets", JSONArray().put("vehicles")).put("enabled", enabled),
            )
            val datasets = reply.getJSONArray("enabled_datasets")
            val active = (0 until datasets.length()).any { datasets.getString(it) == "vehicles" }
            check(enabled == null || active == enabled)
            return Status(reply.getLong("epoch"), reply.getLong("consent_revision"), active).also {
                check(it.epoch >= 0 && it.consent >= 0)
            }
        }

        suspend fun choices(status: Status): List<Pair<CarTransfer, Vehicle>> {
            val cloud = CloudCar.page(send("records", JSONObject().put("dataset", "vehicles").put("limit", 100)))
            val local = db.vehicleDao().listAll().associateBy { it.id }
            check(current())
            return buildList {
                fun addCar(car: Vehicle, download: Boolean) {
                    val payload = CloudCar.encode(car).toString()
                    add(CarTransfer(family, status.epoch, status.consent, payload, car.displayName, download) to car)
                }
                local.values.filter { it.id !in cloud }.forEach { addCar(VehicleMapper.toDomain(it), false) }
                cloud.forEach { (id, car) -> if (id !in local && car != null) addCar(car, true) }
            }
        }

        suspend fun upload(status: Status, car: Vehicle, payload: String, access: PremiumStatusSnapshot) {
            val active = if (status.enabled) status else this.status(true)
            check(active.epoch == status.epoch && active.consent >= status.consent)
            val device = send("devices")
            val deviceId = CloudCar.uuid(device.getString("id"))
            check(device.get("revoked") == false)
            val binding = listOf(environment.origin, account, active.epoch, active.consent, deviceId, payload)
            val op = UUID.nameUUIDFromBytes(binding.joinToString("\u0000").toByteArray()).toString()
            val command = JSONObject().put("operation_id", op).put("dataset", "vehicles")
                .put("id", car.id.value).put("expected_revision", 0).put("delete", false).put("payload", JSONObject(payload))
            val body = JSONObject().put("device_id", deviceId).put("epoch", active.epoch)
                .put("consent_revision", active.consent).put("commands", JSONArray().put(command))
            val local = requireNotNull(db.vehicleDao().findById(car.id.value))
            check(CloudCar.encode(VehicleMapper.toDomain(local)).toString() == payload)
            check(access.permits(account, Instant.now(), "cloud.sync", "cloud.backup"))
            CloudCar.confirm(send("commands", body, op), active.epoch, op, car.id.value)
        }

        suspend fun restore(car: Vehicle, access: PremiumStatusSnapshot) {
            fun allowed() = current() && access.permits(account, Instant.now(), "cloud.restore", "cloud.sync")
            db.withTransaction {
                val dao = db.vehicleDao()
                check(allowed() && dao.findById(car.id.value) == null)
                dao.admit(VehicleMapper.toEntity(car), VehicleAdmissionRule.FREE_LIMIT, VehicleAdmissionRule.TECHNICAL_CEILING) {
                    allowed() && access.status.hasCapability("vehicles.multiple")
                }
                check(allowed())
            }
        }
    }

    private fun request(owner: String) = Request(owner, requireNotNull(sessions.load()).familyId)

    suspend fun preview(owner: String): List<CarTransfer> = withContext(Dispatchers.IO) {
        val request = request(owner)
        val status = request.status()
        check(premium().permits(owner, Instant.now(), "cloud.sync"))
        request.choices(status).map { it.first }
    }

    suspend fun revoke(owner: String) = withContext(Dispatchers.IO) {
        request(owner).status(false)
        Unit
    }

    suspend fun confirm(owner: String, choice: CarTransfer) = withContext(Dispatchers.IO) {
        val request = Request(owner, choice.family)
        val status = request.status()
        check(status.epoch == choice.epoch && status.consent == choice.consent)
        val (_, car) = request.choices(status).single {
            it.first.payload == choice.payload && it.first.download == choice.download
        }
        val access = premium()
        val capability = if (choice.download) "cloud.restore" else "cloud.backup"
        check(request.current() && access.permits(owner, Instant.now(), "cloud.sync", capability))
        if (choice.download) {
            check(status == request.status())
            request.restore(car, access)
        } else request.upload(status, car, choice.payload, access)
    }
}
