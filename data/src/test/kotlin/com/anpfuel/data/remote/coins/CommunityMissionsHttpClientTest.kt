package com.anpfuel.data.remote.coins

import com.anpfuel.data.remote.coins.CoinsServerFixture.Companion.example
import com.anpfuel.data.remote.coins.CoinsServerFixture.Companion.recorded
import com.anpfuel.domain.coins.AreaStanding
import com.anpfuel.domain.coins.CityGoal
import com.anpfuel.domain.coins.CoinsFailure
import com.anpfuel.domain.coins.CoinsResult
import com.anpfuel.domain.coins.MissionList
import com.anpfuel.domain.coins.MissionQuery
import com.anpfuel.domain.coins.OwnGuardianship
import com.anpfuel.domain.coins.valueOrNull
import com.anpfuel.domain.community.DriverArea
import com.anpfuel.domain.community.DriverRanking
import java.time.LocalDate
import java.time.YearMonth
import java.util.Locale
import kotlinx.coroutines.test.runTest
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.SocketPolicy
import org.json.JSONArray
import org.json.JSONObject
import org.junit.jupiter.api.AfterEach
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

/** docs/product/community/coins.md, community reads. */
class CommunityMissionsHttpClientTest {
    private val phone = CoinsServerFixture()
    private val community = phone.community
    private val near = MissionQuery.Near(-12.543216, -55.712349)
    private val unavailable = CoinsResult.Failed(CoinsFailure.UNAVAILABLE)

    @AfterEach fun stop() = phone.stop()

    private fun asked() = phone.server.takeRequest().requestUrl!!

    @Test
    fun `B-BR-COIN-22 missions of a city carry no position`() = runTest {
        phone.answer(recorded("/v1/community/missions?state=MT&municipality_code=5107925"))
        val list = community.missions(MissionQuery.InCity(CITY)).valueOrNull()!!
        assertNull(list.coins)
        assertEquals(listOf("Posto Alfa", "Posto Beta"), list.missions.map { it.stationName })
        assertTrue(list.missions.all { it.distanceMeters == null && it.lastPriceOn == null && it.hasPin })
        val sent = asked()
        assertEquals("/v1/community/missions", sent.encodedPath)
        assertEquals(setOf("state", "municipality_code", "limit"), sent.queryParameterNames)
    }

    @Test
    fun `B-BR-COIN-22 missions near a position send it rounded, in every language of the phone`() = runTest {
        val before = Locale.getDefault()
        try {
            Locale.setDefault(Locale.forLanguageTag("pt-BR"))
            phone.answer(
                recorded("/v1/community/missions?lat=-12.54&lon=-55.71&radius_m=2000&limit=1").edited {
                    put("coins", 20)
                    getJSONArray("items").getJSONObject(0).put("last_price_day", "2026-12-14").put("distance_m", 350.4)
                },
            )
            val list = community.missions(near).valueOrNull()!!
            assertEquals(20, list.coins)
            assertEquals(LocalDate.of(2026, 12, 14) to 350.4, list.missions.single().run { lastPriceOn to distanceMeters })
            val sent = asked()
            assertEquals(setOf("lat", "lon", "radius_m", "limit"), sent.queryParameterNames)
            assertEquals("-12.5432" to "-55.7123", sent.queryParameter("lat") to sent.queryParameter("lon"))
        } finally {
            Locale.setDefault(before)
        }
        assertFalse("12.5" in near.toString())
    }

    /** The server ends a silent connection after a minute, and the phone learns it only from the next read. */
    @Test
    fun `a read over a connection that the server closed meanwhile still answers`() = runTest {
        val answer = recorded("/v1/community/missions?state=MT&municipality_code=5107925")
        phone.server.enqueue(MockResponse().setBody(answer.toString()).setSocketPolicy(SocketPolicy.DISCONNECT_AT_END))
        phone.answer(answer)
        repeat(2) { assertEquals(2, community.missions(MissionQuery.InCity(CITY)).valueOrNull()?.missions?.size) }
    }

    @Test
    fun `missions that contradict the rules are unavailable`() = runTest {
        val good = recorded("/v1/community/missions?state=MT&municipality_code=5107925")
        fun JSONObject.first() = getJSONArray("items").getJSONObject(0)
        listOf<JSONObject.() -> Unit>(
            { put("coins", 0) },
            { put("coins", -5) },
            { put("items", JSONArray(List(51) { first() })) },
            { first().put("distance_m", 10) },
            { first().put("last_price_day", "2026-12-23") },
            { first().put("last_price_day", "yesterday") },
            { first().put("station_name", " ") },
            { first().getJSONObject("coordinates").put("lat", 91) },
            { first().getJSONObject("coordinates").remove("lon") },
            { remove("generated_at") },
        ).forEach {
            phone.answer(good.edited(it))
            assertEquals(unavailable, community.missions(MissionQuery.InCity(CITY)))
        }
        phone.answer(good)
        assertEquals(unavailable, community.missions(near), "a search by position has distances")
        phone.answer(good.edited { put("items", JSONArray()) })
        assertEquals(CoinsResult.Ok(MissionList(null, emptyList())), community.missions(near))
    }

    @Test
    fun `B-BR-COIN-21 the goal of a city, and a city without stations has none`() = runTest {
        val good = recorded("/v1/community/goal?state=MT&municipality_code=5107925")
        phone.answer(good)
        assertEquals(CoinsResult.Ok(CityGoal(CITY, 2, 0, 2)), community.goal(CITY))
        assertEquals("state=MT&municipality_code=5107925", asked().encodedQuery)
        phone.answer(good.edited { put("stations", 0).put("goal", 0) })
        assertEquals(CoinsResult.Ok(null), community.goal(CITY))
        listOf<JSONObject.() -> Unit>(
            { put("updated", 3) },
            { put("goal", 3) },
            { put("goal", 0) },
            { put("stations", -1) },
            { put("municipality_code", "3550308") },
            { put("state", "SP") },
        ).forEach {
            phone.answer(good.edited(it))
            assertEquals(unavailable, community.goal(CITY))
        }
    }

