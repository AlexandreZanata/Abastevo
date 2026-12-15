package com.anpfuel.app.ui.driver

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.anpfuel.application.portable.AuthSessionStore
import com.anpfuel.application.usecase.premium.GetPremiumStatusUseCase
import com.anpfuel.application.usecase.vehicle.ListVehiclesUseCase
import com.anpfuel.data.repository.DriverLocalStore
import com.anpfuel.domain.model.Vehicle
import com.anpfuel.domain.premium.PremiumStatusException
import com.anpfuel.domain.valueobject.DomainId
import dagger.hilt.android.lifecycle.HiltViewModel
import java.io.IOException
import java.util.UUID
import javax.inject.Inject
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Job
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.launch

enum class DriverHubAccess { VERIFIED, OFFLINE, LAPSED, UNAVAILABLE, SIGNED_OUT }

data class DriverHubUiState(
    val loading: Boolean = true,
    val access: DriverHubAccess = DriverHubAccess.UNAVAILABLE,
    val vehicles: List<Vehicle> = emptyList(),
    val vehicleLoadFailed: Boolean = false,
    val paymentsConfigured: Boolean = false,
    val selectedVehicleId: DomainId? = vehicles.singleOrNull()?.id,
    val removedShiftVehicleId: String? = null,
) {
    val selectedVehicle: Vehicle? get() = vehicles.singleOrNull { it.id == selectedVehicleId }
}

/** DRV-16 owner-scoped hub state; never infers entitlement locally. */
@HiltViewModel
class DriverHubViewModel @Inject constructor(
    private val listVehicles: ListVehiclesUseCase,
    private val premiumStatus: GetPremiumStatusUseCase,
    private val sessions: AuthSessionStore,
    private val store: DriverLocalStore,
) : ViewModel() {
    private val state = MutableStateFlow(DriverHubUiState())
    val uiState = state.asStateFlow()

    private data class SessionKey(val accountId: String, val familyId: String)
    private var displayedSession: SessionKey? = null
    private var refreshJob: Job? = null

    private fun sessionKey(): Result<SessionKey?> = runCatching {
        sessions.load()?.let {
            check(it.accountId.isNotBlank())
            SessionKey(it.accountId, it.familyId)
        }
    }

    fun selectVehicle(id: DomainId) {
        if (isReady() && state.value.vehicles.any { it.id == id }) {
            state.value = state.value.copy(selectedVehicleId = id)
        }
    }

    fun isCurrentVehicle(id: String): Boolean = isReady() && state.value.selectedVehicle?.id?.value == id

    fun canReviewShift(id: String): Boolean = isReady() && state.value.removedShiftVehicleId == id

    private fun isReady(): Boolean {
        if (state.value.loading || state.value.vehicleLoadFailed) return false
        val session = sessionKey()
        if (session.isSuccess && displayedSession == session.getOrNull()) return true
        refresh()
        return false
    }

    fun refresh() {
        refreshJob?.cancel()
        val previous = state.value
        state.value = previous.copy(loading = true)
        refreshJob = viewModelScope.launch {
            val identity = sessionKey()
            val session = identity.getOrNull()
            val access = loadAccess(session)
            ensureActive()
            // The garage can change while the remote status lookup is in flight.
            val vehicles = try {
                listVehicles()
            } catch (cancelled: CancellationException) {
                throw cancelled
            } catch (_: Exception) {
                null
            }
            ensureActive()
            val recovery = if (vehicles != null && identity.isSuccess) {
                removedShiftVehicle(session?.accountId ?: "local", vehicles)
            } else null
            ensureActive()
            if (identity.isFailure || identity != sessionKey()) {
                displayedSession = null
                state.value = DriverHubUiState(
                    loading = false, access = DriverHubAccess.SIGNED_OUT, vehicleLoadFailed = true,
                )
                return@launch
            }
            val priorId = previous.selectedVehicleId.takeIf { displayedSession == session }
            val selectedId = when {
                vehicles == null -> priorId
                // Only an initial or previously empty garage can select its sole vehicle automatically.
                previous.vehicles.isEmpty() && !previous.vehicleLoadFailed -> vehicles.singleOrNull()?.id
                else -> vehicles.singleOrNull { it.id == priorId }?.id
            }
            displayedSession = session
            state.value = access.copy(
                loading = false, vehicles = vehicles.orEmpty(), vehicleLoadFailed = vehicles == null,
                selectedVehicleId = selectedId,
                removedShiftVehicleId = recovery,
            )
        }
    }

    // Older versions could remove a car with a shift in progress. Its route
    // stays separate from all normal vehicle actions, including expenses.
    private suspend fun removedShiftVehicle(owner: String, vehicles: List<Vehicle>): String? {
        val shift = try {
            store.currentShiftChecked(owner, "android")
        } catch (cancelled: CancellationException) {
            throw cancelled
        } catch (_: Exception) {
            return null
        } ?: return null
        if (shift.ownerAccount != owner || shift.origin != "android" || shift.state == "CLOSED") return null
        val id = shift.vehicleId
        if (vehicles.any { it.id.value == id }) return null
        return id.takeIf { runCatching { UUID.fromString(it).toString() == it }.getOrDefault(false) }
    }

    private suspend fun loadAccess(session: SessionKey?): DriverHubUiState {
        if (session == null) return DriverHubUiState(access = DriverHubAccess.SIGNED_OUT)
        return try {
            val snapshot = premiumStatus()
            val access = when {
                snapshot.accountId != session.accountId -> DriverHubAccess.SIGNED_OUT
                snapshot.status.canUsePaidCapabilities -> DriverHubAccess.VERIFIED
                else -> DriverHubAccess.LAPSED
            }
            DriverHubUiState(
                access = access,
                paymentsConfigured = access != DriverHubAccess.SIGNED_OUT && snapshot.status.paymentsConfigured,
            )
        } catch (cancelled: CancellationException) {
            throw cancelled
        } catch (error: Exception) {
            DriverHubUiState(
                access = when (error) {
                    is PremiumStatusException.SignedOut -> DriverHubAccess.SIGNED_OUT
                    is PremiumStatusException.Denied -> DriverHubAccess.LAPSED
                    is PremiumStatusException.Unavailable, is IOException -> DriverHubAccess.OFFLINE
                    else -> DriverHubAccess.UNAVAILABLE
                },
            )
        }
    }
}
