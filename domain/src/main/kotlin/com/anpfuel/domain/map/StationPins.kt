package com.anpfuel.domain.map

import com.anpfuel.domain.discovery.ServerStation
import com.anpfuel.domain.rule.GeoDistanceRule
import com.anpfuel.domain.valueobject.GeoCoordinates
import java.text.Normalizer
import java.time.LocalDate
import kotlin.math.abs

/** Discovery is either static or server-backed. A failed static query must never disclose the viewport. */
interface StationPinSource {
    val enabled: Boolean
    suspend fun load(query: StationPinQuery): StationPinPage
}

data class StationPinPage(
    val stations: List<ServerStation>,
    val activatedOn: LocalDate,
    val cached: Boolean,
)

data class StationPinQuery(
    val municipalityCode: String,
    val center: GeoCoordinates? = null,
    val radiusMeters: Int = 10_000,
    val search: String = "",
    val limit: Int = 100,
) {
    init {
        require(code.matches(municipalityCode))
        require(limit in 1..100 && radiusMeters in 100..15_000)
    }

    val state: String = requireNotNull(states[municipalityCode.take(2)])

    /** The city picker centers on the best quality tier. A pan may cross city boundaries in this UF. */
    fun select(stations: List<ServerStation>): List<ServerStation> {
        val needle = folded(search)
        val eligible = stations.asSequence().filter { it.state == state && it.hasPin }
            .filter { needle.isBlank() || folded(it.displayName).contains(needle) }
        if (center == null) {
            return eligible.filter { it.municipalityCode == municipalityCode }
                .sortedByDescending { it.locationQuality.pinRank }.take(limit).toList()
        }
        return eligible.filter { abs(checkNotNull(it.latitude) - center.latitude) <= radiusMeters / 110_000.0 }
            .map { station ->
                val point = GeoCoordinates.of(checkNotNull(station.latitude), checkNotNull(station.longitude))
                station to GeoDistanceRule.distanceMeters(center, point)
            }
            .filter { it.second <= radiusMeters }
            .sortedBy { it.second }.take(limit).map { it.first }.toList()
    }

    private fun folded(value: String): String =
        Normalizer.normalize(value.trim(), Normalizer.Form.NFD).replace(marks, "").lowercase()

    private companion object {
        val code = Regex("[0-9]{7}")
        val marks = Regex("\\p{M}+")
        // IBGE's two-digit UF prefix. Only these fixed abbreviations can enter a file name.
        val states = mapOf(
            "11" to "RO", "12" to "AC", "13" to "AM", "14" to "RR", "15" to "PA",
            "16" to "AP", "17" to "TO", "21" to "MA", "22" to "PI", "23" to "CE",
            "24" to "RN", "25" to "PB", "26" to "PE", "27" to "AL", "28" to "SE",
            "29" to "BA", "31" to "MG", "32" to "ES", "33" to "RJ", "35" to "SP",
            "41" to "PR", "42" to "SC", "43" to "RS", "50" to "MS", "51" to "MT",
            "52" to "GO", "53" to "DF",
        )
    }
}
