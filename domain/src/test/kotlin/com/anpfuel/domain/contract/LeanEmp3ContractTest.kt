package com.anpfuel.domain.contract

import com.anpfuel.domain.enterprise.EnterpriseDeviceClock
import com.anpfuel.domain.enterprise.fleet.MyAssets
import com.anpfuel.domain.enterprise.fleet.ReferenceCache
import com.anpfuel.domain.enterprise.fleet.ReferenceFeedRequest
import com.anpfuel.domain.enterprise.fleet.ReferenceFeedRequestSnapshot
import com.anpfuel.domain.enterprise.fleet.ReferenceFeedResponse
import com.anpfuel.domain.enterprise.trip.LocalTrip
import com.anpfuel.domain.enterprise.trip.TripAssetLabel
import com.anpfuel.domain.enterprise.trip.TripBook
import com.anpfuel.domain.enterprise.trip.TripLocalException
import java.time.Instant
import org.junit.jupiter.api.Test

/** What the phone of a driver decides alone, against contracts/lean/Abastevo/Rules/Emp3Device.lean. */
class LeanEmp3ContractTest {
    private fun id(n: Long) = "7b0e2a54-0000-4000-8000-" + n.toString().padStart(12, '0')
    private fun number(id: String): Long = id.takeLast(12).toLong()
    private fun Map<String, Any?>.long(key: String): Long = this[key] as Long

    /** B-BR-EMP-377: the trips that the phone starts, records, finishes and sends. */
    @Test
    fun theTripsOfThePhone() = LeanContract.replay("emp3/trip-book") { input ->
        var book = TripBook.empty(id(1), id(2))
        val answers = mutableListOf<String>()
        for (item in input["orders"] as List<*>) {
            @Suppress("UNCHECKED_CAST")
            val order = item as Map<String, Any?>
            val trip = id(order.long("trip"))
            val operation = id(order.long("operation"))
            fun at() = Instant.ofEpochSecond(1_763_208_000 + order.long("at"))
            try {
                book = when (order["kind"]) {
                    "START" -> book.withStart(LocalTrip(trip, id(order.long("asset")), TripAssetLabel("Truck", "F-1", ""), false,
                        operation, at()))
                    "EVENT" -> book.withEvent(trip, operation, at())
                    "FINISH" -> book.withFinish(trip, operation, at())
                    "SUBMIT" -> book.withSubmission(trip, operation)
                    "REFUSE" -> book.withStartRefused(trip, operation)
                    else -> error("unknown order ${order["kind"]}")
                }
                answers += ""
            } catch (refused: TripLocalException) {
                answers += refused.failure.name
            }
        }
        // What the phone keeps after a restart is what it had.
        val restored = TripBook.decode(book.canonicalBytes)
        mapOf("answers" to answers.toList(), "trips" to restored.trips.map { trip ->
            mapOf("trip" to number(trip.tripId), "state" to trip.state.name, "operations" to trip.operationIds.map { number(it) })
        })
    }

    /** B-BR-EMP-350: whether the list of vehicles, and each of its rows, is confirmed. */
    @Test
    fun theListOfVehicles() = LeanContract.replay("emp3/assets-list") { input ->
        val received = clock(input["received"])
        val snapshot = MyAssets.present(cache(input["vehicles"] as List<*>, received), clock(input["now"]))
        mapOf("confirmed" to snapshot.listConfirmed, "rows" to snapshot.assets.map { row ->
            mapOf("id" to number(row.asset.id), "available" to row.available, "ended" to row.assignmentEnded,
                "confirmed" to row.confirmed)
        })
    }

    private fun clock(raw: Any?): EnterpriseDeviceClock {
        @Suppress("UNCHECKED_CAST")
        val value = raw as Map<String, Any?>
        return EnterpriseDeviceClock("boot-${value["boot"]}", value.long("elapsed"), value.long("wall"))
    }

    /** The cache that a complete answer of the server leaves. */
    private fun cache(vehicles: List<*>, received: EnterpriseDeviceClock): ReferenceCache {
        val member = id(3)
        val enrollment = id(4)
        val changes = vehicles.mapIndexed { index, item ->
            @Suppress("UNCHECKED_CAST")
            val vehicle = item as Map<String, Any?>
            val entity = id(vehicle.long("id"))
            val state = if (vehicle["active"] as Boolean) "ACTIVE" else "INACTIVE"
            val end = (vehicle["until"] as Long?)?.let { "\"${Instant.ofEpochMilli(it)}\"" } ?: "null"
            """{"revision":${index + 1},"entity_type":"asset","entity_id":"$entity","op":"UPSERT","asset":""" +
                """{"id":"$entity","revision":1,"kind":"VEHICLE","usage_basis":"DISTANCE","state":"$state","name":"Truck",""" +
                """"fleet_number":"F-${vehicle["id"]}","plate":"","catalog":"fuel-products-v1","products":[],"meters":[],""" +
                """"assignment":{"kind":"PRIMARY","valid_to":$end}}}"""
        }
        val answer = """{"schema_version":1,"request_id":"${id(5)}","membership_id":"$member","enrollment_id":"$enrollment",""" +
            """"mode":"RESET","reason":"NEW_CURSOR","from_revision":null,"revision":${changes.size},""" +
            """"confirmed_at":"2025-11-15T12:00:00Z","cursor":"cursor-1","entity_types":["asset"],""" +
            """"changes":[${changes.joinToString(",")}]}"""
        val request = ReferenceFeedRequest.create(ReferenceFeedRequestSnapshot(id(5), id(6), "synthetic-access", member, enrollment, null))
        return ReferenceCache.apply(null, request, ReferenceFeedResponse.parse(answer.toByteArray(), request, null), received)
    }
}
