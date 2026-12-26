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

data class ImportResult(
    val surveyWeekId: String,
    val rowsImported: Int,
)

/**
 * Stores a survey file in Room, whole or not at all, with audit logging and FTS sync. A file that [SurveyFileReader]
 * refuses changes nothing: the weeks that are already stored stay as they are.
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
        importAuditLogger.append(
            action = ImportAuditAction.DOWNLOADED,
            detail = "local WEEKLY_SUMMARY file=${file.name}",
        )
        importAuditLogger.append(
            action = ImportAuditAction.IMPORTED,
            detail = "WEEKLY_SUMMARY import started file=${file.name}",
        )

        return try {
            catalogSeeder.seedIfEmpty()

            val weekId = DomainId.forSurveyWeek(surveyWeek).value
            val rows = reader.averages(file, surveyWeek, averagePriceDao.countByFuelInLastWeekBeside(weekId).byFuel())
            database.withTransaction {
                ensureWeek(surveyWeek)
                surveyWeekDao.markSummaryImported(weekId, System.currentTimeMillis())
                rows.chunked(BATCH_SIZE).forEach { averagePriceDao.insertAll(it) }
            }

            aliasMerger.mergeAliasesFromSurveyWeek(weekId)

            importAuditLogger.append(
                action = ImportAuditAction.IMPORTED,
                surveyWeekId = weekId,
                detail = "WEEKLY_SUMMARY imported rows=${rows.size}",
            )
            ImportResult(surveyWeekId = weekId, rowsImported = rows.size)
        } catch (error: Exception) {
            importAuditLogger.append(
                action = ImportAuditAction.FAILED,
                detail = "WEEKLY_SUMMARY import failed: ${error.message}",
            )
            throw error
        }
    }

    /** Stores the station prices of [surveyWeek], the week that the file was downloaded for. */
    suspend fun importStationDetail(file: File, surveyWeek: SurveyWeek): ImportResult {
        val weekId = DomainId.forSurveyWeek(surveyWeek).value
        importAuditLogger.append(
            action = ImportAuditAction.DOWNLOADED,
            surveyWeekId = weekId,
            detail = "local STATION_DETAIL file=${file.name}",
        )
        importAuditLogger.append(
            action = ImportAuditAction.IMPORTED,
            surveyWeekId = weekId,
            detail = "STATION_DETAIL import started file=${file.name}",
        )

        return try {
            val rows = reader.stations(file, surveyWeek, stationPriceDao.countByFuelInLastWeekBeside(weekId).byFuel())
            database.withTransaction {
                ensureWeek(surveyWeek)
                rows.chunked(BATCH_SIZE).forEach { stationPriceDao.insertAll(it) }
                surveyWeekDao.updateStationImportedAt(
                    id = weekId,
                    stationImportedAt = System.currentTimeMillis(),
                )
            }

            importAuditLogger.append(
                action = ImportAuditAction.IMPORTED,
                surveyWeekId = weekId,
                detail = "STATION_DETAIL imported rows=${rows.size}",
            )
            ImportResult(surveyWeekId = weekId, rowsImported = rows.size)
        } catch (error: Exception) {
            importAuditLogger.append(
                action = ImportAuditAction.FAILED,
                surveyWeekId = weekId,
                detail = "STATION_DETAIL import failed: ${error.message}",
            )
            throw error
        }
    }

    /** The two files of a week come in any order, and each may be the only one. */
    private suspend fun ensureWeek(surveyWeek: SurveyWeek) = surveyWeekDao.insert(
        EntityDomainMapper.toSurveyWeekEntity(surveyWeek = surveyWeek, summaryImportedAt = SurveyWeekEntity.NO_SUMMARY),
    )

    private fun List<FuelRowCount>.byFuel(): Map<FuelProduct, Int> = buildMap {
        for (count in this@byFuel) {
            FuelProduct.entries.find { it.name == count.fuelProduct }?.let { put(it, count.rowCount) }
        }
    }

    companion object {
        const val BATCH_SIZE = 1000
    }
}
