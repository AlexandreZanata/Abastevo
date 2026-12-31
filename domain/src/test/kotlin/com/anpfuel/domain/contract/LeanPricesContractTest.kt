package com.anpfuel.domain.contract

import com.anpfuel.domain.comparison.ComparisonState
import com.anpfuel.domain.comparison.StationComparison
import com.anpfuel.domain.model.PriceSurvey
import com.anpfuel.domain.model.PriceTable
import com.anpfuel.domain.rule.ActiveSurveyWeekRule
import com.anpfuel.domain.rule.NewerSurveyWeek
import com.anpfuel.domain.rule.NewerSurveyWeekRule
import com.anpfuel.domain.rule.SurveyFileReviewRule
import com.anpfuel.domain.valueobject.FuelProduct
import com.anpfuel.domain.valueobject.PriceTableType
import com.anpfuel.domain.valueobject.SurveyWeek
import java.time.Instant
import java.time.LocalDate
import java.time.temporal.ChronoUnit
import kotlin.math.roundToLong
import org.junit.jupiter.api.Test

/** The files of the weekly survey on the phone against contracts/lean/Abastevo/Rules/PricesApp.lean. */
class LeanPricesContractTest {
    @Test
    fun aFileThatIsNotWhatItSeemsIsRefused() = LeanContract.replay("prices/app-file") { input ->
        @Suppress("UNCHECKED_CAST")
        val aside = (input["aside"] as Map<String, Long>).mapValues { it.value.toInt() }
        code(SurveyFileReviewRule.refusal(int(input["kept"]), aside, input["same"] as Boolean))
    }

    @Test
    fun aNewNameCountsWhenAFuelShrinks() = LeanContract.replay("prices/app-fuels") { input ->
        val fuels = (input["fuels"] as List<*>).map { it as Map<*, *> }.zip(FuelProduct.entries)
        SurveyFileReviewRule.fuelsKeepTheirSize(
            known = fuels.filter { it.first["known"] as Boolean }.map { it.second }.toSet(),
            stored = rows(fuels, "stored"),
            file = rows(fuels, "file"),
        )
    }

    @Test
    fun eachScreenHasItsOwnWeek() = LeanContract.replay("prices/app-weeks") { input ->
        val surveys = surveys(input)
        val active = (input["active"] as Long?)?.let { week(it) }
        buildMap<String, Any> {
            ActiveSurveyWeekRule.resolveDisplayWeek(active, surveys)?.let { put("averages", number(it)) }
            ActiveSurveyWeekRule.resolveStationWeek(active, surveys)?.let { put("stations", number(it)) }
            ActiveSurveyWeekRule.resolveMapWeek(active, surveys)?.let { put("map", number(it)) }
        }
    }

    @Test
    fun aNewerWeekWithoutAveragesIsTold() = LeanContract.replay("prices/app-newer-week") { input ->
        val requested = tables(input["asked"], PriceTableType.WEEKLY_SUMMARY) +
            tables(input["other"], PriceTableType.STATION_DETAIL)
        val found = NewerSurveyWeekRule.find(
            activeSurveyWeek = (input["active"] as Long?)?.let { week(it) },
            importedSurveys = surveys(input),
            requested = requested,
        )
        buildMap<String, Any> {
            found?.let {
                put("week", number(it.week))
                put("only_stations", it.reason == NewerSurveyWeek.Reason.ONLY_STATIONS)
            }
        }
    }

    @Test
    fun premiumIsExplainedOnlyWithAPossibleSample() = LeanContract.replay("prices/app-analysis") { input ->
        val days = (input["ages"] as List<*>).map { TODAY.minusDays(it as Long) }
        when (val state = ComparisonState.preview(days, TODAY)) {
            is ComparisonState.Premium -> preview(state.day, possible = true)
            is ComparisonState.Insufficient -> preview(state.day, possible = false)
            ComparisonState.Unsurveyed -> emptyMap<String, Any>()
            else -> error("unexpected $state")
        }
    }

    @Test
    fun theRulerShowsOneWeekOnly() = LeanContract.replay("prices/app-ruler") { input ->
        val shown = StationComparison(
            day = TODAY.minusDays(input["day"] as Long), station = input["station"] as Long,
            cityDay = TODAY.minusDays(input["city_day"] as Long), municipality = "5103403", observations = 6,
            mean = input["mean"] as Long?, periods = emptyList(),
        ).withRange(input["low"] as Long, input["high"] as Long)
        val low = shown.minimum
        val high = shown.maximum
        mapOf(
            "range" to if (low == null || high == null) emptyMap() else mapOf("low" to low, "high" to high),
            "marker" to shown.marker?.let { place ->
                // Both ends equal: the middle of the ruler.
                val size = (checkNotNull(high) - checkNotNull(low)).takeIf { it > 0 } ?: 2L
                mapOf("at" to (place * size).roundToLong(), "of" to size)
            }.orEmpty(),
        )
    }

    private fun preview(day: LocalDate, possible: Boolean) =
        mapOf("latest" to ChronoUnit.DAYS.between(day, TODAY), "possible" to possible)

    private fun code(refusal: String?) = refusal?.let { mapOf("code" to it) } ?: emptyMap<String, String>()

    private fun int(value: Any?) = (value as Long).toInt()

    /** A fuel without rows is not in the map, as in the app. */
    private fun rows(fuels: List<Pair<Map<*, *>, FuelProduct>>, name: String) =
        fuels.associate { (size, fuel) -> fuel to int(size[name]) }.filterValues { it > 0 }

    private fun tables(weeks: Any?, type: PriceTableType) = (weeks as List<*>).map {
        PriceTable.create(week(it as Long), type, "https://www.gov.br/anp/$it.xlsx")
    }

    private fun surveys(input: Map<String, Any?>) = (input["surveys"] as List<*>).map { it as Map<*, *> }.map {
        PriceSurvey.create(week(it["week"] as Long)).apply {
            if (it["averages"] as Boolean) markSummaryImported(Instant.EPOCH)
            if (it["stations"] as Boolean) markStationImported(Instant.EPOCH)
        }
    }

    private fun week(number: Long) = FIRST.plusWeeks(number).let { SurveyWeek(it, it.plusDays(6)) }

    private fun number(week: SurveyWeek) = ChronoUnit.WEEKS.between(FIRST, week.startDate)

    private companion object {
        val FIRST: LocalDate = LocalDate.of(2026, 1, 4)
        val TODAY: LocalDate = LocalDate.of(2026, 12, 26)
    }
}
