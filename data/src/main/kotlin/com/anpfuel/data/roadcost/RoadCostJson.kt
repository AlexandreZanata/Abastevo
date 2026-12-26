package com.anpfuel.data.roadcost

import com.anpfuel.domain.roadcost.RoadCity
import com.anpfuel.domain.roadcost.RoadEmergencyContact
import com.anpfuel.domain.roadcost.RoadOperator
import com.anpfuel.domain.roadcost.RoadOperatorDirectory
import com.anpfuel.domain.roadcost.RoadTrip
import com.anpfuel.domain.roadcost.Toll
import com.anpfuel.domain.roadcost.TollCatalog
import com.anpfuel.domain.roadcost.TollKind
import com.anpfuel.domain.roadcost.TollPoint
import com.anpfuel.domain.roadcost.TollPriceStatus
import com.anpfuel.domain.roadcost.TollPrices
import java.time.LocalDate
import java.time.format.DateTimeParseException
import org.json.JSONArray
import org.json.JSONException
import org.json.JSONObject

/**
 * Reads the contract of docs/product/road-costs.md. The list itself is required;
 * inside it, what is missing or unknown stays missing and never becomes a price.
 */
internal object RoadCostJson {

    fun tolls(body: String): TollCatalog {
        val root = JSONObject(body)
        return TollCatalog(
            generatedOn = root.day("generated_on"),
            attribution = root.text("attribution"),
            // B-BR-ROAD-01: Brazil always has tolls, so an empty list is a failure of the source.
            tolls = root.getJSONArray("tolls").objects().mapNotNull(::toll).ifEmpty { throw JSONException("tolls") },
        )
    }

    fun operators(body: String): RoadOperatorDirectory {
        val root = JSONObject(body)
        return RoadOperatorDirectory(
            generatedOn = root.day("generated_on"),
            operators = root.getJSONArray("operators").objects().mapNotNull(::operator),
            emergency = root.optJSONArray("emergency").objects().mapNotNull { row ->
                RoadEmergencyContact(row.text("name") ?: return@mapNotNull null, row.phone("number") ?: return@mapNotNull null)
            },
            freeFlowDueDays = root.count("free_flow_due_days")?.toInt(),
        )
    }

    fun cities(body: String): List<RoadCity> {
        val rows = JSONObject(body).getJSONArray("cities")
        return (0 until rows.length()).mapNotNull { index ->
            val row = rows.optJSONArray(index) ?: return@mapNotNull null
            RoadCity(
                ibge = row.optString(0).takeIf(IBGE::matches) ?: return@mapNotNull null,
                name = row.optString(1).ifBlank { return@mapNotNull null },
                uf = row.optString(2).ifBlank { return@mapNotNull null },
            )
        }
    }

    fun trip(body: String): RoadTrip {
        val root = JSONObject(body)
        return RoadTrip(
            from = city(root.getJSONObject("from")),
            to = city(root.getJSONObject("to")),
            distanceMeters = root.getLong("distance_m").also { if (it <= 0) throw JSONException("distance_m") },
            durationSeconds = root.count("duration_s") ?: 0,
            roads = root.texts("roads"),
            ufs = root.texts("ufs"),
            tolls = root.getJSONArray("tolls").objects().mapNotNull(::toll),
        )
    }

    /** Date of a payload, so two copies compare without a full parse; the key can be anywhere in it. */
    fun generatedOn(body: String): LocalDate? =
        GENERATED_ON.find(body)?.groupValues?.get(1)?.let(::parseDay)

    private fun city(row: JSONObject) =
        RoadCity(ibge = row.getString("ibge"), name = row.getString("name"), uf = row.getString("uf"))

