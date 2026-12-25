package com.anpfuel.domain.coins

import com.anpfuel.domain.community.DriverProfile
import com.anpfuel.domain.community.FeedCity
import java.time.Duration
import java.time.LocalDate
import java.time.YearMonth
import java.time.ZoneId
import java.time.temporal.ChronoUnit

/** Coin days, weeks and ranking months follow the clock of Brasília. */
val COINS_ZONE: ZoneId = ZoneId.of("America/Sao_Paulo")

/** Where to look for missions. A position lives only for the request. */
sealed interface MissionQuery {
    class Near(val latitude: Double, val longitude: Double) : MissionQuery {
        init {
            require(latitude.isFinite() && latitude in -90.0..90.0 && longitude.isFinite() && longitude in -180.0..180.0)
        }

        override fun toString() = "Near(private)"
    }

    data class InCity(val city: FeedCity) : MissionQuery
}

/** An active station without a community price in the last 7 days (B-BR-COIN-22). */
data class CommunityMission(
    val stationId: String,
    val stationName: String,
    val latitude: Double?,
    val longitude: Double?,
    /** Only when the request had a position. */
    val distanceMeters: Double?,
    /** Null when the station never had a community price. */
    val lastPriceOn: LocalDate?,
) {
    init {
        require(stationId.isNotBlank() && stationName.isNotBlank())
        require((latitude == null) == (longitude == null))
        require(distanceMeters == null || distanceMeters.isFinite() && distanceMeters >= 0)
    }

    val hasPin: Boolean get() = latitude != null

    /** The server calls a visit from here near whatever the accuracy (B-BR-COIN-03); false when the distance is not known. */
    val surelyNear: Boolean get() = distanceMeters != null && distanceMeters <= CoinsPolicyV1.NEAR_METERS

    /** Whole days since the last price, or null when there never was one. */
    fun daysWithoutPrice(today: LocalDate): Int? =
        lastPriceOn?.let { ChronoUnit.DAYS.between(it, today).coerceIn(0, Int.MAX_VALUE.toLong()).toInt() }
}

/** [coins] is present only while the program is on. */
data class MissionList(val coins: Int?, val missions: List<CommunityMission>) {
    init {
        require(coins == null || coins > 0)
    }

    companion object {
        /** After this another driver may have been at a station of the list. */
        val VALID: Duration = Duration.ofMinutes(10)
    }
}

/** Stations of a city with a validated price in the current coin week (B-BR-COIN-21). */
data class CityGoal(val city: FeedCity, val activeStations: Int, val stationsWithPrice: Int, val goal: Int) {
    init {
        require(activeStations >= 0 && stationsWithPrice >= 0 && goal > 0)
    }

    val fraction: Float get() = (stationsWithPrice.toFloat() / goal).coerceIn(0f, 1f)
    val halfReached: Boolean get() = stationsWithPrice.toLong() * 2 >= goal
    val reached: Boolean get() = stationsWithPrice >= goal
}

/** One public driver of a month. [driver] opens the existing profile, photo and report. */
data class MonthlyDriver(val place: Int, val visits: Int, val driver: DriverProfile) {
    init {
        require(place >= 1 && visits >= 1)
    }
}

data class MonthlyRanking(val month: YearMonth, val drivers: List<MonthlyDriver>) {
    init {
        require(drivers.zipWithNext().all { (a, b) -> a.place < b.place && a.visits >= b.visits })
        require(drivers.distinctBy { it.driver.alias }.size == drivers.size)
    }
}

/**
 * Own month in one area. The place is null without a visit or outside the
 * public ranking, and [visits] is null when the server did not count this area.
 */
data class AreaStanding(val place: Int?, val visits: Int?, val visitsOfPlaceAbove: Int? = null) {
    init {
        require(place == null || place >= 1)
        require(visits == null || visits >= 0)
        require(visitsOfPlaceAbove == null || visitsOfPlaceAbove >= 0)
    }
}

data class OwnGuardianship(val stationId: String, val stationName: String, val days: Int) {
    init {
        require(stationId.isNotBlank() && stationName.isNotBlank() && days >= 1)
    }
}

/** Own month in one city (B-BR-COIN-25). It never names another driver. */
data class OwnStanding(
    val month: YearMonth,
    val inCity: AreaStanding,
    val inState: AreaStanding,
    val inBrazil: AreaStanding,
    val guardianOf: List<OwnGuardianship>,
)

/** The public guardian of a station (B-BR-COIN-24). */
data class StationGuardian(val driver: DriverProfile, val days: Int) {
    init {
        require(days >= 1)
    }
}
