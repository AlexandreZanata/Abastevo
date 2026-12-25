package com.anpfuel.data.parser

import com.anpfuel.data.mapper.WireFuelMapper
import com.anpfuel.domain.rule.FuelProductNormalizationRule
import com.anpfuel.domain.valueobject.FuelProduct
import java.math.BigDecimal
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

/** What the label of a fuel says. */
internal sealed interface FuelLabel {
    data class Known(val fuel: FuelProduct) : FuelLabel

    /** More than one fuel has this name, so it is never guessed. */
    data object Ambiguous : FuelLabel

    /** A name that is in no list. */
    data object New : FuelLabel
}

/** The unit of a fuel and the prices that are possible for it. */
internal data class FuelPriceLimits(val unit: String, val lowest: BigDecimal, val highest: BigDecimal)

/**
 * The names that ANP gives to the columns, fuels and units of the weekly survey. The files are copies of
 * contracts/testdata/anp-source, which the server and the iPhone app read too.
 */
internal object SurveyNames {

    private val layout: JSONObject by lazy { resource("layout-survey-v1.json") }

    private val vocabulary: JSONObject by lazy { resource("vocabulary-v1.json") }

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

    private val fuelLabels: Map<SurveyFileKind, Map<String, FuelLabel>> by lazy {
        perKind { kind ->
            val words = vocabulary.getJSONObject("kinds").getJSONObject(kind.key)
            words.getJSONArray("ambiguous").strings().associateWith { FuelLabel.Ambiguous } +
                spellings(words.getJSONObject("products"))
                    .mapValues { (_, fuel) -> FuelLabel.Known(WireFuelMapper.fromWire(fuel).getOrThrow()) }
        }
    }

    private val units: Map<String, String> by lazy { spellings(vocabulary.getJSONObject("units")) }

    private val priceLimits: Map<FuelProduct, FuelPriceLimits> by lazy {
        val prices = vocabulary.getJSONObject("prices")
        prices.keys().asSequence().associate { fuel ->
            val limits = prices.getJSONObject(fuel)
            WireFuelMapper.fromWire(fuel).getOrThrow() to FuelPriceLimits(
                unit = limits.getString("unit"),
                lowest = BigDecimal.valueOf(limits.getLong("min"), THOUSANDTHS),
                highest = BigDecimal.valueOf(limits.getLong("max"), THOUSANDTHS),
            )
        }
    }

    /** The fuels that ANP publishes. */
    val fuels: Set<FuelProduct> get() = priceLimits.keys

    /** The names of the contract come first; the rule of the app knows the premium gasoline besides. */
    fun fuelOf(kind: SurveyFileKind, label: String): FuelLabel {
        val name = fold(label)
        return fuelLabels.getValue(kind)[name]
            ?: FuelProductNormalizationRule.normalizeOrNull(name)?.let(FuelLabel::Known)
            ?: FuelLabel.New
    }

    /** The unit of a price, such as "R$ / 13 kg", or null for an unknown one. */
    fun unitOf(text: String): String? = units[fold(text).replace("³", "3").replace(" ", "")]

    /** The premium gasoline has no limits of its own, and is a gasoline by the litre. */
    fun priceLimits(fuel: FuelProduct): FuelPriceLimits =
        priceLimits[fuel] ?: priceLimits.getValue(FuelProduct.GASOLINE_PREMIUM)

    private fun spellings(words: JSONObject): Map<String, String> =
        words.keys().asSequence().flatMap { key -> words.getJSONArray(key).strings().map { it to key } }.toMap()

    private fun columnsOf(kind: SurveyFileKind): List<JSONObject> =
        layout.getJSONObject("kinds").getJSONArray(kind.key).let { list -> List(list.length(), list::getJSONObject) }

    private fun <T> perKind(read: (SurveyFileKind) -> T): Map<SurveyFileKind, T> =
        SurveyFileKind.entries.associateWith(read)

    private fun JSONArray.strings(): List<String> = List(length(), ::getString)

    private fun resource(name: String): JSONObject =
        checkNotNull(SurveyNames::class.java.getResourceAsStream("/anp-source/$name")) { "Missing $name" }
            .bufferedReader()
            .use { JSONObject(it.readText()) }

    private const val THOUSANDTHS = 3
    private val ACCENTS = Regex("\\p{Mn}+")
    private val SPACES = Regex("[\\s\\u00A0\\u0085]+")
}
