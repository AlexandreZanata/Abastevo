package com.anpfuel.data.local.importing

import androidx.room.withTransaction
import com.anpfuel.data.local.AnpFuelDatabase
import com.anpfuel.data.local.dao.AveragePriceDao
import com.anpfuel.data.local.dao.StationPriceDao
import com.anpfuel.data.local.dao.SurveyWeekDao
import com.anpfuel.data.local.entity.AveragePriceEntity
import com.anpfuel.data.local.entity.StationPriceEntity
import com.anpfuel.data.local.catalog.MunicipalityAnpAliasMerger
import com.anpfuel.data.local.catalog.MunicipalityCatalogSeeder
import com.anpfuel.data.mapper.EntityDomainMapper
import com.anpfuel.data.parser.StationDetailSheetParser
import com.anpfuel.data.parser.WeeklySummarySheetParser
import com.anpfuel.domain.valueobject.DomainId
import com.anpfuel.domain.valueobject.SurveyWeek
import java.io.File
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive

data class ImportResult(
    val surveyWeekId: String,
    val rowsImported: Int,
)

/**
 * B-BR-ANP-LOCAL-01. Parse outside the write lock, then publish each workbook atomically.
 */
class PriceTableBatchImporter(
    private val database: AnpFuelDatabase,
    private val surveyWeekDao: SurveyWeekDao,
    private val averagePriceDao: AveragePriceDao,
    private val stationPriceDao: StationPriceDao,
    private val importAuditLogger: ImportAuditLogger,
    private val catalogSeeder: MunicipalityCatalogSeeder,
    private val aliasMerger: MunicipalityAnpAliasMerger,
    private val summaryParser: WeeklySummarySheetParser = WeeklySummarySheetParser(),
    private val stationParser: StationDetailSheetParser = StationDetailSheetParser(),
) {

    suspend fun importWeeklySummary(
        file: File,
        expectedWeek: SurveyWeek? = null,
    ): ImportResult = audited("WEEKLY_SUMMARY") {
        val rows = ArrayList<AveragePriceEntity>(BATCH_SIZE)
        var week: SurveyWeek? = null
        var id: String? = null
        val context = currentCoroutineContext()
        summaryParser.parse(file) { row ->
            context.ensureActive()
            val period = SurveyWeek(row.startDate, row.endDate)
            if (week == null) {
                require(expectedWeek == null || period == expectedWeek) { "Summary period differs from the selected week" }
                week = period
                id = DomainId.forSurveyWeek(period).value
            }
            require(period == week) { "Summary file mixes survey weeks" }
            rows += EntityDomainMapper.toAveragePriceEntity(row, checkNotNull(id))
        }
        val surveyWeek = requireNotNull(week) { "Summary file contained no data rows" }
        val weekId = checkNotNull(id)
        catalogSeeder.seedIfEmpty()
        database.withTransaction {
            surveyWeekDao.insert(EntityDomainMapper.toSurveyWeekEntity(surveyWeek, System.currentTimeMillis()))
            insertBatches(rows, averagePriceDao::insertAll)
            aliasMerger.mergeAliasesFromSurveyWeek(weekId)
            complete("WEEKLY_SUMMARY", weekId, rows.size)
        }
    }

    suspend fun importStationDetail(file: File, surveyWeekId: String): ImportResult = audited("STATION_DETAIL", surveyWeekId) {
        val summary = requireNotNull(surveyWeekDao.findById(surveyWeekId)) { "Station import requires a summary" }
        val week = SurveyWeek.fromIsoDates(summary.startDate, summary.endDate)
        require(DomainId.forSurveyWeek(week).value == surveyWeekId) { "Station import requires the selected week" }
        val rows = ArrayList<StationPriceEntity>(BATCH_SIZE)
        val context = currentCoroutineContext()
        stationParser.parse(file, week) { row ->
            context.ensureActive()
            rows += EntityDomainMapper.toStationPriceEntity(row, surveyWeekId)
        }
        context.ensureActive()
        require(rows.isNotEmpty()) { "Station file contained no eligible rows" }
        database.withTransaction {
            // The foreign key requires the week to exist for every station row.
            insertBatches(rows, stationPriceDao::insertAll)
            surveyWeekDao.updateStationImportedAt(surveyWeekId, System.currentTimeMillis())
            complete("STATION_DETAIL", surveyWeekId, rows.size)
        }
    }

    private suspend fun <T> insertBatches(rows: List<T>, insert: suspend (List<T>) -> Unit) {
        for (start in rows.indices step BATCH_SIZE) {
            currentCoroutineContext().ensureActive()
            insert(rows.subList(start, minOf(start + BATCH_SIZE, rows.size)))
        }
    }

    private suspend fun complete(kind: String, weekId: String, rows: Int): ImportResult {
        currentCoroutineContext().ensureActive()
        importAuditLogger.append(ImportAuditAction.IMPORTED, weekId, "$kind imported rows=$rows")
        return ImportResult(weekId, rows)
    }

    private suspend fun audited(kind: String, weekId: String? = null, work: suspend () -> ImportResult): ImportResult {
        importAuditLogger.append(ImportAuditAction.DISCOVERED, weekId, "$kind workbook selected")
        importAuditLogger.append(ImportAuditAction.DOWNLOADED, weekId, "$kind workbook ready")
        return try {
            work()
        } catch (cancelled: CancellationException) {
            throw cancelled
        } catch (failure: Exception) {
            // A full database can also refuse the audit. Keep the original cause and no workbook content.
            try {
                importAuditLogger.append(ImportAuditAction.FAILED, weekId, "$kind import failed")
            } catch (auditFailure: Exception) {
                failure.addSuppressed(auditFailure)
            }
            throw failure
        }
    }

    companion object {
        const val BATCH_SIZE = 1000
    }
}
