package com.anpfuel.data.local.preferences

import android.content.Context
import com.anpfuel.application.port.RoadCostPreferences
import com.anpfuel.application.port.TripPlan
import com.anpfuel.domain.roadcost.RoadCity
import com.anpfuel.domain.roadcost.TollVehicleClass
import com.anpfuel.domain.roadcost.TripEnergy
import dagger.hilt.android.qualifiers.ApplicationContext
import javax.inject.Inject
import javax.inject.Singleton
import org.json.JSONException
import org.json.JSONObject

/** Local-only choices of the road cost screens; shared preferences stay out of backups. */
@Singleton
class RoadCostPreferenceStore internal constructor(
    private val read: (String) -> String?,
    private val write: (String, String?) -> Unit,
) : RoadCostPreferences {

    @Inject
    constructor(@ApplicationContext context: Context) : this(
        read = { key -> context.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE).getString(key, null) },
        write = { key, value ->
            context.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE).edit().putString(key, value).apply()
        },
    )

    override var tollVehicleClass: TollVehicleClass
        get() = named(read(KEY_CLASS), TollVehicleClass.CAR)
        set(value) = write(KEY_CLASS, value.name)

    override var tripPlan: TripPlan?
        get() = read(KEY_PLAN)?.let(::decode)
        set(value) = write(KEY_PLAN, value?.let(::encode))

    private fun encode(plan: TripPlan): String = JSONObject()
        .put("from", plan.from?.let(::city))
        .put("to", plan.to?.let(::city))
        .put("round_trip", plan.roundTrip)
        .put("vehicle_class", plan.vehicleClass.name)
        .put("energy", plan.energy.name)
        .put("city_consumption", plan.cityConsumption)
        .put("highway_consumption", plan.highwayConsumption)
        .put("city_share", plan.cityShare)
        .put("price", plan.price)
        .put("margin", plan.margin)
        .put("tank", plan.tank)
        .put("parking", plan.parking)
        .put("food", plan.food)
        .put("lodging", plan.lodging)
        .put("other", plan.other)
        .put("people", plan.people)
        .toString()

    private fun decode(text: String): TripPlan? = try {
        val row = JSONObject(text)
        TripPlan(
            from = row.optJSONObject("from")?.let(::city),
            to = row.optJSONObject("to")?.let(::city),
            roundTrip = row.optBoolean("round_trip"),
            vehicleClass = named(row.optString("vehicle_class"), TollVehicleClass.CAR),
            energy = named(row.optString("energy"), TripEnergy.GASOLINE),
            cityConsumption = row.optString("city_consumption"),
            highwayConsumption = row.optString("highway_consumption"),
            cityShare = row.optString("city_share"),
            price = row.optString("price"),
            margin = row.optString("margin"),
            tank = row.optString("tank"),
            parking = row.optString("parking"),
            food = row.optString("food"),
            lodging = row.optString("lodging"),
            other = row.optString("other"),
            people = row.optString("people"),
        )
    } catch (_: JSONException) {
        null
    }

    private fun city(city: RoadCity) =
        JSONObject().put("ibge", city.ibge).put("name", city.name).put("uf", city.uf)

    private fun city(row: JSONObject) =
        RoadCity(ibge = row.getString("ibge"), name = row.getString("name"), uf = row.getString("uf"))

    private inline fun <reified T : Enum<T>> named(value: String?, default: T): T =
        enumValues<T>().firstOrNull { it.name == value } ?: default

    private companion object {
        const val PREFS_NAME = "road_costs"
        const val KEY_CLASS = "toll_vehicle_class"
        const val KEY_PLAN = "trip_plan"
    }
}
