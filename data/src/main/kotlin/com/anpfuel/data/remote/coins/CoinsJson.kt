package com.anpfuel.data.remote.coins

import com.anpfuel.domain.coins.AreaStanding
import com.anpfuel.domain.coins.CityGoal
import com.anpfuel.domain.coins.CoinVisit
import com.anpfuel.domain.coins.CoinVisitReason
import com.anpfuel.domain.coins.CoinVisitState
import com.anpfuel.domain.coins.CoinsExchangeReason
import com.anpfuel.domain.coins.CoinsFirstExchange
import com.anpfuel.domain.coins.CoinsLedgerEntry
import com.anpfuel.domain.coins.CoinsLedgerKind
import com.anpfuel.domain.coins.CoinsLedgerPage
import com.anpfuel.domain.coins.CoinsLimits
import com.anpfuel.domain.coins.CoinsMembership
import com.anpfuel.domain.coins.CoinsOffer
import com.anpfuel.domain.coins.CoinsRedemption
import com.anpfuel.domain.coins.CoinsWallet
import com.anpfuel.domain.coins.CommunityMission
import com.anpfuel.domain.coins.MissionList
import com.anpfuel.domain.coins.MonthlyDriver
import com.anpfuel.domain.coins.MonthlyRanking
import com.anpfuel.domain.coins.OwnGuardianship
import com.anpfuel.domain.coins.OwnStanding
import com.anpfuel.domain.coins.StationGuardian
import com.anpfuel.domain.coins.coinDay
import com.anpfuel.domain.community.DriverProfile
import com.anpfuel.domain.community.FeedCity
import java.time.Instant
import java.time.LocalDate
import java.time.OffsetDateTime
import java.time.YearMonth
import org.json.JSONArray
import org.json.JSONObject

/** An answer that this version cannot trust. It names the field and never its value. */
internal class CoinsMalformed(field: String) : IllegalStateException("coins.invalid-$field")

/**
 * Strict decoding of the answers of Abastevo Coins (contracts/openapi/v1.yaml).
 * A field or an enum value of a newer server is accepted: the field is ignored
 * and the value becomes UNKNOWN. A missing or contradictory one refuses the
 * whole answer, by [CoinsMalformed] or by the `require` of the model.
 */
internal object CoinsJson {
    const val MAX_LEDGER = 20
    const val MAX_MISSIONS = 50
    private const val MAX_VISITS = 20
    private const val MAX_OFFERS = 8
    private const val MAX_OWN_STATIONS = 100
    private const val MAX_TITLES = 50
    private val GUARDIAN_DAYS = 3..31

    /** Every real date of the program is inside; a zero date of the server is not. */
    private val DATES = Instant.parse("2020-01-01T00:00:00Z")..Instant.parse("2100-01-01T00:00:00Z")

    fun wallet(root: JSONObject): CoinsWallet = with(root) {
        CoinsWallet(
            enabled = flag("enabled"),
            currentTermsVersion = text("current_terms_version"),
            membership = membership(child("membership")),
            balance = int("balance"),
            pendingCoins = int("pending_coins"),
            limits = with(child("limits")) {
                CoinsLimits(int("day_visits"), int("day_limit"), date("day_resets_at"), int("week_coins"), int("week_limit"), date("week_resets_at"))
            },
            firstExchange = with(child("first_exchange")) {
                CoinsFirstExchange(flag("ready"), date("account_ready_at"), int("visits"), int("visits_needed"), int("days"), int("days_needed"))
            },
            offers = rows("offers", MAX_OFFERS) {
                CoinsOffer(it.text("id"), it.int("coins"), it.int("days"), it.flag("available"), CoinsExchangeReason.fromWire(it.text("reason")))
            },
            premiumUntil = dateOrNull("premium_until"),
            visits = rows("visits", MAX_VISITS, ::visit),
            ownStationIds = ownStations(),
        )
    }

    private fun JSONObject.ownStations(): Set<String> {
        val ids = opt("own_station_ids") as? JSONArray ?: throw CoinsMalformed("own_station_ids")
        if (ids.length() > MAX_OWN_STATIONS) throw CoinsMalformed("own_station_ids")
        return List(ids.length()) { ids.opt(it) as? String ?: throw CoinsMalformed("own_station_ids") }.toSet()
    }

