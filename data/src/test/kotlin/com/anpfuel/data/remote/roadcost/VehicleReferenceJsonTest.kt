package com.anpfuel.data.remote.roadcost

import com.anpfuel.data.roadcost.ShippedRoadCosts
import com.anpfuel.domain.energy.EnergyFlag
import com.anpfuel.domain.vehicleeconomy.ModelFuel
import com.anpfuel.domain.vehicleeconomy.ModelPropulsion
import com.anpfuel.domain.weather.WeatherSeverity
import java.io.File
import java.time.Instant
import org.json.JSONObject
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import org.junit.jupiter.api.assertThrows

/** Contract of docs/product/road-costs.md. */
class VehicleReferenceJsonTest {

    private fun vehicle(id: String, extra: String) =
        """{"id":"$id","category":"Compacto","brand":"HYUNDAI","model":"HB20","version":"Sense","engine":"1.0-12V","transmission":"M-5",$extra}"""

    private fun vehicles(rows: String) = VehicleReferenceJson.vehicles(
        JSONObject("""{"format":"abastevo.fuel-economy-v1","edition":"2026","source_url":"https://www.gov.br/inmetro","vehicles":[$rows]}"""),
    )

    @Test
    fun `vehicles keep null as not published`() {
        val model = vehicles(
            vehicle("a", """"propulsion":"COMBUSTION","fuel":"FLEX","ethanol_city":99,"ethanol_highway":107,"gasoline_city":133,"gasoline_highway":null,"mj_km":148,"range_km":null"""),
        ).vehicles.single()

        assertEquals(ModelPropulsion.COMBUSTION, model.propulsion)
        assertEquals(ModelFuel.FLEX, model.fuel)
        assertEquals(99, model.ethanolCity)
        assertNull(model.gasolineHighway)
        assertNull(model.rangeKm)
        assertEquals("HYUNDAI HB20 Sense", model.name)
    }

