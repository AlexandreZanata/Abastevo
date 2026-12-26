package com.anpfuel.data.parser

import com.anpfuel.application.error.AppError
import com.anpfuel.application.error.AppErrorResolver
import java.io.File
import java.math.BigDecimal
import java.time.LocalDate
import org.json.JSONObject
import org.junit.jupiter.api.Assertions.assertArrayEquals
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertThrows
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.DynamicTest
import org.junit.jupiter.api.DynamicTest.dynamicTest
import org.junit.jupiter.api.Test
import org.junit.jupiter.api.TestFactory

/** A number is read only from the column that carries its name; a file without that certainty gives no row. */
class SurveyColumnsTest {

    private val formReasons = setOf(
        SurveyFileRefusedException.UNREADABLE_FORMAT,
        SurveyFileRefusedException.MISSING_COLUMN,
        SurveyFileRefusedException.AMBIGUOUS_COLUMN,
        SurveyFileRefusedException.SHEETS_DIFFER,
        SurveyFileRefusedException.SUMMARY_FILE,
    )

    @Test
    fun `the app carries an exact copy of the shared names`() {
        val name = "layout-survey-v1.json"
        assertArrayEquals(
            SharedSurveyCases.contract(name).readBytes(),
            File("src/main/resources/anp-source/$name").readBytes(),
            "copy contracts/testdata/anp-source/$name to data/src/main/resources/anp-source",
        )
    }

    @TestFactory
    fun `a station file in another form gives the rows of the original one, or none`(): List<DynamicTest> {
        val original = StationDetailSheetParser().parseToList(SharedSurveyCases.file("original.xlsx"))
        assertEquals(SharedSurveyCases.stationRows.size, original.size)
        assertEquals(LocalDate.parse("2026-06-08"), original.first().collectedAt)
        val otherValues = setOf("text-values.xlsx", "product-spellings.xlsx", "stations-new-fuel.xlsx")
        return SharedSurveyCases.stationFiles
            .filter { it.hold in formReasons || it.hold == null && it.name !in otherValues }
            .map { case ->
                dynamicTest(case.name) {
                    if (case.hold == null) {
                        assertEquals(original, StationDetailSheetParser().parseToList(case.file))
                    } else {
                        assertRefused(case.hold) { StationDetailSheetParser().parse(case.file, it) }
                    }
                }
            }
    }

    @TestFactory
    fun `a summary with moved columns gives the same averages, and one without a needed column gives none`(): List<DynamicTest> {
        val original = WeeklySummarySheetParser().parseToList(SharedSurveyCases.file("summary-original.xlsx"))
        assertEquals(SharedSurveyCases.summaryRows.size, original.size)
        assertEquals(BigDecimal("4.35"), original.first().averagePrice)
        assertEquals(BigDecimal("4.19"), original.first().minimumPrice)
        return SharedSurveyCases.summaryFiles
            .filter { it.hold in formReasons || it.hold == null && it.name != "summary-new-fuel.xlsx" }
            .map { case ->
                dynamicTest(case.name) {
                    if (case.hold == null) {
                        assertEquals(original, WeeklySummarySheetParser().parseToList(case.file))
                    } else {
                        assertRefused(case.hold) { WeeklySummarySheetParser().parse(case.file, it) }
                    }
                }
            }
    }

    @Test
    fun `every known name finds its column, and a second one of a needed column refuses the sheet`() {
        for (kind in SurveyFileKind.entries) {
            val listed = JSONObject(SharedSurveyCases.contract("layout-survey-v1.json").readText())
                .getJSONObject("kinds").getJSONArray(kind.name.lowercase())
            val columns = List(listed.length(), listed::getJSONObject)
            val titles = columns.map { it.getJSONArray("names").getString(0) }
            for ((place, column) in columns.withIndex()) {
                val names = column.getJSONArray("names").let { list -> List(list.length(), list::getString) }
                for (name in names) {
                    val header = titles.toMutableList().also { it[place] = "  " + name.lowercase().replace(" ", "\n ") }
                    val found = checkNotNull(SurveyHeader.find(kind, listOf(SheetRow(7, header))))
                    assertEquals("value $place", found.cell(SheetRow(8, header.indices.map { "value $it" }), column.getString("key")))

                    val twice = listOf(SheetRow(7, header + names.first()))
                    if (column.getBoolean("required")) {
                        val refused = assertThrows(SurveyFileRefusedException::class.java) { SurveyHeader.find(kind, twice) }
                        assertEquals(SurveyFileRefusedException.AMBIGUOUS_COLUMN, refused.reason)
                    } else {
                        val read = checkNotNull(SurveyHeader.find(kind, twice))
                        assertNull(read.cell(SheetRow(8, List(header.size + 1) { "value" }), column.getString("key")))
                    }
                }
            }
        }
    }

    @Test
    fun `a refusal is told as a file that could not be read, not as a lost connection`() {
        val refused = assertThrows(SurveyFileRefusedException::class.java) {
            StationDetailSheetParser().parseToList(SharedSurveyCases.file("format-html.bin"))
        }
        assertEquals(AppError.SyncParseError, AppErrorResolver.fromThrowable(refused))
    }

    private fun assertRefused(reason: String, parse: ((Any) -> Unit) -> Unit) {
        val rows = mutableListOf<Any>()
        val refused = assertThrows(SurveyFileRefusedException::class.java) { parse { rows += it } }
        assertEquals(reason, refused.reason)
        assertTrue(rows.isEmpty())
    }
}
