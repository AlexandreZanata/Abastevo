package com.anpfuel.app.ui.notifications

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.mutableStateOf
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.unit.Density
import com.anpfuel.app.R
import com.anpfuel.app.mapper.FuelProductI18n
import com.anpfuel.app.mapper.SurveyWeekFormatter
import com.anpfuel.app.ui.theme.AnpFuelTheme
import com.anpfuel.application.usecase.notification.NoticeWeek
import com.anpfuel.application.usecase.price.MunicipalityPricesResult
import com.anpfuel.domain.model.AveragePrice
import com.anpfuel.domain.notification.AppNotificationContent
import com.anpfuel.domain.notification.FuelDrop
import com.anpfuel.domain.radar.RadarFuelPrices
import com.anpfuel.domain.radar.ReportedPrice
import com.anpfuel.domain.radar.SurveyedPrice
import com.anpfuel.domain.valueobject.BrazilianState
import com.anpfuel.domain.valueobject.DataAvailability
import com.anpfuel.domain.valueobject.DomainId
import com.anpfuel.domain.valueobject.FuelProduct
import com.anpfuel.domain.valueobject.PriceAmount
import com.anpfuel.domain.valueobject.SurveyWeek
import java.time.Instant
import java.time.LocalDate
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test

class WeeklyNoticeSheetTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val earlier = SurveyWeek.fromIsoDates("2026-05-17", "2026-05-23")
    private val later = SurveyWeek.fromIsoDates("2026-06-07", "2026-06-13")
    private val drops = listOf(
        FuelDrop(FuelProduct.LPG_P13, 105000, 1800),
        FuelDrop(FuelProduct.GASOLINE_REGULAR, 6470, 120),
        FuelDrop(FuelProduct.CNG, 4300, 90),
        FuelDrop(FuelProduct.ETHANOL, 4100, 30),
    )
    private val city = AppNotificationContent.CityAverageDrop("Curitiba", "PR", drops, earlier, later)
    private val detail = mutableStateOf<NoticeDetail?>(null)
    private var retries = 0
    private val opened = mutableListOf<Pair<String, FuelProduct>>()

    private fun text(id: Int, vararg args: Any) = compose.activity.getString(id, *args)
    private fun range(week: SurveyWeek) =
        SurveyWeekFormatter.formatRangeCompact(week, compose.activity.resources.configuration.locales[0])

    private fun render(initial: NoticeDetail, dark: Boolean = false) {
        detail.value = initial
        compose.setContent {
            CompositionLocalProvider(LocalDensity provides Density(LocalDensity.current.density, 1.5f)) {
                AnpFuelTheme(darkTheme = dark, dynamicColor = false) {
                    detail.value?.let {
                        WeeklyNoticeSheet(
                            it,
                            onClose = { detail.value = null },
                            onRetry = { retries++ },
                            onOpenStation = { station, fuel -> opened += station to fuel },
                        )
                    }
                }
            }
        }
    }

    @Test fun comparisonListsEvenTheFourthFuelAndExactImportedPeriods() {
        render(NoticeDetail.Drop(city))
        compose.onNodeWithText("Curitiba, PR").assertIsDisplayed()
        compose.onNodeWithText(range(later)).performScrollTo().assertIsDisplayed()
        compose.onNodeWithText(text(R.string.notice_compared, range(earlier))).performScrollTo().assertIsDisplayed()
        drops.forEach {
            compose.onNodeWithText(text(FuelProductI18n.toStringRes(it.fuel))).performScrollTo().assertIsDisplayed()
        }
        compose.onNodeWithText("0,03", substring = true).performScrollTo().assertIsDisplayed()
        compose.onNodeWithText(text(R.string.feed_close)).assertIsDisplayed().performClick()
        compose.onNodeWithText("Curitiba, PR").assertDoesNotExist()
    }

    @Test fun olderNoticeNeverInventsADate() {
        render(NoticeDetail.Drop(city.copy(previousWeek = null, currentWeek = null)), dark = true)
        compose.onNodeWithText(text(R.string.notice_undated)).performScrollTo().assertIsDisplayed()
        compose.onNodeWithText(range(later)).assertDoesNotExist()
        compose.onNodeWithText("6,47", substring = true).performScrollTo().assertIsDisplayed()
    }

    @Test fun aSurveyShowsLocalPricesWithoutPretendingThatTheyFell() {
        val state = BrazilianState.PARANA
        val price = AveragePrice.create(
            DomainId.forSurveyWeek(later), later, state, "Curitiba", FuelProduct.CNG, average = PriceAmount.of("4.30"),
        )
        val result = MunicipalityPricesResult(later, state, "Curitiba", listOf(price), DataAvailability.HAS_DATA)
        render(NoticeDetail.Week(NoticeWeek.Prices(result)), dark = true)
        compose.onNodeWithText(range(later)).performScrollTo().assertIsDisplayed()
        compose.onNodeWithText("4,30", substring = true).performScrollTo().assertIsDisplayed()
        compose.onNodeWithText("m³", substring = true).assertExists()
        compose.onNodeWithText(text(R.string.notice_drop_heading)).assertDoesNotExist()
        compose.runOnIdle {
            val empty = result.copy(prices = emptyList(), dataAvailability = DataAvailability.NO_DATA_THIS_WEEK)
            detail.value = NoticeDetail.Week(NoticeWeek.Prices(empty))
        }
        compose.onNodeWithText(text(R.string.prices_empty_no_data_this_week)).performScrollTo().assertIsDisplayed()
        compose.onNodeWithText("4,30", substring = true).assertDoesNotExist()
    }

    @Test fun radarNoticeNamesItsSourceAndOpensTheStation() {
        val limits = listOf(FuelProduct.ETHANOL to 3_990L, FuelProduct.LPG_P13 to 120_000L)
        val survey = AppNotificationContent.RadarSurveyPrices("CUIABÁ", "MT", later, limits.map { (fuel, limit) ->
            RadarFuelPrices(fuel, limit, listOf(SurveyedPrice("anp-$fuel", "Posto $fuel", limit - 500, LocalDate.parse("2026-06-10"))))
        })
        render(NoticeDetail.RadarSurvey(survey))
        compose.onNodeWithText(text(R.string.radar_official_heading)).assertIsDisplayed()
        compose.onNodeWithText("CUIABÁ, MT").assertIsDisplayed()
        compose.onNodeWithText(range(later)).performScrollTo().assertIsDisplayed()
        compose.onNodeWithText(text(R.string.radar_official_note)).performScrollTo().assertIsDisplayed()
        compose.onNodeWithText("Posto LPG_P13").performScrollTo().performClick()
        assertEquals(listOf("anp-LPG_P13" to FuelProduct.LPG_P13), opened)

        val report = ReportedPrice("driver", "Posto Beta", 3_690, Instant.parse("2026-06-12T12:00:00Z"), Instant.MAX)
        val community = AppNotificationContent.RadarCommunityPrices("CUIABÁ", "MT", listOf(RadarFuelPrices(FuelProduct.ETHANOL, 3_990, listOf(report))))
        compose.runOnIdle { detail.value = NoticeDetail.RadarCommunity(community) }
        compose.onNodeWithText(text(R.string.radar_community_heading)).performScrollTo().assertIsDisplayed()
        compose.onNodeWithText(text(R.string.radar_official_heading)).assertDoesNotExist()
        compose.onNodeWithText(range(later)).assertDoesNotExist()
        compose.onNodeWithText(text(R.string.radar_community_note)).performScrollTo().assertIsDisplayed()
        compose.onNodeWithText("Posto Beta").performScrollTo().performClick()
        assertEquals("driver" to FuelProduct.ETHANOL, opened.last())
    }

    @Test fun missingCityRemovedWeekAndReadErrorHaveDistinctActions() {
        render(NoticeDetail.Week(NoticeWeek.MissingCity))
        compose.onNodeWithText(text(R.string.notice_pick_city)).performScrollTo().assertIsDisplayed()
        compose.runOnIdle { detail.value = NoticeDetail.Week(NoticeWeek.Unavailable) }
        compose.onNodeWithText(text(R.string.notice_unavailable)).performScrollTo().assertIsDisplayed()
        compose.onNodeWithText(text(R.string.action_retry)).assertDoesNotExist()
        compose.runOnIdle {
            detail.value = NoticeDetail.Failed(AppNotificationContent.NewSurveyWeek("2026-06-07", "2026-06-13"))
        }
        compose.onNodeWithText(text(R.string.action_retry)).performScrollTo().performClick()
        assertEquals(1, retries)
    }
}