    @Test
    fun `an unreadable or impossible version is left out and a foreign document refused`() {
        val good = vehicle("good", """"propulsion":"COMBUSTION","fuel":"FLEX","gasoline_city":133""")
        val catalog = vehicles(
            listOf(
                good,
                vehicle("unknown", """"propulsion":"STEAM","fuel":"FLEX","gasoline_city":133"""),
                vehicle("zero", """"propulsion":"COMBUSTION","fuel":"FLEX","gasoline_city":0"""),
                vehicle("text", """"propulsion":"COMBUSTION","fuel":"FLEX","gasoline_city":"13,3""""),
                vehicle("decimal", """"propulsion":"COMBUSTION","fuel":"FLEX","gasoline_city":13.3"""),
                good,
            ).joinToString(","),
        )
        assertEquals(listOf("good"), catalog.vehicles.map { it.id })
        assertThrows<IllegalArgumentException> { vehicles("") }
        assertThrows<IllegalArgumentException> { VehicleReferenceJson.vehicles(JSONObject("""{"format":"other","edition":"2026","vehicles":[$good]}""")) }
    }

    @Test
    fun `a version Inmetro left blank is kept and named by its engine`() {
        val row = vehicle("virtus", """"propulsion":"COMBUSTION","fuel":"FLEX","gasoline_city":133""").replace("\"Sense\"", "\"\"")
        val model = vehicles(row).vehicles.single()

        assertEquals("", model.version)
        assertEquals("HYUNDAI HB20 1.0-12V", model.name)
    }

    @Test
    fun `the copy shipped with the app follows the contract`() {
        val shipped = JSONObject(File("src/main/assets/${ShippedRoadCosts.asset("vehicles")}").readText())
        val catalog = VehicleReferenceJson.vehicles(shipped)

        assertTrue(catalog.edition.isNotBlank())
        assertTrue(catalog.sourceUrl!!.startsWith("https://www.gov.br/"))
        assertEquals(shipped.getJSONArray("vehicles").length(), catalog.vehicles.size)
    }

    @Test
    fun `energy needs its flag and leaves out a distributor without a tariff`() {
        val energy = VehicleReferenceJson.energy(
            JSONObject(
                """{"format":"abastevo.home-energy-v1","flag":{"name":"Amarela","month":"2026-12","surcharge_e4":189},"distributors":[
                {"id":"copel","name":"Copel-DIS","cnpj":"04368898000106","kwh_e4":6750,"valid_from":"2026-06-24","valid_to":"2027-06-23","act":"REH 1"},
                {"id":"none","name":"Nenhuma","kwh_e4":0},
                {"id":"ambar","name":"Âmbar Amazonas","cnpj":null,"kwh_e4":8000,"valid_from":null,"valid_to":null,"act":null}]}""",
            ),
        )
        assertEquals(EnergyFlag("Amarela", "2026-12", 189), energy.flag)
        // Accents do not push a name to the end of the list.
        assertEquals(listOf("ambar", "copel"), energy.distributors.map { it.id })
        assertEquals("2027-06-23", energy.distributors[1].validTo)
        assertEquals("REH 1", energy.distributors[1].act)
        assertNull(energy.distributors[0].act)
        assertThrows<Exception> {
            VehicleReferenceJson.energy(JSONObject("""{"format":"abastevo.home-energy-v1","distributors":[{"id":"a","name":"A","kwh_e4":1}]}"""))
        }
    }

    @Test
    fun `motor oil counts must add up`() {
        val report = VehicleReferenceJson.motorOils(
            JSONObject(
                """{"format":"abastevo.motor-oils-v1","years":[{"year":2024,"samples":10,"nonconforming":1},{"year":2025,"samples":20,"nonconforming":2}],
                "brands":[{"brand":"Alfa","holder":"Alfa SA","samples":6,"nonconforming":1,"last_year":2025},{"brand":"Beta","samples":2,"nonconforming":3}],
                "recent_nonconforming":[{"brand":"Alfa","holder":"Alfa SA","grade":"15W40","level":"SL","batch":"L1","bulletin":"3","year":2025,"summary":null}]}""",
            ),
        )
        assertEquals(listOf(2025, 2024), report.years.map { it.year })
        assertEquals(listOf("Alfa"), report.brands.map { it.brand })
        assertNull(report.recentNonconforming.single().summary)
    }

    @Test
    fun `weather alerts keep INMET's words and only INMET's links`() {
        fun alert(id: String, severity: String, url: String) =
            """{"id":"$id","event":"Tempestade","severity":"$severity","starts_at":"2026-12-21T09:00:00-03:00","ends_at":"2026-12-22T09:00:00-03:00","risks":["Granizo"," "],"instructions":["Ligue 199"],"source_url":"$url"}"""
        val alerts = VehicleReferenceJson.weatherAlerts(
            JSONObject(
                """{"source":"INMET","fetched_at":"2026-12-21T12:00:00Z","stale":false,"alerts":[
                ${alert("1", "GREAT_DANGER", "https://alertas2.inmet.gov.br/1")},
                ${alert("2", "SEVERE", "https://alertas2.inmet.gov.br/2")},
                ${alert("3", "DANGER", "https://inmet.gov.br.example.com/3")}]}""",
            ),
        )
        assertEquals(listOf("1", "3"), alerts.map { it.id })
        assertEquals(WeatherSeverity.GREAT_DANGER, alerts[0].severity)
        assertEquals(Instant.parse("2026-12-21T12:00:00Z"), alerts[0].startsAt)
        assertEquals(listOf("Granizo"), alerts[0].risks)
        assertEquals("https://alertas2.inmet.gov.br/1", alerts[0].sourceUrl)
        assertNull(alerts[1].sourceUrl)
        assertFalse(VehicleReferenceJson.isInmet("http://alertas2.inmet.gov.br/1"))
        assertThrows<IllegalArgumentException> { VehicleReferenceJson.weatherAlerts(JSONObject("""{"source":"OTHER","alerts":[]}""")) }
    }
}
