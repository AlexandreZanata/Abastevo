package com.anpfuel.data.parser

import com.anpfuel.domain.valueobject.SurveyWeek
import java.io.File
import org.json.JSONArray
import org.json.JSONObject

/** The synthetic survey files that every reader of the survey is tested with: contracts/testdata/anp-source/cases. */
internal object SharedSurveyCases {

    data class Case(val name: String, val hold: String?) {
        val file: File get() = file(name)
    }

    private const val DIRECTORY = "../contracts/testdata/anp-source"
    private val shared = json("cases/cases-v1.json")
    private val ofTheApps = json("cases/app-cases-v1.json")

    val week: SurveyWeek = shared.getJSONObject("week")
        .let { SurveyWeek.fromIsoDates(it.getString("first_day"), it.getString("last_day")) }

    val stationFiles: List<Case> = cases(shared, "files") + cases(ofTheApps, "station_files")
    val summaryFiles: List<Case> = cases(ofTheApps, "summary_files")
    val stationRows: List<JSONObject> = shared.getJSONArray("rows").objects()
    val summaryRows: List<JSONObject> = ofTheApps.getJSONArray("summary_rows").objects()
    val limits: List<JSONObject> = ofTheApps.getJSONArray("limits").objects()
    val fuelSizes: List<JSONObject> = ofTheApps.getJSONArray("fuel_sizes").objects()

    fun file(name: String) = File("$DIRECTORY/cases/$name")

    fun contract(name: String) = File("$DIRECTORY/$name")

    private fun cases(index: JSONObject, list: String): List<Case> =
        index.getJSONArray(list).objects().map { Case(it.getString("file"), it.optString("hold").ifEmpty { null }) }

    private fun json(path: String) = JSONObject(File("$DIRECTORY/$path").readText())

    private fun JSONArray.objects(): List<JSONObject> = List(length(), ::getJSONObject)
}
