package com.anpfuel.data.local.notifications

import com.anpfuel.data.mapper.WireFuelMapper
import com.anpfuel.domain.notification.AppNotification
import com.anpfuel.domain.notification.AppNotificationContent
import com.anpfuel.domain.notification.AppNotificationSource
import com.anpfuel.domain.notification.FuelDrop
import com.anpfuel.domain.valueobject.FuelProduct
import com.anpfuel.domain.valueobject.SurveyWeek
import com.anpfuel.domain.weather.WeatherAlert
import com.anpfuel.domain.weather.WeatherSeverity
import java.time.Instant
import org.json.JSONArray
import org.json.JSONObject

/**
 * Device JSON for notifications (local inbox, account page cache) and the
 * decoder of B-BR-NOTIF-03 server items. Unknown or malformed items decode to
 * null and are skipped, so new server kinds never break the screen.
 */
internal object NotificationJsonCodec {

    private const val MAX_TEXT = 160

    fun encode(items: List<AppNotification>): String = JSONArray().apply { items.forEach { put(encode(it)) } }.toString()

    fun decodeList(raw: String?): List<AppNotification> {
        if (raw.isNullOrBlank()) return emptyList()
        return try {
            val array = JSONArray(raw)
            (0 until array.length()).mapNotNull { decode(array.optJSONObject(it)) }
        } catch (_: Exception) {
            emptyList()
        }
    }

    fun encode(item: AppNotification): JSONObject = JSONObject()
        .put("id", item.id)
        .put("source", item.source.name)
        .put("at", item.createdAtMillis)
        .put("read", item.read)
        .put("content", encodeContent(item.content))

    fun decode(json: JSONObject?): AppNotification? {
        json ?: return null
        return try {
            val content = decodeContent(json.getJSONObject("content")) ?: return null
            AppNotification(
                id = json.getString("id").also { require(it.isNotBlank() && it.length <= 200) },
                source = AppNotificationSource.valueOf(json.getString("source")),
                content = content,
                createdAtMillis = json.getLong("at"),
                read = json.optBoolean("read", false),
            )
        } catch (_: Exception) {
            null
        }
    }

    private fun encodeContent(content: AppNotificationContent): JSONObject = when (content) {
        is AppNotificationContent.ForumReply -> JSONObject().put("k", "forum_reply")
            .put("topic_id", content.topicId).put("topic_title", content.topicTitle).put("author_name", content.authorName)
        is AppNotificationContent.ContributionDecided -> JSONObject().put("k", "contribution")
            .put("station_name", content.stationName).put("fuel", content.fuel?.name ?: JSONObject.NULL)
            .put("validated", content.validated)
        is AppNotificationContent.HelpdeskReply -> JSONObject().put("k", "helpdesk_reply")
            .put("report_id", content.reportId).put("number", content.number).put("subject", content.subject)
        is AppNotificationContent.CityAverageDrop -> JSONObject().put("k", "city_drop")
            .put("municipality", content.municipality).put("state", content.stateAbbreviation)
            .put("previous_week", content.previousWeek?.toJson())
            .put("current_week", content.currentWeek?.toJson())
            .put("drops", JSONArray().apply {
                content.drops.forEach { put(JSONObject().put("fuel", it.fuel.name).put("current", it.currentMilli).put("drop", it.dropMilli)) }
            })
        is AppNotificationContent.VehiclePriceDrop -> JSONObject().put("k", "vehicle_drop")
            .put("vehicle", content.vehicleName).put("price", content.priceFormatted)
        is AppNotificationContent.NewSurveyWeek -> JSONObject().put("k", "new_week")
            .put("start", content.startIso).put("end", content.endIso)
        is AppNotificationContent.WeatherWarning -> JSONObject().put("k", "weather_alert")
            .put("municipality", content.municipality).put("state", content.stateAbbreviation)
            .put("alert_id", content.alert.id).put("event", content.alert.event)
            .put("severity", content.alert.severity.name)
            .put("starts_at", content.alert.startsAt.toString()).put("ends_at", content.alert.endsAt.toString())
            .put("risks", JSONArray(content.alert.risks)).put("instructions", JSONArray(content.alert.instructions))
            .put("source_url", content.alert.sourceUrl)
    }

    private fun JSONObject.texts(key: String): List<String> =
        getJSONArray(key).let { array -> (0 until array.length()).map(array::getString) }

