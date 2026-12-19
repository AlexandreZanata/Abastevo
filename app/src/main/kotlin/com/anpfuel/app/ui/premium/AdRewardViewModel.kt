package com.anpfuel.app.ui.premium

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.anpfuel.application.port.RewardedAdHost
import com.anpfuel.application.port.RewardedAdPlayer
import com.anpfuel.application.portable.AuthSessionStore
import com.anpfuel.application.usecase.premium.AdRewardOutcome
import com.anpfuel.application.usecase.premium.EarnPremiumWithAdUseCase
import com.anpfuel.domain.premium.AdRewardOffer
import com.anpfuel.domain.premium.AdRewardRead
import com.anpfuel.domain.premium.AdRewardRules
import com.anpfuel.domain.premium.PremiumStatus
import com.anpfuel.domain.premium.hasPaidSource
import com.anpfuel.domain.repository.AdRewardGateway
import dagger.hilt.android.lifecycle.HiltViewModel
import java.time.Instant
import javax.inject.Inject
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Job
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.launch

enum class AdRewardPhase { IDLE, LOADING_AD, CONFIRMING }

/** What the ad card says after a tap (B-BR-ADS-07). */
sealed interface AdRewardMessage {
    data class Credited(val earnedUntil: Instant?) : AdRewardMessage

    /** Watched; the server has not confirmed yet. Premium updates when it does. */
    data object ConfirmingLater : AdRewardMessage

    data object ClosedEarly : AdRewardMessage

    data object NoAd : AdRewardMessage

    data object NotCredited : AdRewardMessage

    data object SignInRequired : AdRewardMessage

    data object Error : AdRewardMessage
}

data class AdRewardUiState(
    val visible: Boolean = false,
    val offer: AdRewardOffer? = null,
    val phase: AdRewardPhase = AdRewardPhase.IDLE,
    val message: AdRewardMessage? = null,
    val privacyOptionsRequired: Boolean = false,
    /** Bumped after a watched ad, so the Premium status is read again. */
    val creditVersion: Int = 0,
) {
    val busy: Boolean get() = phase != AdRewardPhase.IDLE
    val canWatch: Boolean get() = visible && !busy && offer?.mayRequest == true
}

/**
 * Orchestrates the rewarded-ad offer card. Rules live in the domain
 * ([AdRewardRules]) and the flow in [EarnPremiumWithAdUseCase]; this class
 * only reads the offer for the shown Premium status and maps outcomes.
 */
