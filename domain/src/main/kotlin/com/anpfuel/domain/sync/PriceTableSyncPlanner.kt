package com.anpfuel.domain.sync

import com.anpfuel.domain.model.PriceTable
import com.anpfuel.domain.valueobject.PriceTableType
import com.anpfuel.domain.valueobject.SurveyWeek

/**
 * Selects which discovered [PriceTable] files are downloaded (UC-001). A week with only one of its two files gives that
 * one.
 */
object PriceTableSyncPlanner {

    /**
     * B-BR-APP-SURVEY-04 — the newest averages and the newest stations. They are of two weeks while ANP has only one
     * file of the newest one: the week before it still has the other.
     */
    fun selectLatestTables(discovered: List<PriceTable>): List<PriceTable> = PriceTableType.entries.mapNotNull { type ->
        discovered.filter { it.tableType == type }.maxByOrNull { it.surveyWeek.endDate }
    }

    fun selectWeekTables(
        discovered: List<PriceTable>,
        surveyWeek: SurveyWeek,
    ): List<PriceTable> = discovered.filter { it.surveyWeek == surveyWeek }

    fun resolveTablesForSync(
        weekTables: List<PriceTable>,
        syncStationDetail: Boolean,
    ): List<PriceTable> {
        val summary = weekTables.firstOrNull { it.tableType == PriceTableType.WEEKLY_SUMMARY }
        val station = weekTables.firstOrNull { it.tableType == PriceTableType.STATION_DETAIL }
        return listOfNotNull(summary, station.takeIf { syncStationDetail })
    }
}
