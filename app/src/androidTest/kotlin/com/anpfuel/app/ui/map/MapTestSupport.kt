package com.anpfuel.app.ui.map

import androidx.test.core.app.ApplicationProvider
import com.anpfuel.application.portable.AuthSessionStore
import com.anpfuel.data.local.map.MapGenerationEntity
import com.anpfuel.data.local.map.MapPackageEntity
import com.anpfuel.data.map.MapPackageStore
import com.anpfuel.domain.portable.PortableAuth

/**
 * MapScreen's production default is a Hilt ViewModel, which a plain `createComposeRule` host cannot
 * provide. Tests that render the shell without the Hilt activity pass this explicit, session-less one.
 */
internal fun testGuidance(): GuidanceViewModel = GuidanceViewModel(
    ApplicationProvider.getApplicationContext(),
    object : AuthSessionStore {
        override fun save(session: PortableAuth.Session) = Unit
        override fun load(): PortableAuth.Session? = null
        override fun clear() = Unit
    },
)

/** No downloaded map and no download to resume. */
internal object NoMapPackages : MapPackageStore {
    override suspend fun insertGeneration(generation: MapGenerationEntity, packages: List<MapPackageEntity>) = Unit
    override suspend fun generation(generation: String): MapGenerationEntity? = null
    override suspend fun activeGeneration(): MapGenerationEntity? = null
    override suspend fun packages(generation: String) = emptyList<MapPackageEntity>()
    override suspend fun updatePackage(
        generation: String, packageId: String, status: String, downloadedBytes: Long,
        etag: String?, error: String?, updatedAtMillis: Long,
    ) = Unit
    override suspend fun activate(generation: String, activatedAtMillis: Long) = Unit
    override suspend fun deleteInactive(generation: String) = Unit
}
