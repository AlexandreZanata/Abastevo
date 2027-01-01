package com.anpfuel.data.mapper

import com.anpfuel.data.local.entity.AveragePriceEntity
import com.anpfuel.data.parser.dto.AveragePriceRow
import com.anpfuel.data.parser.dto.StationPriceRow
import com.anpfuel.domain.model.PriceSurvey
import com.anpfuel.domain.valueobject.DomainId
import com.anpfuel.domain.valueobject.FuelProduct
import com.anpfuel.domain.valueobject.SurveyWeek
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Test
import java.math.BigDecimal
import java.time.Instant
import java.time.LocalDate

class EntityDomainMapperTest {

    @Test
    fun averagePriceEntityRoundTripPreservesBusinessFields() {
        val surveyWeek = SurveyWeek(LocalDate.parse("2026-06-07"), LocalDate.parse("2026-06-13"))
        val surveyWeekId = DomainId.forSurveyWeek(surveyWeek).value
        val row = AveragePriceRow(
            startDate = surveyWeek.startDate,
            endDate = surveyWeek.endDate,
            state = "SAO PAULO",
            municipality = "CAMPINAS",
            productLabel = "ETANOL HIDRATADO",
            stationCount = 42,
            unit = "R$/l",
            averagePrice = BigDecimal("3.42"),
            standardDeviation = BigDecimal("0.12"),
            minimumPrice = BigDecimal("3.10"),
            maximumPrice = BigDecimal("3.80"),
            variationCoefficient = BigDecimal("3.50"),
        )

        val entity = EntityDomainMapper.toAveragePriceEntity(row, surveyWeekId)
        val domain = EntityDomainMapper.toAveragePrice(entity, surveyWeek)

        assertEquals("SP", entity.state)
        assertEquals(FuelProduct.ETHANOL, domain.fuelProduct)
        assertEquals("CAMPINAS", domain.municipality)
        assertEquals(42, domain.stationCount)
        assertEquals(BigDecimal("3.42"), domain.average?.value)
    }

    @Test
    fun stationPriceEntityRoundTripPreservesAddressAndPrice() {
        val surveyWeek = SurveyWeek(LocalDate.parse("2026-06-07"), LocalDate.parse("2026-06-13"))
        val surveyWeekId = DomainId.forSurveyWeek(surveyWeek).value
        val row = StationPriceRow(
            cnpj = "12.345.678/0001-99",
            legalName = "Example Ltd",
            tradeName = "Example Posto",
            address = "Rua Example",
            number = "100",
            complement = "Sala 1",
            neighborhood = "Centro",
            zipCode = "01001000",
            municipality = "SÃO PAULO",
            stateName = "SAO PAULO",
            brand = "Example",
            productLabel = "GLP",
            unit = "R$/kg",
            price = BigDecimal("95.50"),
            collectedAt = LocalDate.parse("2026-06-10"),
        )

        val entity = EntityDomainMapper.toStationPriceEntity(row, surveyWeekId)
        val domain = EntityDomainMapper.toStationPrice(entity, surveyWeek)

        assertEquals("12345678000199", entity.cnpj)
        assertTrueContains(entity.address, "Rua Example")
        assertTrueContains(entity.address, "100")
        assertEquals(FuelProduct.LPG_P13, domain.fuelProduct)
        assertEquals(BigDecimal("95.50"), domain.price.value)
        assertEquals("SÃO PAULO", domain.station.municipality)
    }

    /** BR-003: the key of a price is the week, the place or station, and the fuel. Its value is not in the key. */
    @Test
    fun aCorrectedPriceKeepsItsKeyAndAnotherWeekHasAnotherOne() {
        val week = "synthetic-week-1"
        val city = AveragePriceRow(
            startDate = LocalDate.parse("2026-06-07"), endDate = LocalDate.parse("2026-06-13"), state = "SAO PAULO",
            municipality = "CAMPINAS", productLabel = "ETANOL HIDRATADO", stationCount = 42, unit = "R$/l",
            averagePrice = BigDecimal("3.42"), standardDeviation = null, minimumPrice = null, maximumPrice = null,
            variationCoefficient = null,
        )
        val station = StationPriceRow(
            cnpj = "12.345.678/0001-99", legalName = null, tradeName = "Example Posto", address = "Rua Example",
            number = null, complement = null, neighborhood = null, zipCode = null, municipality = "CAMPINAS",
            stateName = "SAO PAULO",
            brand = null, productLabel = "ETANOL HIDRATADO", unit = "R$/l", price = BigDecimal("3.50"),
            collectedAt = LocalDate.parse("2026-06-10"),
        )
        val average = EntityDomainMapper.toAveragePriceEntity(city, week)
        val price = EntityDomainMapper.toStationPriceEntity(station, week)

        val correctedCity = city.copy(averagePrice = BigDecimal("3.99"), stationCount = 43)
        assertEquals(average.id, EntityDomainMapper.toAveragePriceEntity(correctedCity, week).id)
        val correctedStation = station.copy(price = BigDecimal("3.89"), tradeName = "Example New Name")
        assertEquals(price.id, EntityDomainMapper.toStationPriceEntity(correctedStation, week).id)

        val otherAverages = listOf(
            EntityDomainMapper.toAveragePriceEntity(city, "synthetic-week-2"),
            EntityDomainMapper.toAveragePriceEntity(city.copy(municipality = "SANTOS"), week),
            EntityDomainMapper.toAveragePriceEntity(city.copy(state = "PARANA"), week),
            EntityDomainMapper.toAveragePriceEntity(city.copy(productLabel = "GASOLINA COMUM"), week),
        )
        assertEquals(5, (otherAverages + average).map { it.id }.toSet().size)
        val otherPrices = listOf(
            EntityDomainMapper.toStationPriceEntity(station, "synthetic-week-2"),
            EntityDomainMapper.toStationPriceEntity(station.copy(cnpj = "12.345.678/0002-70"), week),
            EntityDomainMapper.toStationPriceEntity(station.copy(productLabel = "GASOLINA COMUM"), week),
        )
        assertEquals(4, (otherPrices + price).map { it.id }.toSet().size)
    }

    @Test
    fun surveyWeekEntityMapsToPriceSurveyAggregate() {
        val surveyWeek = SurveyWeek(LocalDate.parse("2026-06-07"), LocalDate.parse("2026-06-13"))
        val entity = EntityDomainMapper.toSurveyWeekEntity(
            surveyWeek = surveyWeek,
            summaryImportedAt = 1_000L,
            stationImportedAt = 2_000L,
        )

        val restored = EntityDomainMapper.toPriceSurvey(entity)

        assertEquals(surveyWeek, restored.surveyWeek)
        assertEquals(1_000L, restored.summaryImportedAt?.toEpochMilli())
        assertEquals(2_000L, restored.stationImportedAt?.toEpochMilli())
    }

    @Test
    fun aWeekWithOnlyItsStationsHasNoAverages() {
        val week = SurveyWeek(LocalDate.parse("2026-06-07"), LocalDate.parse("2026-06-13"))
        val survey = PriceSurvey.create(week).apply { markStationImported(Instant.ofEpochMilli(2_000L)) }

        val restored = EntityDomainMapper.toPriceSurvey(EntityDomainMapper.toSurveyWeekEntity(survey))

        assertEquals(false, restored.hasSummaryData)
        assertEquals(true, restored.hasStationData)
    }

    private fun assertTrueContains(haystack: String, needle: String) {
        assertEquals(true, haystack.contains(needle))
    }
}
