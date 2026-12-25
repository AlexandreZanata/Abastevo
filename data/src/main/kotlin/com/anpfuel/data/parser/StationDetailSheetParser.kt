package com.anpfuel.data.parser

import com.anpfuel.data.parser.dto.StationPriceRow
import java.io.File

/**
 * Streams the prices of an ANP station file. The columns are found by their names, in every sheet that has them;
 * a file whose columns are not certain is refused with [SurveyFileRefusedException] before any row is given.
 */
class StationDetailSheetParser {

    fun parse(file: File, emit: (StationPriceRow) -> Unit) = readSurveyFile(file) { workbook ->
        for ((name, header) in stationSheets(workbook)) {
            workbook.streamSheet(name, SheetParseOptions(firstDataRowNumber = header.rowNumber + 1)) { row ->
                if (!header.isBlank(row)) emit(header.toStationPriceRow(row, workbook.usesDates1904))
            }
        }
    }

    fun parseToList(file: File): List<StationPriceRow> {
        val rows = mutableListOf<StationPriceRow>()
        parse(file) { rows += it }
        return rows
    }

    /** Beside a sheet of stations, only another sheet of stations matters. */
    private fun stationSheets(workbook: StreamingXlsxParser): List<Pair<String, SurveyHeader>> {
        val refusals = mutableListOf<SurveyFileRefusedException>()
        val found = workbook.sheetNames.mapNotNull { name ->
            try {
                SurveyHeader.find(SurveyFileKind.STATION, workbook.firstRows(name, SurveyNames.headerScanRows))?.let { name to it }
            } catch (refused: SurveyFileRefusedException) {
                refusals += refused
                null
            }
        }
        if (found.isEmpty()) {
            throw FIRST_TOLD.firstNotNullOfOrNull { reason -> refusals.find { it.reason == reason } }
                ?: refusals.firstOrNull()
                ?: SurveyFileRefusedException(SurveyFileRefusedException.MISSING_COLUMN, "no header with the known names")
        }
        val sameColumns = found.all { it.second.sameColumns(found.first().second) }
        if (!sameColumns || refusals.any { it.reason != SurveyFileRefusedException.SUMMARY_FILE }) {
            throw SurveyFileRefusedException(
                SurveyFileRefusedException.SHEETS_DIFFER,
                workbook.sheetNames.take(MAX_SHEETS_SHOWN).joinToString(),
            )
        }
        return found
    }

    private fun SurveyHeader.toStationPriceRow(row: SheetRow, date1904: Boolean) = StationPriceRow(
        cnpj = cell(row, "cnpj").orEmpty(),
        legalName = cell(row, "legal_name"),
        tradeName = cell(row, "trade_name"),
        address = cell(row, "address").orEmpty(),
        number = cell(row, "number"),
        complement = cell(row, "complement"),
        neighborhood = cell(row, "district"),
        zipCode = cell(row, "postal_code"),
        municipality = cell(row, "city").orEmpty(),
        stateName = cell(row, "state").orEmpty(),
        brand = cell(row, "brand"),
        productLabel = cell(row, "product").orEmpty(),
        unit = cell(row, "unit"),
        price = SurveyNumber.parse(cell(row, "price")),
        collectedAt = AnpDateMapper.parseCellValue(cell(row, "collected_on"), date1904),
        collectedMonthFirst = AnpDateMapper.monthFirst(cell(row, "collected_on")),
    )

    private companion object {
        /** Reasons that say more about the file than a missing column does. */
        val FIRST_TOLD = listOf(SurveyFileRefusedException.SUMMARY_FILE, SurveyFileRefusedException.AMBIGUOUS_COLUMN)
        const val MAX_SHEETS_SHOWN = 5
    }
}
