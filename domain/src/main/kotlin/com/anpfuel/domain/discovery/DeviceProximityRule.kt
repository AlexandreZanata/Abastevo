package com.anpfuel.domain.discovery

import com.anpfuel.domain.community.FeedCity
import com.anpfuel.domain.rule.MunicipalitySearchTextNormalizer
import com.anpfuel.domain.valueobject.BrazilianState

/** Municipality named by a canonical station: IBGE code and UF. */
data class StationMunicipality(val ibgeCode: String, val state: BrazilianState)

/**
 * What one device fix says about where the driver is, read from the nearest
 * canonical stations of a single `/v1/stations/nearby` page. Pure; the fix
 * itself is never kept.
 *
 * - B-BR-LOC-01 [preselectable]: the nearest station with a real map pin no
 *   farther than [PRESELECT_MAX_METERS]. It is a suggestion the contributor
 *   can reject, never a proximity claim or a trust signal.
 * - B-BR-LOC-02 [municipalityOf]: the municipality of the nearest station no
 *   farther than [CITY_MAX_METERS] that names a valid IBGE code and UF. A
 *   station alone in its municipality is passed over when stations at
 *   [STRAY_CONTRADICTION_POSITIONS] positions within
 *   [STRAY_CONTRADICTION_METERS] name another one: its position is wrong.
 */
object DeviceProximityRule {
    /** A driver photographing a board stands at the station; GPS and pin error stay inside this. */
    const val PRESELECT_MAX_METERS = 250.0

    /** The nearest station names the city only while it is reasonably close. */
    const val CITY_MAX_METERS = 15_000.0

    /** Only stations this close to the fix can say that the nearest one is in the wrong city. */
    const val STRAY_CONTRADICTION_METERS = 3_000.0
    const val STRAY_CONTRADICTION_POSITIONS = 3

    /** One bounded lookup serves both rules (the directory accepts 100..15000 m). */
    const val LOOKUP_RADIUS_METERS = 15_000
    const val LOOKUP_LIMIT = 10

    private val IBGE_CODE = Regex("^[0-9]{7}$")

    fun preselectable(stations: List<NearbyServerStation>): NearbyServerStation? =
        stations
            .filter { it.station.hasPin && it.distanceMeters.isFinite() && it.distanceMeters in 0.0..PRESELECT_MAX_METERS }
            .minByOrNull { it.distanceMeters }

    const val PHOTO_RADIUS_METERS = 100.0
    const val PHOTO_ACCURACY_METERS = 50.0

    /** A photo needs a unique station, not just the first result in distance order. */
    data class PhotoChoices(
        val plausible: List<NearbyServerStation>,
        val suggestion: NearbyServerStation?,
    )

    fun photoChoices(stations: List<NearbyServerStation>, accuracyMeters: Double, city: FeedCity?): PhotoChoices {
        val accuracy = accuracyMeters.takeIf { it.isFinite() && it > 0.0 }
        val nearby = stations.filter {
            it.station.hasPin && it.distanceMeters in 0.0..(PRESELECT_MAX_METERS + (accuracy ?: 0.0))
        }.sortedBy { it.distanceMeters }.distinctBy { it.station.stationId }
        val suggestion = accuracy?.takeIf { it <= PHOTO_ACCURACY_METERS }?.let { margin ->
            nearby.singleOrNull { it.distanceMeters <= PHOTO_RADIUS_METERS + margin }?.takeIf {
                city != null && belongsTo(it.station, city) && it.distanceMeters + margin <= PHOTO_RADIUS_METERS
            }
        }
        return PhotoChoices(nearby, suggestion)
    }

    fun belongsTo(station: ServerStation, city: FeedCity): Boolean =
        station.municipalityCode == city.code && city.state.abbreviation.equals(station.state, ignoreCase = true)

    /** Never collapse branches with equivalent names. Preserve proximity ordering within each group. */
    fun photoSearch(nearby: List<NearbyServerStation>, city: FeedCity, query: String): List<ServerStation> {
        val term = MunicipalitySearchTextNormalizer.normalize(query)
        return nearby.map { it.station }.filter { station ->
            belongsTo(station, city) && (term.isBlank() || listOfNotNull(station.displayName, station.legalName).any {
                MunicipalitySearchTextNormalizer.normalize(it).contains(term)
            })
        }
    }

    fun municipalityOf(stations: List<NearbyServerStation>): StationMunicipality? {
        val named = stations
            .filter { it.distanceMeters.isFinite() && it.distanceMeters in 0.0..CITY_MAX_METERS }
            .sortedBy { it.distanceMeters }
            .mapNotNull { candidate -> municipalityNamedBy(candidate.station)?.let { candidate to it } }
        val page = positionsByMunicipality(named)
        val close = positionsByMunicipality(named.filter { (it, _) -> it.distanceMeters <= STRAY_CONTRADICTION_METERS })
        return named.firstOrNull { (_, municipality) ->
            page.getValue(municipality) > 1 ||
                close.none { (other, positions) -> other != municipality && positions >= STRAY_CONTRADICTION_POSITIONS }
        }?.second
    }

    private fun municipalityNamedBy(station: ServerStation): StationMunicipality? {
        val code = station.municipalityCode?.takeIf(IBGE_CODE::matches) ?: return null
        val state = station.state?.let(BrazilianState::fromAbbreviation) ?: return null
        return StationMunicipality(code, state)
    }

    /** Stations on the same coordinates count once; without a pin, each station counts for itself. */
    private fun positionsByMunicipality(
        named: List<Pair<NearbyServerStation, StationMunicipality>>,
    ): Map<StationMunicipality, Int> =
        named.groupBy({ it.second }, { it.first.station }).mapValues { (_, stations) ->
            stations.distinctBy { if (it.hasPin) it.latitude to it.longitude else it.stationId }.size
        }
}
