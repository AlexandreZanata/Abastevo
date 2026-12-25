package com.anpfuel.data.radar

import android.content.Context
import android.content.SharedPreferences
import com.anpfuel.domain.community.FeedCity
import com.anpfuel.domain.map.saved.SavedOwner
import com.anpfuel.domain.radar.AnnouncedReport
import com.anpfuel.domain.radar.PriceRadar
import com.anpfuel.domain.radar.PriceRadarStore
import com.anpfuel.domain.valueobject.BrazilianState
import com.anpfuel.domain.valueobject.FuelProduct
import dagger.hilt.android.qualifiers.ApplicationContext
import java.security.MessageDigest
import java.time.Instant
import java.time.LocalDate
import javax.inject.Inject
import javax.inject.Singleton
import org.json.JSONArray
import org.json.JSONObject

/**
 * B-BR-NOTIF-11 storage: private app preferences, which the backup rules
 * exclude, under a digest of origin and account. Writes are committed, because
 * a notice that was announced and then forgotten would ring again.
 */
@Singleton
class PriceRadarPreferences internal constructor(private val prefs: SharedPreferences) : PriceRadarStore {

    @Inject constructor(@ApplicationContext context: Context) :
        this(context.getSharedPreferences("price-radars", Context.MODE_PRIVATE))

    override fun radars(owner: SavedOwner): List<PriceRadar> = rows(owner, RADARS) { row ->
        val state = requireNotNull(BrazilianState.fromAbbreviation(row.getString("state")))
        PriceRadar(FeedCity(row.getString("ibge"), state, row.getString("city")), FuelProduct.valueOf(row.getString("fuel")), row.getLong("limit"))
    }

    override fun saveRadars(owner: SavedOwner, radars: List<PriceRadar>): Boolean = write(
        owner, RADARS,
        radars.toJson {
            put("ibge", it.city.code).put("state", it.city.state.abbreviation).put("city", it.city.name)
                .put("fuel", it.fuel.name).put("limit", it.limitMilliBrl)
        },
    )

    override fun announcedSurvey(owner: SavedOwner, cityCode: String): LocalDate? =
        runCatching { LocalDate.parse(surveys(owner).getString(cityCode)) }.getOrNull()

    @Synchronized
    override fun rememberSurvey(owner: SavedOwner, cityCode: String, surveyEnd: LocalDate) {
        write(owner, SURVEYS, surveys(owner).put(cityCode, surveyEnd.toString()).toString())
    }

    override fun announcedReports(owner: SavedOwner): List<AnnouncedReport> = rows(owner, REPORTS) { row ->
        AnnouncedReport(row.getString("station"), FuelProduct.valueOf(row.getString("fuel")), row.getLong("price"), Instant.parse(row.getString("at")))
    }

    override fun saveAnnouncedReports(owner: SavedOwner, reports: List<AnnouncedReport>) {
        write(
            owner, REPORTS,
            reports.toJson { put("station", it.stationId).put("fuel", it.fuel.name).put("price", it.amountMilliBrl).put("at", it.at.toString()) },
        )
    }

    override fun erase(owner: SavedOwner) {
        prefs.edit().apply { listOf(RADARS, SURVEYS, REPORTS).forEach { remove(key(owner, it)) } }.commit()
    }

    private fun surveys(owner: SavedOwner): JSONObject =
        runCatching { JSONObject(read(owner, SURVEYS).orEmpty()) }.getOrDefault(JSONObject())

    /** An entry that this version cannot read is skipped and never hides the others. */
    private fun <T : Any> rows(owner: SavedOwner, kind: String, decode: (JSONObject) -> T): List<T> {
        val rows = runCatching { JSONArray(read(owner, kind).orEmpty()) }.getOrNull() ?: return emptyList()
        return (0 until rows.length()).mapNotNull { runCatching { decode(rows.getJSONObject(it)) }.getOrNull() }
    }

    private fun <T> List<T>.toJson(encode: JSONObject.(T) -> Unit): String =
        JSONArray().also { rows -> forEach { rows.put(JSONObject().apply { encode(it) }) } }.toString()

    private fun read(owner: SavedOwner, kind: String): String? = prefs.getString(key(owner, kind), null)

    private fun write(owner: SavedOwner, kind: String, value: String): Boolean =
        prefs.edit().putString(key(owner, kind), value).commit()

    private fun key(owner: SavedOwner, kind: String): String {
        val digest = MessageDigest.getInstance("SHA-256").digest("${owner.origin}\u0000${owner.owner}".toByteArray())
        return digest.joinToString("", postfix = ".$kind") { "%02x".format(it) }
    }

    private companion object {
        const val RADARS = "radars"
        const val SURVEYS = "surveys"
        const val REPORTS = "reports"
    }
}
