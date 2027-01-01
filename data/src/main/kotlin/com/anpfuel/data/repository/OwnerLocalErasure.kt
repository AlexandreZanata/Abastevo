package com.anpfuel.data.repository

import com.anpfuel.application.usecase.auth.OwnerErasure
import com.anpfuel.application.usecase.auth.OwnerPurgeSummary
import com.anpfuel.application.port.ContributionScopeProvider
import com.anpfuel.application.portable.PhotoCache
import com.anpfuel.data.local.dao.PhotoUploadSessionDao
import com.anpfuel.data.local.helpdesk.HelpdeskLocalErasure
import com.anpfuel.data.local.media.DriverPhotoLocalErasure
import com.anpfuel.domain.coins.CoinsExchangeStore
import com.anpfuel.domain.coins.CoinsSnapshotStore
import com.anpfuel.domain.repository.ContributionOutboxRepository
import javax.inject.Inject

/**
 * SEC04-D owner erasure for local private copies (AUD-05): after logout
 * or account deletion, no pending operation of the erased owner may
 * remain to send, and its private media copies go with it.
 *
 * Coverage: outbox rows scoped to the owner (payload-embedded scope,
 * no schema change), photo upload sessions of the owner
 * ([PhotoUploadSessionDao.deleteByOwner]), and sealed-cache copies for
 * those sessions (best-effort deletes; unknown ids are a no-op).
 * Unscoped/unparseable rows are kept (fail-closed, quarantined from
 * dispatch by the existing rule). Call BEFORE clearing identity keys:
 * scope resolution needs the current device identity.
 */
class OwnerLocalErasure @Inject constructor(
    private val outbox: ContributionOutboxRepository,
    private val photoSessions: PhotoUploadSessionDao,
    private val photoCache: PhotoCache,
    private val scopeProvider: ContributionScopeProvider,
    private val quality:com.anpfuel.application.port.QualityReportLocalErasure=com.anpfuel.application.port.QualityReportLocalErasure {true},
    private val driverPhotoErasure: DriverPhotoLocalErasure = DriverPhotoLocalErasure {},
    private val coinsSnapshots: CoinsSnapshotStore? = null,
    private val coinsExchanges: CoinsExchangeStore? = null,
    private val helpdeskErasure: HelpdeskLocalErasure = HelpdeskLocalErasure {},
    private val feedback: com.anpfuel.data.local.feedback.StationFeedbackVault? = null,
) : OwnerErasure {
    data class Report(
        override val outboxPurged: Int,
        override val sessionsPurged: Int,
        override val cacheDeleted: Int,
        override val qualityErased: Boolean = true,
    ) : OwnerPurgeSummary

    /** Current owner scope, or null when identity is unavailable. */
    override suspend fun currentScopeOrNull(): String? = try {
        scopeProvider.currentScope().ownerScope.takeIf { it.isNotBlank() }
    } catch (_: Exception) {
        null
    }

    suspend fun purgeCurrentOwner(): Report {
        return purgeScope(currentScopeOrNull() ?: return Report(0, 0, 0,qualityErased=false))
    }

    override suspend fun purgeScope(ownerScope: String): Report {
        if (ownerScope.isBlank()) return Report(0, 0, 0,qualityErased=false)
        val qualityErased=try {quality.eraseOwner(ownerScope)}catch(_:Exception){false}
        val feedbackErased = try { feedback?.erase(ownerScope) != false } catch (_: Exception) { false }
        runCatching { driverPhotoErasure.clear() }
        runCatching { coinsSnapshots?.clear() }
        runCatching { coinsExchanges?.clear() }
        runCatching { helpdeskErasure.clear() }
        val outboxPurged = try {
            outbox.purgeOwned(ownerScope)
        } catch (_: Exception) {
            0
        }
        val sessions = try {
            photoSessions.listByOwner(ownerScope)
        } catch (_: Exception) {
            emptyList()
        }
        var cacheDeleted = 0
        for (session in sessions) {
            runCatching { photoCache.delete(session.photoId); cacheDeleted++ }
            runCatching { photoCache.delete(session.captureId); cacheDeleted++ }
        }
        val sessionsPurged = try {
            photoSessions.deleteByOwner(ownerScope)
        } catch (_: Exception) {
            0
        }
        return Report(outboxPurged, sessionsPurged, cacheDeleted, qualityErased && feedbackErased)
    }
}
