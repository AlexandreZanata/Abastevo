package com.anpfuel.app.ui.map

import android.content.Context
import androidx.core.content.ContextCompat
import androidx.lifecycle.ViewModel
import com.anpfuel.application.portable.AuthSessionStore
import com.anpfuel.domain.routing.NativeRouteRequest
import dagger.hilt.android.lifecycle.HiltViewModel
import dagger.hilt.android.qualifiers.ApplicationContext
import javax.inject.Inject
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow

@HiltViewModel
class GuidanceViewModel @Inject constructor(
    @ApplicationContext private val appContext: Context,
    private val sessions: AuthSessionStore,
) : ViewModel() {
    val serviceState = GuidanceServiceState.flow
    private val mutableResume = MutableStateFlow<GuidanceRecoveryStore.Saved?>(null)
    val resume: StateFlow<GuidanceRecoveryStore.Saved?> = mutableResume.asStateFlow()

    fun currentOwner(): String {
        return try {
            sessions.load()?.accountId ?: "anonymous"
        } catch (_: Exception) {
            ""
        }
    }

    fun refreshResume() {
        if (GuidanceServiceState.current().active) {
            mutableResume.value = null
            return
        }
        val saved = try {
            GuidanceRecoveryStore(appContext).load()
        } catch (_: Exception) {
            null
        }
        mutableResume.value = if (saved != null && saved.owner == currentOwner()) saved else null
        GuidanceServiceState.update { it.copy(resumeAvailable = mutableResume.value != null) }
    }

    fun start(request: NativeRouteRequest): Boolean = startFor(currentOwner(), request)

    internal fun startPrivate(request: NativeRouteRequest, leg: PrivateRouteLeg): Boolean {
        if (!leg.matches(request) || !leg.permit.current()) return false
        return startFor(currentOwner(), request, leg)
    }

    private fun startFor(owner: String, request: NativeRouteRequest, leg: PrivateRouteLeg? = null): Boolean {
        if (!guidanceOwnerReady(owner, currentOwner())) return false
        if (GuidanceServiceState.current().let { it.active || it.starting }) return false
        return try {
            request.validate()
            GuidanceServiceState.update {
                GuidanceUiState(starting = true, destinationLabel = if (leg == null) request.points.last().label else "",
                    privateLegId = leg?.id)
            }
            val intent = if (leg == null) GuidanceService.startIntent(appContext, owner, request) else {
                val key = GuidanceService.pending.issue(owner, request, leg)
                android.os.Handler(android.os.Looper.getMainLooper()).postDelayed({ GuidanceService.pending.clear(key) }, 15_000L)
                GuidanceService.privateStartIntent(appContext, key)
            }
            ContextCompat.startForegroundService(appContext, intent)
            if (leg == null) refreshResume() else mutableResume.value = null
            true
        } catch (_: Exception) {
            GuidanceServiceState.update { GuidanceUiState(error = "start-refused") }
            false
        }
    }

    fun clearInactiveStatus() {
        GuidanceServiceState.update { if (it.active || it.starting) it else GuidanceUiState() }
    }

    fun resumeSaved(): Boolean {
        val saved = mutableResume.value ?: return false
        return startFor(saved.owner, saved.request)
    }

    fun setVoiceMuted(muted: Boolean) {
        if (GuidanceServiceState.current().active) {
            runCatching { appContext.startService(GuidanceService.voiceIntent(appContext, muted)) }
        }
    }

    fun stop() {
        runCatching {
            appContext.startService(GuidanceService.stopIntent(appContext))
        }
        mutableResume.value = null
    }
}
