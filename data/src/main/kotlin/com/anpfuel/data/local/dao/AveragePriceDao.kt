package com.anpfuel.data.local.dao

import androidx.room.Dao
import androidx.room.Insert
import androidx.room.OnConflictStrategy
import androidx.room.Query
import androidx.room.Transaction
import androidx.room.Update
import com.anpfuel.data.local.entity.AveragePriceEntity
import com.anpfuel.data.local.model.FuelRowCount
import com.anpfuel.data.local.model.MunicipalityLocationAvailabilityRow
import com.anpfuel.data.local.model.MunicipalityLocationRow

@Dao
interface AveragePriceDao {

    /** The row id of each new price, or -1 for one that the week already has. */
    @Insert(onConflict = OnConflictStrategy.IGNORE)
    suspend fun insertMissing(entities: List<AveragePriceEntity>): List<Long>

    @Update
    suspend fun updateAll(entities: List<AveragePriceEntity>)

    /** BR-003: adds the prices that the week lacks and corrects the ones it has. */
    @Transaction
    suspend fun insertAll(entities: List<AveragePriceEntity>) {
        val added = insertMissing(entities)
        updateAll(entities.filterIndexed { at, _ -> added[at] == -1L })
    }

    @Query(
        """
        SELECT * FROM average_price
        WHERE survey_week_id = :surveyWeekId
          AND state = :state
          AND municipality IN (:municipalities)
        """,
    )
    suspend fun findByLocation(
        surveyWeekId: String,
        state: String,
        municipalities: List<String>,
    ): List<AveragePriceEntity>

    /** Rows by fuel of the last stored week with such rows, leaving out [surveyWeekId]: the size to compare a new file with. */
    @Query(
        """
        SELECT fuel_product AS fuelProduct, COUNT(*) AS rowCount FROM average_price
        WHERE survey_week_id = (
            SELECT sw.id FROM survey_week sw
            WHERE sw.id != :surveyWeekId
              AND EXISTS (SELECT 1 FROM average_price WHERE survey_week_id = sw.id)
            ORDER BY sw.end_date DESC LIMIT 1
        )
        GROUP BY fuel_product
        """,
    )
    suspend fun countByFuelInLastWeekBeside(surveyWeekId: String): List<FuelRowCount>

    @Query("SELECT COUNT(*) FROM average_price")
    suspend fun count(): Int

    @Query("SELECT * FROM average_price WHERE survey_week_id = :surveyWeekId LIMIT 1")
    suspend fun findAnyBySurveyWeek(surveyWeekId: String): AveragePriceEntity?

    @Query(
        """
        SELECT ap.* FROM average_price ap
        INNER JOIN survey_week sw ON ap.survey_week_id = sw.id
        WHERE ap.state = :state
          AND ap.municipality IN (:municipalities)
          AND ap.fuel_product = :fuelProduct
        ORDER BY sw.end_date ASC
        """,
    )
    suspend fun findPriceHistory(
        state: String,
        municipalities: List<String>,
        fuelProduct: String,
    ): List<AveragePriceEntity>

    @Query(
        """
        SELECT DISTINCT state FROM average_price
        WHERE survey_week_id = :surveyWeekId
        ORDER BY state ASC
        """,
    )
    suspend fun findDistinctStates(surveyWeekId: String): List<String>

    @Query(
        """
        SELECT DISTINCT municipality FROM average_price
        WHERE survey_week_id = :surveyWeekId AND state = :state
        ORDER BY municipality COLLATE NOCASE ASC
        """,
    )
    suspend fun findDistinctMunicipalities(
        surveyWeekId: String,
        state: String,
    ): List<String>

    @Query(
        """
        SELECT DISTINCT state, municipality FROM average_price
        WHERE survey_week_id = :surveyWeekId
        """,
    )
    suspend fun findDistinctLocationsBySurveyWeek(surveyWeekId: String): List<MunicipalityLocationRow>

    @Query(
        """
        SELECT state AS state, municipality AS municipality,
               MAX(CASE WHEN survey_week_id = :surveyWeekId THEN 1 ELSE 0 END) AS hasWeekData
        FROM average_price
        GROUP BY state, municipality
        """,
    )
    suspend fun findLocationAvailability(surveyWeekId: String): List<MunicipalityLocationAvailabilityRow>

    @Query(
        """
        SELECT DISTINCT state, municipality FROM average_price
        """,
    )
    suspend fun findDistinctLocationsEverImported(): List<MunicipalityLocationRow>

    @Query("DELETE FROM average_price")
    suspend fun deleteAll()
}
