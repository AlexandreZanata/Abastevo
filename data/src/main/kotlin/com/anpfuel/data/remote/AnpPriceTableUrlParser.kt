package com.anpfuel.data.remote

import com.anpfuel.domain.model.PriceTable
import com.anpfuel.domain.valueobject.DomainId
import com.anpfuel.domain.valueobject.PriceTableType
import com.anpfuel.domain.valueobject.SurveyWeek
import java.util.UUID

/**
 * Parses ANP XLSX URLs and file names into domain [PriceTable] metadata (BR-001, UC-001).
 * Supports the current, legacy and irregular gov.br filename variants.
 */
object AnpPriceTableUrlParser {

    /**
     * Year-month-day ranges with any of the separators ANP has used: ISO
     * (`2026-06-07_2026-06-13`), underscore dates (`2026_11_29-2026_12_05`,
     * the shape since 2026-10-11), mixed (`2026_11_15_2026-11-21`), dotted
     * (`2024.12.22_2024.12.28`) and unpadded days (`2026-08-30-2026-09-5`),
     * plus the duplicate-upload `-1` suffix. Observed names are pinned in
     * `contracts/testdata/anp-source/source-v1.json`.
     */
    private val SEPARATED_DATE_PATTERN = Regex(
        """arquivos-lpc/\d{4}/(resumo[_-]semanal|revendas)[_-]lpc[_-]""" +
            """(\d{4})[-_.](\d{1,2})[-_.](\d{1,2})[-_](\d{4})[-_.](\d{1,2})[-_.](\d{1,2})(?:-\d+)?\.xlsx""",
        RegexOption.IGNORE_CASE,
    )

    private val COMPACT_DATE_PATTERN = Regex(
        """arquivos-lpc/\d{4}/(resumo[_-]semanal|revendas)[_-]lpc[_-](\d{2})(\d{2})(\d{4})-a-(\d{2})(\d{2})(\d{4})\.xlsx""",
        RegexOption.IGNORE_CASE,
    )

    private val LPC_FILE_PATTERN = Regex("""/arquivos-lpc/.+\.xlsx""", RegexOption.IGNORE_CASE)

    /** The words of ANP for each file, the same ones that the server knows. The summary comes first. */
    private val SUMMARY_WORDS = Regex("resumo|m[eé]dios", RegexOption.IGNORE_CASE)
    private val STATION_WORDS = Regex("posto|revend", RegexOption.IGNORE_CASE)

    fun isPriceTableUrl(url: String): Boolean =
        SEPARATED_DATE_PATTERN.containsMatchIn(url) ||
            COMPACT_DATE_PATTERN.containsMatchIn(url) ||
            LPC_FILE_PATTERN.containsMatchIn(url)

    fun toPriceTable(sourceUrl: String): PriceTable? {
        val normalizedUrl = sourceUrl.trim()
        val parsed = parseUrlMetadata(normalizedUrl) ?: return null

        return try {
            val surveyWeek = SurveyWeek.fromIsoDates(parsed.startDate, parsed.endDate).fromSundayToSaturday()
            PriceTable.create(
                id = priceTableId(normalizedUrl),
                surveyWeek = surveyWeek,
                tableType = parsed.tableType,
                sourceUrl = normalizedUrl,
            )
        } catch (_: Exception) {
            null
        }
    }

    /** Which file a link of the listing says it is, by its text and the name of the file; null when it says neither. */
    fun inferTableTypeFromLinkText(linkText: String, sourceUrl: String = ""): PriceTableType? {
        val says = linkText + " " + sourceUrl.substringBefore('?').substringAfterLast('/')
        return when {
            SUMMARY_WORDS.containsMatchIn(says) -> PriceTableType.WEEKLY_SUMMARY
            STATION_WORDS.containsMatchIn(says) -> PriceTableType.STATION_DETAIL
            else -> null
        }
    }

    private fun parseUrlMetadata(sourceUrl: String): ParsedUrlMetadata? {
        SEPARATED_DATE_PATTERN.find(sourceUrl)?.let { match ->
            val tableType = tableTypeFromToken(match.groupValues[1]) ?: return null
            val group = match.groupValues
            return ParsedUrlMetadata(
                tableType = tableType,
                startDate = isoDate(group[2], group[3], group[4]),
                endDate = isoDate(group[5], group[6], group[7]),
            )
        }

        COMPACT_DATE_PATTERN.find(sourceUrl)?.let { match ->
            val tableType = tableTypeFromToken(match.groupValues[1]) ?: return null
            return ParsedUrlMetadata(
                tableType = tableType,
                startDate = "${match.groupValues[4]}-${match.groupValues[3]}-${match.groupValues[2]}",
                endDate = "${match.groupValues[7]}-${match.groupValues[6]}-${match.groupValues[5]}",
            )
        }

        return null
    }

    private fun isoDate(year: String, month: String, day: String): String =
        "$year-${month.padStart(2, '0')}-${day.padStart(2, '0')}"

    private fun tableTypeFromToken(typeToken: String): PriceTableType? =
        when (typeToken.lowercase().replace("-", "_")) {
            "resumo_semanal" -> PriceTableType.WEEKLY_SUMMARY
            "revendas" -> PriceTableType.STATION_DETAIL
            else -> null
        }

    private data class ParsedUrlMetadata(
        val tableType: PriceTableType,
        val startDate: String,
        val endDate: String,
    )

    private fun priceTableId(sourceUrl: String): DomainId =
        DomainId.from(UUID.nameUUIDFromBytes(sourceUrl.toByteArray()).toString())
}