    private fun visit(row: JSONObject): CoinVisit = with(row) {
        val received = date("received_at")
        val release = dateOrNull("release_at")
        if (release != null && release < received) throw CoinsMalformed("release_at")
        CoinVisit(
            id = text("id"), stationId = textOrNull("station_id"), stationName = textOrNull("station_name"), receivedAt = received,
            state = CoinVisitState.fromWire(text("state")), coins = int("coins"), reason = CoinVisitReason.fromWire(textOrNull("reason")),
            inReview = flag("in_review"), releaseAt = release,
        )
    }

    fun membership(row: JSONObject): CoinsMembership = with(row) {
        CoinsMembership(flag("joined"), flag("show_guardian"), flag("suspended"), dateOrNull("suspended_until"))
    }

    /** The sequences fall from below [before]; anything else would repeat or skip a row. */
    fun ledger(root: JSONObject, before: Long?): CoinsLedgerPage {
        val entries = root.rows("items", MAX_LEDGER, ::entry)
        val sequences = listOfNotNull(before) + entries.map { it.sequence }
        if (sequences.zipWithNext().any { (newer, older) -> older >= newer }) throw CoinsMalformed("sequence")
        val next = if (root.isNull("next_before")) null else root.long("next_before")
        if (next != null && next != entries.lastOrNull()?.sequence) throw CoinsMalformed("next_before")
        return CoinsLedgerPage(entries, next)
    }

    private fun entry(row: JSONObject): CoinsLedgerEntry = with(row) {
        val kind = CoinsLedgerKind.fromWire(text("kind"))
        val coins = signed("coins")
        val possible = when (kind) {
            CoinsLedgerKind.EARN -> coins > 0
            CoinsLedgerKind.REDEEM, CoinsLedgerKind.REVERSAL -> coins < 0
            CoinsLedgerKind.UNKNOWN -> true
        }
        if (!possible) throw CoinsMalformed("coins")
        CoinsLedgerEntry(long("sequence"), kind, coins, int("balance_after"), textOrNull("visit_id"), dateOrNull("premium_until"), date("at"))
    }

    /** Only the result of exactly this exchange counts as its success. */
    fun redemption(root: JSONObject, offerId: String, operationId: String): CoinsRedemption = with(root) {
        if (text("operation_id") != operationId || child("offer").text("id") != offerId) throw CoinsMalformed("operation")
        val until = date("premium_until")
        if (until <= date("redeemed_at")) throw CoinsMalformed("premium_until")
        CoinsRedemption(int("balance"), until)
    }

    /** [near] tells whether the request had a position: then, and only then, every station has a distance. */
    fun missions(root: JSONObject, near: Boolean): MissionList {
        val today = coinDay(root.date("generated_at"))
        val missions = root.rows("items", MAX_MISSIONS) { row ->
            val pin = if (row.isNull("coordinates")) null else row.child("coordinates")
            val distance = if (row.isNull("distance_m")) null else row.decimal("distance_m")
            val last = row.textOrNull("last_price_day")?.let(LocalDate::parse)
            val point = pin?.let { it.decimal("lat") to it.decimal("lon") }
            if (point != null && (point.first !in -90.0..90.0 || point.second !in -180.0..180.0)) throw CoinsMalformed("coordinates")
            if ((distance != null) != near) throw CoinsMalformed("distance_m")
            if (last != null && last > today) throw CoinsMalformed("last_price_day")
            CommunityMission(row.text("station_id"), row.text("station_name"), point?.first, point?.second, distance, last)
        }
        return MissionList(if (root.isNull("coins")) null else root.int("coins"), missions)
    }

    /** Null for a city without an active station, which the server answers with zeros. */
    fun goal(root: JSONObject, city: FeedCity): CityGoal? = with(root) {
        if (text("municipality_code") != city.code || text("state") != city.state.abbreviation) throw CoinsMalformed("city")
        val stations = int("stations")
        val updated = int("updated")
        val goal = int("goal")
        if (updated > stations || goal > stations || (goal == 0) != (stations == 0)) throw CoinsMalformed("goal")
        if (stations == 0) null else CityGoal(city, stations, updated, goal)
    }

