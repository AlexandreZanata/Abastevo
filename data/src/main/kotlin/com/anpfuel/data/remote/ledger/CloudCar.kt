package com.anpfuel.data.remote.ledger

import com.anpfuel.data.mapper.WireFuelMapper
import com.anpfuel.domain.model.Vehicle
import com.anpfuel.domain.valueobject.*
import java.math.BigDecimal
import java.util.UUID
import org.json.JSONObject

internal object CloudCar {
    fun uuid(id: String) = id.also {
        require(UUID.fromString(id).toString() == id && id != UUID(0, 0).toString())
    }

    fun encode(car: Vehicle): JSONObject {
        // The server requires a product/unit pair even for tankless BEVs.
        val product = car.fuelProduct ?: FuelProduct.GASOLINE_REGULAR
        require(product != FuelProduct.LPG_P13)
        return JSONObject().put("id", uuid(car.id.value))
            .put("display_name", car.displayName)
            .put("capacity_milli", car.tankCapacity?.liters?.movePointRight(3)?.longValueExact() ?: 0L)
            .put("fuel_product", WireFuelMapper.toWire(product))
            .put("unit", if (product == FuelProduct.CNG) "M3" else "L")
            .put("price_source", car.priceSource.mode.name)
            .put("specific_station_cnpj", car.priceSource.specificStationCnpj?.digits)
            .put("price_drop_alert_enabled", car.priceDropAlertEnabled)
            .put("sort_order", car.sortOrder)
            .put("archived", false)
            .put("propulsion", car.propulsion.name)
            .put("battery_wh", car.batteryCapacity?.wattHours)
    }

    fun decode(id: String, body: JSONObject): Vehicle {
        require(body.getString("id") == uuid(id) && body.get("archived") == false)
        val product = WireFuelMapper.fromWire(body.getString("fuel_product")).getOrThrow()
        require(product != FuelProduct.LPG_P13)
        require(body.getString("unit") == if (product == FuelProduct.CNG) "M3" else "L")
        val kind = Propulsion.valueOf(body.optString("propulsion", "ICE"))
        val tank = body.get("capacity_milli").toString().toLong()
        if (kind == Propulsion.BEV) require(tank == 0L) else require(tank in 10..200000 && tank % 10 == 0L)
        val source = when (body.getString("price_source")) {
            "CHEAPEST_STATION" -> VehiclePriceSource.cheapest().also { require(!body.has("specific_station_cnpj")) }
            "SPECIFIC_STATION" -> VehiclePriceSource.specific(Cnpj.parse(body.getString("specific_station_cnpj")))
            else -> error("cloud.source")
        }
        val name = body.getString("display_name")
        require(name.codePointCount(0, name.length) in 1..100 && name.none(Char::isISOControl))
        return Vehicle.restore(
            id = DomainId.from(id),
            displayName = name,
            tankCapacity = if (tank == 0L) null else TankCapacity.of(BigDecimal.valueOf(tank, 3)),
            fuelProduct = product.takeUnless { kind == Propulsion.BEV },
            priceSource = source,
            priceDropAlertEnabled = body.get("price_drop_alert_enabled") as Boolean,
            sortOrder = body.get("sort_order").toString().toInt().also { require(it in 0..100000) },
            propulsion = kind,
            batteryCapacity = if (body.has("battery_wh")) BatteryCapacity.ofWh(body.get("battery_wh").toString().toLong()) else null,
        )
    }

    /** Keep tombstone IDs occupied. Never create a new car over a deleted one. */
    fun page(root: JSONObject): Map<String, Vehicle?> = buildMap {
        val rows = root.getJSONArray("items")
        require(rows.length() <= 100 && root.getString("next_cursor").isEmpty())
        repeat(rows.length()) {
            val row = rows.getJSONObject(it)
            val id = uuid(row.getString("id"))
            require(!containsKey(id) && row.getString("dataset") == "vehicles" && row.getLong("revision") > 0)
            val deleted = row.get("deleted") as Boolean
            val payload = if (deleted) null else row.getJSONObject("payload")
            put(id, if (payload == null || payload.getBoolean("archived")) null else decode(id, payload))
        }
    }

    fun confirm(root: JSONObject, epoch: Long, op: String, id: String) {
        val rows = root.getJSONArray("results")
        require(root.getLong("epoch") == epoch && rows.length() == 1)
        val row = rows.getJSONObject(0)
        require(row.getString("operation_id") == op && row.getString("id") == id &&
            row.getString("dataset") == "vehicles" && row.getLong("revision") > 0 && row.getString("status") == "accepted")
    }
}
