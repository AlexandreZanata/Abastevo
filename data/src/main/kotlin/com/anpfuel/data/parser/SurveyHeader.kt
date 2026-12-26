package com.anpfuel.data.parser

/**
 * The row that names the columns of a sheet. Each column keeps the place where its exact name was found, so a
 * column that moved, a new one or an empty one never changes what a number means.
 */
internal data class SurveyHeader(
    val rowNumber: Int,
    /** Place of each known column, by its key. */
    private val places: Map<String, Int>,
) {
    fun sameColumns(other: SurveyHeader): Boolean = places == other.places

    /** The text of a column, or null when it is empty or the sheet does not have the column. */
    fun cell(row: SheetRow, key: String): String? =
        places[key]?.let(row.cells::getOrNull)?.takeIf(String::isNotBlank)

    fun isBlank(row: SheetRow): Boolean = places.values.all { row.cells.getOrNull(it).isNullOrBlank() }

    companion object {
        /** How many known names make a row a header. Fewer may be a title or a row of data. */
        private const val MIN_NAMES = 3
        private const val MAX_NAMES_SHOWN = 20
        private const val MAX_NAME_LENGTH = 30

        /**
         * Finds the header in the first rows of a sheet. A sheet without one gives null. A header with a needed
         * column that is missing, or that two columns name, refuses the sheet.
         */
        fun find(
            kind: SurveyFileKind,
            rows: List<SheetRow>,
            alsoRequired: Set<String> = emptySet(),
        ): SurveyHeader? {
            var missing: SurveyFileRefusedException? = null
            for (row in rows) {
                try {
                    match(kind, row, alsoRequired)?.let { return it }
                } catch (refused: SurveyFileRefusedException) {
                    if (refused.reason != SurveyFileRefusedException.MISSING_COLUMN) throw refused
                    missing = missing ?: refused // The real header may still come.
                }
            }
            missing?.let { throw it }
            return null
        }

        private fun match(kind: SurveyFileKind, row: SheetRow, alsoRequired: Set<String>): SurveyHeader? {
            val names = row.cells.withIndex().filter { !it.value.isNullOrBlank() }.map { it.index to it.value.orEmpty() }
            if (kind == SurveyFileKind.STATION && isSummary(names.map { it.second })) {
                throw refused(SurveyFileRefusedException.SUMMARY_FILE, "header", names)
            }
            val found = names
                .mapNotNull { (place, name) -> SurveyNames.columnKey(kind, name)?.let { key -> key to place } }
                .groupBy({ it.first }, { it.second })
            if (found.size < MIN_NAMES) return null
            val required = SurveyNames.columns(kind).filter { it.required }.map { it.key } + alsoRequired
            required.firstOrNull { found[it].orEmpty().size > 1 }?.let {
                throw refused(SurveyFileRefusedException.AMBIGUOUS_COLUMN, it, names)
            }
            val missing = required.filterNot(found::containsKey)
            if (missing.isNotEmpty()) {
                throw refused(SurveyFileRefusedException.MISSING_COLUMN, missing.joinToString(), names)
            }
            // An optional column that two columns name is not read.
            return SurveyHeader(row.rowNumber, found.filterValues { it.size == 1 }.mapValues { it.value.single() })
        }

        private fun isSummary(names: List<String>): Boolean {
            val found = names.mapNotNull { SurveyNames.columnKey(SurveyFileKind.SUMMARY, it) }.toSet()
            return SurveyNames.columns(SurveyFileKind.SUMMARY).all { !it.required || it.key in found }
        }

        private fun refused(reason: String, detail: String, names: List<Pair<Int, String>>) = SurveyFileRefusedException(
            reason,
            "$detail; header " + names.take(MAX_NAMES_SHOWN)
                .joinToString(" | ") { SurveyNames.fold(it.second).take(MAX_NAME_LENGTH) },
        )
    }
}