    /** The place is the order of the answer. */
    fun ranking(root: JSONObject, limit: Int): MonthlyRanking {
        val rows = root.rows("items", limit) { it }
        return MonthlyRanking(root.month(), rows.mapIndexed { index, row -> row.int("visits").let { MonthlyDriver(index + 1, it, driver(row, it)) } })
    }

    fun guardian(root: JSONObject): StationGuardian? {
        if (!root.has("guardian")) throw CoinsMalformed("guardian")
        if (root.isNull("guardian")) return null
        val row = root.child("guardian")
        return row.guardianDays().let { StationGuardian(driver(row, it), it) }
    }

    /**
     * These reads do not say how many prices the driver sent, so [seen], one
     * price for each visit, is only a floor. The profile read has the number.
     */
    private fun driver(row: JSONObject, seen: Int) =
        DriverProfile(row.text("public_alias"), seen.toLong(), row.flag("has_photo"), row.textOrNull("public_name"))

    fun standing(root: JSONObject): OwnStanding = OwnStanding(
        month = root.month(), inCity = area(root.child("city")), inState = area(root.child("state")), inBrazil = area(root.child("brazil")),
        guardianOf = root.rows("guardian_of", MAX_TITLES) { OwnGuardianship(it.text("station_id"), it.text("station_name"), it.guardianDays()) },
    )

    private fun area(row: JSONObject): AreaStanding {
        val visits = row.int("visits")
        val place = if (row.isNull("place")) null else row.int("place")
        val above = if (row.isNull("visits_above")) null else row.int("visits_above")
        if (place != null && visits == 0) throw CoinsMalformed("place")
        if (above != null && (place == null || place == 1 || above < visits)) throw CoinsMalformed("visits_above")
        return AreaStanding(place, visits, above)
    }

    private fun JSONObject.guardianDays(): Int = int("days").also { if (it !in GUARDIAN_DAYS) throw CoinsMalformed("days") }

    private fun JSONObject.month(): YearMonth = YearMonth.parse(text("month"))

    private fun JSONObject.child(name: String): JSONObject = opt(name) as? JSONObject ?: throw CoinsMalformed(name)

    private fun <T> JSONObject.rows(name: String, limit: Int, read: (JSONObject) -> T): List<T> {
        val rows = opt(name) as? JSONArray ?: throw CoinsMalformed(name)
        if (rows.length() > limit) throw CoinsMalformed(name)
        return List(rows.length()) { read(rows.opt(it) as? JSONObject ?: throw CoinsMalformed(name)) }
    }

    private fun JSONObject.flag(name: String): Boolean = opt(name) as? Boolean ?: throw CoinsMalformed(name)

    private fun JSONObject.text(name: String): String = textOrNull(name) ?: throw CoinsMalformed(name)

    /** Null when the server left it out; an empty text says the same. */
    private fun JSONObject.textOrNull(name: String): String? =
        if (isNull(name)) null else (opt(name) as? String ?: throw CoinsMalformed(name)).takeIf { it.isNotBlank() }

    /** JSON integers only: a text, a fraction or a number out of range is refused. */
    private fun JSONObject.long(name: String): Long = when (val value = opt(name)) {
        is Int -> value.toLong()
        is Long -> value
        else -> throw CoinsMalformed(name)
    }

    private fun JSONObject.signed(name: String): Int =
        long(name).also { if (it !in Int.MIN_VALUE..Int.MAX_VALUE) throw CoinsMalformed(name) }.toInt()

    private fun JSONObject.int(name: String): Int = signed(name).also { if (it < 0) throw CoinsMalformed(name) }

    private fun JSONObject.decimal(name: String): Double =
        (opt(name) as? Number)?.toDouble()?.takeIf { it.isFinite() } ?: throw CoinsMalformed(name)

    private fun JSONObject.date(name: String): Instant =
        OffsetDateTime.parse(text(name)).toInstant().also { if (it !in DATES) throw CoinsMalformed(name) }

    private fun JSONObject.dateOrNull(name: String): Instant? = if (isNull(name)) null else date(name)
}
