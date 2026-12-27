package com.anpfuel.data.parser

import com.anpfuel.data.parser.dto.AveragePriceRow
import java.io.File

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
            if (!header.isBlank(row)) emit(header.toAveragePriceRow(row, workbook.usesDates1904))
        }
    }

    fun parseToList(file: File): List<AveragePriceRow> {
        val rows = mutableListOf<AveragePriceRow>()
        parse(file) { rows += it }
        return rows
    }

    private fun SurveyHeader.toAveragePriceRow(row: SheetRow, date1904: Boolean) = AveragePriceRow(
        startDate = AnpDateMapper.parseCellValue(cell(row, "first_day"), date1904),
        endDate = AnpDateMapper.parseCellValue(cell(row, "last_day"), date1904),
        state = cell(row, "state").orEmpty(),
        municipality = cell(row, "city").orEmpty(),
        productLabel = cell(row, "product").orEmpty(),
        stationCount = SurveyNumber.parse(cell(row, "stations"))?.toInt(),
        unit = cell(row, "unit"),
        averagePrice = SurveyNumber.parse(cell(row, "average")),
        standardDeviation = SurveyNumber.parse(cell(row, "deviation")),
        minimumPrice = SurveyNumber.parse(cell(row, "minimum")),
        maximumPrice = SurveyNumber.parse(cell(row, "maximum")),
        variationCoefficient = SurveyNumber.parse(cell(row, "variation")),
    )

    private fun missingColumn(detail: String) =
        SurveyFileRefusedException(SurveyFileRefusedException.MISSING_COLUMN, detail)

    companion object {
        const val SHEET_NAME = "MUNICIPIOS"
    }
}
