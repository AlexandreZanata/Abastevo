package com.anpfuel.data.parser

import com.anpfuel.data.parser.dto.AveragePriceRow
import java.io.File
import java.math.BigDecimal

/**
 * Streams the averages by city of an ANP weekly summary. The sheet is found by its name, because the one of the
 * capitals has the same columns, and the columns by theirs; a summary whose columns are not certain is refused with
 * [SurveyFileRefusedException] before any row is given.
 */
class WeeklySummarySheetParser {

    fun parse(file: File, emit: (AveragePriceRow) -> Unit) = readSurveyFile(file) { workbook ->
        val sheet = workbook.sheetNames.firstOrNull { SurveyNames.fold(it) == SHEET_NAME }
            ?: throw missingColumn("no sheet $SHEET_NAME")
        val header = SurveyHeader.find(
            kind = SurveyFileKind.SUMMARY,
            rows = workbook.firstRows(sheet, SurveyNames.headerScanRows),
            alsoRequired = setOf("state", "city"), // Only the sheets of larger areas have none.
        ) ?: throw missingColumn("no header with the known names")
        workbook.streamSheet(sheet, SheetParseOptions(firstDataRowNumber = header.rowNumber + 1)) { row ->
            header.toAveragePriceRowOrNull(row, workbook.usesDates1904)?.let(emit)
        }
    }

    fun parseToList(file: File): List<AveragePriceRow> {
        val rows = mutableListOf<AveragePriceRow>()
        parse(file) { rows += it }
        return rows
    }

    private fun SurveyHeader.toAveragePriceRowOrNull(row: SheetRow, date1904: Boolean): AveragePriceRow? {
        val productLabel = cell(row, "product") ?: return null
        val startDate = AnpDateMapper.parseCellValue(cell(row, "first_day"), date1904) ?: return null
        val endDate = AnpDateMapper.parseCellValue(cell(row, "last_day"), date1904) ?: return null
        return AveragePriceRow(
            startDate = startDate,
            endDate = endDate,
            state = cell(row, "state").orEmpty(),
            municipality = cell(row, "city").orEmpty(),
            productLabel = productLabel,
            stationCount = cell(row, "stations")?.toIntOrNull(),
            unit = cell(row, "unit"),
            averagePrice = cell(row, "average")?.let(::BigDecimal),
            standardDeviation = cell(row, "deviation")?.let(::BigDecimal),
            minimumPrice = cell(row, "minimum")?.let(::BigDecimal),
            maximumPrice = cell(row, "maximum")?.let(::BigDecimal),
            variationCoefficient = cell(row, "variation")?.let(::BigDecimal),
        )
    }

    private fun missingColumn(detail: String) =
        SurveyFileRefusedException(SurveyFileRefusedException.MISSING_COLUMN, detail)

    companion object {
        const val SHEET_NAME = "MUNICIPIOS"
    }
}
