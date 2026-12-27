package com.anpfuel.data.parser

import com.anpfuel.data.parser.dto.StationPriceRow
import com.anpfuel.domain.valueobject.SurveyWeek
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertThrows
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import org.junit.jupiter.api.io.TempDir
import java.io.File
import java.math.BigDecimal
import java.util.zip.ZipEntry
import java.util.zip.ZipOutputStream

class StationDetailSheetParserTest {

    private val parser = StationDetailSheetParser()

    private val week = SurveyWeek.fromIsoDates("2026-06-07", "2026-06-13")

    @Test
    fun formattedBlanksBetweenAndAfterPricesPreserveEveryObservation(@TempDir dir: File) {
        assertObservations(parser.parseToList(sheetWithBlanks(dir)))
    }

    @Test
    fun formattedBlanksDoNotChangeWhichPricesBelongToTheWeek(@TempDir dir: File) {
        val file = sheetWithBlanks(dir)
        val rows = buildList<StationPriceRow> { parser.parse(file, week) { add(it) } }
        assertObservations(rows)
    }

    private fun assertObservations(rows: List<StationPriceRow>) {
        assertEquals(listOf("GLP", "GASOLINA COMUM"), rows.map { it.productLabel })
        assertEquals(listOf(BigDecimal("91.00"), BigDecimal("5.999")), rows.map { it.price })
        assertEquals(listOf(week.startDate, null), rows.map { it.collectedAt })
    }

    @Test
    fun aPartiallyPopulatedRowWithoutAPriceStillFails(@TempDir dir: File) {
        val file = workbook(dir, """<row r="11"><c r="L11" t="str"><v>GLP</v></c><c r="N11" s="1"/></row>""")
        for (expectedWeek in listOf(null, week)) {
            val failure = assertThrows(IllegalStateException::class.java) {
                parser.parse(file, expectedWeek) { error("A row without a price was emitted") }
            }
            assertEquals("Missing price at row 11", failure.message)
        }
    }

    private fun sheetWithBlanks(dir: File) = workbook(
        dir,
        """
        <row r="6"><c r="A6" t="str"><v>PERÍODO: 07/06/2026 A 13/06/2026</v></c></row>
        <row r="11"><c r="L11" t="str"><v>GLP</v></c><c r="N11"><v>91.00</v></c>
            <c r="O11" t="str"><v>2026-06-07</v></c></row>
        <row r="12"><c r="A12" s="1"/><c r="N12" s="1"/><c r="O12" s="1"/></row>
        <row r="13"><c r="L13" t="str"><v>GASOLINA COMUM</v></c><c r="N13"><v>5.999</v></c></row>
        <row r="14"><c r="A14" t="str"><v>   </v></c><c r="N14" s="1"/></row>
        <row r="15" s="1" customFormat="1"/>
        """,
    )

    private fun workbook(dir: File, rows: String): File {
        val file = File(dir, "synthetic.xlsx")
        val parts = mapOf(
            "xl/workbook.xml" to """<workbook xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">
                <sheets><sheet name="POSTOS REVENDEDORES" r:id="r1"/></sheets></workbook>""",
            "xl/_rels/workbook.xml.rels" to """<Relationships><Relationship Id="r1" Target="worksheets/sheet1.xml"/></Relationships>""",
            "xl/worksheets/sheet1.xml" to """<worksheet><sheetData>$rows</sheetData></worksheet>""",
        )
        ZipOutputStream(file.outputStream()).use { zip ->
            for ((name, xml) in parts) {
                zip.putNextEntry(ZipEntry(name))
                zip.write(xml.toByteArray())
                zip.closeEntry()
            }
        }
        return file
    }

    @Test
    fun parsesStationSheetFromSampleFile() {
        val rows = parser.parseToList(SampleXlsxFiles.resolve(SampleXlsxFiles.STATION_SAMPLE))

        assertTrue(rows.size in 19000..20000, "Expected ~19676 rows but got ${rows.size}")
    }

    @Test
    fun firstDataRowContainsCnpjProductAndPrice() {
        val firstRow = parser.parseToList(SampleXlsxFiles.resolve(SampleXlsxFiles.STATION_SAMPLE)).first()

        assertTrue(firstRow.cnpj.isNotBlank())
        assertEquals("GLP", firstRow.productLabel)
        assertTrue(firstRow.price >= BigDecimal.ZERO)
        assertTrue(firstRow.address.isNotBlank())
    }

    @Test
    fun configurableHeaderSkipsMetadataRows() {
        val customParser = StationDetailSheetParser(
            headerRowNumber = 10,
            firstDataRowNumber = 11,
        )
        val rows = customParser.parseToList(SampleXlsxFiles.resolve(SampleXlsxFiles.STATION_SAMPLE))

        assertTrue(rows.isNotEmpty())
        assertTrue(rows.first().municipality.isNotBlank())
    }
}
