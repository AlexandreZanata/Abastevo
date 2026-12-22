package com.anpfuel.data.remote.ledger

import com.anpfuel.domain.model.Vehicle
import com.anpfuel.domain.valueobject.*
import org.json.JSONObject
import org.junit.jupiter.api.Assertions.*
import org.junit.jupiter.api.Test

class CloudVehiclesTest {
    private val car = Vehicle.create(
        displayName = "Local", tankCapacity = TankCapacity.of(42.5),
        fuelProduct = FuelProduct.GASOLINE_PREMIUM, priceSource = VehiclePriceSource.cheapest(),
        id = DomainId.generate(),
    )

    @Test fun exactTankMappedFuelAndNoLocalPath() {
        val wire = CloudCar.encode(car)
        assertEquals(42500, wire.getInt("capacity_milli"))
        assertEquals("GASOLINE_ADDITIVED", wire.getString("fuel_product"))
        assertFalse(wire.has("photo_path"))
        val restored = CloudCar.decode(car.id.value, wire)
        assertEquals(car.tankCapacity, restored.tankCapacity)
        assertEquals(car.fuelProduct, restored.fuelProduct)
        assertEquals(car.id, restored.id)
        assertNull(restored.photoPath)
        assertThrows(Exception::class.java) { CloudCar.decode(car.id.value, wire.put("capacity_milli", 42501)) }
    }

    // The server allowlist refuses unknown vehicle keys, so the consumption never travels (B-BR-ROAD-07).
    @Test fun consumptionStaysOnTheDeviceAndOldPayloadsStillRead() {
        val fuel = com.anpfuel.domain.vehicleeconomy.RoadEfficiency.of(99, 107)
        val measured = car.withConsumption(com.anpfuel.domain.vehicleeconomy.VehicleConsumption(ethanol = fuel, gasoline = fuel))
        assertEquals(CloudCar.encode(car).toString(), CloudCar.encode(measured).toString())
        assertNull(CloudCar.decode(car.id.value, CloudCar.encode(measured)).consumption)
    }

    @Test fun rejectWrongIdUnitDeletedArchivedAndUnboundedPages() {
        val id = car.id.value
        fun payload() = CloudCar.encode(car)
        assertThrows(Exception::class.java) { CloudCar.decode(DomainId.generate().value, payload()) }
        assertThrows(Exception::class.java) { CloudCar.decode(id, payload().put("unit", "M3")) }
        assertThrows(Exception::class.java) { CloudCar.decode(id, payload().put("archived", true)) }
        val row = JSONObject().put("id", id).put("dataset", "vehicles").put("revision", 1).put("deleted", true)
        val root = JSONObject().put("items", org.json.JSONArray().put(row)).put("next_cursor", "")
        assertEquals(mapOf(id to null), CloudCar.page(root))
        assertThrows(Exception::class.java) { CloudCar.page(root.put("next_cursor", "more")) }
    }

    @Test fun requireOneExactReceiptIncludingRevisionAndEpoch() {
        val id = car.id.value
        val row = JSONObject().put("id", id).put("operation_id", "op").put("dataset","vehicles")
            .put("revision", 1).put("status", "accepted")
        val reply = JSONObject().put("epoch", 2).put("results", org.json.JSONArray().put(row))
        CloudCar.confirm(reply, 2, "op", id)
        assertThrows(Exception::class.java) { CloudCar.confirm(reply, 3, "op", id) }
        assertThrows(Exception::class.java) { CloudCar.confirm(reply, 2, "other", id) }
        row.put("revision", 0)
        assertThrows(Exception::class.java) { CloudCar.confirm(reply, 2, "op", id) }
    }
}
