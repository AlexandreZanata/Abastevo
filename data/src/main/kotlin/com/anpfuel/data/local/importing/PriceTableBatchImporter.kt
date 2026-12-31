package com.anpfuel.data.local.importing

import androidx.room.withTransaction
import com.anpfuel.data.local.AnpFuelDatabase
import com.anpfuel.data.local.catalog.MunicipalityAnpAliasMerger
import com.anpfuel.data.local.catalog.MunicipalityCatalogSeeder
import com.anpfuel.data.local.dao.AveragePriceDao
import com.anpfuel.data.local.dao.StationPriceDao
import com.anpfuel.data.local.dao.SurveyWeekDao
import com.anpfuel.data.local.entity.SurveyWeekEntity
import com.anpfuel.data.local.model.FuelRowCount
import com.anpfuel.data.mapper.EntityDomainMapper
import com.anpfuel.domain.valueobject.DomainId
import com.anpfuel.domain.valueobject.FuelProduct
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
 * B-BR-ANP-LOCAL-01. Reads and judges a survey file outside the write lock, then publishes it in one transaction, whole
 * or not at all. A file that [SurveyFileReader] refuses changes nothing: the weeks that are already stored stay as they
 * are.
 */
class PriceTableBatchImporter(
    private val database: AnpFuelDatabase,
    private val surveyWeekDao: SurveyWeekDao,
    private val averagePriceDao: AveragePriceDao,
    private val stationPriceDao: StationPriceDao,
    private val importAuditLogger: ImportAuditLogger,
    private val catalogSeeder: MunicipalityCatalogSeeder,
    private val aliasMerger: MunicipalityAnpAliasMerger,
    private val reader: SurveyFileReader = SurveyFileReader(),
) {

    /** Stores the averages of [surveyWeek], the week that the file was downloaded for. */
    suspend fun importWeeklySummary(file: File, surveyWeek: SurveyWeek): ImportResult {
        val weekId = DomainId.forSurveyWeek(surveyWeek).value
        return audited("WEEKLY_SUMMARY", weekId) {
            val stored = averagePriceDao.countByFuelInLastWeekBeside(weekId).byFuel()
            val context = currentCoroutineContext()
            val rows = reader.averages(file, surveyWeek, stored, onRow = { context.ensureActive() })
            context.ensureActive()
            catalogSeeder.seedIfEmpty()
            database.withTransaction {
                ensureWeek(surveyWeek)
                surveyWeekDao.markSummaryImported(weekId, System.currentTimeMillis())
                insertBatches(rows.distinctBy { it.id }, averagePriceDao::insertAll)
                aliasMerger.mergeAliasesFromSurveyWeek(weekId)
                complete("WEEKLY_SUMMARY", weekId, rows.size)
            }
        }
    }

    /** Stores the station prices of [surveyWeek], the week that the file was downloaded for. */
    suspend fun importStationDetail(file: File, surveyWeek: SurveyWeek): ImportResult {
        val weekId = DomainId.forSurveyWeek(surveyWeek).value
        return audited("STATION_DETAIL", weekId) {
            val stored = stationPriceDao.countByFuelInLastWeekBeside(weekId).byFuel()
            val context = currentCoroutineContext()
            val rows = reader.stations(file, surveyWeek, stored, onRow = { context.ensureActive() })
            context.ensureActive()
            database.withTransaction {
                ensureWeek(surveyWeek)
                insertBatches(rows.distinctBy { it.id }, stationPriceDao::insertAll)
                surveyWeekDao.updateStationImportedAt(weekId, System.currentTimeMillis())
                complete("STATION_DETAIL", weekId, rows.size)
            }
        }
    }

    /** The two files of a week come in any order, and each may be the only one. The rows need the week to exist. */
    private suspend fun ensureWeek(surveyWeek: SurveyWeek) = surveyWeekDao.insert(
        EntityDomainMapper.toSurveyWeekEntity(surveyWeek = surveyWeek, summaryImportedAt = SurveyWeekEntity.NO_SUMMARY),
    )

    /** [rows] has each key once, the first of the file: a repeated one would pass for a correction. */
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

    private suspend fun audited(kind: String, weekId: String, work: suspend () -> ImportResult): ImportResult {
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

    private fun List<FuelRowCount>.byFuel(): Map<FuelProduct, Int> = buildMap {
        for (count in this@byFuel) {
            FuelProduct.entries.find { it.name == count.fuelProduct }?.let { put(it, count.rowCount) }
        }
    }

    companion object {
        const val BATCH_SIZE = 1000
    }
}
