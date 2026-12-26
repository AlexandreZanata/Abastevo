package com.anpfuel.data.parser

import java.io.File
import java.util.concurrent.CancellationException

/**
 * A file of the weekly survey that is not certain to say what it seems to say. None of its rows may be used, and
 * the prices that are already stored stay. [reason] is a code of contracts/testdata/anp-source.
 */
class SurveyFileRefusedException(val reason: String, detail: String) : IllegalStateException("$reason: $detail") {

    companion object {
        const val UNREADABLE_FORMAT = "unreadable-format"
        const val MISSING_COLUMN = "missing-column"
        const val AMBIGUOUS_COLUMN = "ambiguous-column"
        const val SHEETS_DIFFER = "sheets-differ"
        const val SUMMARY_FILE = "summary-instead-of-stations"
    }
}

/** Reads a downloaded survey file. A page, another format or a damaged workbook is a refusal, never a lost connection. */
internal fun <T> readSurveyFile(file: File, read: (StreamingXlsxParser) -> T): T = try {
    StreamingXlsxParser.open(file).use(read)
} catch (refused: SurveyFileRefusedException) {
    throw refused
} catch (cancelled: CancellationException) {
    throw cancelled
} catch (error: Exception) {
    throw SurveyFileRefusedException(SurveyFileRefusedException.UNREADABLE_FORMAT, error.message ?: error.javaClass.simpleName)
        .apply { addSuppressed(error) }
}
