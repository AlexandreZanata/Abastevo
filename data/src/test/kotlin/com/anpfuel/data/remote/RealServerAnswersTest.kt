package com.anpfuel.data.remote

import com.anpfuel.data.remote.coins.CoinsHttp
import com.anpfuel.data.remote.coins.CommunityMissionsHttpClient
import com.anpfuel.data.remote.contributor.ContributorsHttpClient
import com.anpfuel.data.remote.forum.ForumHttpClient
import com.anpfuel.data.remote.profile.StationProfileHttpClient
import com.anpfuel.data.remote.ranking.PriceRankingHttpClient
import com.anpfuel.data.remote.ranking.PriceRankingParams
import com.anpfuel.data.repository.BackendPriceHttpGatewayImpl
import com.anpfuel.data.repository.DirectoryStationGatewayImpl
import com.anpfuel.domain.coins.CityGoal
import com.anpfuel.domain.coins.CoinsResult
import com.anpfuel.domain.coins.MissionQuery
import com.anpfuel.domain.coins.valueOrNull
import com.anpfuel.domain.community.DriverArea
import com.anpfuel.domain.community.DriverRanking
import com.anpfuel.domain.community.FeedCity
import com.anpfuel.domain.community.FeedQuery
import com.anpfuel.domain.discovery.DirectoryCursorExpiredException
import com.anpfuel.domain.discovery.StationLocationQuality
import com.anpfuel.domain.forum.ForumCategory
import com.anpfuel.domain.valueobject.BrazilianState
import com.anpfuel.domain.valueobject.FuelProduct
import io.mockk.every
import io.mockk.mockk
import java.io.File
import java.time.Instant
import java.time.YearMonth
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.test.runTest
import okhttp3.HttpUrl
import okhttp3.OkHttpClient
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import org.json.JSONArray
import org.json.JSONObject
import org.junit.jupiter.api.AfterEach
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

/**
 * The clients of this app read the answers that the real API process gave.
 * The backend checks the same file against the running process, so a renamed or
 * retyped field fails here before it reaches an installed app.
 */
class RealServerAnswersTest {
    private val server = MockWebServer().apply { start() }
    private val http = OkHttpClient()
    private val origin = server.url("/").toString()
    private val directory = DirectoryStationGatewayImpl(DirectoryStationHttpClient(http, origin))
    private val prices = BackendPriceHttpGatewayImpl(BackendStationPriceHttpClient(http, origin))
    private val ranking = PriceRankingHttpClient(http, origin)
    private val feed = CityCommunityFeedHttpClient(http, origin)
    private val city = FeedCity("5107925", BrazilianState.MATO_GROSSO, "Cidade Modelo")

    private val expected = mutableListOf<HttpUrl>()

    @AfterEach
    fun stop() {
        val sent = generateSequence { server.takeRequest(0, TimeUnit.SECONDS)?.requestUrl }.toList()
        server.shutdown()
        assertEquals(expected.map { it.encodedPath }, sent.map { it.encodedPath }, "the client asked another route")
        expected.zip(sent).forEach { (recorded, asked) ->
            // The size of a page is a choice of each caller; every other shared parameter decides the answer.
            (recorded.queryParameterNames intersect asked.queryParameterNames - "limit").forEach {
                assertEquals(recorded.queryParameter(it), asked.queryParameter(it), "$it of $recorded")
            }
        }
    }

    @Test
    fun `the stations of a city`() = runTest {
        answer("/v1/stations?state=MT&municipality_code=5107925")
        val page = directory.listInMunicipality("5107925", 20, null)

        assertEquals(listOf(ALFA, BETA), page.items.map { it.stationId })
        val alfa = page.items.first()
        assertEquals("Posto Alfa", alfa.displayName)
        assertEquals("Alfa Combustiveis Ltda", alfa.legalName)
        assertEquals("11222333000181", alfa.cnpjNormalized)
        assertEquals("MT", alfa.state)
        assertEquals(StationLocationQuality.REVIEWED, alfa.locationQuality)
        assertEquals(-12.54, alfa.latitude)
        assertEquals(-55.71, alfa.longitude)
        assertEquals("Avenida Central", alfa.address["street"])
        assertNull(page.items.last().cnpjNormalized)
        assertNull(page.nextCursor)
    }

    @Test
    fun `a page that continues, a search and an empty search`() = runTest {
        answer("/v1/stations?state=MT&municipality_code=5107925&limit=1")
        assertEquals(CURSOR, directory.listInMunicipality("5107925", 1, null).nextCursor)

        answer("/v1/stations?q=gama")
        val gama = directory.search("3550308", "gama", 20, null).items.single()
        assertEquals("Auto Posto Gama", gama.displayName)
        assertNull(gama.latitude)

        answer("/v1/stations?state=SP&q=alfa")
        assertTrue(directory.search("3550308", "alfa", 20, null).items.isEmpty())
    }

