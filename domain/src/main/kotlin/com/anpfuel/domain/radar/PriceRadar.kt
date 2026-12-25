package com.anpfuel.domain.radar

import com.anpfuel.domain.community.FeedCity
import com.anpfuel.domain.rule.FavoriteTarget
import com.anpfuel.domain.valueobject.FuelProduct
import com.anpfuel.domain.valueobject.SurveyWeek
import java.time.Duration
import java.time.Instant
import java.time.LocalDate

/** B-BR-NOTIF-11: a city, a fuel and the highest price to be told about, in the fuel's own unit. */
data class PriceRadar(val city: FeedCity, val fuel: FuelProduct, val limitMilliBrl: Long) {
    init {
        require(limitMilliBrl in 1..PriceRadarRule.HIGHEST_LIMIT) { "a radar limit is a price up to R$ 1,000" }
    }

    /** An account has one radar for each city and fuel. */
    fun samePair(other: PriceRadar): Boolean = city.code == other.city.code && fuel == other.fuel
}

/** A station price that is compared with the limit of a radar. */
sealed interface RadarPrice {
    val stationId: String
    val stationName: String
    val amountMilliBrl: Long
}

/** A price of the ANP survey and the day the ANP visited the station. */
data class SurveyedPrice(
    override val stationId: String,
    override val stationName: String,
    override val amountMilliBrl: Long,
    val collectedOn: LocalDate,
) : RadarPrice

/** A price reported by the community. */
data class ReportedPrice(
    override val stationId: String,
    override val stationName: String,
    override val amountMilliBrl: Long,
    val reportedAt: Instant,
    val expiresAt: Instant,
) : RadarPrice

/** The part of one radar in a notice: its fuel, its limit and the stations within it, the cheapest first. */
data class RadarFuelPrices<out P : RadarPrice>(val fuel: FuelProduct, val limitMilliBrl: Long, val stations: List<P>) {
    init {
        require(stations.size in 1..PriceRadarRule.DETAIL_STATIONS) { "a notice names between one and ten stations of a fuel" }
        require(stations.all { it.amountMilliBrl in 1..limitMilliBrl && it.stationId.isNotBlank() && it.stationName.isNotBlank() }) {
            "a notice names stations with a price within the limit"
        }
    }
}

/** The latest published ANP survey of one fuel in one city: how many stations have a price and the cheapest of them. */
data class CityFuelSurvey(val week: SurveyWeek, val stationsWithPrice: Long, val prices: List<SurveyedPrice>)

/** A community price that was already told. */
data class AnnouncedReport(val stationId: String, val fuel: FuelProduct, val amountMilliBrl: Long, val at: Instant)

/** B-BR-NOTIF-11 — which prices reach the driver. Pure; shared with iOS by price-radar-v1.psv. */
object PriceRadarRule {
    const val CAPABILITY = "alerts.advanced"
    const val HIGHEST_LIMIT = 1_000_000L
    const val MOST_SAVED = 5
    const val SURVEY_DAYS = 14L
    const val NOTICE_STATIONS = 3
    const val DETAIL_STATIONS = 10
    const val REPEAT_DAYS = 30L
    const val PERIOD_HOURS = 3L

    /** The directory knows most sellers of cooking gas only by CNPJ, without a city or an address. */
    val FUELS: List<FuelProduct> = FuelProduct.entries - FuelProduct.LPG_P13

    /** Device memory of the community prices already told. */
    const val MOST_REMEMBERED = 200

    /** The typed maximum price in thousandths, or null. */
    fun parseLimit(text: String): Long? = FavoriteTarget.parse(text)

    /**
     * ANP stations to announce, the cheapest first. A survey is announced once for each city, and only
     * while it is newer than the last one announced and ended at most [SURVEY_DAYS] days ago.
     */
    fun official(
        limitMilliBrl: Long,
        today: LocalDate,
        surveyEnd: LocalDate,
        lastAnnounced: LocalDate?,
        prices: List<SurveyedPrice>,
    ): List<SurveyedPrice> {
        if (lastAnnounced != null && !surveyEnd.isAfter(lastAnnounced)) return emptyList()
        if (today.isAfter(surveyEnd.plusDays(SURVEY_DAYS))) return emptyList()
        return cheapestWithin(limitMilliBrl, prices).take(DETAIL_STATIONS)
    }

    /**
     * Reports to announce, the cheapest first: current ones whose station and price are not in [announced].
     * A notice lists the first [DETAIL_STATIONS] of them and stands for all.
     */
    fun community(
        limitMilliBrl: Long,
        now: Instant,
        announced: Set<Pair<String, Long>>,
        reports: List<ReportedPrice>,
    ): List<ReportedPrice> = cheapestWithin(
        limitMilliBrl,
        reports.filter {
            !it.reportedAt.isAfter(now) && it.expiresAt.isAfter(now) && (it.stationId to it.amountMilliBrl) !in announced
        },
    )

    /** The same station, fuel and price is told once in [REPEAT_DAYS] days. */
    fun stillAnnounced(report: AnnouncedReport, now: Instant): Boolean =
        report.at.plus(Duration.ofDays(REPEAT_DAYS)).isAfter(now)

    /**
     * The radars of an account after [radar] is saved, in the place of [edited] or of the radar with the
     * same city and fuel; null when there is no room for one more.
     */
    fun saved(radars: List<PriceRadar>, radar: PriceRadar, edited: PriceRadar? = null): List<PriceRadar>? {
        fun leaves(other: PriceRadar) = other.samePair(radar) || edited?.samePair(other) == true
        val kept = radars.filterNot(::leaves)
        if (kept.size >= MOST_SAVED) return null
        val place = radars.indexOfFirst(::leaves).takeIf { it >= 0 } ?: kept.size
        return kept.take(place) + radar + kept.drop(place)
    }

    // Equal prices keep the order of the server.
    private fun <P : RadarPrice> cheapestWithin(limitMilliBrl: Long, prices: List<P>): List<P> =
        prices.filter { it.amountMilliBrl in 1..limitMilliBrl }.sortedBy { it.amountMilliBrl }
}
