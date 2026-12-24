package com.anpfuel.app.ui.coins

import androidx.lifecycle.SavedStateHandle
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.anpfuel.app.location.LocationPermissionHandler
import com.anpfuel.application.usecase.coins.CoinsAccount
import com.anpfuel.domain.coins.CoinsFailure
import com.anpfuel.domain.coins.CoinsPolicyV1
import com.anpfuel.domain.coins.CoinsResult
import com.anpfuel.domain.coins.CoinsWalletView
import dagger.hilt.android.lifecycle.HiltViewModel
import javax.inject.Inject
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

enum class CoinsJoinStep { READING, SIGN_IN, LOCATION, JOINING, JOINED }

data class CoinsJoinUiState(val step: CoinsJoinStep = CoinsJoinStep.READING, val error: CoinsFailure? = null) {
    val busy: Boolean get() = step != CoinsJoinStep.READING
}

/**
 * One tap on "Participar": sign-in when needed, then Android's location
 * question, then joining (B-BR-COIN-01). A refused permission still joins; the
 * wallet says that visits without location earn nothing.
 */
@HiltViewModel
class CoinsJoinViewModel @Inject constructor(
    private val account: CoinsAccount,
    private val location: LocationPermissionHandler,
    private val saved: SavedStateHandle,
) : ViewModel() {
    private val mutable = MutableStateFlow(CoinsJoinUiState())
    val state = mutable.asStateFlow()

    fun participate() {
        if (mutable.value.busy) return
        if (account.signedIn) afterSignIn() else mutable.value = CoinsJoinUiState(CoinsJoinStep.SIGN_IN)
    }

    /** The sign-in screen is open; its result is known when this screen comes back. */
    fun onSignInOpened() {
        saved[AWAITING_SIGN_IN] = true
        mutable.value = CoinsJoinUiState()
    }

    fun onResumed() {
        if (saved.remove<Boolean>(AWAITING_SIGN_IN) == true && account.signedIn) afterSignIn(returned = true)
    }

    /** Whatever the person answered, the choice to join stands. */
    fun onLocationAnswered() {
        if (mutable.value.step == CoinsJoinStep.LOCATION) join()
    }

    /** [returned] from the sign-in screen: a session that still fails is told, never sent there again by itself. */
    private fun afterSignIn(returned: Boolean = false) {
        mutable.value = CoinsJoinUiState(CoinsJoinStep.JOINING)
        viewModelScope.launch {
            val view = account.wallet()
            val wallet = (view as? CoinsWalletView.Current)?.wallet
            val failure = when (view) {
                is CoinsWalletView.Failed -> view.failure
                is CoinsWalletView.LastKnown -> view.failure
                is CoinsWalletView.Current -> null
                null -> CoinsFailure.SESSION_REQUIRED
            }
            when {
                // Android's question comes only before a joining that can work.
                failure == CoinsFailure.SESSION_REQUIRED && !returned -> mutable.value = CoinsJoinUiState(CoinsJoinStep.SIGN_IN)
                failure != null -> mutable.value = CoinsJoinUiState(error = failure)
                // Someone who joined on another phone or before a new sign-in has nothing to decide here.
                wallet?.membership?.joined == true && wallet.enabled -> mutable.value = CoinsJoinUiState(CoinsJoinStep.JOINED)
                wallet?.enabled == false -> mutable.value = CoinsJoinUiState(error = CoinsFailure.OFF)
                !location.hasPreciseLocationPermission() -> mutable.value = CoinsJoinUiState(CoinsJoinStep.LOCATION)
                else -> join()
            }
        }
    }

    private fun join() {
        mutable.update { it.copy(step = CoinsJoinStep.JOINING, error = null) }
        viewModelScope.launch {
            mutable.value = when (val answer = account.join(CoinsPolicyV1.TERMS_VERSION)) {
                is CoinsResult.Ok -> CoinsJoinUiState(CoinsJoinStep.JOINED)
                is CoinsResult.Failed -> CoinsJoinUiState(error = answer.failure)
            }
        }
    }

    private companion object {
        const val AWAITING_SIGN_IN = "coinsAwaitingSignIn"
    }
}
