package com.anpfuel.domain.weather

import java.time.Instant

/** INMET's own three levels, mildest first. */
enum class WeatherSeverity { POTENTIAL_DANGER, DANGER, GREAT_DANGER }

/** One INMET warning for a municipality. Texts are INMET's, in Portuguese. */
data class WeatherAlert(
    val id: String,
    val event: String,
    val severity: WeatherSeverity,
    val startsAt: Instant,
    val endsAt: Instant,
    val risks: List<String>,
    val instructions: List<String>,
    val sourceUrl: String?,
) {
    init {
        require(id.isNotBlank() && event.isNotBlank()) { "a weather alert needs an id and an event" }
        require(endsAt.isAfter(startsAt)) { "a weather alert ends after it starts" }
    }

    fun isOver(now: Instant): Boolean = !endsAt.isAfter(now)
}

/** B-BR-NOTIF-10: which INMET alerts become a new notice on the device. */
object WeatherAlertRule {
    /** Drops the alerts that are over or whose id was already told; the most severe comes first. */
    fun toNotify(alerts: List<WeatherAlert>, knownIds: Set<String>, now: Instant): List<WeatherAlert> =
        alerts.filter { !it.isOver(now) && it.id !in knownIds }
            .distinctBy { it.id }
            .sortedWith(compareByDescending<WeatherAlert> { it.severity }.thenBy { it.startsAt }.thenBy { it.id })
}

/** Current INMET alerts of one municipality, read by its IBGE code. */
fun interface WeatherAlertGateway {
    suspend fun alerts(municipalityCode: String): List<WeatherAlert>
}

/** The person's choice, off until an explicit tap. Turning it on or off also starts or stops the background check. */
interface WeatherAlertSwitch {
    fun isOn(): Boolean
    fun set(on: Boolean)
}
