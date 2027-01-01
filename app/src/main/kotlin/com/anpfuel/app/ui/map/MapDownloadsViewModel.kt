package com.anpfuel.app.ui.map

import android.content.Context
import androidx.lifecycle.SavedStateHandle
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import androidx.work.WorkInfo
import androidx.work.WorkManager
import com.anpfuel.data.map.MapDistribution
import com.anpfuel.data.map.MapDistributionConfig
import com.anpfuel.data.map.MapDownloadException
import com.anpfuel.data.map.MapManifestVerifier
import com.anpfuel.application.usecase.map.OfflineMaps
import com.anpfuel.data.map.MapPackageStore
import com.anpfuel.data.map.PACKAGE_FAILED
import com.anpfuel.data.map.PACKAGE_READY
import com.anpfuel.application.usecase.map.VerifiedMapCandidate
import com.anpfuel.data.worker.MapDownloadScheduler
import dagger.hilt.android.lifecycle.HiltViewModel
import dagger.hilt.android.qualifiers.ApplicationContext
import java.io.IOException
import javax.inject.Inject
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Job
import kotlinx.coroutines.async
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

data class MapPackageUi(
    val packageId: String,
    val bytes: Long,
    val downloadedBytes: Long,
    val status: String,
    val error: String?,
)

data class MapDownloadsUi(
    val loading: Boolean = true,
    val missingUrl: Boolean = false,
    val missingKeys: Boolean = false,
    val keysInvalid: Boolean = false,
    val activeGeneration: String? = null,
    val published: Boolean = false,
    val candidateGeneration: String? = null,
    val candidateBytes: Long = 0,
    val downloadedBytes: Long = 0,
    val candidatePackages: List<MapPackageUi> = emptyList(),
    val candidateDependencies: List<String> = emptyList(),
    val downloading: Boolean = false,
    val error: String? = null,
    val retryable: Boolean = false,
    val wifiOnly: Boolean = true,
    val inactiveGenerations: List<String> = emptyList(),
    /** Region to download: the opened city's region, else the build default. */
    val region: MapRegionUi? = null,
    /** No region could be determined (no city opened inside Brazil). */
    val regionUnknown: Boolean = false,
) {
    val unconfigured: Boolean get() = missingUrl || missingKeys || keysInvalid
}

/** Enqueue/cancel seam over WorkManager unique work; faked in unit tests. */
interface MapWorkControl {
    suspend fun enqueue(generation: String, requireUnmetered: Boolean)
    suspend fun awaitSuccess(generation: String): Boolean
    fun cancel(generation: String)
}

class WorkManagerControl @Inject constructor(
    @ApplicationContext private val context: Context,
    private val config: MapDistributionConfig,
) : MapWorkControl {
    override suspend fun enqueue(generation: String, requireUnmetered: Boolean) {
        MapDownloadScheduler.enqueue(WorkManager.getInstance(context), generation, config.baseUrl, requireUnmetered)
    }

    override suspend fun awaitSuccess(generation: String): Boolean {
        val manager = WorkManager.getInstance(context)
        // KEEP may have retained an older request. Follow the actual work, including backoff.
        val jobs = manager.getWorkInfosForUniqueWorkFlow(MapDownloadScheduler.uniqueName(generation)).first()
        val job = jobs.singleOrNull { !it.state.isFinished } ?: jobs.singleOrNull() ?: return false
        val result = if (job.state.isFinished) job else {
            manager.getWorkInfoByIdFlow(job.id).first { it == null || it.state.isFinished }
        }
        return result?.state == WorkInfo.State.SUCCEEDED
    }

    override fun cancel(generation: String) {
        MapDownloadScheduler.cancel(WorkManager.getInstance(context), generation)
    }
}

/**
 * Usable download flow: configured origin -> real envelope -> pinned-key
 * verification -> catalog/dependencies/size -> explicit unique-work download
 * with progress/cancel/retry -> verified activation -> observable state.
 * Missing configuration shows the specific pendency; a network failure is
 * reported as retryable and never as "no package" nor success.
 */
