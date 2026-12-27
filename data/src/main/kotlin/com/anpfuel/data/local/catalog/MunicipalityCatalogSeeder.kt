package com.anpfuel.data.local.catalog

import android.content.Context
import androidx.room.withTransaction
import com.anpfuel.data.local.AnpFuelDatabase
import com.anpfuel.data.local.dao.MunicipalityCatalogDao
import com.anpfuel.data.local.fts.MunicipalityFtsIndexer
import com.anpfuel.domain.rule.MunicipalityCatalogCompletenessRule
import dagger.hilt.android.qualifiers.ApplicationContext
import javax.inject.Inject
import javax.inject.Singleton
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.withContext

@Singleton
class MunicipalityCatalogSeeder @Inject constructor(
    @ApplicationContext private val context: Context,
    private val database: AnpFuelDatabase,
    private val municipalityCatalogDao: MunicipalityCatalogDao,
    private val ftsIndexer: MunicipalityFtsIndexer,
) {

    suspend fun seedIfEmpty() {
        if (municipalityCatalogDao.count() > 0) {
            return
        }

        // Looking up the preferred city can start on the main thread during Home startup.
        val entities = withContext(Dispatchers.IO) {
            val json = context.assets.open(IbgeMunicipalityAsset.assetFileName())
                .bufferedReader()
                .use { it.readText() }
            ensureActive()
            IbgeMunicipalityAsset.parse(json).map { it.toEntity() }
        }

        MunicipalityCatalogCompletenessRule.validate(entities.size)

        database.withTransaction {
            // Another importer may have completed the seed while the asset was being parsed.
            if (municipalityCatalogDao.count() > 0) return@withTransaction
            entities.chunked(BATCH_SIZE).forEach { batch ->
                municipalityCatalogDao.insertAll(batch)
            }
            ftsIndexer.syncAfterCatalogChange()
        }
    }

    companion object {
        const val BATCH_SIZE = 500
    }
}