    private fun SurveyWeek.toJson(): JSONObject =
        JSONObject().put("start", startDate.toString()).put("end", endDate.toString())

    private fun JSONObject.surveyWeek(): SurveyWeek = SurveyWeek.fromIsoDates(getString("start"), getString("end"))

    private fun decodeContent(json: JSONObject): AppNotificationContent? = when (json.optString("k")) {
        "forum_reply" -> AppNotificationContent.ForumReply(
            json.getString("topic_id"), json.getString("topic_title").take(MAX_TEXT), json.getString("author_name").take(MAX_TEXT),
        )
        "contribution" -> AppNotificationContent.ContributionDecided(
            json.getString("station_name").take(MAX_TEXT),
            json.optString("fuel").takeIf { it.isNotBlank() && it != "null" }?.let { runCatching { FuelProduct.valueOf(it) }.getOrNull() },
            json.getBoolean("validated"),
        )
        "helpdesk_reply" -> AppNotificationContent.HelpdeskReply(
            json.getString("report_id"), json.getLong("number"), json.getString("subject").take(MAX_TEXT),
        )
        "city_drop" -> {
            val drops = json.getJSONArray("drops")
            val alert = AppNotificationContent.CityAverageDrop(
                json.getString("municipality"), json.getString("state"),
                (0 until drops.length()).map { index ->
                    val drop = drops.getJSONObject(index)
                    FuelDrop(FuelProduct.valueOf(drop.getString("fuel")), drop.getLong("current"), drop.getLong("drop"))
                },
            )
            val previous = json.optJSONObject("previous_week")
            val current = json.optJSONObject("current_week")
            if (previous == null || current == null) alert else try {
                alert.copy(previousWeek = previous.surveyWeek(), currentWeek = current.surveyWeek())
            } catch (_: Exception) {
                // Invalid optional dates must not discard a valid stored price comparison.
                alert
            }
        }
        "vehicle_drop" -> AppNotificationContent.VehiclePriceDrop(json.getString("vehicle"), json.getString("price"))
        "new_week" -> AppNotificationContent.NewSurveyWeek(json.getString("start"), json.getString("end"))
        "weather_alert" -> AppNotificationContent.WeatherWarning(
            alert = WeatherAlert(
                id = json.getString("alert_id"),
                event = json.getString("event"),
                severity = WeatherSeverity.valueOf(json.getString("severity")),
                startsAt = Instant.parse(json.getString("starts_at")),
                endsAt = Instant.parse(json.getString("ends_at")),
                risks = json.texts("risks"),
                instructions = json.texts("instructions"),
                sourceUrl = json.optString("source_url").ifEmpty { null },
            ),
            municipality = json.getString("municipality"),
            stateAbbreviation = json.getString("state"),
        )
        else -> null
    }

    /** One B-BR-NOTIF-03 list item; null for an unknown kind or a malformed payload. */
    fun decodeServerItem(json: JSONObject): AppNotification? = decodeServerItemOrThrow(json)

    private fun decodeServerItemOrThrow(json: JSONObject): AppNotification? = try {
        val id = json.getString("notification_id").also { require(UUID.matches(it)) }
        val payload = json.getJSONObject("payload")
        val content = when (val kind = json.getString("kind")) {
            "forum.reply" -> AppNotificationContent.ForumReply(
                topicId = payload.getString("topic_id").also { require(UUID.matches(it)) },
                topicTitle = payload.getString("topic_title").take(MAX_TEXT),
                authorName = payload.getString("author_name").take(MAX_TEXT),
            )
            "contribution.validated", "contribution.rejected" -> AppNotificationContent.ContributionDecided(
                stationName = payload.getString("station_name").take(MAX_TEXT),
                fuel = WireFuelMapper.fromWire(payload.optString("fuel")).getOrNull(),
                validated = kind == "contribution.validated",
            )
            "helpdesk.reply" -> AppNotificationContent.HelpdeskReply(
                reportId = payload.getString("report_id").also { require(UUID.matches(it)) },
                number = payload.getLong("number").also { require(it > 0) },
                subject = payload.getString("subject").take(MAX_TEXT),
            )
            else -> null
        }
        if (content == null) null else AppNotification(
            id = id,
            source = AppNotificationSource.ACCOUNT,
            content = content,
            createdAtMillis = Instant.parse(json.getString("created_at")).toEpochMilli(),
            read = json.getBoolean("read"),
        )
    } catch (_: Exception) {
        null
    }

    private val UUID = Regex("^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$")
}
