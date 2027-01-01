package com.anpfuel.domain.enterprise.tracking

/**
 * BR-GPS-016. One volatile anchor per recording period. A break in coverage cannot
 * prove a stop. Compare each accepted report to the anchor, not to its neighbour.
 */
class StationaryGuard(private val hours: Int = DEFAULT_HOURS) {
    init { require(hours in 0..12) }
    private var since: Long? = null
    private var lastElapsed = 0L
    private var latitude = 0
    private var longitude = 0

    fun reset() {
        since = null
        latitude = 0
        longitude = 0
    }

    /** Called only after the sampler accepted the observation, including between heartbeats. */
    fun due(fix: TrackingObservation): Boolean {
        if (hours == 0) return false
        val start = since
        val elapsed = fix.elapsedMillis
        val lat = Math.round(fix.latitude * 1e7).toInt()
        val lon = Math.round(fix.longitude * 1e7).toInt()
        val continuous = elapsed - lastElapsed in 1..TrackingSamplingPolicy.GAP_MILLIS
        lastElapsed = elapsed
        if (start == null || !continuous || TrackingSampler.metres(latitude, longitude, lat, lon) > 200.0) {
            since = elapsed
            latitude = lat
            longitude = lon
            return false
        }
        return elapsed - start >= hours * 3_600_000L
    }

    override fun toString(): String = "StationaryGuard(redacted)"

    companion object { const val DEFAULT_HOURS = 4 }
}
