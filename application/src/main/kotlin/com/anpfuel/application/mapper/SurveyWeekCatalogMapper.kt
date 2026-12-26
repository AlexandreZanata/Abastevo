package com.anpfuel.application.mapper

import com.anpfuel.domain.model.PriceTable
import com.anpfuel.domain.model.SurveyWeekCatalogEntry
import com.anpfuel.domain.valueobject.PriceTableType

object SurveyWeekCatalogMapper {

    fun toPriceTables(entry: SurveyWeekCatalogEntry): List<PriceTable> = listOfNotNull(
        entry.summaryUrl?.let { entry.tableOf(PriceTableType.WEEKLY_SUMMARY, it) },
        entry.stationUrl?.let { entry.tableOf(PriceTableType.STATION_DETAIL, it) },
    )

    private fun SurveyWeekCatalogEntry.tableOf(type: PriceTableType, url: String): PriceTable =
        PriceTable.create(surveyWeek = surveyWeek, tableType = type, sourceUrl = url)
}
