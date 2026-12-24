package com.anpfuel.domain.coins

import com.anpfuel.domain.community.DriverArea
import java.time.YearMonth

/** One row below the podium. */
data class RankingRow(val entry: MonthlyDriver, val own: Boolean)

/** The person's row when the public list does not reach it. */
data class OwnRankingRow(val place: Int?, val visits: Int?)

/** The monthly ranking as the screen draws it. */
data class RankingBoard(
    val month: YearMonth,
    /** Zero to three drivers, first place first. */
    val podium: List<RankingRow>,
    val rows: List<RankingRow>,
    /** Null when the person is already in the list or has no visit in the month. */
    val ownBelow: OwnRankingRow?,
) {
    val empty: Boolean get() = podium.isEmpty() && ownBelow == null

    companion object {
        const val PODIUM = 3

        /**
         * [ownAlias] marks the own row. Without it the row with the place and
         * the visits of [standing] is the own one.
         */
        fun of(ranking: MonthlyRanking, area: DriverArea, ownAlias: String?, standing: OwnStanding?): RankingBoard {
            val mine = standing?.takeIf { it.month == ranking.month }?.let {
                when (area) {
                    DriverArea.CITY -> it.inCity
                    DriverArea.STATE -> it.inState
                    DriverArea.BRAZIL -> it.inBrazil
                }
            }
            val rows = ranking.drivers.map {
                RankingRow(it, own = if (ownAlias != null) it.driver.alias == ownAlias else it.place == mine?.place && it.visits == mine.visits)
            }
            val lastPlace = ranking.drivers.lastOrNull()?.place ?: 0
            // The two reads are not one instant: a place inside the list never gives a second row.
            val listed = rows.any { it.own } || mine?.place != null && mine.place <= lastPlace
            val hasVisit = mine?.place != null || (mine?.visits ?: 0) > 0
            return RankingBoard(
                month = ranking.month,
                podium = rows.filter { it.entry.place <= PODIUM },
                rows = rows.filter { it.entry.place > PODIUM },
                ownBelow = mine?.takeIf { hasVisit && !listed }?.let { OwnRankingRow(it.place, it.visits) },
            )
        }
    }
}