    @Test
    fun `nearby stations carry their distance`() = runTest {
        answer("/v1/stations/nearby?lat=-12.54&lon=-55.71&radius_m=2000")
        val near = directory.nearby(-12.54, -55.71, 2000, 20)

        assertEquals(listOf(ALFA, BETA), near.map { it.station.stationId })
        assertEquals(0.0, near.first().distanceMeters)
        assertEquals(1086.81, near.last().distanceMeters, 0.01)
    }

    @Test
    fun `one station by id and by CNPJ, and stations that do not exist`() = runTest {
        answer("/v1/stations/$ALFA")
        assertEquals("Posto Alfa", directory.detail(ALFA).displayName)

        answer("/v1/stations/by-cnpj/11222333000181")
        assertEquals(ALFA, directory.byCnpj("11222333000181")?.stationId)

        answer("/v1/stations/by-cnpj/00000000000000")
        assertNull(directory.byCnpj("00000000000000"))

        answer("/v1/stations/a0000000-0000-4000-8000-0000000000ff")
        val missing = runCatching { directory.detail("a0000000-0000-4000-8000-0000000000ff") }.exceptionOrNull()
        assertEquals("station not found", missing?.message)

        answer("/v1/stations/a0000000-0000-4000-8000-000000000003/profile")
        assertNull(StationProfileHttpClient(http, origin).getProfile("a0000000-0000-4000-8000-000000000003"))

        answer("/v1/stations?limit=0")
        assertTrue(runCatching { directory.list(20, "old") }.exceptionOrNull() is DirectoryCursorExpiredException)
    }

    @Test
    fun `the prices of a station`() = runTest {
        answer("/v1/stations/$ALFA/prices")
        val groups = prices.fetchGroups(ALFA, null).groups

        assertEquals(listOf("ETHANOL", "GASOLINE_REGULAR"), groups.map { it.fuelProductWire })
        assertEquals(listOf("L", "L"), groups.map { it.unit })
        assertEquals(listOf("STANDARD", "STANDARD"), groups.map { it.conditionKind })
        val ethanol = checkNotNull(groups.first().official)
        assertEquals("ANP", ethanol.source)
        assertEquals(4190L, ethanol.amountMilliBrl)
        assertEquals("2026-01-13", ethanol.collectedOn)
        assertEquals("2026-01-11", ethanol.surveyWeekStart)
        assertEquals("2026-01-17", ethanol.surveyWeekEnd)
        assertNull(groups.first().community)
    }

    @Test
    fun `the ranking of stations and of states`() = runTest {
        answer("/v1/prices/ranking?source=ANP_WEEKLY&survey_week_start=2026-01-11&fuel=GASOLINE_REGULAR&unit=L&geography=COUNTRY&metric=OBSERVATION_PRICE&group_by=STATION&sort=ASC")
        val stations = ranking.rank(ranked(metric = "OBSERVATION_PRICE", groupBy = "STATION", sort = "ASC"))
        assertEquals(listOf(5890L, 6090L, 6290L), stations.stations.map { it.amountMilliBrl })
        assertEquals("SP", stations.stations.first().state)
        assertEquals("3550308", stations.stations.first().ibgeCode)
        assertEquals("2026-01-14", stations.stations.first().collectedOn)

        answer("/v1/prices/ranking?source=ANP_WEEKLY&survey_week_start=2026-01-11&fuel=GASOLINE_REGULAR&unit=L&geography=COUNTRY&metric=AREA_MEAN&group_by=STATE&sort=DESC")
        val states = ranking.rank(ranked(metric = "AREA_MEAN", groupBy = "STATE", sort = "DESC"))
        assertEquals(listOf("MT", "SP"), states.areas.map { it.state })
        assertEquals("6190", states.areas.first().meanNumerator)
        assertEquals("1", states.areas.first().meanDenominator)
        assertEquals(6090L, states.areas.first().minMilliBrl)
        assertEquals(6290L, states.areas.first().maxMilliBrl)
        assertEquals(2L, states.areas.first().observations)
    }

    @Test
    fun `the community summary and feed of a city without prices`() = runTest {
        answer("/v1/community/summary?state=MT&municipality_code=5107925")
        val summary = feed.readSummary(city)
        assertTrue(summary.items.isEmpty())
        assertEquals(Instant.parse(GENERATED_AT), summary.generatedAt)

        answer("/v1/community/feed?state=MT&municipality_code=5107925&fuel_product=GASOLINE_REGULAR")
        val page = feed.read(FeedQuery(city, FuelProduct.GASOLINE_REGULAR), null)
        assertTrue(page.items.isEmpty())
        assertNull(page.nextCursor)
    }

    @Test
    fun `the forum, the driver ranking and the contributors`() = runTest {
        val forum = ForumHttpClient(http, origin)
        answer("/v1/forum/categories")
        val categories = forum.getCategories().items.map { it.code }
        assertEquals(ForumCategory.entries - ForumCategory.UNKNOWN, categories)

        answer("/v1/forum/posts")
        val posts = forum.getFeed()
        assertTrue(posts.items.isEmpty())
        assertEquals("rev-0", posts.snapshot)
        assertEquals(GENERATED_AT, posts.fetchedAt)

        answer("/v1/community/drivers/ranking")
        val proof = mockk<PhotoProofTransport> { every { this@mockk.origin } returns this@RealServerAnswersTest.origin }
        assertTrue(DriverDirectoryHttpClient(proof, mockk(), http).ranking(DriverRanking(DriverArea.BRAZIL, null)).isEmpty())

        answer("/v1/contributors")
        assertTrue(ContributorsHttpClient(http, origin).page(null).items.isEmpty())
    }

