package com.anpfuel.application.parity

import com.anpfuel.application.format.BrlPriceFormatter
import com.anpfuel.application.portable.reusesAccessToken
import com.anpfuel.domain.contributor.isValidGistId
import com.anpfuel.domain.contributor.isValidGithubLogin
import com.anpfuel.domain.driver.DriverDayEarnings
import com.anpfuel.domain.driver.DriverWorkInput
import com.anpfuel.domain.enterprise.EnterpriseInvitationContract
import com.anpfuel.domain.model.AveragePrice
import com.anpfuel.domain.model.PriceSurvey
import com.anpfuel.domain.portable.AccountInput
import com.anpfuel.domain.portable.PortableMoney
import com.anpfuel.domain.portable.PortablePhoto
import com.anpfuel.domain.premium.PremiumSource
import com.anpfuel.domain.premium.PremiumState
import com.anpfuel.domain.premium.PremiumStatus
import com.anpfuel.domain.premium.PremiumTier
import com.anpfuel.domain.premium.onlyEarned
import com.anpfuel.domain.radar.PriceRadarRule
import com.anpfuel.domain.radar.RadarPrice
import com.anpfuel.domain.radar.ReportedPrice
import com.anpfuel.domain.radar.SurveyedPrice
import com.anpfuel.domain.rule.ActiveSurveyWeekRule
import com.anpfuel.domain.rule.CitySavingsRule
import com.anpfuel.domain.rule.DetourSavings
import com.anpfuel.domain.rule.PreviousSurveyWeekRule
import com.anpfuel.domain.rule.PriceDropDetectionRule
import com.anpfuel.domain.rule.PriceHistoryAvailabilityRule
import com.anpfuel.domain.rule.SurveyWeekFreshnessRule
import com.anpfuel.domain.rule.TankFillCostRule
import com.anpfuel.domain.valueobject.BrazilianState
import com.anpfuel.domain.valueobject.DomainId
import com.anpfuel.domain.valueobject.FuelProduct
import com.anpfuel.domain.valueobject.PriceAmount
import com.anpfuel.domain.valueobject.SurveyWeek
import com.anpfuel.domain.valueobject.TankCapacity
import java.io.File
import java.math.BigDecimal
import java.time.Instant
import java.time.LocalDate
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.DynamicTest
import org.junit.jupiter.api.TestFactory

/**
 * The rules that both apps share, with the same input and the same result (B-BR-PARITY-06).
 * `SharedRulesTests.swift` reads the same files. A rule that only Android has yet goes to a file of
 * its own, and the item of the register names that file.
 */
class SharedRulesTest {
    private val files = listOf(
        "savings-v1", "survey-weeks-v1", "contribution-v1", "premium-access-v1", "premium-coins-v1", "limits-v1",
        "format-v1", "account-input-v1", "invitation-code-v1", "price-radar-v1", "driver-work-v1", "session-arrival-v1",
    )

    @TestFactory
    fun `Android gives the shared results`(): List<DynamicTest> = files.flatMap { name ->
        val rows = File("../contracts/testdata/parity/$name.psv").readLines().filter { it.isNotBlank() && !it.startsWith("#") }
        assertTrue(rows.isNotEmpty(), name)
        rows.map { row ->
            DynamicTest.dynamicTest("$name: $row") {
                val (rule, input, expected) = row.split("|", limit = 3).map { it.trim(' ') }
                assertEquals(expected, result(rule, input), row)
            }
        }
    }

    private fun result(rule: String, input: String): String {
        val parts = input.split(";")
        return when (rule) {
            "city-saving" -> CitySavingsRule.saving(averages(input))
                ?.let { "${it.fuelProduct.name};${it.litres};${milli(it.amount)}" } ?: "none"
            "ethanol-parity" -> CitySavingsRule.ethanolParity(averages(input))?.let { "${it.ratioTenths};${it.position}" } ?: "none"
            "detour" -> DetourSavings.compare(parts[0], parts[1], parts[2], parts[3], parts[4])
                ?.let { "${it.gross};${it.fuel};${it.net}" } ?: "none"
            "tank-cost" -> TankFillCostRule.multiply(price(parts[0]), TankCapacity.of(thousandths(parts[1])))
                .value.movePointRight(2).longValueExact().toString()
            "survey-stale" -> SurveyWeekFreshnessRule.isStale(LocalDate.parse(parts[0]), LocalDate.parse(parts[1])).toString()
            "display-week" -> name(ActiveSurveyWeekRule.resolveDisplayWeek(week(parts[0]), surveys(parts[1])))
            "previous-week" -> name(PreviousSurveyWeekRule.resolvePreviousWeek(requireNotNull(week(parts[0])), surveys(parts[1])))
            "price-drop" -> PriceDropDetectionRule.shouldNotify(priceOrNull(parts[0]), priceOrNull(parts[1])).toString()
            "photo-expired" -> PortablePhoto.isTransientExpired(parts[0].toLong(), parts[1].toLong()).toString()
            "photo-fits" -> PortablePhoto.fitsWireCap(input.toLong()).toString()
            "photo-sample" -> PortablePhoto.sampleSizeForBounds(parts[0].toInt(), parts[1].toInt()).toString()
            "photo-format" -> PortablePhoto.isSupportedIntentMime(input).toString()
            "premium" -> premium(parts).let { "${it.canUsePaidCapabilities};${it.onlyEarned}" }
            "limit" -> limits.getValue(input).toString()
            "brl" -> BrlPriceFormatter.format(price(input)).replace('\u00A0', ' ')
            "session-fresh" -> reusesAccessToken(parts[0].toLong(), parts[1].toLong()).toString()
            "email" -> AccountInput.isEmail(typed(input)).toString()
            "account-key" -> AccountInput.isAccountKey(typed(input)).toString()
            "github-login" -> isValidGithubLogin(typed(input)).toString()
            "gist-id" -> isValidGistId(typed(input)).toString()
            "invitation" -> EnterpriseInvitationContract.run { "${looksComplete(typed(input))};${normalizeCode(typed(input))}" }
            "radar-official" -> ids(
                PriceRadarRule.official(
                    parts[0].toLong(), today = LocalDate.parse(parts[1]), surveyEnd = LocalDate.parse(parts[2]),
                    lastAnnounced = parts[3].takeIf { it != "none" }?.let(LocalDate::parse),
                    prices = rows(parts[4]).map { (id, amount) -> SurveyedPrice(id, id, amount.toLong(), LocalDate.EPOCH) },
                ),
            )
            "radar-community" -> ids(
                PriceRadarRule.community(
                    parts[0].toLong(), now = Instant.ofEpochSecond(parts[1].toLong()),
                    announced = rows(parts[2]).map { (id, amount) -> id to amount.toLong() }.toSet(),
                    reports = rows(parts[3]).map { (id, amount, reported, expires) ->
                        ReportedPrice(id, id, amount.toLong(), Instant.ofEpochSecond(reported.toLong()), Instant.ofEpochSecond(expires.toLong()))
                    },
                ),
            )
            "radar-fuels" -> PriceRadarRule.FUELS.map { it.name }.sorted().joinToString(" ")
            "radar-limit" -> PriceRadarRule.parseLimit(input)?.toString() ?: "none"
            "driver-money" -> DriverWorkInput.centavos(typed(parts[1]), parts[0].single())?.toString() ?: "none"
            "driver-km" -> DriverWorkInput.metres(typed(parts[1]), parts[0].single())?.toString() ?: "none"
            "driver-per-km" -> DriverDayEarnings.centavosPerKm(parts[0].toLongOrNull(), parts[1].toLongOrNull())?.toString() ?: "none"
            else -> throw AssertionError("Android has no reader for the rule $rule")
        }
    }

