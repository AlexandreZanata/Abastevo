package com.anpfuel.data.local.dao

import androidx.room.Dao
import androidx.room.Insert
import androidx.room.OnConflictStrategy
import androidx.room.Query
import androidx.room.Transaction
import androidx.room.Update
import com.anpfuel.data.local.entity.StationPriceEntity
import com.anpfuel.data.local.model.FuelRowCount

@Dao
interface StationPriceDao {

    /** The row id of each new price, or -1 for one that the week already has. */
    @Insert(onConflict = OnConflictStrategy.IGNORE)
    suspend fun insertMissing(entities: List<StationPriceEntity>): List<Long>

    @Update
    suspend fun updateAll(entities: List<StationPriceEntity>)

    /** BR-003: adds the prices that the week lacks and corrects the ones it has. */
    @Transaction
    suspend fun insertAll(entities: List<StationPriceEntity>) {
        val added = insertMissing(entities)
        updateAll(entities.filterIndexed { at, _ -> added[at] == -1L })
    }

    @Query(
        """
        SELECT * FROM station_price
        WHERE survey_week_id = :surveyWeekId
          AND state = :state
          AND municipality = :municipality
        ORDER BY price ASC
        """,
    )
    suspend fun findByLocationOrderedByPrice(
        surveyWeekId: String,
        state: String,
        municipality: String,
    ): List<StationPriceEntity>

    /** Rows by fuel of the last stored week with such rows, leaving out [surveyWeekId]: the size to compare a new file with. */
    @Query(
        """
        SELECT fuel_product AS fuelProduct, COUNT(*) AS rowCount FROM station_price
        WHERE survey_week_id = (
            SELECT sw.id FROM survey_week sw
            WHERE sw.id != :surveyWeekId
              AND EXISTS (SELECT 1 FROM station_price WHERE survey_week_id = sw.id)
            ORDER BY sw.end_date DESC LIMIT 1
        )
        GROUP BY fuel_product
        """,
    )
    suspend fun countByFuelInLastWeekBeside(surveyWeekId: String): List<FuelRowCount>

    @Query("SELECT COUNT(*) FROM station_price")
    suspend fun count(): Int

    @Query(
        """
        SELECT * FROM station_price
        WHERE survey_week_id = :surveyWeekId
          AND state = :state
          AND municipality IN (:municipalities)
          AND fuel_product = :fuelProduct
        ORDER BY price ASC
        """,
    )
    suspend fun findByLocationAndProduct(
        surveyWeekId: String,
        state: String,
        municipalities: List<String>,
        fuelProduct: String,
    ): List<StationPriceEntity>

    /**
     * Bounded discovery window. An empty [search] matches every row;
     * callers pass LIKE-escaped text so `%`/`_` stay literal. Ordering
     * carries a stable `id` tiebreak so pages never shift or repeat
     * rows; `%` matches anything, hence the match-all fast path.
     */
    @Query(
        """
        SELECT * FROM station_price
        WHERE survey_week_id = :surveyWeekId
          AND state = :state
          AND municipality IN (:municipalities)
          AND fuel_product = :fuelProduct
          AND (:search = '' OR trade_name_search LIKE '%' || :search || '%' ESCAPE '\' COLLATE NOCASE
            OR legal_name_search LIKE '%' || :search || '%' ESCAPE '\' COLLATE NOCASE
            OR brand_search LIKE '%' || :search || '%' ESCAPE '\' COLLATE NOCASE
            OR address_search LIKE '%' || :search || '%' ESCAPE '\' COLLATE NOCASE)
        ORDER BY price ASC, id ASC
        LIMIT :limit OFFSET :offset
        """,
    )
    suspend fun findPageByPrice(
        surveyWeekId: String,
        state: String,
        municipalities: List<String>,
        fuelProduct: String,
        search: String,
        limit: Int,
        offset: Int,
    ): List<StationPriceEntity>

    @Query(
        """
        SELECT * FROM station_price
        WHERE survey_week_id = :surveyWeekId
          AND state = :state
          AND municipality IN (:municipalities)
          AND fuel_product = :fuelProduct
          AND (:search = '' OR trade_name_search LIKE '%' || :search || '%' ESCAPE '\' COLLATE NOCASE
            OR legal_name_search LIKE '%' || :search || '%' ESCAPE '\' COLLATE NOCASE
            OR brand_search LIKE '%' || :search || '%' ESCAPE '\' COLLATE NOCASE
            OR address_search LIKE '%' || :search || '%' ESCAPE '\' COLLATE NOCASE)
        ORDER BY collected_at DESC, price ASC, id ASC
        LIMIT :limit OFFSET :offset
        """,
    )
    suspend fun findPageByRecency(
        surveyWeekId: String,
        state: String,
        municipalities: List<String>,
        fuelProduct: String,
        search: String,
        limit: Int,
        offset: Int,
    ): List<StationPriceEntity>

    @Query(
        """
        SELECT COUNT(*) FROM station_price
        WHERE survey_week_id = :surveyWeekId
          AND state = :state
          AND municipality IN (:municipalities)
          AND fuel_product = :fuelProduct
          AND (:search = '' OR trade_name_search LIKE '%' || :search || '%' ESCAPE '\' COLLATE NOCASE
            OR legal_name_search LIKE '%' || :search || '%' ESCAPE '\' COLLATE NOCASE
            OR brand_search LIKE '%' || :search || '%' ESCAPE '\' COLLATE NOCASE
            OR address_search LIKE '%' || :search || '%' ESCAPE '\' COLLATE NOCASE)
        """,
    )
    suspend fun countPage(
        surveyWeekId: String,
        state: String,
        municipalities: List<String>,
        fuelProduct: String,
        search: String,
    ): Int

    @Query(
        """
        SELECT * FROM station_price
        WHERE survey_week_id = :surveyWeekId
          AND state = :state
          AND municipality IN (:municipalities)
          AND fuel_product = :fuelProduct
          AND cnpj = :cnpjDigits
        LIMIT 1
        """,
    )
    suspend fun findByCnpj(
        surveyWeekId: String,
        state: String,
        municipalities: List<String>,
        fuelProduct: String,
        cnpjDigits: String,
    ): StationPriceEntity?

    @Query(
        """
        SELECT COUNT(*) FROM station_price
        WHERE survey_week_id = :surveyWeekId
          AND state = :state
          AND municipality IN (:municipalities)
        """,
    )
    suspend fun countByLocation(
        surveyWeekId: String,
        state: String,
        municipalities: List<String>,
    ): Int

    @Query("DELETE FROM station_price WHERE survey_week_id IN (:surveyWeekIds)")
    suspend fun deleteBySurveyWeekIds(surveyWeekIds: List<String>)

    @Query("DELETE FROM station_price")
    suspend fun deleteAll()
}
