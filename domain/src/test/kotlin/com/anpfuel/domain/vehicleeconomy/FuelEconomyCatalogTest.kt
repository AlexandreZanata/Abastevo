package com.anpfuel.domain.vehicleeconomy

import com.anpfuel.domain.valueobject.FuelProduct
import com.anpfuel.domain.valueobject.Propulsion
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Test

class FuelEconomyCatalogTest {

    private fun model(
        id: String,
        brand: String = "FIAT",
        model: String = "MOBI",
        version: String = "LIKE",
        propulsion: ModelPropulsion = ModelPropulsion.COMBUSTION,
        fuel: ModelFuel = ModelFuel.FLEX,
        ethanolCity: Int? = null,
        ethanolHighway: Int? = null,
        gasolineCity: Int? = null,
        gasolineHighway: Int? = null,
        mjKm: Int? = null,
    ) = FuelEconomyModel(
        id = id, category = "Compacto", brand = brand, model = model, version = version, engine = "1.0-6V",
        transmission = "M-5", propulsion = propulsion, fuel = fuel, ethanolCity = ethanolCity,
        ethanolHighway = ethanolHighway, gasolineCity = gasolineCity, gasolineHighway = gasolineHighway,
        mjKm = mjKm, rangeKm = null,
    )

    @Test
    fun `flex values become the vehicle's consumption with the exact version named`() {
        val picked = model("mobi", ethanolCity = 101, ethanolHighway = 111, gasolineCity = 145, gasolineHighway = 158, mjKm = 140)

        assertEquals(
            VehicleConsumption(
                ethanol = RoadEfficiency(101, 111),
                gasoline = RoadEfficiency(145, 158),
                official = OfficialModel("mobi", "FIAT MOBI LIKE", "2026"),
            ),
            picked.consumption("2026"),
        )
    }

    @Test
    fun `diesel models publish diesel in the gasoline columns`() {
        val hilux = model("hilux", fuel = ModelFuel.DIESEL, gasolineCity = 93, gasolineHighway = 106)

        val consumption = requireNotNull(hilux.consumption("2026"))
        assertEquals(RoadEfficiency(93, 106), consumption.diesel)
        assertNull(consumption.gasoline)
    }

    @Test
    fun `electric models convert megajoules to kilowatt hours and plug-in hybrids never do`() {
        val electric = model("dolphin", propulsion = ModelPropulsion.ELECTRIC, fuel = ModelFuel.ELECTRIC, mjKm = 41)
        // 0.41 MJ/km / 3.6 MJ per kWh = 11.4 kWh per 100 km.
        assertEquals(114, electric.consumption("2026")?.kwhPer100KmTenths)

        val plugIn = model(
            "song", propulsion = ModelPropulsion.PLUGIN_HYBRID, fuel = ModelFuel.GASOLINE,
            gasolineCity = 150, gasolineHighway = 112, mjKm = 58,
        )
        assertNull(plugIn.consumption("2026")?.kwhPer100KmTenths)
        assertEquals(RoadEfficiency(150, 112), plugIn.consumption("2026")?.gasoline)
    }

    @Test
    fun `a blank version is told apart by its engine`() {
        val virtus = model("virtus", brand = "VW", model = "VIRTUS", version = "", gasolineCity = 130)
        assertEquals("VW VIRTUS 1.0-6V", virtus.name)
        assertEquals("VW VIRTUS 1.0-6V", virtus.consumption("2026")?.official?.label)
        assertEquals("VW VIRTUS 1.0-6V", virtus.copy(version = "-").name)
        assertEquals("VW VIRTUS", virtus.copy(engine = " ").name)
    }

    @Test
    fun `a version without published values gives no consumption`() {
        assertNull(model("empty").consumption("2026"))
        assertNull(model("ev", propulsion = ModelPropulsion.ELECTRIC, fuel = ModelFuel.ELECTRIC).consumption("2026"))
    }

    private val catalog = FuelEconomyCatalog(
        edition = "2026",
        sourceUrl = "https://www.gov.br/inmetro",
        vehicles = listOf(
            model("strada-f", model = "STRADA", version = "FREEDOM CS13", gasolineCity = 130),
            model("strada-e", model = "STRADA", version = "ENDURANCE CS13", gasolineCity = 130),
            model("hilux", brand = "TOYOTA", model = "HILUX", version = "CHASSI", fuel = ModelFuel.DIESEL, gasolineCity = 93),
            model("corolla", brand = "TOYOTA", model = "COROLLA", version = "ALTIS HV", propulsion = ModelPropulsion.HYBRID, gasolineCity = 175),
            model("dolphin", brand = "BYD", model = "DOLPHIN", version = "GS", propulsion = ModelPropulsion.ELECTRIC, fuel = ModelFuel.ELECTRIC, mjKm = 42),
            model("song", brand = "BYD", model = "SONG PLUS", version = "GS", propulsion = ModelPropulsion.PLUGIN_HYBRID, fuel = ModelFuel.GASOLINE, gasolineCity = 150),
            model("nothing", model = "STRADA", version = "SEM VALOR"),
        ),
    )

    private fun search(query: String, propulsion: Propulsion = Propulsion.ICE, fuel: FuelProduct? = FuelProduct.GASOLINE_REGULAR) =
        FuelEconomySearch(catalog).find(query, propulsion, fuel).map { it.id }

    @Test
    fun `every typed word must start a word of the exact version, accents and case aside`() {
        assertEquals(listOf("strada-e", "strada-f"), search("fiat strada"))
        assertEquals(listOf("strada-e"), search("STRÁDA endur"))
        assertEquals(emptyList<String>(), search("strada volcano"))
        // "rada" is inside the word, not its start: a loose match would suggest the wrong car.
        assertEquals(emptyList<String>(), search("rada"))
        assertEquals(emptyList<String>(), search("s"))
        assertEquals(emptyList<String>(), search("  "))
    }

    @Test
    fun `only versions the registered car can be are offered`() {
        assertEquals(emptyList<String>(), search("toyota hilux"))
        assertEquals(listOf("hilux"), search("toyota", fuel = FuelProduct.DIESEL_S10))
        assertEquals(listOf("corolla"), search("toyota", Propulsion.HEV))
        assertEquals(listOf("corolla"), search("toyota", Propulsion.MHEV))
        assertEquals(listOf("dolphin"), search("byd", Propulsion.BEV, fuel = null))
        assertEquals(listOf("song"), search("byd", Propulsion.PHEV))
    }
}