    private val limits = mapOf(
        "survey.stale-days" to SurveyWeekFreshnessRule.STALE_THRESHOLD_DAYS,
        "history.minimum-weeks" to PriceHistoryAvailabilityRule.MIN_WEEKS,
        "saving.reference-litres" to CitySavingsRule.REFERENCE_LITRES,
        "saving.minimum-stations" to CitySavingsRule.MINIMUM_STATIONS,
        "photo.largest-bytes" to PortablePhoto.CAP_BYTES,
        "photo.longest-edge" to PortablePhoto.MAX_EDGE_PIXELS,
        "photo.most-pixels" to PortablePhoto.MAX_PIXELS,
        "photo.life-millis" to PortablePhoto.TRANSIENT_TTL_MILLIS,
        "photo.attempts" to PortablePhoto.MAX_ATTEMPTS,
        "price.largest-milli" to PortableMoney.MAX_MILLI,
        "radar.most-saved" to PriceRadarRule.MOST_SAVED,
        "radar.survey-days" to PriceRadarRule.SURVEY_DAYS,
        "radar.notice-stations" to PriceRadarRule.NOTICE_STATIONS,
        "radar.detail-stations" to PriceRadarRule.DETAIL_STATIONS,
        "radar.repeat-days" to PriceRadarRule.REPEAT_DAYS,
        "radar.period-hours" to PriceRadarRule.PERIOD_HOURS,
    )

    private fun rows(text: String) = text.split(" ").filter(String::isNotEmpty).map { it.split(":") }
    private fun ids(prices: List<RadarPrice>) = prices.joinToString(" ") { it.stationId }.ifEmpty { "none" }

    private fun typed(text: String) = text.replace("\\s", " ").replace("\\n", "\n")
    private fun thousandths(text: String): BigDecimal = BigDecimal(text).movePointLeft(3)
    private fun price(text: String) = PriceAmount.of(thousandths(text))
    private fun priceOrNull(text: String) = text.takeIf { it != "none" }?.let(::price)
    private fun milli(amount: PriceAmount) = amount.value.movePointRight(3).longValueExact()

    private fun averages(input: String) = input.split(" ").map { row ->
        val (product, average, lowest, stations) = row.split(":")
        AveragePrice.create(
            priceSurveyId = DomainId.generate(), surveyWeek = SurveyWeek.fromIsoDates("2026-11-08", "2026-11-14"),
            state = BrazilianState.SAO_PAULO, municipality = "SAO PAULO", fuelProduct = FuelProduct.valueOf(product),
            stationCount = stations.toInt(), average = price(average), minimum = price(lowest),
        )
    }

    private fun week(text: String) = text.takeIf { it != "none" }?.split("_")?.let { (first, last) -> SurveyWeek.fromIsoDates(first, last) }
    private fun name(week: SurveyWeek?) = week?.let { "${it.startDate}_${it.endDate}" } ?: "none"
    private fun surveys(text: String) = text.split(" ").filter(String::isNotEmpty).map { name ->
        PriceSurvey.create(requireNotNull(week(name))).apply { markSummaryImported(Instant.EPOCH) }
    }

    private fun premium(parts: List<String>) = PremiumStatus(
        policyVersion = 1, state = PremiumState.parse(parts[0]), reason = "",
        capabilities = List(parts[1].toInt()) { "capability.$it" }.toSet(), validUntil = null, retainedDataAccess = true,
        paymentsConfigured = true, managementUrl = PremiumStatus.MANAGEMENT_URL,
        tiers = parts[2].split(" ").filter(String::isNotEmpty).map { PremiumTier("premium", PremiumSource.parse(it), null) },
    )
}