@HiltViewModel
class AdRewardViewModel @Inject constructor(
    private val gateway: AdRewardGateway,
    private val earn: EarnPremiumWithAdUseCase,
    private val player: RewardedAdPlayer,
    private val sessions: AuthSessionStore,
) : ViewModel() {

    private val state = MutableStateFlow(AdRewardUiState())
    val uiState: StateFlow<AdRewardUiState> = state.asStateFlow()

    private var status: PremiumStatus? = null
    private var owner: String? = null
    private var read: Job? = null
    private var watch: Job? = null

    /** The Premium screen's verified status; null while signed out or unknown. */
    fun onStatus(verified: PremiumStatus?) {
        val current = sessions.load()?.accountId?.takeIf { it.isNotBlank() }
        if (current != owner) {
            cancelAll()
            state.value = AdRewardUiState(creditVersion = state.value.creditVersion)
        }
        val unchanged = current == owner && verified == status && state.value.offer != null
        status = verified
        owner = current
        if (verified == null || current == null || !player.available || verified.hasPaidSource) {
            // B-BR-ADS-01: no offer read for paid users, signed-out users or builds without ads.
            read?.cancel()
            state.value = state.value.copy(visible = false)
            return
        }
        if (unchanged || state.value.busy) {
            state.value = state.value.copy(visible = visibleFor(state.value.offer))
            return
        }
        readOffer(current)
    }

    fun watch(host: RewardedAdHost) {
        if (!state.value.canWatch) return
        val expected = owner ?: return
        state.value = state.value.copy(phase = AdRewardPhase.LOADING_AD, message = null)
        watch = viewModelScope.launch {
            val outcome = try {
                earn(host) { state.value = state.value.copy(phase = AdRewardPhase.CONFIRMING) }
            } catch (cancelled: CancellationException) {
                throw cancelled
            } catch (_: Exception) {
                AdRewardOutcome.Unavailable
            }
            if (owner != expected) return@launch
            finish(outcome)
        }
    }

    fun privacyOptions(host: RewardedAdHost) {
        if (state.value.busy) return
        viewModelScope.launch {
            try {
                player.showPrivacyOptions(host)
            } catch (cancelled: CancellationException) {
                throw cancelled
            } catch (_: Exception) {
                // The consent form could not open; the choices stay as they were.
            }
            state.value = state.value.copy(privacyOptionsRequired = player.privacyOptionsRequired)
        }
    }

    fun clearMessage() {
        state.value = state.value.copy(message = null)
    }

    private fun finish(outcome: AdRewardOutcome) {
        val idle = state.value.copy(phase = AdRewardPhase.IDLE, privacyOptionsRequired = player.privacyOptionsRequired)
        state.value = when (outcome) {
            is AdRewardOutcome.Credited -> idle.withOffer(outcome.offer).copy(
                message = AdRewardMessage.Credited(outcome.earnedUntil),
                creditVersion = idle.creditVersion + 1,
            )
            is AdRewardOutcome.Confirming -> (outcome.offer?.let { idle.withOffer(it) } ?: idle).copy(
                message = AdRewardMessage.ConfirmingLater,
                creditVersion = idle.creditVersion + 1,
            )
            is AdRewardOutcome.Refused -> idle.withOffer(outcome.offer).copy(message = AdRewardMessage.NotCredited)
            is AdRewardOutcome.LimitReached -> (outcome.offer?.let { idle.withOffer(it) } ?: idle).copy(
                // The card explains the limit from the offer itself.
                message = if (outcome.offer == null) AdRewardMessage.Error else null,
            )
            AdRewardOutcome.NotEarned -> idle.copy(message = AdRewardMessage.ClosedEarly)
            AdRewardOutcome.NoAd -> idle.copy(message = AdRewardMessage.NoAd)
            AdRewardOutcome.SignInRequired -> idle.copy(message = AdRewardMessage.SignInRequired)
            AdRewardOutcome.OwnerChanged -> AdRewardUiState(creditVersion = idle.creditVersion + 1)
            AdRewardOutcome.Denied,
            AdRewardOutcome.Unavailable,
            -> idle.copy(message = AdRewardMessage.Error)
        }
        // A read-back that ended without a fresh offer refreshes it.
        if (outcome !is AdRewardOutcome.Credited && outcome !is AdRewardOutcome.Refused) {
            owner?.let(::readOffer)
        }
    }

    private fun AdRewardUiState.withOffer(offer: AdRewardOffer): AdRewardUiState =
        copy(offer = offer, visible = visibleFor(offer))

    private fun visibleFor(offer: AdRewardOffer?): Boolean =
        AdRewardRules.offerVisible(owner != null, player.available, status, offer)

    private fun readOffer(expected: String) {
        read?.cancel()
        read = viewModelScope.launch {
            val result = try {
                gateway.offer(expected)
            } catch (cancelled: CancellationException) {
                throw cancelled
            } catch (_: Exception) {
                AdRewardRead.Unavailable
            }
            if (owner != expected || state.value.busy) return@launch
            state.value = when (result) {
                is AdRewardRead.Ok -> state.value.withOffer(result.offer)
                    .copy(privacyOptionsRequired = player.privacyOptionsRequired)
                // A failed read keeps the last offer the server gave for this owner.
                else -> state.value
            }
        }
    }

    private fun cancelAll() {
        read?.cancel()
        watch?.cancel()
        read = null
        watch = null
    }
}
