package com.anpfuel.data.parser

import java.text.Normalizer
import org.json.JSONArray
import org.json.JSONObject

/** The two files that ANP publishes for a week. One word can mean one thing in the summary and nothing in the other. */
enum class SurveyFileKind(internal val key: String) {
    STATION("station"),
    SUMMARY("summary"),
}

/** One known column of a survey file. */
internal data class SurveyColumn(val key: String, val required: Boolean)

/**
 * The names that ANP gives to the columns of the weekly survey. The file is a copy of
 * contracts/testdata/anp-source, which the server and the iPhone app read too.
 */
internal object SurveyNames {

    private val layout: JSONObject by lazy { resource("layout-survey-v1.json") }

    /** How many rows from the top the header may be. */
    val headerScanRows: Int by lazy { layout.getInt("header_scan_rows") }

    private val columns: Map<SurveyFileKind, List<SurveyColumn>> by lazy {
        perKind { kind ->
            columnsOf(kind).map { SurveyColumn(it.getString("key"), it.getBoolean("required")) }
        }
    }

    private val columnKeys: Map<SurveyFileKind, Map<String, String>> by lazy {
        perKind { kind ->
            columnsOf(kind).flatMap { column ->
                column.getJSONArray("names").strings().map { it to column.getString("key") }
            }.toMap()
        }
    }

    fun columns(kind: SurveyFileKind): List<SurveyColumn> = columns.getValue(kind)

    /** The column that a header cell names, or null for a name that is in no list. */
    fun columnKey(kind: SurveyFileKind, title: String): String? = columnKeys.getValue(kind)[fold(title)]

    /** The form in which names are compared: upper case, no accents and one space between words. */
    fun fold(text: String): String =
        Normalizer.normalize(text.uppercase(), Normalizer.Form.NFD)
            .replace(ACCENTS, "")
            .split(SPACES)
            .filter(String::isNotEmpty)
            .joinToString(" ")

    private fun columnsOf(kind: SurveyFileKind): List<JSONObject> =
        layout.getJSONObject("kinds").getJSONArray(kind.key).let { list -> List(list.length(), list::getJSONObject) }

    private fun <T> perKind(read: (SurveyFileKind) -> T): Map<SurveyFileKind, T> =
        SurveyFileKind.entries.associateWith(read)

    private fun JSONArray.strings(): List<String> = List(length(), ::getString)

    private fun resource(name: String): JSONObject =
        checkNotNull(SurveyNames::class.java.getResourceAsStream("/anp-source/$name")) { "Missing $name" }
            .bufferedReader()
            .use { JSONObject(it.readText()) }

    private val ACCENTS = Regex("\\p{Mn}+")
    private val SPACES = Regex("[\\s\\u00A0\\u0085]+")
}