/** What a stored package status means on screen (B-BR-MAP-DL-PROGRESS-01). */
enum class MapPackagePhase { QUEUED, DOWNLOADING, READY, FAILED }

/**
 * Maps the store's package status to its phase. Bound to the store constants,
 * never to literals, so a renamed status cannot silently show a finished
 * package as queued again; unknown values read as queued.
 */
fun mapPackagePhase(status: String): MapPackagePhase = when (status) {
    com.anpfuel.data.map.PACKAGE_DOWNLOADING -> MapPackagePhase.DOWNLOADING
    com.anpfuel.data.map.PACKAGE_READY -> MapPackagePhase.READY
    com.anpfuel.data.map.PACKAGE_FAILED -> MapPackagePhase.FAILED
    else -> MapPackagePhase.QUEUED
}

@HiltViewModel
class MapDownloadsViewModel @Inject constructor(
    private val config: MapDistributionConfig,
    private val distribution: MapDistribution,
    private val repository: OfflineMaps,
    private val store: MapPackageStore,
    private val work: MapWorkControl,
    private val preferences: com.anpfuel.domain.repository.UserPreferencesRepository,
    private val selection: MapRegionSelection = MapRegionSelection(),
    private val savedState: SavedStateHandle = SavedStateHandle(),
) : ViewModel() {
    // Fixed for this screen instance (restored after process death): the
    // region the map resolved for the opened city, else the build default.
    private val regionSlug: String? =
        savedState.get<String>(KEY_REGION) ?: selection.selected.value ?: config.defaultRegion
    private val _ui = MutableStateFlow(MapDownloadsUi(region = regionSlug?.let(::regionUi)))
    val ui: StateFlow<MapDownloadsUi> = _ui.asStateFlow()
    private var pollJob: Job? = null
    private var pendingDownload = regionSlug?.takeIf { config.configured }?.let(selection::consumeDownloadRequest)
    private var mobileDataGeneration: String? = null

    init {
        savedState[KEY_REGION] = regionSlug
        if (pendingDownload != null) {
            checkForUpdate()
        } else {
            refresh()
        }
    }

    fun refresh() {
        if (_ui.value.downloading) return
        pollJob?.cancel()
        if (!config.configured) {
            _ui.update {
                it.copy(
                    loading = false, missingUrl = config.missingUrl,
                    missingKeys = config.missingKeys, keysInvalid = config.keysInvalid,
                )
            }
            return
        }
        viewModelScope.launch {
            _ui.update { it.copy(loading = true, error = null, retryable = false) }
            try {
                val wifiOnly = requiresUnmetered(_ui.value.candidateGeneration)
                val active = store.activeGeneration()
                val published = repository.publishedState()?.complete == true
                val inactive = runCatching { store.inactiveGenerations() }.getOrDefault(emptyList())
                _ui.update {
                    val settled = it.candidateGeneration != null && it.candidateGeneration == active?.generation
                    it.copy(
                        loading = false, missingUrl = false,
                        missingKeys = false, keysInvalid = false, regionUnknown = regionSlug == null,
                        activeGeneration = active?.generation, published = published,
                        wifiOnly = wifiOnly, inactiveGenerations = inactive,
                        // An already-active candidate is current, not an update.
                        candidateGeneration = if (settled) null else it.candidateGeneration,
                        candidatePackages = if (settled) emptyList() else it.candidatePackages,
                        candidateDependencies = if (settled) emptyList() else it.candidateDependencies,
                    )
                }
            } catch (_: Exception) {
                _ui.update { it.copy(loading = false, error = "load-failed", retryable = true) }
            }
        }
    }

    fun checkForUpdate() {
        if (_ui.value.downloading) return
        pollJob?.cancel()
        val region = regionSlug
        if (!config.configured || region == null) {
            refresh()
            return
        }
        val request = pendingDownload
        viewModelScope.launch {
            _ui.update { it.copy(loading = true, error = null, retryable = false) }
            try {
                val envelope = distribution.fetchEnvelope(region).decodeToString()
                // Refuse a manifest of another region before any Room row is written.
                if (MapManifestVerifier.verify(envelope, config.trustedKeys).manifest.regionId != region) {
                    throw MapDownloadException("map-region-mismatch")
                }
                val verified = try {
                    repository.importManifest(envelope, config.trustedKeys)
                } catch (e: MapDownloadException) {
                    if (e.message == "active-generation-reimport") {
                        // Already on this generation: show current state, no fake update.
                        pendingDownload = null
                        refresh()
                        return@launch
                    }
                    throw e
                }
                if (request != null) {
                    pendingDownload = null
                    mobileDataGeneration = verified.manifest.generation.takeIf { request.allowMobileData }
                }
                showCandidate(verified)
                if (request != null) download()
            } catch (e: CancellationException) {
                throw e
            } catch (error: MapDownloadException) {
                pendingDownload = null
                _ui.update { it.copy(loading = false, error = error.message, retryable = false) }
            } catch (_: IOException) {
                _ui.update { it.copy(loading = false, error = "network-offline", retryable = true) }
            } catch (_: Exception) {
                _ui.update { it.copy(loading = false, error = "check-failed", retryable = true) }
            }
        }
    }

    private suspend fun showCandidate(verified: VerifiedMapCandidate) {
        val rows = store.packages(verified.manifest.generation)
        val active = store.activeGeneration()
        val wifiOnly = requiresUnmetered(verified.manifest.generation)
        _ui.update {
            it.copy(
                loading = false,
                candidateGeneration = verified.manifest.generation,
                wifiOnly = wifiOnly,
                candidateBytes = rows.sumOf { row -> row.bytes },
                downloadedBytes = rows.sumOf { row -> row.downloadedBytes },
                candidatePackages = rows.map { row ->
                    MapPackageUi(row.packageId, row.bytes, row.downloadedBytes, row.status, row.error)
                },
                candidateDependencies = verified.manifest.dependencies,
                activeGeneration = active?.generation,
                published = repository.publishedState()?.complete == true,
            )
        }
    }

    fun download() {
        val generation = _ui.value.candidateGeneration ?: return
        if (_ui.value.downloading) return
        pollJob?.cancel()
        _ui.update { it.copy(downloading = true, error = null, retryable = false) }
        pollJob = viewModelScope.launch {
            observeDownloadInner(generation)
        }
    }

    private suspend fun requiresUnmetered(generation: String?): Boolean {
        if (generation != null && generation == mobileDataGeneration) return false
        return try {
            !preferences.getPreferences().allowMapDownloadsOnMobileData
        } catch (e: CancellationException) {
            throw e
        } catch (_: Exception) {
            true
        }
    }

    private suspend fun observeDownloadInner(generation: String) {
        try {
            val wifiOnly = requiresUnmetered(generation)
            _ui.update { it.copy(wifiOnly = wifiOnly) }
            work.enqueue(generation, wifiOnly)
            followActivation(generation)
        } catch (e: CancellationException) {
            throw e
        } catch (_: Exception) {
            _ui.update { it.copy(downloading = false, error = "observe-failed", retryable = true) }
        }
    }

    // B-BR-MAP-DL-ACTIVATION-01. READY describes the transfer, ahead of native publication.
    private suspend fun followActivation(generation: String) = coroutineScope {
        val outcome = async { work.awaitSuccess(generation) }
        try {
            while (true) {
                delay(500)
                val finished = outcome.isCompleted
                val rows = store.packages(generation)
                _ui.update {
                    it.copy(
                        downloadedBytes = rows.sumOf { row -> row.downloadedBytes },
                        candidatePackages = rows.map { row ->
                            MapPackageUi(row.packageId, row.bytes, row.downloadedBytes, row.status, row.error)
                        },
                    )
                }
                val failed = rows.firstOrNull { it.status == PACKAGE_FAILED }
                if (failed != null) {
                    showDownloadFailure(failed.error ?: "download-failed")
                    return@coroutineScope
                }
                val ready = rows.isNotEmpty() && rows.all { it.status == PACKAGE_READY }
                if (!finished && !ready) continue
                // Once all bytes are ready, suspend instead of continuously querying Room.
                if (!outcome.await() || !ready) {
                    val reason = store.packages(generation).firstOrNull { it.status == PACKAGE_FAILED }?.error
                    showDownloadFailure(reason ?: "download-failed")
                    return@coroutineScope
                }
                val published = repository.publishedState()
                if (published?.generation != generation || !published.complete ||
                    store.activeGeneration()?.generation != generation
                ) {
                    showDownloadFailure("activation-pending")
                    return@coroutineScope
                }
                mobileDataGeneration = null
                val wifiOnly = requiresUnmetered(null)
                _ui.update {
                    it.copy(
                        downloading = false, activeGeneration = generation, published = true,
                        wifiOnly = wifiOnly, candidateGeneration = null, candidatePackages = emptyList(),
                        candidateDependencies = emptyList(), error = null, retryable = false,
                    )
                }
                return@coroutineScope
            }
        } finally {
            outcome.cancel()
        }
    }

    private fun showDownloadFailure(error: String) {
        _ui.update { it.copy(downloading = false, error = error, retryable = true) }
    }

    fun cancel() {
        val generation = _ui.value.candidateGeneration ?: return
        pollJob?.cancel()
        work.cancel(generation)
        mobileDataGeneration = null
        viewModelScope.launch {
            val rows = store.packages(generation)
            val wifiOnly = requiresUnmetered(null)
            _ui.update {
                it.copy(
                    downloading = false,
                    wifiOnly = wifiOnly,
                    downloadedBytes = rows.sumOf { row -> row.downloadedBytes },
                    candidatePackages = rows.map { row ->
                        MapPackageUi(row.packageId, row.bytes, row.downloadedBytes, row.status, row.error)
                    },
                )
            }
        }
    }

    fun retry() {
        _ui.update { it.copy(error = null, retryable = false) }
        if (_ui.value.candidateGeneration == null) {
            checkForUpdate()
        } else {
            download()
        }
    }

    /**
     * Deletes a staged inactive generation. The repository refuses the active
     * generation and any leased generation (route/navigation readers); refusal
     * surfaces as an explicit in-use state, never silent navigation cancel.
     */
    fun deleteInactive(generation: String) {
        viewModelScope.launch {
            _ui.update { it.copy(error = null, retryable = false) }
            try {
                val removed = repository.deleteGeneration(generation)
                if (!removed) {
                    _ui.update { it.copy(error = "in-use", retryable = false) }
                    return@launch
                }
                refresh()
            } catch (_: Exception) {
                _ui.update { it.copy(error = "delete-failed", retryable = true) }
            }
        }
    }

    /**
     * Activates the already-downloaded active generation (repair path for an
     * interrupted publish or a legacy row): the worker re-verifies, publishes
     * and flips without inventing any data.
     */
    fun activateActive() {
        if (_ui.value.downloading) return
        val generation = _ui.value.activeGeneration ?: return
        viewModelScope.launch {
            val rows = store.packages(generation)
            _ui.update {
                it.copy(
                    candidateGeneration = generation,
                    candidateBytes = rows.sumOf { row -> row.bytes },
                    downloadedBytes = rows.sumOf { row -> row.downloadedBytes },
                    candidatePackages = rows.map { row ->
                        MapPackageUi(row.packageId, row.bytes, row.downloadedBytes, row.status, row.error)
                    },
                )
            }
            download()
        }
    }

    private companion object {
        const val KEY_REGION = "map_download_region"

        fun regionUi(slug: String): MapRegionUi =
            MapRegionUi.ofSlug(slug) ?: MapRegionUi(countryId = slug, slug = slug, name = slug)
    }
}
