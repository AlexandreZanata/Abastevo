package com.anpfuel.application.enterprise.fueling

import com.anpfuel.domain.enterprise.fueling.PublicStationRef

/** Only an explicit, separate public search can reach the station directory.
 * Neither the form nor the organization context is accepted by this port. */
fun interface FuelingDirectory {
    suspend fun search(request: FuelingSearch): FuelingMatches
}

sealed class FuelingSearch {
    class Cities(val query: String) : FuelingSearch()
    class Stations(val city: FuelingCity, val query: String, val cursor: String? = null) : FuelingSearch()
    final override fun toString(): String = "FuelingSearch(redacted)"
}

class FuelingCity(val code: String, val label: String) {
    init { require(code.matches(Regex("[0-9]{7}")) && label.isNotBlank()) }
    override fun toString(): String = "FuelingCity(redacted)"
}

class FuelingStation(val ref: PublicStationRef, val label: String) {
    init { require(label.isNotBlank()) }
    override fun toString(): String = "FuelingStation(redacted)"
}

class FuelingMatches(
    val cities: List<FuelingCity> = emptyList(),
    val stations: List<FuelingStation> = emptyList(),
    val nextCursor: String? = null,
) {
    override fun toString(): String = "FuelingMatches(redacted)"
}