    private fun toll(row: JSONObject): Toll? {
        val latitude = row.coordinate("lat", MAX_LATITUDE) ?: return null
        val longitude = row.coordinate("lon", MAX_LONGITUDE) ?: return null
        val prices = TollPrices(row.count("car"), row.count("moto"), row.count("axle"))
        return Toll(
            id = row.text("id") ?: return null,
            name = row.text("name").orEmpty(),
            kind = if (row.text("kind") == TollKind.FREE_FLOW.name) TollKind.FREE_FLOW else TollKind.PLAZA,
            latitude = latitude,
            longitude = longitude,
            points = points(row.optJSONArray("points")),
            operator = row.text("operator"),
            operatorId = row.text("operator_id"),
            road = row.text("road"),
            uf = row.text("uf"),
            prices = prices,
            weekendPrices = TollPrices(row.count("car_weekend"), row.count("moto_weekend"), row.count("axle_weekend")),
            priceSource = row.text("price_source"),
            priceDate = row.day("price_date"),
            priceStatus = status(row.text("price_status")),
            byDistance = row.optBoolean("by_distance", false),
        )
    }

    /** A status this version does not know is shown as not confirmed, never as official. */
    private fun status(value: String?): TollPriceStatus = when (value) {
        null -> TollPriceStatus.UNKNOWN
        else -> TollPriceStatus.entries.firstOrNull { it.name == value } ?: TollPriceStatus.UNCONFIRMED
    }

    private fun points(rows: JSONArray?): List<TollPoint> {
        if (rows == null) return emptyList()
        return (0 until rows.length()).mapNotNull { index ->
            val row = rows.optJSONArray(index) ?: return@mapNotNull null
            TollPoint(
                latitude = row.optDouble(0).takeIf { it in -MAX_LATITUDE..MAX_LATITUDE } ?: return@mapNotNull null,
                longitude = row.optDouble(1).takeIf { it in -MAX_LONGITUDE..MAX_LONGITUDE } ?: return@mapNotNull null,
                bearing = (row.opt(2) as? Number)?.toInt()?.takeIf { it in 0..360 },
            )
        }
    }

    private fun operator(row: JSONObject): RoadOperator? {
        return RoadOperator(
            id = row.text("id") ?: return null,
            name = row.text("name") ?: return null,
            phone = row.phone("phone"),
            whatsapp = row.phone("whatsapp"),
            site = row.link("site"),
            freeFlow = row.optBoolean("free_flow", false),
            paymentUrl = row.link("payment_url"),
            sourceUrl = row.link("source_url"),
            checkedOn = row.day("checked_on"),
        )
    }

    private fun JSONArray?.objects(): List<JSONObject> =
        if (this == null) emptyList() else (0 until length()).mapNotNull(::optJSONObject)

    private fun JSONObject.text(key: String): String? =
        (opt(key) as? String)?.trim()?.takeIf { it.isNotEmpty() && it.length <= MAX_TEXT }

    private fun JSONObject.texts(key: String): List<String> {
        val rows = optJSONArray(key) ?: return emptyList()
        return (0 until rows.length()).mapNotNull { (rows.opt(it) as? String)?.takeIf(String::isNotBlank) }
    }

    private fun JSONObject.count(key: String): Long? = when (val value = opt(key)) {
        is Int -> value.toLong()
        is Long -> value
        else -> null
    }?.takeIf { it in 0..MAX_COUNT }

    private fun JSONObject.coordinate(key: String, limit: Double): Double? =
        (opt(key) as? Number)?.toDouble()?.takeIf { it in -limit..limit }

    private fun JSONObject.phone(key: String): String? = text(key)?.takeIf(PHONE::matches)

    private fun JSONObject.link(key: String): String? = text(key)?.takeIf { it.startsWith("https://") }

    private fun JSONObject.day(key: String): LocalDate? = text(key)?.let(::parseDay)

    private fun parseDay(value: String): LocalDate? = try {
        LocalDate.parse(value)
    } catch (_: DateTimeParseException) {
        null
    }

    private val IBGE = Regex("[0-9]{7}")
    private val PHONE = Regex("[0-9+*# ()\\-]{3,24}")
    private val GENERATED_ON = Regex("\"generated_on\"\\s*:\\s*\"([0-9-]{10})\"")
    private const val MAX_TEXT = 1_024
    private const val MAX_COUNT = 100_000_000L
    private const val MAX_LATITUDE = 90.0
    private const val MAX_LONGITUDE = 180.0
}