    /** docs/product/community/coins.md, on a server with the program switched off. */
    @Test
    fun `the city goal, the missions, the monthly ranking and the guardian`() = runTest {
        val community = CommunityMissionsHttpClient(CoinsHttp(http, origin), mockk())
        answer("/v1/community/goal?state=MT&municipality_code=5107925")
        assertEquals(CityGoal(city, 2, 0, 2), community.goal(city).valueOrNull())

        answer("/v1/community/missions?state=MT&municipality_code=5107925")
        val missions = checkNotNull(community.missions(MissionQuery.InCity(city)).valueOrNull())
        assertNull(missions.coins)
        assertEquals(listOf(ALFA to "Posto Alfa", BETA to "Posto Beta"), missions.missions.map { it.stationId to it.stationName })
        assertTrue(missions.missions.all { it.distanceMeters == null && it.lastPriceOn == null })
        assertEquals(-12.54 to -55.71, missions.missions.first().run { latitude to longitude })

        answer("/v1/community/drivers/monthly")
        val month = checkNotNull(community.monthlyRanking(DriverRanking(DriverArea.BRAZIL, null)).valueOrNull())
        assertEquals(YearMonth.of(2026, 1), month.month)
        assertTrue(month.drivers.isEmpty())

        answer("/v1/stations/$ALFA/guardian")
        assertEquals(CoinsResult.Ok(null), community.guardian(ALFA))
    }

    /** The published examples of the contract fill the lists that the recorded process answers leave empty. */
    @Test
    fun `the examples of the contract with community prices`() {
        val stations = DirectoryStationJsonCodec.decodeList(example("station-list-valid"))
        assertEquals("aac027be-d331-40e4-8d63-52ec3b8d2f41", stations.items.single().currentRevisionId)

        val priced = JSONObject(example("price-groups-valid"))
        priced.getJSONArray("items").getJSONObject(0).put("community", JSONObject(example("community-price-valid")))
        val group = BackendPriceGroupsJsonCodec.decode(
            priced.toString(), "d6c74c23-63db-4c24-a2e5-408cb23bad26", null, 1, 2,
        ).groups.single()
        assertEquals(6030L, group.official?.amountMilliBrl)
        assertEquals(5890L, group.community?.amountMilliBrl)
        assertEquals(2, group.community?.supporters)
        assertEquals(1, group.community?.confirmations)
        assertEquals(Instant.parse("2026-09-30T12:00:00Z"), group.community?.expiresAt)
    }

    private fun ranked(metric: String, groupBy: String, sort: String) = PriceRankingParams(
        fuel = "GASOLINE_REGULAR", unit = "L", geography = "COUNTRY", uf = null, ibgeCode = null,
        metric = metric, groupBy = groupBy, sort = sort, limit = 100, cursor = null,
    )

    /** The next read gets the recorded answer of [request]. */
    private fun answer(request: String) {
        val recorded = checkNotNull(ANSWERS[request]) { "the backend no longer records $request" }
        expected += server.url(request)
        server.enqueue(MockResponse().setResponseCode(recorded.getInt("status")).setBody(recorded.getJSONObject("body").toString()))
    }

    private fun example(name: String): String =
        JSONObject(File("../contracts/testdata/api/$name.json").readText()).getJSONObject("value").toString()

    private companion object {
        const val ALFA = "a0000000-0000-4000-8000-000000000001"
        const val BETA = "a0000000-0000-4000-8000-000000000002"
        const val CURSOR = "c3ludGhldGlj"
        const val GENERATED_AT = "2026-01-20T12:00:00Z"

        /** The recording replaces what changes on every run; the clients need real values there. */
        val ANSWERS: Map<String, JSONObject> = File("../backend/cmd/api/testdata/expected_public_reads.json").readText()
            .replace("<generated_at>", GENERATED_AT)
            .replace("<fetched_at>", GENERATED_AT)
            .replace("<week_starts_at>", "2026-01-19T03:00:00Z")
            .replace("<week_ends_at>", "2026-01-26T03:00:00Z")
            .replace("<month>", "2026-01")
            .replace("<trace_id>", "0".repeat(32))
            .replace("<policy_version>", "mex-exploration-v1")
            .replace("<next_cursor>", CURSOR)
            .replace("<citation>", "Abastevo, com dados da ANP.")
            .also { check(!Regex("\"<[a-z_]+>\"").containsMatchIn(it)) { "a new placeholder needs a value here" } }
            .let(::JSONArray)
            .let { rows -> (0 until rows.length()).map(rows::getJSONObject).associateBy { it.getString("request") } }
    }
}
