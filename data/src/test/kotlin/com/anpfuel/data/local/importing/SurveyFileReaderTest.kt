package com.anpfuel.data.local.importing

import com.anpfuel.data.mapper.WireFuelMapper
import com.anpfuel.data.parser.SampleXlsxFiles
import com.anpfuel.data.parser.SharedSurveyCases
import com.anpfuel.data.parser.SharedSurveyCases.Case
import com.anpfuel.data.parser.SurveyFileRefusedException
import com.anpfuel.data.parser.SurveyNames
import com.anpfuel.domain.rule.SurveyFileReviewRule
import com.anpfuel.domain.valueobject.DomainId
import com.anpfuel.domain.valueobject.FuelProduct
import com.anpfuel.domain.valueobject.SurveyWeek
import java.io.File
import java.math.BigDecimal
import org.json.JSONObject
import org.junit.jupiter.api.Assertions.assertArrayEquals
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertThrows
import org.junit.jupiter.api.DynamicTest
import org.junit.jupiter.api.DynamicTest.dynamicTest
import org.junit.jupiter.api.Test
import org.junit.jupiter.api.TestFactory

/** Every reader gives the same rows for the same file, or refuses it for the same reason. */
class SurveyFileReaderTest {

    private val reader = SurveyFileReader()
    private val week = SharedSurveyCases.week
    private val weekId = DomainId.forSurveyWeek(week).value

    @Test
    fun `the app carries an exact copy of the shared words`() {
        val name = "vocabulary-v1.json"
        assertArrayEquals(
            SharedSurveyCases.contract(name).readBytes(),
            File("src/main/resources/anp-source/$name").readBytes(),
            "copy contracts/testdata/anp-source/$name to data/src/main/resources/anp-source",
        )
    }

    @TestFactory
    fun `a station file gives exactly the shared rows, or its reason`(): List<DynamicTest> = each(SharedSurveyCases.stationFiles) { file ->
        val rows = reader.stations(file, week, stored = emptyMap()).map {
            listOf(it.cnpj, it.state, it.fuelProduct, thousandths(it.price), it.collectedAt, it.surveyWeekId)
        }
        assertEquals(
            SharedSurveyCases.stationRows.map {
                listOf(it.getString("cnpj"), it.getString("state"), fuel(it), it.getLong("price_thousandths"), it.getString("collected_on"), weekId)
            },
            rows,
        )
    }

    @TestFactory
    fun `a summary gives exactly the shared averages, or its reason`(): List<DynamicTest> = each(SharedSurveyCases.summaryFiles) { file ->
        val rows = reader.averages(file, week, stored = emptyMap()).map {
            listOf(
                it.state, it.municipality, it.fuelProduct, SurveyNames.unitOf(it.unit.orEmpty()), it.stationCount,
                thousandths(it.avgPrice), thousandths(it.minPrice), thousandths(it.maxPrice), it.surveyWeekId,
            )
        }
        assertEquals(
            SharedSurveyCases.summaryRows.map {
                listOf(
                    it.getString("state"), it.getString("city"), fuel(it), it.getString("unit"), it.getInt("stations"),
                    it.getLong("average_thousandths"), it.getLong("minimum_thousandths"), it.getLong("maximum_thousandths"), weekId,
                )
            },
            rows,
        )
    }

    @Test
    fun `the ordinary files of a week lose no row`() {
        val averages = reader.averages(SampleXlsxFiles.resolve(SampleXlsxFiles.SUMMARY_SAMPLE), week, emptyMap())
        val stations = reader.stations(SampleXlsxFiles.resolve(SampleXlsxFiles.STATION_SAMPLE), week, emptyMap())
        assertEquals(2344, averages.size)
        assertEquals(19676, stations.size)
        assertEquals(averages.size, averages.distinctBy { it.id }.size)
    }

    @Test
    fun `a file asked for another week is refused`() {
        val next = SurveyWeek(week.startDate.plusDays(7), week.endDate.plusDays(7))
        for (read in listOf<() -> Any>(
            { reader.averages(SharedSurveyCases.file("summary-original.xlsx"), next, emptyMap()) },
            { reader.stations(SharedSurveyCases.file("original.xlsx"), next, emptyMap()) },
        )) {
            assertEquals("other-week", assertThrows(SurveyFileRefusedException::class.java) { read() }.reason)
        }
    }

    @Test
    fun `a new fuel holds the file when a known fuel of the last stored week shrank`() {
        val stored = mapOf(FuelProduct.ETHANOL to 100)
        for (read in listOf<() -> Any>(
            { reader.averages(SharedSurveyCases.file("summary-new-fuel.xlsx"), week, stored) },
            { reader.stations(SharedSurveyCases.file("stations-new-fuel.xlsx"), week, stored) },
        )) {
            assertEquals("quarantine-share", assertThrows(SurveyFileRefusedException::class.java) { read() }.reason)
        }
    }

    @TestFactory
    fun `the limits of a file are the shared ones`(): List<DynamicTest> = SharedSurveyCases.limits.map { limit ->
        dynamicTest(limit.toString()) {
            val aside = limit.getJSONObject("set_aside")
            assertEquals(
                limit.optString("hold").ifEmpty { null },
                SurveyFileReviewRule.refusal(
                    kept = limit.getInt("kept"),
                    setAside = aside.keySet().associateWith(aside::getInt),
                    fuelsKeepTheirSize = limit.getBoolean("fuels_keep_size"),
                ),
            )
        }
    }

    @TestFactory
    fun `the known fuels keep their size as in the shared examples`(): List<DynamicTest> = SharedSurveyCases.fuelSizes.map { example ->
        dynamicTest(example.toString()) {
            assertEquals(
                example.getBoolean("keep"),
                SurveyFileReviewRule.fuelsKeepTheirSize(
                    known = SurveyNames.fuels,
                    stored = rowsByFuel(example.getJSONObject("stored")),
                    file = rowsByFuel(example.getJSONObject("file")),
                ),
            )
        }
    }

    private fun each(cases: List<Case>, check: (File) -> Unit): List<DynamicTest> = cases.map { case ->
        dynamicTest(case.name) {
            if (case.hold == null) {
                check(case.file)
            } else {
                assertEquals(case.hold, assertThrows(SurveyFileRefusedException::class.java) { check(case.file) }.reason)
            }
        }
    }

    private fun fuel(row: JSONObject) = WireFuelMapper.fromWire(row.getString("product")).getOrThrow().name

    private fun rowsByFuel(rows: JSONObject) = rows.keySet().associate { WireFuelMapper.fromWire(it).getOrThrow() to rows.getInt(it) }

    private fun thousandths(price: Double?) = BigDecimal(price.toString()).movePointRight(3).longValueExact()
}
