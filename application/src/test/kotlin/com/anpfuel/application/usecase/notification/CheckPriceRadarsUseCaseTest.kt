package com.anpfuel.application.usecase.notification

import com.anpfuel.domain.community.CityCommunityFeedReader
import com.anpfuel.domain.community.CommunityFeedItem
import com.anpfuel.domain.community.CommunityFeedPage
import com.anpfuel.domain.community.FeedCity
import com.anpfuel.domain.community.FeedQuery
import com.anpfuel.domain.community.FeedSort
import com.anpfuel.domain.map.saved.SavedOwner
import com.anpfuel.domain.notification.AppNotification
import com.anpfuel.domain.notification.AppNotificationContent.RadarCommunityPrices
import com.anpfuel.domain.notification.AppNotificationContent.RadarSurveyPrices
import com.anpfuel.domain.notification.AppNotificationSource
import com.anpfuel.domain.radar.CityFuelSurvey
import com.anpfuel.domain.radar.CitySurveyReader
import com.anpfuel.domain.radar.PriceRadar
import com.anpfuel.domain.radar.PriceRadarRule
import com.anpfuel.domain.radar.RadarFuelPrices
import com.anpfuel.domain.radar.ReportedPrice
import com.anpfuel.domain.radar.SurveyedPrice
import com.anpfuel.domain.valueobject.BrazilianState
import com.anpfuel.domain.valueobject.FuelProduct
import com.anpfuel.domain.valueobject.SurveyWeek
import java.io.IOException
import java.time.Duration
import java.time.Instant
import java.time.LocalDate
import java.time.ZoneOffset
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.test.runTest
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import org.junit.jupiter.api.assertThrows

/** B-BR-NOTIF-11. */
class CheckPriceRadarsUseCaseTest {
    private val ana = SavedOwner("ana", "https://api.example.test")
    private val bia = SavedOwner("bia", "https://api.example.test")
    private val cuiaba = FeedCity("5103403", BrazilianState.MATO_GROSSO, "Cuiabá")
    private val sinop = FeedCity("5107909", BrazilianState.MATO_GROSSO, "Sinop")
    private val ethanol = PriceRadar(cuiaba, FuelProduct.ETHANOL, 3_990)
    private val gasoline = PriceRadar(cuiaba, FuelProduct.GASOLINE_REGULAR, 5_990)
    private val week = SurveyWeek.fromIsoDates("2026-12-13", "2026-12-19")
    private val nextWeek = SurveyWeek.fromIsoDates("2026-12-20", "2026-12-26")
    private val alfa = "00000000-0000-4000-8000-00000000000a"
    private val beta = "00000000-0000-4000-8000-00000000000b"
    private var now = Instant.parse("2026-12-24T12:00:00Z")

    private val lookups = mutableListOf<String>()
    private val surveys = mutableMapOf<Pair<FeedCity, FuelProduct>, () -> CityFuelSurvey>()
    private val feeds = mutableMapOf<Pair<FeedCity, FuelProduct>, () -> List<CommunityFeedItem>>()
    private val survey = CitySurveyReader { city, fuel ->
        lookups += "anp:${city.code}:$fuel"
        surveys[city to fuel]?.invoke() ?: CityFuelSurvey(week, 0, emptyList())
    }
    private val feed = object : CityCommunityFeedReader {
        override suspend fun read(query: FeedQuery, cursor: String?): CommunityFeedPage {
            assertEquals(FeedSort.CHEAPEST, query.sort)
            assertNull(cursor)
            lookups += "community:${query.city.code}:${query.fuel}"
            return CommunityFeedPage(feeds[query.city to query.fuel]?.invoke().orEmpty(), null, now)
        }
    }

    private val radars = MemoryRadars()
    private val account = MemoryAccount(ana)
    private val inbox = MemoryInbox()
    private val poster = object : MemoryPoster() {
        var allowed = true
        override fun canPost() = allowed
        override suspend fun postLocal(notification: AppNotification) {
            // The survey is remembered before the phone rings, so a stop here never rings again.
            assertTrue(notification.content !is RadarSurveyPrices || radars.surveys.isNotEmpty())
            super.postLocal(notification)
        }
    }
    private val check = CheckPriceRadarsUseCase(radars, account, survey, feed, inbox, poster, { now }, ZoneOffset.UTC)

