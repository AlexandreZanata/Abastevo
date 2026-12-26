package com.anpfuel.data.remote.ranking

import com.anpfuel.data.mapper.WireFuelMapper
import com.anpfuel.domain.comparison.ComparisonPeriod
import com.anpfuel.domain.comparison.ComparisonState
import com.anpfuel.domain.comparison.StationComparison
import com.anpfuel.domain.valueobject.FuelProduct
import java.time.LocalDate
import java.util.UUID
import java.util.concurrent.TimeUnit
import okhttp3.HttpUrl.Companion.toHttpUrl
import okhttp3.OkHttpClient
import okhttp3.Request
import org.json.JSONArray
import org.json.JSONObject

internal val FuelProduct.unitWire get() = when (this) {
    FuelProduct.CNG -> "M3"
    FuelProduct.LPG_P13 -> "KG_13"
    else -> "L"
}

internal class ComparisonHistory(http: OkHttpClient, origin: String) {
    private val base = origin.toHttpUrl()
    private val client = http.newBuilder().followRedirects(false).followSslRedirects(false)
        .callTimeout(20, TimeUnit.SECONDS).build()

    fun weeks(id: String, fuel: FuelProduct): List<LocalDate> {
        require(UUID.fromString(id).toString() == id)
        val wire = WireFuelMapper.toWire(fuel)
        val url = base.newBuilder().addPathSegments("v1/stations/$id/official-prices")
            .addQueryParameter("fuel_product", wire).addQueryParameter("limit", "100").build()
        val request = Request.Builder().url(url).header("Cache-Control", "no-store").build()
        return client.newCall(request).execute().use { response ->
            check(response.isSuccessful)
            val source = checkNotNull(response.body).source()
            check(!source.request(262145))
            val items = JSONObject(source.readUtf8()).getJSONArray("items")
            require(items.length() <= 100)
            List(items.length()) { index ->
                val row = items.getJSONObject(index)
                require(row.getString("fuel_product") == wire && row.getString("unit") == fuel.unitWire)
                require(row.getString("currency") == "BRL" && row.getLong("amount_milli_brl") > 0)
                require(row.getJSONObject("source").getString("kind") == "ANP")
                val week = row.getJSONObject("survey_week")
                val start = LocalDate.parse(week.getString("start"))
                require(LocalDate.parse(week.getString("end")) == start.plusDays(6))
                require(LocalDate.parse(row.getString("collected_on")) in start..start.plusDays(6))
                start
            }
        }
    }
}

private fun JSONObject.amount(key: String): Long? = when (getString("sample")) {
    "AVAILABLE" -> get(key).toString().toLong()
    "INSUFFICIENT_SAMPLE" -> null
    else -> error("Unknown sample")
}

private fun JSONArray.rows() = List(length()) { getJSONObject(it) }

internal fun decodeComparison(root: JSONObject, id: String, fuel: FuelProduct): ComparisonState {
    require(root.getString("source") == "ANP" && root.getString("currency") == "BRL")
    val station = root.getJSONArray("stations").rows().single()
    require(station.getString("station_id") == id)
    val row = station.getJSONArray("fuels").rows().filter { it.getString("fuel_product") == WireFuelMapper.toWire(fuel) }
        .let { if (it.isEmpty()) return ComparisonState.Unsurveyed else it.single() }
    require(row.getString("unit") == fuel.unitWire)
    val day = LocalDate.parse(row.getString("last_survey_week_start"))
    val cityDay = LocalDate.parse(row.getString("survey_week_start"))
    require(day <= cityDay && cityDay.plusDays(6) == LocalDate.parse(row.getString("survey_week_end")))
    val city = row.getJSONObject("city")
    val mean = city.amount("mean_milli_brl")
    val observations = city.getInt("stations")
    require(mean == null || (mean > 0 && observations >= 5))
    val windows = row.getJSONArray("windows").rows()
    val trends = city.getJSONArray("trend").rows()
    val periods = ComparisonState.samples.map { (weeks, needed) ->
        val window = windows.single { it.getInt("weeks") == weeks }
        val trend = trends.single { it.getInt("weeks") == weeks }
        val deviation = window.amount("deviation_milli_brl")
        require(deviation == null || window.getInt("observed_weeks") in needed..weeks)
        ComparisonPeriod(weeks, deviation, trend.amount("change_milli_brl")?.also { require(mean != null) })
    }
    if (mean == null && periods.all { it.deviation == null }) return ComparisonState.Insufficient(day)
    val amount = row.getLong("last_amount_milli_brl")
    require(amount > 0)
    return ComparisonState.Available(StationComparison(
        day, amount, cityDay, city.getString("municipality_code"), observations, mean, periods,
    ))
}
