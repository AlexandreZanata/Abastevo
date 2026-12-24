package com.anpfuel.domain.coins

import java.time.Duration
import java.time.Instant
import java.time.LocalDate
import java.time.YearMonth

/** What the phone knew just before a price left and read right after it. */
data class PriceSentFacts(
    val stationId: String,
    /** The program just before the send. */
    val program: CoinsProgram,
    /** The missions just before the send. */
    val missionsBefore: MissionList?,
    /** Location evidence went with the photo receipt (B-BR-COIN-03). */
    val locationSent: Boolean,
    /** The phone's own camera app took the photo, so a person of the team looks at it. */
    val externalCamera: Boolean,
    val goalBefore: CityGoal?,
    val goalAfter: CityGoal?,
    val standingAfter: OwnStanding?,
    val now: Instant,
    /** When the facts of "just before the send" were read; a review may stay open for hours. */
    val readAt: Instant = now,
    /** The server has the price and did not finish its validation, without which there is no visit. */
    val stillValidating: Boolean = false,
    /** Stations of [CoinsWallet.stationsToday] that earn nothing. */
    val unpaid: Set<String> = emptySet(),
) {
    /** Program, missions and goal still tell what was true just before the send. */
    val fresh: Boolean
        get() = Duration.between(readAt, now) in Duration.ZERO..MissionList.VALID && coinDay(readAt) == coinDay(now)

    /** The mission of this station just before the send. */
    val mission: CommunityMission? get() = missionsBefore?.missions?.firstOrNull { it.stationId == stationId }?.takeIf { fresh }
}

/** Why the visit will not earn, known before the server decides. */
enum class NoCoinsYet { NOT_JOINED, NO_LOCATION, OWN_STATION, DAY_FULL, WEEK_FULL, SUSPENDED }

/**
 * The coins line of the "price sent" screen. The server decides about ten
 * minutes later, so an amount appears only when the rules leave no open
 * question that this phone can see.
 */
sealed interface SentCoins {
    data class Pending(val coins: Int) : SentCoins
    data object Checking : SentCoins
    data class None(val why: NoCoinsYet) : SentCoins

    companion object {
        fun of(facts: PriceSentFacts): SentCoins? = when (val program = facts.program) {
            CoinsProgram.Unavailable, is CoinsProgram.Paused -> null
            is CoinsProgram.NotJoined -> None(NoCoinsYet.NOT_JOINED)
            is CoinsProgram.Joined -> when {
                facts.stationId in program.ownStationIds -> None(NoCoinsYet.OWN_STATION)
                !facts.locationSent -> None(NoCoinsYet.NO_LOCATION)
                else -> decide(program, facts)
            }
        }

        private fun decide(program: CoinsProgram.Joined, facts: PriceSentFacts): SentCoins {
            // Limits and missions of an hour or a day ago say nothing about this visit.
            val wallet = program.wallet?.takeIf { program.lastKnownAt == null && facts.fresh } ?: return Checking
            when (EarningRoom.of(wallet, facts.now, facts.unpaid)) {
                EarningRoom.Suspended -> return None(NoCoinsYet.SUSPENDED)
                // A day that only visits still settling fill may have room after all.
                is EarningRoom.DayFull -> return if (wallet.limits.dayVisitsLeft == 0) None(NoCoinsYet.DAY_FULL) else Checking
                is EarningRoom.WeekFull -> return None(NoCoinsYet.WEEK_FULL)
                is EarningRoom.Open -> Unit
            }
            val coins = facts.missionsBefore?.coins ?: return Checking
            val mission = facts.mission ?: return Checking
            // Stations that the server still settles do not count in the limits yet.
            val settling = wallet.settlingStations(facts.now, facts.unpaid)
            val certain = mission.hasPin && mission.surelyNear && !facts.externalCamera && !facts.stillValidating &&
                wallet.limits.weekCoinsLeft >= coins * (settling + 1)
            return if (certain) Pending(coins) else Checking
        }
    }
}

/** A station that just got a price from this phone: what the missions map still says about it. */
data class SentStation(val stationId: String, val coins: SentCoins, val mission: CommunityMission?)

/** The sentence about the city goal; the ring needs a goal read after the send. */
sealed interface SentGoal {
    val goal: CityGoal

    /** This price took the city to half of the goal. */
    data class HalfReached(override val goal: CityGoal) : SentGoal

    /** This price completed the goal. */
    data class Completed(override val goal: CityGoal) : SentGoal
    data class Progress(override val goal: CityGoal) : SentGoal

    companion object {
        /** Credits the person only when the two reads differ by one station and that one crossed the mark. */
        fun of(before: CityGoal?, after: CityGoal?): SentGoal? {
            if (after == null) return null
            val own = before?.takeIf {
                it.city.code == after.city.code && it.goal == after.goal && after.stationsWithPrice - it.stationsWithPrice == 1
            } ?: return Progress(after)
            return when {
                after.reached && !own.reached -> Completed(after)
                after.halfReached && !own.halfReached -> HalfReached(after)
                else -> Progress(after)
            }
        }
    }
}

/** Own visits of the month in the city; [missing] visits reach the count of [nextPlace]. */
data class SentVisits(val month: YearMonth, val visits: Int, val place: Int?, val nextPlace: Int?, val missing: Int?) {
    companion object {
        fun of(standing: OwnStanding?): SentVisits? {
            val visits = standing?.inCity?.visits?.takeIf { it > 0 } ?: return null
            val place = standing.inCity.place
            val above = standing.inCity.visitsOfPlaceAbove?.takeIf { place != null && place > 1 }
            return SentVisits(
                month = standing.month,
                visits = visits,
                place = place,
                nextPlace = above?.let { place!! - 1 },
                // The public code breaks a tie, so from equal counts one more visit is what passes.
                missing = above?.let { (it - visits).coerceAtLeast(1) },
            )
        }
    }
}

data class PriceSentSummary(
    val goal: SentGoal?,
    val coins: SentCoins?,
    val visits: SentVisits?,
    /** Set when the station was a mission; [daysWithoutPrice] null means that it never had a price. */
    val mission: CommunityMission?,
    val daysWithoutPrice: Int?,
    val next: CommunityMission?,
) {
    companion object {
        /** Null while the program is unavailable: the usual feedback stays. */
        fun of(facts: PriceSentFacts, sent: Set<String> = emptySet()): PriceSentSummary? {
            val coins = SentCoins.of(facts) ?: return null
            val mission = facts.mission
            val today: LocalDate = coinDay(facts.now)
            return PriceSentSummary(
                goal = SentGoal.of(facts.goalBefore.takeIf { facts.fresh }, facts.goalAfter),
                coins = coins,
                visits = SentVisits.of(facts.standingAfter),
                mission = mission,
                daysWithoutPrice = mission?.daysWithoutPrice(today),
                next = MissionBoard.of(facts.missionsBefore, sent + facts.stationId + facts.program.ownStationIds).hero,
            )
        }
    }
}