    private fun anp(id: String, amount: Long) = SurveyedPrice(id, "Posto $id", amount, LocalDate.parse("2026-12-15"))
    private fun report(id: String, amount: Long, fuel: FuelProduct = FuelProduct.ETHANOL) = CommunityFeedItem(
        id, "Posto $id", fuel, amount, now.minusSeconds(60), now.plusSeconds(3_600), 1, 0, "LOW", 1,
    )
    private fun survey(radar: PriceRadar, vararg prices: SurveyedPrice, of: SurveyWeek = week) {
        surveys[radar.city to radar.fuel] = { CityFuelSurvey(of, prices.size.toLong(), prices.toList()) }
    }
    private fun reports(radar: PriceRadar, vararg items: CommunityFeedItem) {
        feeds[radar.city to radar.fuel] = { items.toList() }
    }
    private fun save(vararg saved: PriceRadar) { radars.radars[ana] = saved.toList() }

    @Test
    fun `without an account or a radar nothing is asked`() = runTest {
        check()
        save(ethanol)
        account.owner = null
        check()

        assertTrue(lookups.isEmpty())
        assertEquals(0, account.checks)
    }

    @Test
    fun `without a verified entitlement no price is asked`() = runTest {
        save(ethanol)
        account.permits = mutableListOf(false)
        check()
        account.permits = mutableListOf(null)
        assertThrows<IOException> { check() }

        assertTrue(lookups.isEmpty())
        assertTrue(inbox.items.isEmpty())
    }

    @Test
    fun `the radars of a city share one notice of the survey`() = runTest {
        save(ethanol, gasoline)
        survey(ethanol, anp(alfa, 3_790), anp(beta, 4_090))
        survey(gasoline, anp(beta, 5_890))

        check()

        val notice = inbox.items.single()
        assertEquals("local.price_radar:5103403:2026-12-19", notice.id)
        assertEquals(AppNotificationSource.LOCAL, notice.source)
        assertEquals(now.toEpochMilli(), notice.createdAtMillis)
        assertEquals(
            RadarSurveyPrices(
                "Cuiabá", "MT", week,
                listOf(
                    RadarFuelPrices(FuelProduct.ETHANOL, 3_990, listOf(anp(alfa, 3_790))),
                    RadarFuelPrices(FuelProduct.GASOLINE_REGULAR, 5_990, listOf(anp(beta, 5_890))),
                ),
            ),
            notice.content,
        )
        assertEquals(listOf(notice), poster.posted)
        assertEquals(LocalDate.parse("2026-12-19"), radars.surveys[ana to "5103403"])
    }

    @Test
    fun `a survey is announced once and the next one again`() = runTest {
        save(ethanol)
        survey(ethanol, anp(alfa, 3_790))
        check()
        survey(ethanol, anp(alfa, 3_590))
        check()
        assertEquals(1, poster.posted.size)

        now = now.plus(Duration.ofDays(5))
        survey(ethanol, anp(alfa, 3_690), of = nextWeek)
        check()
        assertEquals(listOf("local.price_radar:5103403:2026-12-19", "local.price_radar:5103403:2026-12-26"), poster.posted.map { it.id })
    }

    @Test
    fun `a survey without a station within the limit can still be announced after a correction or a new limit`() = runTest {
        save(ethanol)
        survey(ethanol, anp(alfa, 4_090))
        check()
        assertTrue(inbox.items.isEmpty())
        assertTrue(radars.surveys.isEmpty())

        save(ethanol.copy(limitMilliBrl = 4_190))
        check()
        assertEquals(1, inbox.items.size)
    }

