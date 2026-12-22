package com.anpfuel.data.remote.roadcost

import com.anpfuel.domain.energy.EnergyDistributor
import com.anpfuel.domain.energy.EnergyFlag
import com.anpfuel.domain.energy.HomeEnergyReference
import com.anpfuel.domain.motoroil.MotorOilBrand
import com.anpfuel.domain.motoroil.MotorOilReport
import com.anpfuel.domain.motoroil.MotorOilYear
import com.anpfuel.domain.motoroil.NonconformingOil
import com.anpfuel.domain.rule.MunicipalitySearchTextNormalizer
import com.anpfuel.domain.vehicleeconomy.FuelEconomyCatalog
import com.anpfuel.domain.vehicleeconomy.FuelEconomyModel
import com.anpfuel.domain.vehicleeconomy.ModelFuel
import com.anpfuel.domain.vehicleeconomy.ModelPropulsion
import com.anpfuel.domain.weather.WeatherAlert
import com.anpfuel.domain.weather.WeatherSeverity
import java.time.LocalDate
import java.time.OffsetDateTime
import java.time.YearMonth
import okhttp3.HttpUrl.Companion.toHttpUrlOrNull
import org.json.JSONArray
import org.json.JSONObject

/**
 * Decoders of the road costs contract (docs/product/road-costs.md). A document
 * of another format is refused; an unreadable row is left out, never repaired.
 */
internal object VehicleReferenceJson {

    fun vehicles(root: JSONObject): FuelEconomyCatalog {
        root.requireFormat("abastevo.fuel-economy-v1")
        val edition = root.text("edition")
        val vehicles = root.rows("vehicles", 20_000) { row ->
            FuelEconomyModel(
                id = row.text("id"),
                category = row.textOrNull("category").orEmpty(),
                brand = row.text("brand"),
                model = row.text("model"),
                version = row.textOrNull("version").orEmpty(),
                engine = row.textOrNull("engine").orEmpty(),
                transmission = row.textOrNull("transmission").orEmpty(),
                propulsion = ModelPropulsion.valueOf(row.text("propulsion")),
                fuel = ModelFuel.valueOf(row.text("fuel")),
                ethanolCity = row.intOrNull("ethanol_city"),
                ethanolHighway = row.intOrNull("ethanol_highway"),
                gasolineCity = row.intOrNull("gasoline_city"),
                gasolineHighway = row.intOrNull("gasoline_highway"),
                mjKm = row.intOrNull("mj_km"),
                rangeKm = row.intOrNull("range_km"),
            ).also { it.consumption(edition) }
        }
        require(vehicles.isNotEmpty())
        return FuelEconomyCatalog(edition, root.httpsOrNull("source_url"), vehicles.distinctBy { it.id })
    }

    fun energy(root: JSONObject): HomeEnergyReference {
        root.requireFormat("abastevo.home-energy-v1")
        val flag = root.getJSONObject("flag").let {
            EnergyFlag(it.text("name"), YearMonth.parse(it.text("month")).toString(), it.count("surcharge_e4"))
        }
        val distributors = root.rows("distributors", 1_000) { row ->
            EnergyDistributor(
                id = row.text("id"),
                name = row.text("name"),
                cnpj = row.textOrNull("cnpj"),
                kwhE4 = row.count("kwh_e4").also { require(it in 1..100_000) },
                validFrom = row.dayOrNull("valid_from"),
                validTo = row.dayOrNull("valid_to"),
                act = row.textOrNull("act"),
            )
        }
        require(distributors.isNotEmpty())
        return HomeEnergyReference(flag, distributors.distinctBy { it.id }.sortedBy { MunicipalitySearchTextNormalizer.normalize(it.name) })
    }

    fun motorOils(root: JSONObject): MotorOilReport {
        root.requireFormat("abastevo.motor-oils-v1")
        val report = MotorOilReport(
            years = root.rows("years", 100) { row ->
                val (samples, bad) = row.sample()
                MotorOilYear(row.year("year"), samples, bad)
            }.sortedByDescending { it.year },
            brands = root.rows("brands", 5_000) { row ->
                val (samples, bad) = row.sample()
                MotorOilBrand(row.text("brand"), row.textOrNull("holder"), samples, bad, row.intOrNull("last_year"))
            },
            recentNonconforming = root.rows("recent_nonconforming", 5_000) { row ->
                NonconformingOil(
                    brand = row.text("brand"), holder = row.textOrNull("holder"), grade = row.textOrNull("grade"),
                    level = row.textOrNull("level"), batch = row.textOrNull("batch"), bulletin = row.textOrNull("bulletin"),
                    year = row.intOrNull("year"), summary = row.textOrNull("summary", 2_000),
                )
            },
        )
        require(report.years.isNotEmpty() && report.brands.isNotEmpty())
        return report
    }

    fun weatherAlerts(root: JSONObject): List<WeatherAlert> {
        require(root.text("source") == "INMET")
        return root.rows("alerts", 50) { row ->
            WeatherAlert(
                id = row.text("id", 100),
                event = row.text("event", 160),
                severity = WeatherSeverity.valueOf(row.text("severity")),
                startsAt = OffsetDateTime.parse(row.text("starts_at")).toInstant(),
                endsAt = OffsetDateTime.parse(row.text("ends_at")).toInstant(),
                risks = row.texts("risks"),
                instructions = row.texts("instructions"),
                sourceUrl = row.httpsOrNull("source_url")?.takeIf(::isInmet),
            )
        }
    }

    /** The detail opens this link, so it can only be INMET's own site. */
    fun isInmet(url: String): Boolean =
        url.toHttpUrlOrNull()?.let { it.isHttps && (it.host == "inmet.gov.br" || it.host.endsWith(".inmet.gov.br")) } == true

    private fun JSONObject.requireFormat(expected: String) = require(getString("format") == expected)

    private fun <T : Any> JSONObject.rows(key: String, limit: Int, read: (JSONObject) -> T): List<T> {
        val array = getJSONArray(key)
        require(array.length() <= limit)
        return (0 until array.length()).mapNotNull { runCatching { read(array.getJSONObject(it)) }.getOrNull() }
    }

    private fun JSONObject.text(key: String, limit: Int = 300): String =
        requireNotNull(textOrNull(key, limit)) { key }

    private fun JSONObject.textOrNull(key: String, limit: Int = 300): String? =
        (opt(key) as? String)?.trim()?.takeIf { it.isNotEmpty() }?.also { require(it.length <= limit) }

    private fun JSONObject.texts(key: String): List<String> {
        val array: JSONArray = optJSONArray(key) ?: return emptyList()
        return (0 until minOf(array.length(), 20)).mapNotNull { (array.opt(it) as? String)?.trim()?.ifEmpty { null }?.take(1_000) }
    }

    private fun JSONObject.intOrNull(key: String): Int? = when (val value = opt(key)) {
        null, JSONObject.NULL -> null
        is Int -> value
        else -> throw IllegalArgumentException(key)
    }

    private fun JSONObject.count(key: String): Int = requireNotNull(intOrNull(key)).also { require(it >= 0) }

    private fun JSONObject.year(key: String): Int = count(key).also { require(it in 1990..2100) }

    private fun JSONObject.sample(): Pair<Int, Int> {
        val samples = count("samples")
        val bad = count("nonconforming")
        require(bad <= samples)
        return samples to bad
    }

    private fun JSONObject.dayOrNull(key: String): String? = textOrNull(key)?.let { LocalDate.parse(it).toString() }

    private fun JSONObject.httpsOrNull(key: String): String? = textOrNull(key, 500)?.takeIf { it.toHttpUrlOrNull()?.isHttps == true }
}
