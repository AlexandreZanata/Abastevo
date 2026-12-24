package com.anpfuel.app.notification

import android.content.Context
import com.anpfuel.app.R
import com.anpfuel.app.ui.notifications.NotificationText
import com.anpfuel.app.ui.notifications.NotificationTextFormatter
import com.anpfuel.domain.notification.AppNotificationContent
import com.anpfuel.domain.radar.RadarFuelPrices
import com.anpfuel.domain.radar.ReportedPrice
import com.anpfuel.domain.radar.SurveyedPrice
import com.anpfuel.domain.valueobject.FuelProduct
import com.anpfuel.domain.valueobject.SurveyWeek
import io.mockk.every
import io.mockk.mockk
import java.io.File
import java.time.Instant
import java.time.LocalDate
import java.util.Locale
import java.util.TimeZone
import org.junit.jupiter.api.AfterEach
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.BeforeEach
import org.junit.jupiter.api.Test

/** B-BR-NOTIF-11: the words of the two radar notices, on the phone's screen and in the inbox. */
class RadarNoticeTextTest {
    /** The English texts of the app, so the test reads as the person does. */
    private val texts: Map<Int, String> = File("src/main/res/values").listFiles().orEmpty()
        .flatMap { Regex("""<string name="(\w+)"[^>]*>(.*?)</string>""").findAll(it.readText()).toList() }
        .mapNotNull { match ->
            val id = runCatching { R.string::class.java.getField(match.groupValues[1]).getInt(null) }.getOrNull()
            id?.let { it to match.groupValues[2] }
        }.toMap()
    private val context = mockk<Context> {
        every { getString(any()) } answers { texts.getValue(firstArg()) }
        every { getString(any(), *anyVararg()) } answers { texts.getValue(firstArg()).format(*secondArg<Array<Any>>()) }
    }
    private val zone = TimeZone.getDefault()

    @BeforeEach fun setUp() { TimeZone.setDefault(TimeZone.getTimeZone("UTC")) }
    @AfterEach fun tearDown() { TimeZone.setDefault(zone) }

    private fun surveyed(name: String, amount: Long) = SurveyedPrice(name, name, amount, LocalDate.parse("2026-12-15"))
    private fun reported(name: String, amount: Long, at: String) =
        ReportedPrice(name, name, amount, Instant.parse(at), Instant.parse("2026-12-25T00:00:00Z"))
    private fun official(vararg fuels: RadarFuelPrices<SurveyedPrice>) =
        AppNotificationContent.RadarSurveyPrices("Cuiabá", "MT", SurveyWeek.fromIsoDates("2026-12-13", "2026-12-19"), fuels.toList())
    /** Java puts narrow and no-break spaces in prices and times. */
    private fun text(content: AppNotificationContent) = NotificationTextFormatter.format(context, content, Locale.US).let {
        fun String.plain() = replace(Regex("[\\u00A0\\u202F]"), " ")
        NotificationText(it.title.plain(), it.body.plain())
    }

    @Test
    fun `one fuel names its limit, up to three stations and the survey`() {
        val stations = listOf(surveyed("Alfa", 3_590), surveyed("Beta", 3_690), surveyed("Gama", 3_790), surveyed("Delta", 3_890))
        assertEquals(
            NotificationText(
                "Ethanol up to R$ 3,99/L in Cuiabá",
                "Alfa: R$ 3,59/L; Beta: R$ 3,69/L; Gama: R$ 3,79/L. ANP survey from Dec 13, 2026 to Dec 19, 2026.",
            ),
            text(official(RadarFuelPrices(FuelProduct.ETHANOL, 3_990, stations))),
        )
    }

    @Test
    fun `several fuels name the cheapest station of each with its own unit`() {
        assertEquals(
            NotificationText(
                "Prices within your limit in Cuiabá",
                "Ethanol: Alfa: R$ 3,59/L; CNG: Beta: R$ 4,89/m³; Diesel S10: Delta: R$ 5,90/L. " +
                    "ANP survey from Dec 13, 2026 to Dec 19, 2026.",
            ),
            text(
                official(
                    RadarFuelPrices(FuelProduct.GASOLINE_PREMIUM, 6_990, listOf(surveyed("Gama", 6_890))),
                    RadarFuelPrices(FuelProduct.DIESEL_S10, 6_000, listOf(surveyed("Delta", 5_900))),
                    RadarFuelPrices(FuelProduct.ETHANOL, 3_990, listOf(surveyed("Alfa", 3_590), surveyed("Beta", 3_690))),
                    RadarFuelPrices(FuelProduct.CNG, 4_990, listOf(surveyed("Beta", 4_890))),
                ),
            ),
        )
    }

    @Test
    fun `a third decimal is shown and never rounded up`() {
        val notice = text(official(RadarFuelPrices(FuelProduct.ETHANOL, 5_999, listOf(surveyed("Alfa", 5_989)))))
        assertEquals("Ethanol up to R$ 5,999/L in Cuiabá", notice.title)
        assertEquals("Alfa: R$ 5,989/L. ANP survey from Dec 13, 2026 to Dec 19, 2026.", notice.body)
    }

    @Test
    fun `the community notice names its fuel and says when the latest price was reported`() {
        assertEquals(
            NotificationText(
                "Community price in Cuiabá",
                "Ethanol: Alfa: R$ 3,59/L; Beta: R$ 3,69/L. Reported by drivers, latest on Dec 24, 2026, 11:30 AM.",
            ),
            text(
                AppNotificationContent.RadarCommunityPrices(
                    "Cuiabá", "MT",
                    listOf(
                        RadarFuelPrices(
                            FuelProduct.ETHANOL, 3_990,
                            listOf(reported("Alfa", 3_590, "2026-12-24T09:00:00Z"), reported("Beta", 3_690, "2026-12-24T11:30:00Z")),
                        ),
                    ),
                ),
            ),
        )
    }
}
