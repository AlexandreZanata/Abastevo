package com.anpfuel.app.ui.profile

import android.graphics.Bitmap
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.anpfuel.app.ui.premium.PremiumStatusCache
import com.anpfuel.application.portable.AuthSessionStore
import com.anpfuel.application.usecase.community.CommunityDrivers
import com.anpfuel.application.usecase.premium.GetPremiumStatusUseCase
import com.anpfuel.data.local.media.DriverPhotoCache
import com.anpfuel.data.local.media.DriverPhotoCodec
import com.anpfuel.domain.community.DriverProfile
import dagger.hilt.android.lifecycle.HiltViewModel
import javax.inject.Inject
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Job
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.launch

/** Visual header state displayed on Perfil (avatar + server-verified Premium badge). */
data class ProfileHeaderUiState(
    val avatarBitmap: Bitmap? = null,
    val hasPhoto: Boolean = false,
    val isPremium: Boolean = false,
    /** Filled by [HelpdeskEntryViewModel]. */
    val helpdeskOpen: Boolean = false,
)

/**
 * Feeds Perfil with the signed-in owner's cached square avatar and verified Premium state
 * without hammering the API on every tab switch or resume:
 * - Renders immediately from [DriverPhotoCache] (memory + `noBackupFilesDir`).
 * - Calls `/me` only when the owner cache is absent or past its TTL.
 * - Downloads `/photo` only when `hasPhoto == true` and bytes are not cached.
 * - Observes [DriverPhotoCache.version] so uploading/removing a photo updates Perfil locally with zero extra GET.
 * - Reads [PremiumStatusCache] first and throttles failed status retries.
 */
@HiltViewModel
class ProfileHeaderViewModel @Inject constructor(
    private val drivers: CommunityDrivers,
    private val photoCache: DriverPhotoCache,
    private val codec: DriverPhotoCodec,
    private val sessions: AuthSessionStore,
    private val premiumStatus: GetPremiumStatusUseCase,
    private val premiumCache: PremiumStatusCache,
) : ViewModel() {
    private val mutable = MutableStateFlow(ProfileHeaderUiState())
    val uiState = mutable.asStateFlow()

    private var currentAccountId: String? = null
    private var loadedBytesRef: ByteArray? = null
    private var decodeJob: Job? = null
    private var avatarJob: Job? = null
    private var premiumJob: Job? = null
    private var lastPremiumFailureAtMillis: Long = 0L
    private var lastAvatarFailureAtMillis: Long = 0L

    init {
        viewModelScope.launch {
            photoCache.version.collect {
                val accountId = currentAccountId ?: return@collect
                if (sessions.load()?.accountId == accountId) applyCachedOwner(accountId) else resetOwner(null)
            }
        }
    }

    private fun resetOwner(accountId: String?) {
        avatarJob?.cancel()
        premiumJob?.cancel()
        decodeJob?.cancel()
        currentAccountId = accountId
        loadedBytesRef = null
        lastPremiumFailureAtMillis = 0L
        lastAvatarFailureAtMillis = 0L
        mutable.value = ProfileHeaderUiState()
    }

    fun refresh() {
        val accountId = sessions.load()?.accountId
        if (currentAccountId != accountId) resetOwner(accountId)
        if (accountId == null) return
        val now = System.currentTimeMillis()
        applyCachedOwner(accountId)
        maybeFetchOwner(accountId, now)
        maybeFetchPremium(accountId, now)
    }

    private fun applyCachedOwner(accountId: String) {
        val snapshot = photoCache.getOwnerSnapshot(accountId)
        val hasPhoto = snapshot?.profile?.hasPhoto == true
        val bytes = snapshot?.photoBytes?.takeIf { hasPhoto }
        if (bytes === loadedBytesRef && mutable.value.hasPhoto == hasPhoto) return
        decodeJob?.cancel()
        loadedBytesRef = bytes
        mutable.value = mutable.value.copy(avatarBitmap = null, hasPhoto = hasPhoto)
        if (bytes == null) return
        decodeJob = viewModelScope.launch {
            val decoded = try {
                codec.display(bytes, thumbnail = false)
            } catch (cancelled: CancellationException) {
                throw cancelled
            } catch (_: Exception) {
                null
            }
            ensureActive()
            if (sessions.load()?.accountId != accountId || photoCache.getOwnerSnapshot(accountId)?.photoBytes !== bytes) {
                return@launch
            }
            if (decoded == null) loadedBytesRef = null
            mutable.value = mutable.value.copy(avatarBitmap = decoded)
        }
    }

    private fun maybeFetchOwner(accountId: String, now: Long) {
        if (avatarJob?.isActive == true) return
        val snapshot = photoCache.getOwnerSnapshot(accountId)
        val ownerFresh = photoCache.isOwnerFresh(accountId, now)
        val missingPhotoBytes = snapshot != null && snapshot.profile.hasPhoto && snapshot.photoBytes == null
        if (ownerFresh && !missingPhotoBytes) return
        if (now - lastAvatarFailureAtMillis in 0..FAILURE_COOLDOWN_MILLIS) return
        avatarJob = viewModelScope.launch {
            try {
                val profile: DriverProfile = if (ownerFresh && snapshot != null) {
                    snapshot.profile
                } else {
                    drivers.mine().profile
                }
                ensureActive()
                if (sessions.load()?.accountId != accountId) return@launch
                if (profile.hasPhoto && photoCache.getOwnerSnapshot(accountId)?.photoBytes == null) {
                    drivers.photo(profile)
                }
                ensureActive()
                if (sessions.load()?.accountId != accountId) return@launch
                applyCachedOwner(accountId)
            } catch (cancelled: CancellationException) {
                throw cancelled
            } catch (_: Exception) {
                ensureActive()
                if (sessions.load()?.accountId != accountId) return@launch
                lastAvatarFailureAtMillis = System.currentTimeMillis()
            }
        }
    }

    private fun maybeFetchPremium(accountId: String, now: Long) {
        val cached = premiumCache.get(accountId, now)
        if (cached != null) {
            mutable.value = mutable.value.copy(isPremium = cached.canUsePaidCapabilities)
            return
        }
        if (premiumJob?.isActive == true) return
        if (now - lastPremiumFailureAtMillis in 0..FAILURE_COOLDOWN_MILLIS) return
        premiumJob = viewModelScope.launch {
            try {
                val snapshot = premiumStatus.invoke()
                ensureActive()
                if (sessions.load()?.accountId != accountId || snapshot.accountId != accountId) return@launch
                premiumCache.put(snapshot, System.currentTimeMillis())
                mutable.value = mutable.value.copy(isPremium = snapshot.status.canUsePaidCapabilities)
            } catch (cancelled: CancellationException) {
                throw cancelled
            } catch (_: Exception) {
                ensureActive()
                if (sessions.load()?.accountId != accountId) return@launch
                lastPremiumFailureAtMillis = System.currentTimeMillis()
                mutable.value = mutable.value.copy(isPremium = false)
            }
        }
    }

    companion object {
        private const val FAILURE_COOLDOWN_MILLIS = 60_000L
    }
}
