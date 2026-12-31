package com.anpfuel.domain.contract

import com.anpfuel.domain.community.FeedCity
import com.anpfuel.domain.model.BackendCommunitySection
import com.anpfuel.domain.model.BackendPriceGroup
import com.anpfuel.domain.radar.AnnouncedReport
import com.anpfuel.domain.radar.PriceRadar
import com.anpfuel.domain.radar.PriceRadarRule
import com.anpfuel.domain.radar.ReportedPrice
import com.anpfuel.domain.radar.SurveyedPrice
import com.anpfuel.domain.rule.DriverEfficiency
import com.anpfuel.domain.rule.FavoriteTarget
import com.anpfuel.domain.valueobject.BrazilianState
import com.anpfuel.domain.valueobject.FuelProduct
import com.anpfuel.domain.weather.WeatherAlert
import com.anpfuel.domain.weather.WeatherAlertRule
import com.anpfuel.domain.weather.WeatherSeverity
import java.math.BigDecimal
import java.time.Instant
import java.time.LocalDate
import org.junit.jupiter.api.Test

/** The prices and warnings that the phone announces against contracts/lean/Abastevo/Rules/CommunityAlerts.lean. */
class LeanCommunityAlertsContractTest {
    @Test
    fun theTargetOfAFavourite() = LeanContract.replay("community/alert-target") { input ->
        val groups = (input["groups"] as List<*>).map { group(it as Map<*, *>) }
        FavoriteTarget(input["product"] as String, input["limit"] as Long)
            .match(uuid(input["station"]), groups, second(input["now"]))
            ?.let(::number)
    }

    @Test
    fun ethanolOrGasoline() = LeanContract.replay("community/alert-efficiency") { input ->
        fun typed(kilometres: Any?) = amount(kilometres).toPlainString().replace('.', ',')
        DriverEfficiency.parse(typed(input["ethanolKm"]), typed(input["gasolineKm"]))!!
            .ethanolWins(amount(input["ethanol"]), amount(input["gasoline"]))
    }

    @Test
    fun theSurveyOfAReminder() = LeanContract.replay("community/alert-survey-day") { input ->
        DriverEfficiency.eligible(day(input["today"]), day(input["survey"]), input["last"]?.let { day(it).toString() })
    }

    @Test
    fun theWeatherToTell() = LeanContract.replay("community/alert-weather") { input ->
        val alerts = rows(input["alerts"]).map { (id, severity, starts, ends) ->
            WeatherAlert(
                id = padded(id), event = "Synthetic", severity = WeatherSeverity.entries[severity.toInt()],
                startsAt = second(starts), endsAt = second(ends),
                risks = emptyList(), instructions = emptyList(), sourceUrl = null,
            )
        }
        val known = (input["known"] as List<*>).map { padded(it as Long) }.toSet()
        WeatherAlertRule.toNotify(alerts, known, second(input["now"])).map { it.id.toLong() }
    }

    @Test
    fun theSurveyInTheRadar() = LeanContract.replay("community/radar-survey") { input ->
        PriceRadarRule.official(
            limitMilliBrl = input["limit"] as Long,
            today = day(input["today"]),
            surveyEnd = day(input["survey"]),
            lastAnnounced = input["last"]?.let(::day),
            prices = rows(input["prices"]).map { (station, amount) ->
                SurveyedPrice(padded(station), "Synthetic", amount, LocalDate.EPOCH)
            },
        ).map { it.stationId.toLong() }
    }

    @Test
    fun theCommunityInTheRadar() = LeanContract.replay("community/radar-community") { input ->
        PriceRadarRule.community(
            limitMilliBrl = input["limit"] as Long,
            now = second(input["now"]),
            announced = rows(input["told"]).map { (station, amount) -> padded(station) to amount }.toSet(),
            reports = rows(input["reports"]).map { (station, amount, reported, expires) ->
                ReportedPrice(padded(station), "Synthetic", amount, second(reported), second(expires))
            },
        ).map { listOf(it.stationId.toLong(), it.amountMilliBrl) }
    }

    @Test
    fun theMemoryOfTheRadar() = LeanContract.replay("community/radar-memory") { input ->
        val told = AnnouncedReport("1", FuelProduct.ETHANOL, 1, second(input["told"]))
        PriceRadarRule.stillAnnounced(told, second(input["now"]))
    }

    @Test
    fun theSavedRadars() = LeanContract.replay("community/radar-saved") { input ->
        PriceRadarRule.saved(
            radars = (input["radars"] as List<*>).map { radar(it)!! },
            radar = radar(input["new"])!!,
            edited = radar(input["edited"]),
        )?.map { listOf(it.city.code.toLong() - CITIES, it.fuel.ordinal.toLong(), it.limitMilliBrl) }
    }

    private fun second(at: Any?): Instant = Instant.ofEpochSecond(at as Long)

    private fun day(at: Any?): LocalDate = LocalDate.ofEpochDay(at as Long)

    /** Thousandths, as money and kilometres per litre are in the model. */
    private fun amount(thousandths: Any?): BigDecimal = BigDecimal.valueOf(thousandths as Long, 3)

    /** The order of the text is the order of the number. */
    private fun padded(number: Long) = "%04d".format(number)

    private fun uuid(number: Any?) = "00000000-0000-4000-8000-%012d".format(number as Long)

    private fun number(uuid: String) = uuid.substringAfterLast('-').toLong()

    @Suppress("UNCHECKED_CAST")
    private fun rows(list: Any?): List<List<Long>> = list as List<List<Long>>

    private fun group(entry: Map<*, *>) = BackendPriceGroup.create(
        stationId = uuid(entry["station"]),
        fuelProductWire = entry["product"] as String,
        unit = entry["unit"] as String,
        conditionKind = entry["condition"] as String,
        official = null,
        community = (entry["community"] as Map<*, *>?)?.let { report ->
            BackendCommunitySection(
                source = "COMMUNITY", availability = report["availability"] as String,
                amountMilliBrl = report["price"] as Long, currency = "BRL", confidence = "HIGH",
                freshness = report["freshness"] as String, supporters = 2, confirmations = 1,
                representativeObservationId = report["observation"]?.let(::uuid),
                lastReceivedAt = second(report["received"]), expiresAt = second(report["expires"]),
                algorithmVersion = "v1", projectionVersion = 1,
            )
        },
    )

    private fun radar(entry: Any?): PriceRadar? = (entry as List<*>?)?.let { (city, fuel, limit) ->
        PriceRadar(
            city = FeedCity("${CITIES + city as Long}", BrazilianState.SAO_PAULO, "Synthetic"),
            fuel = FuelProduct.entries[(fuel as Long).toInt()],
            limitMilliBrl = limit as Long,
        )
    }

    private companion object {
        const val CITIES = 3_500_000L
    }
}
