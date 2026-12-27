package com.anpfuel.data.roadcost

import com.anpfuel.domain.roadcost.TollKind
import com.anpfuel.domain.roadcost.TollPoint
import com.anpfuel.domain.roadcost.TollPriceStatus
import java.time.LocalDate
import org.json.JSONException
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertThrows
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

/** Data contract in docs/product/road-costs.md. */
class RoadCostJsonTest {

    @Test
    fun `the date of a payload is found wherever it is written`() {
        val rows = "x".repeat(60_000)

        assertEquals(
            LocalDate.parse("2026-12-21"),
            RoadCostJson.generatedOn("""{"emergency":"$rows","generated_on": "2026-12-21","operators":[]}"""),
        )
        assertNull(RoadCostJson.generatedOn("""{"operators":[]}"""))
    }

    @Test
    fun `the contract toll keeps every published fact`() {
        val catalog = RoadCostJson.tolls(RoadCostFixtures.TOLLS)

        val toll = catalog.tolls.first()
        assertEquals(LocalDate.parse("2026-12-21"), catalog.generatedOn)
        assertEquals("© colaboradores do OpenStreetMap", catalog.attribution)
        assertEquals("osm-1797706004", toll.id)
        assertEquals("São Miguel do Iguaçu", toll.name)
        assertEquals(TollKind.PLAZA, toll.kind)
        assertEquals("EPR Iguaçu", toll.operator)
        assertEquals("epr-iguacu", toll.operatorId)
        assertEquals("BR-277", toll.road)
        assertEquals(listOf(TollPoint(-25.4269, -54.3642, 59), TollPoint(-25.42716, -54.364, null)), toll.points)
        assertEquals(1840L, toll.prices.car)
        assertEquals(0L, toll.prices.moto)
        assertNull(toll.weekendPrices.car)
        assertEquals("ANTT", toll.priceSource)
        assertEquals(LocalDate.parse("2026-11-08"), toll.priceDate)
        assertEquals(TollPriceStatus.OFFICIAL, toll.priceStatus)
    }

    @Test
    fun `missing and unknown fields never become a price or a crash`() {
        val catalog = RoadCostJson.tolls(
            """{"new_field":{"a":1},"tolls":[
              {"id":"bare","lat":-25.0,"lon":-49.0},
              {"id":"future","name":"X","lat":-25.0,"lon":-49.0,"kind":"TUNNEL","car":-5,"moto":"12","axle":100,
               "price_status":"AUDITED","price_date":"ontem","points":[[1],["a","b",3],[-25.0,-49.0,400]]},
              {"name":"without id","lat":-25.0,"lon":-49.0},
              {"id":"outside","lat":-125.0,"lon":-49.0},
              "text"]}""",
        )

        assertEquals(listOf("bare", "future"), catalog.tolls.map { it.id })
        val (bare, future) = catalog.tolls
        assertNull(catalog.generatedOn)
        assertEquals("", bare.name)
        assertEquals(TollPriceStatus.UNKNOWN, bare.priceStatus)
        assertNull(future.prices.car)
        assertNull(future.prices.moto)
        assertEquals(100L, future.prices.axle)
        assertEquals(TollPriceStatus.UNCONFIRMED, future.priceStatus)
        assertNull(future.priceDate)
        assertEquals(listOf(TollPoint(-25.0, -49.0, null)), future.points)
    }

    @Test
    fun `a body without the list is refused`() {
        assertThrows(JSONException::class.java) { RoadCostJson.tolls("{}") }
        // Brazil always has tolls: a list without one that can be used is a failure of the source.
        assertThrows(JSONException::class.java) { RoadCostJson.tolls("""{"tolls":[]}""") }
        assertThrows(JSONException::class.java) { RoadCostJson.tolls("""{"tolls":[{"name":"without id"}]}""") }
        assertThrows(JSONException::class.java) { RoadCostJson.operators("""{"tolls":[]}""") }
        assertThrows(JSONException::class.java) { RoadCostJson.cities("[]") }
    }

    @Test
    fun `operators keep only secure links and dialable numbers`() {
        val directory = RoadCostJson.operators(RoadCostFixtures.OPERATORS)

        val operator = directory.operators.first()
        assertEquals("0800 277 0163", operator.phone)
        assertEquals("https://example.org/pagar", operator.paymentUrl)
        assertNull(operator.whatsapp)
        assertNull(operator.site)
        assertTrue(operator.freeFlow)
        assertEquals(30, directory.freeFlowDueDays)
        assertEquals("191", directory.emergency.single().number)
    }

    @Test
    fun `cities and trips follow the contract`() {
        val cities = RoadCostJson.cities("""{"cities":[["4106902","Curitiba","PR"],["bad"],["3550308","São Paulo","SP"]]}""")
        val trip = RoadCostJson.trip(RoadCostFixtures.TRIP)

        assertEquals(listOf("Curitiba", "São Paulo"), cities.map { it.name })
        assertEquals("SP", trip.to.uf)
        assertEquals(408_000L, trip.distanceMeters)
        assertEquals(17_000L, trip.durationSeconds)
        assertEquals(listOf("BR-116"), trip.roads)
        assertEquals(920L, trip.tolls.single().prices.car)
        assertTrue(trip.tolls.single().points.isEmpty())
    }
}

internal object RoadCostFixtures {
    const val TOLLS = """{"format":"abastevo.road-tolls-v1","generated_on":"2026-12-21","license":"ODbL-1.0",
      "attribution":"© colaboradores do OpenStreetMap","tolls":[
      {"id":"osm-1797706004","name":"São Miguel do Iguaçu","kind":"PLAZA","operator":"EPR Iguaçu",
       "operator_id":"epr-iguacu","road":"BR-277","uf":"PR","lat":-25.42703,"lon":-54.36410,
       "points":[[-25.42690,-54.36420,59],[-25.42716,-54.36400,null]],"car":1840,"moto":0,"axle":1840,
       "car_weekend":null,"moto_weekend":null,"axle_weekend":null,"price_source":"ANTT",
       "price_date":"2026-11-08","price_status":"OFFICIAL","by_distance":false},
      {"id":"osm-2","name":"Pórtico","kind":"FREE_FLOW","lat":-25.1,"lon":-49.1,"points":[[-25.1,-49.1,10]],
       "price_status":"UNKNOWN","by_distance":true}]}"""

    const val OPERATORS = """{"format":"abastevo.road-operators-v1","generated_on":"2026-12-21","operators":[
      {"id":"epr-iguacu","name":"EPR Iguaçu","roads":["BR-277"],"ufs":["PR"],"phone":"0800 277 0163",
       "whatsapp":null,"site":"http://insecure.example.org","free_flow":true,
       "payment_url":"https://example.org/pagar","source_url":"https://example.org","checked_on":"2026-11-09"}],
      "bases":[],"emergency":[{"name":"Polícia Rodoviária Federal","number":"191"}],"free_flow_due_days":30}"""

    const val TRIP = """{"from":{"ibge":"4106902","name":"Curitiba","uf":"PR"},
      "to":{"ibge":"3550308","name":"São Paulo","uf":"SP"},"distance_m":408000,"duration_s":17000,
      "roads":["BR-116"],"ufs":["PR","SP"],"tolls":[{"id":"osm-9","name":"Barra do Turvo","kind":"PLAZA",
      "lat":-24.9,"lon":-48.5,"car":920,"price_status":"OFFICIAL","price_source":"ANTT",
      "price_date":"2026-11-08"}],"totals":{"car":920},"generated_on":"2026-12-21"}"""
}