    @Test
    fun `one fuel that fails or answers from two surveys leave the city for the next run`() = runTest {
        save(ethanol, gasoline)
        survey(ethanol, anp(alfa, 3_790))
        surveys[cuiaba to FuelProduct.GASOLINE_REGULAR] = { throw IOException("offline") }
        assertFalse(check())
        survey(gasoline, of = nextWeek)
        assertFalse(check())
        assertTrue(inbox.items.isEmpty())
        assertTrue(radars.surveys.isEmpty())

        survey(gasoline)
        assertTrue(check())
        assertEquals(listOf(FuelProduct.ETHANOL), (inbox.items.single().content as RadarSurveyPrices).fuels.map { it.fuel })
    }

    @Test
    fun `a failure in one part or city never stops the others`() = runTest {
        val far = ethanol.copy(city = sinop)
        save(ethanol, far)
        surveys[cuiaba to FuelProduct.ETHANOL] = { throw IOException("offline") }
        reports(ethanol, report(alfa, 3_790))
        survey(far, anp(beta, 3_890))
        feeds[sinop to FuelProduct.ETHANOL] = { throw IllegalArgumentException("corrupt") }

        assertFalse(check())

        assertEquals(
            setOf("local.price_radar_community:5103403:${now.toEpochMilli()}", "local.price_radar:5107909:2026-12-19"),
            inbox.items.map { it.id }.toSet(),
        )
    }

    @Test
    fun `a look again after a failure tells only what is new`() = runTest {
        save(ethanol, gasoline)
        survey(ethanol, anp(alfa, 3_790))
        reports(ethanol, report(alfa, 3_790))
        feeds[cuiaba to FuelProduct.GASOLINE_REGULAR] = { throw IOException("offline") }
        assertFalse(check())
        assertEquals(2, inbox.items.size)

        reports(gasoline, report(beta, 5_890, FuelProduct.GASOLINE_REGULAR))
        now = now.plusSeconds(30)
        assertTrue(check())

        assertEquals(3, inbox.items.size)
        assertEquals(listOf(FuelProduct.GASOLINE_REGULAR), (inbox.items.last().content as RadarCommunityPrices).fuels.map { it.fuel })
    }

    @Test
    fun `an entitlement lost between the lookup and the notice tells nothing`() = runTest {
        save(ethanol)
        survey(ethanol, anp(alfa, 3_790))
        reports(ethanol, report(alfa, 3_790))
        account.permits = mutableListOf(true, false)
        check()
        account.permits = mutableListOf(true, null)
        check()

        assertTrue(inbox.items.isEmpty())
        assertTrue(poster.posted.isEmpty())
        assertTrue(radars.surveys.isEmpty())
        assertTrue(radars.reports.isEmpty())
    }

    @Test
    fun `an account switched during the lookup tells nothing and asks nothing more`() = runTest {
        save(ethanol, ethanol.copy(city = sinop))
        radars.radars[bia] = listOf(ethanol)
        surveys[cuiaba to FuelProduct.ETHANOL] = { account.owner = bia; CityFuelSurvey(week, 1, listOf(anp(alfa, 3_790))) }

        check()

        assertTrue(inbox.items.isEmpty())
        assertTrue(radars.surveys.isEmpty())
        assertEquals(listOf("anp:5103403:ETHANOL"), lookups)
    }

    @Test
    fun `a radar removed or changed during the lookup tells nothing of the old one`() = runTest {
        save(ethanol)
        surveys[cuiaba to FuelProduct.ETHANOL] = { save(); CityFuelSurvey(week, 1, listOf(anp(alfa, 3_790))) }
        reports(ethanol, report(alfa, 3_790))
        check()
        assertTrue(inbox.items.isEmpty())

        save(ethanol)
        surveys[cuiaba to FuelProduct.ETHANOL] = {
            save(ethanol.copy(limitMilliBrl = 3_000))
            CityFuelSurvey(week, 1, listOf(anp(alfa, 3_790)))
        }
        check()
        assertTrue(inbox.items.isEmpty())
    }

