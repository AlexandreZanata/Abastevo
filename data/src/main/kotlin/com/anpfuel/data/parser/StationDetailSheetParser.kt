package com.anpfuel.data.parser

import com.anpfuel.data.parser.dto.StationPriceRow
import com.anpfuel.data.remote.AnpBrazilianDateParser
import com.anpfuel.domain.valueobject.SurveyWeek
import java.io.File
import java.math.BigDecimal
import java.time.LocalDate
import java.time.format.DateTimeParseException

/**
 * Streams station-level price rows from ANP station detail files.
 */
class StationDetailSheetParser(
    private val headerRowNumber: Int = DEFAULT_HEADER_ROW_NUMBER,
    private val firstDataRowNumber: Int = DEFAULT_FIRST_DATA_ROW_NUMBER,
) {

    fun parse(file: File, emit: (StationPriceRow) -> Unit) = parse(file, null, emit)

    /** B-BR-WEEK-STATIONS-01. Read metadata and observations in the same pass. */
    internal fun parse(file: File, expectedWeek: SurveyWeek?, emit: (StationPriceRow) -> Unit) {
        StreamingXlsxParser.open(file).use { parser ->
            parser.streamSheet(
                sheetName = SHEET_NAME,
                options = SheetParseOptions(
                    firstDataRowNumber = if (expectedWeek == null) firstDataRowNumber else 1,
                    headerRowNumber = headerRowNumber,
                ),
            ) { row ->
                if (row.rowNumber < firstDataRowNumber) {
                    if (expectedWeek != null) checkPeriod(row.cell(0), expectedWeek)
                    return@streamSheet
                }
                if (row.cells.all { it.isNullOrBlank() }) return@streamSheet
                val collected = collectionDate(row.cell(COL_COLLECTED_AT))
                if (expectedWeek != null && collected != null &&
                    (collected < expectedWeek.startDate || collected > expectedWeek.endDate)
                ) return@streamSheet
                emit(row.toStationPriceRow(collected))
            }
        }
    }

    fun parseToList(file: File): List<StationPriceRow> {
        val rows = mutableListOf<StationPriceRow>()
        parse(file) { rows += it }
        return rows
    }

    private fun checkPeriod(heading: String?, week: SurveyWeek) {
        val text = heading?.trim()?.replace('\u00a0', ' ') ?: return
        val period = PERIOD.matchEntire(text) ?: return
        val start = AnpBrazilianDateParser.parseDate(period.groupValues[1]) ?: return
        val end = AnpBrazilianDateParser.parseDate(period.groupValues[2]) ?: return
        require(start == week.startDate && end == week.endDate) { "Station period differs from the selected week" }
    }

    private fun collectionDate(raw: String?): LocalDate? {
        val value = raw?.trim()?.takeIf { it.isNotEmpty() } ?: return null
        if ('/' in value) return AnpBrazilianDateParser.parseDate(value)
        if (ISO_DATE.matches(value)) {
            return try {
                LocalDate.parse(value)
            } catch (_: DateTimeParseException) {
                null
            }
        }
        val serial = value.toDoubleOrNull() ?: return null
        if (serial.toLong() !in 1L..LAST_EXCEL_DAY) return null
        return AnpDateMapper.toLocalDate(serial)
    }

    private fun SheetRow.toStationPriceRow(collected: LocalDate?): StationPriceRow {
        val streetAddress = cell(COL_ADDRESS).orEmpty()
        return StationPriceRow(
            cnpj = cell(COL_CNPJ).orEmpty(),
            legalName = cell(COL_LEGAL_NAME),
            tradeName = cell(COL_TRADE_NAME),
            address = streetAddress,
            number = cell(COL_NUMBER),
            complement = cell(COL_COMPLEMENT),
            neighborhood = cell(COL_NEIGHBORHOOD),
            zipCode = cell(COL_ZIP_CODE),
            municipality = cell(COL_MUNICIPALITY).orEmpty(),
            stateName = cell(COL_STATE).orEmpty(),
            brand = cell(COL_BRAND),
            productLabel = cell(COL_PRODUCT).orEmpty(),
            unit = cell(COL_UNIT),
            price = cell(COL_PRICE)?.let(::BigDecimal)
                ?: error("Missing price at row $rowNumber"),
            collectedAt = collected,
        )
    }

    private fun SheetRow.cell(index: Int): String? = cells.getOrNull(index)

    companion object {
        const val SHEET_NAME = "POSTOS REVENDEDORES"
        const val DEFAULT_HEADER_ROW_NUMBER = 10
        const val DEFAULT_FIRST_DATA_ROW_NUMBER = 11

        private val PERIOD = Regex(
            """PER[IÍ]ODO\s*:\s*(\d{1,2}/\d{1,2}/\d{4})\s+A\s+(\d{1,2}/\d{1,2}/\d{4})""",
            RegexOption.IGNORE_CASE,
        )
        private val ISO_DATE = Regex("""\d{4}-\d{2}-\d{2}""")
        private const val LAST_EXCEL_DAY = 2_958_465L // 9999-12-31

        private const val COL_CNPJ = 0
        private const val COL_LEGAL_NAME = 1
        private const val COL_TRADE_NAME = 2
        private const val COL_ADDRESS = 3
        private const val COL_NUMBER = 4
        private const val COL_COMPLEMENT = 5
        private const val COL_NEIGHBORHOOD = 6
        private const val COL_ZIP_CODE = 7
        private const val COL_MUNICIPALITY = 8
        private const val COL_STATE = 9
        private const val COL_BRAND = 10
        private const val COL_PRODUCT = 11
        private const val COL_UNIT = 12
        private const val COL_PRICE = 13
        private const val COL_COLLECTED_AT = 14
    }
}
