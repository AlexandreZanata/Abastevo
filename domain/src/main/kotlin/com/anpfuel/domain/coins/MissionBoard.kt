package com.anpfuel.domain.coins

import com.anpfuel.domain.rule.MunicipalitySearchTextNormalizer
import java.time.Instant

/** Missions in the order the app shows them: the hero, then the rows below it. */
data class MissionBoard(
    val hero: CommunityMission?,
    /** The hero may be called the nearest one; otherwise it is only a station of the chosen city. */
    val heroIsNearest: Boolean,
    val rows: List<CommunityMission>,
    /** All of them, hero first, for the map. */
    val all: List<CommunityMission>,
    /** Coins of each mission while the program is on; null too when no visit of this person earns now (B-BR-COIN-09). */
    val coins: Int?,
) {
    companion object {
        const val TAB_ROWS = 3
        val EMPTY = MissionBoard(null, false, emptyList(), emptyList(), null)

        /**
         * Nearest first when the answer has distances, else by name. A station
         * in [sent] got a price from this phone just now and is no mission
         * any more, although the server still needs a moment to know it. The
         * caller also puts the stations there that the person represents. A
         * [room] that is known and closed leaves the missions without an amount.
         */
        fun of(list: MissionList?, sent: Set<String> = emptySet(), rows: Int = TAB_ROWS, room: EarningRoom? = null): MissionBoard {
            if (list == null) return EMPTY
            val ordered = list.missions
                .distinctBy { it.stationId }
                .filter { it.stationId !in sent }
                .sortedWith(
                    compareBy<CommunityMission, Double?>(nullsLast()) { it.distanceMeters }
                        .thenBy { MunicipalitySearchTextNormalizer.normalize(it.stationName) }
                        .thenBy { it.stationId },
                )
            val hero = ordered.firstOrNull()
            val coins = list.coins.takeIf { room == null || room is EarningRoom.Open }
            return MissionBoard(hero, hero?.distanceMeters != null, ordered.drop(1).take(rows), ordered, coins)
        }
    }
}

/** The Comunidade tab. [Today] is the tab without the program, exactly as before it. */
sealed interface CommunityTab {
    data object Today : CommunityTab

    data class WithCoins(
        val program: CoinsProgram,
        /** Its hero is null when no station needs a price: the tab shows the usual invitation. */
        val board: MissionBoard,
        val room: EarningRoom?,
        val exchange: ExchangeCard?,
        val standing: OwnStanding?,
        /** The station guarded for the most days; null hides the row. */
        val guardian: OwnGuardianship?,
    ) : CommunityTab

    companion object {
        fun of(
            program: CoinsProgram,
            missions: MissionList?,
            standing: OwnStanding?,
            now: Instant,
            sent: Set<String> = emptySet(),
            unpaid: Set<String> = emptySet(),
        ): CommunityTab {
            if (!program.isOn) return Today
            // Numbers of another day or week would promise coins that may be gone.
            val wallet = (program as? CoinsProgram.Joined)?.wallet
            val current = wallet?.takeIf { program.lastKnownAt == null }
            val room = current?.let { EarningRoom.of(it, now, unpaid) }
            return WithCoins(
                program = program,
                board = MissionBoard.of(missions, sent + program.ownStationIds, room = room),
                room = room,
                exchange = wallet?.let { ExchangeCard.of(it, now) },
                standing = standing,
                guardian = standing?.guardianOf
                    ?.sortedWith(compareByDescending<OwnGuardianship> { it.days }.thenBy { it.stationName })?.firstOrNull(),
            )
        }
    }
}