    @Test
    fun `new reports of a run and city share one notice and repeat only with another price or after thirty days`() = runTest {
        save(ethanol, gasoline)
        reports(ethanol, report(alfa, 3_790))
        reports(gasoline, report(beta, 5_890, FuelProduct.GASOLINE_REGULAR))
        val first = now
        check()

        assertEquals(
            RadarCommunityPrices(
                "Cuiabá", "MT",
                listOf(
                    RadarFuelPrices(
                        FuelProduct.ETHANOL, 3_990,
                        listOf(ReportedPrice(alfa, "Posto $alfa", 3_790, first.minusSeconds(60), first.plusSeconds(3_600))),
                    ),
                    RadarFuelPrices(
                        FuelProduct.GASOLINE_REGULAR, 5_990,
                        listOf(ReportedPrice(beta, "Posto $beta", 5_890, first.minusSeconds(60), first.plusSeconds(3_600))),
                    ),
                ),
            ),
            inbox.items.single().content,
        )

        now = first.plus(Duration.ofHours(3))
        reports(ethanol, report(alfa, 3_790))
        reports(gasoline, report(beta, 5_790, FuelProduct.GASOLINE_REGULAR))
        check()
        val second = inbox.items.last().content as RadarCommunityPrices
        assertEquals(listOf(FuelProduct.GASOLINE_REGULAR), second.fuels.map { it.fuel })

        now = first.plus(Duration.ofDays(30))
        reports(ethanol, report(alfa, 3_790))
        feeds.remove(cuiaba to FuelProduct.GASOLINE_REGULAR)
        check()
        assertEquals(3, poster.posted.size)
        assertEquals(2, radars.reports.getValue(ana).size)
    }

    @Test
    fun `a notice lists ten reports and the ones it had no room for are not news later`() = runTest {
        save(ethanol)
        val twelve = Array(12) { report("00000000-0000-4000-8000-${"%012d".format(it)}", 3_700L + it) }
        reports(ethanol, *twelve)
        check()
        now = now.plus(Duration.ofHours(3))
        reports(ethanol, *twelve)
        check()

        val told = (inbox.items.single().content as RadarCommunityPrices).fuels.single().stations
        assertEquals(twelve.take(10).map { it.stationId }, told.map { it.stationId })
        assertEquals(12, radars.reports.getValue(ana).size)
    }

    @Test
    fun `a fuel whose reports did not load does not hold the others`() = runTest {
        save(ethanol, gasoline)
        feeds[cuiaba to FuelProduct.ETHANOL] = { throw IOException("offline") }
        reports(gasoline, report(beta, 5_890, FuelProduct.GASOLINE_REGULAR))
        check()
        reports(ethanol, report(alfa, 3_790))
        now = now.plusSeconds(30)
        check()

        assertEquals(
            listOf(listOf(FuelProduct.GASOLINE_REGULAR), listOf(FuelProduct.ETHANOL)),
            inbox.items.map { notice -> (notice.content as RadarCommunityPrices).fuels.map { it.fuel } },
        )
    }

    @Test
    fun `the memory of told reports stays bounded`() = runTest {
        save(ethanol)
        radars.reports[ana] = List(PriceRadarRule.MOST_REMEMBERED) {
            com.anpfuel.domain.radar.AnnouncedReport("station-$it", FuelProduct.ETHANOL, 1_000, now)
        }
        reports(ethanol, report(alfa, 3_790))
        check()

        val remembered = radars.reports.getValue(ana)
        assertEquals(PriceRadarRule.MOST_REMEMBERED, remembered.size)
        assertEquals(alfa, remembered.last().stationId)
        assertEquals("station-1", remembered.first().stationId)
    }

    @Test
    fun `without the notification permission the notice stays in the inbox only`() = runTest {
        save(ethanol)
        survey(ethanol, anp(alfa, 3_790))
        poster.allowed = false
        check()

        assertEquals(1, inbox.items.size)
        assertTrue(poster.posted.isEmpty())
        poster.allowed = true
        check()
        assertTrue(poster.posted.isEmpty())
    }

    @Test
    fun `two checks at the same time tell once`() = runTest {
        save(ethanol)
        survey(ethanol, anp(alfa, 3_790))
        reports(ethanol, report(alfa, 3_790))

        List(2) { async { check() } }.awaitAll()

        assertEquals(2, poster.posted.size)
        assertEquals(2, poster.posted.map { it.id }.toSet().size)
    }
}