    @Test
    fun `B-BR-COIN-23 the monthly ranking of each area`() = runTest {
        phone.answer(example("community-monthly-valid"))
        val ranking = community.monthlyRanking(DriverRanking(DriverArea.CITY, CITY)).valueOrNull()!!
        assertEquals(YearMonth.of(2026, 12), ranking.month)
        assertEquals(listOf(1 to 18, 2 to 14, 3 to 14), ranking.drivers.map { it.place to it.visits })
        assertEquals(listOf("Ana Modelo", null, null), ranking.drivers.map { it.driver.publicName })
        assertEquals(listOf(true, false, false), ranking.drivers.map { it.driver.hasPhoto })
        assertEquals("state=MT&municipality_code=5107925&limit=20", asked().encodedQuery)
        phone.answer(recorded("/v1/community/drivers/monthly"))
        assertTrue(community.monthlyRanking(DriverRanking(DriverArea.BRAZIL, CITY)).valueOrNull()!!.drivers.isEmpty())
        assertEquals("limit=20", asked().encodedQuery)
    }

    @Test
    fun `B-BR-COIN-23 a ranking out of order, repeated or too long is unavailable`() = runTest {
        fun JSONObject.row(index: Int) = getJSONArray("items").getJSONObject(index)
        listOf<JSONObject.() -> Unit>(
            { row(1).put("visits", 19) },
            { row(1).put("public_alias", "aaaa-bbbb-0001") },
            { row(2).put("visits", 0) },
            { put("month", "2026-13") },
            { put("items", JSONArray(List(21) { index -> row(1).edited { put("public_alias", "aaaa-bbbb-%04d".format(index)) } })) },
        ).forEach {
            phone.answer(example("community-monthly-valid").edited(it))
            assertEquals(unavailable, community.monthlyRanking(DriverRanking(DriverArea.BRAZIL, CITY)))
        }
    }

    @Test
    fun `B-BR-COIN-19 an older server reads the monthly ranking as an alias`() = runTest {
        phone.refuse(400, "driver-profile.invalid")
        assertEquals(CoinsResult.Failed(CoinsFailure.OFF), community.monthlyRanking(DriverRanking(DriverArea.BRAZIL, CITY)))
        phone.refuse(400, "community.bad-goal-filter")
        assertEquals(unavailable, community.goal(CITY))
        phone.answer("404 page not found", 404)
        assertEquals(CoinsResult.Failed(CoinsFailure.OFF), community.goal(CITY))
        phone.answer("", 405)
        assertEquals(CoinsResult.Failed(CoinsFailure.OFF), community.standing("a", CITY))
    }

    @Test
    fun `B-BR-COIN-24 the guardian of a station, or none`() = runTest {
        phone.answer(example("community-guardian-valid"))
        val guardian = community.guardian(STATION).valueOrNull()!!
        assertEquals(Triple("aaaa-bbbb-0001", "Ana Modelo", 4), Triple(guardian.driver.alias, guardian.driver.publicName, guardian.days))
        assertEquals("/v1/stations/$STATION/guardian", phone.server.takeRequest().path)
        phone.answer(recorded("/v1/stations/$STATION/guardian"))
        assertEquals(CoinsResult.Ok(null), community.guardian(STATION))
        listOf(2, 32).forEach { days ->
            phone.answer(example("community-guardian-valid").edited { getJSONObject("guardian").put("days", days) })
            assertEquals(unavailable, community.guardian(STATION))
        }
        phone.answer("{}")
        assertEquals(unavailable, community.guardian(STATION))
        val asked = phone.server.requestCount
        listOf("", "11222333000181", "../../coins/wallet", "$STATION?x=1").forEach { assertEquals(CoinsResult.Ok(null), community.guardian(it)) }
        assertEquals(asked, phone.server.requestCount, "an identifier of another source is not sent")
    }

    @Test
    fun `B-BR-COIN-25 the own standing goes in the body with the session`() = runTest {
        phone.answer(example("community-standing-valid"))
        val standing = community.standing("a", CITY).valueOrNull()!!
        assertEquals(AreaStanding(1, 9), standing.inCity)
        assertEquals(AreaStanding(4, 9, 11), standing.inState)
        assertEquals(AreaStanding(null, 9), standing.inBrazil)
        assertEquals(listOf(OwnGuardianship("a0000000-0000-4000-8000-000000000005", "Posto Central", 4)), standing.guardianOf)
        val sent = phone.server.takeRequest()
        assertEquals("POST /v1/community/drivers/standing", "${sent.method} ${sent.path}")
        assertEquals(
            mapOf("family_id" to "family", "access_token" to "secret-access", "state" to "MT", "municipality_code" to "5107925"),
            JSONObject(sent.body.readUtf8()).toMap(),
        )
        listOf<JSONObject.() -> Unit>(
            { put("place", 0) },
            { put("visits", 0) },
            { put("visits_above", 3) },
            { put("place", 1) },
            { put("place", JSONObject.NULL) },
        ).forEach { edit ->
            phone.answer(example("community-standing-valid").edited { getJSONObject("state").edit() })
            assertEquals(unavailable, community.standing("a", CITY))
        }
        phone.active = "b"
        assertEquals(CoinsResult.Failed(CoinsFailure.SESSION_REQUIRED), community.standing("a", CITY))
    }
}
