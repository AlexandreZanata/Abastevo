package com.anpfuel.domain.radar

import com.anpfuel.domain.community.FeedCity
import com.anpfuel.domain.map.saved.SavedOwner
import com.anpfuel.domain.valueobject.FuelProduct
import java.time.LocalDate

/** The radars of each account and what was already told about them. It never leaves the device. */
interface PriceRadarStore {
    fun radars(owner: SavedOwner): List<PriceRadar>
    fun saveRadars(owner: SavedOwner, radars: List<PriceRadar>): Boolean

    /**
     * End of the last ANP survey announced for a city. It stays when the radars of the city are removed:
     * adding one again must not ring twice for the same survey.
     */
    fun announcedSurvey(owner: SavedOwner, cityCode: String): LocalDate?
    fun rememberSurvey(owner: SavedOwner, cityCode: String, surveyEnd: LocalDate)

    fun announcedReports(owner: SavedOwner): List<AnnouncedReport>
    fun saveAnnouncedReports(owner: SavedOwner, reports: List<AnnouncedReport>)

    /** The account was erased: nothing of it stays. */
    fun erase(owner: SavedOwner)
}

interface RadarAccount {
    /** The signed-in account, or null. */
    fun current(): SavedOwner?

    /** Asks the server whether [owner] is still signed in and has the price alerts now. Throws when it cannot be verified. */
    suspend fun permitted(owner: SavedOwner): Boolean
}

/** Reads the latest published ANP survey. Throws when the answer is missing or not usable. */
fun interface CitySurveyReader {
    suspend fun latest(city: FeedCity, fuel: FuelProduct): CityFuelSurvey
}

/** The background check of the radars. */
interface PriceRadarWork {
    /** Keeps the periodic check that may already exist. */
    fun start()
    fun stop()

    /** One check as soon as there is a connection. */
    fun checkSoon()
}
