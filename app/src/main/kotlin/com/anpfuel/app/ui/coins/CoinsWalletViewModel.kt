package com.anpfuel.app.ui.coins

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.anpfuel.app.location.LocationPermissionHandler
import com.anpfuel.app.ui.premium.PremiumStatusCache
import com.anpfuel.application.usecase.coins.CoinsAccount
import com.anpfuel.application.usecase.coins.CommunityMissions
import com.anpfuel.domain.coins.CoinsFailure
import com.anpfuel.domain.coins.CoinsLedgerEntry
import com.anpfuel.domain.coins.CoinsMovement
import com.anpfuel.domain.coins.CoinsMovements
import com.anpfuel.domain.coins.CoinsProgram
import com.anpfuel.domain.coins.CoinsResult
import com.anpfuel.domain.coins.CoinsWallet
import com.anpfuel.domain.coins.CoinsWalletView
import com.anpfuel.domain.coins.ExchangeCard
import com.anpfuel.domain.coins.coinDay
import com.anpfuel.domain.coins.valueOrNull
import dagger.hilt.android.lifecycle.HiltViewModel
import java.time.Instant
import java.time.LocalDate
import javax.inject.Inject
import kotlinx.coroutines.Job
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

/** What the wallet route shows as a whole. */
sealed interface CoinsWalletContent {
    data object Loading : CoinsWalletContent
    data object SignedOut : CoinsWalletContent

    /** Nothing to show, not even an earlier value. */
    data class Failed(val failure: CoinsFailure) : CoinsWalletContent

    /** No wallet to open here: the person never joined, or [left] on this screen without coins. */
    data class Invite(val left: Boolean) : CoinsWalletContent

    data class Wallet(
        val balance: Int,
        val pendingCoins: Int,
        val joined: Boolean,
        /** Null when only the balance of an earlier day is known. */
        val details: CoinsWallet?,
        val exchange: ExchangeCard?,
        /** The day as every screen counts it; null without a fresh or known [details]. */
        val stationsToday: Int?,
        val movements: List<CoinsMovement>,
        /** Set when the numbers are not from a read that just worked. */
        val lastKnownAt: Instant? = null,
        val staleBecause: CoinsFailure? = null,
        /** The program is off: the balance stays, and the person may still leave (B-BR-COIN-19). */
        val paused: Boolean = false,
    ) : CoinsWalletContent {
        /** Coins are spent only over numbers that the server just confirmed. */
        val canExchange: Boolean get() = lastKnownAt == null && exchange?.possible == true
    }
}

sealed interface CoinsWalletMessage {
    data class Exchanged(val premiumUntil: Instant) : CoinsWalletMessage

    /** The answer got lost; the next try repeats the same operation. */
    data object ExchangeUncertain : CoinsWalletMessage
    data class Failed(val failure: CoinsFailure) : CoinsWalletMessage
}

data class CoinsWalletUiState(
    val content: CoinsWalletContent = CoinsWalletContent.Loading,
    val moreBefore: Long? = null,
    val loadingMore: Boolean = false,
    val busy: Boolean = false,
    val preciseLocation: Boolean = true,
    val message: CoinsWalletMessage? = null,
    val today: LocalDate = coinDay(Instant.now()),
    /** When the content was made; a visit that waits longer than promised is told by it. */
    val readAt: Instant = Instant.now(),
)

/** Balance, exchange, limits, movements and choices of one member. */
@HiltViewModel
class CoinsWalletViewModel @Inject constructor(
    private val account: CoinsAccount,
    private val community: CommunityMissions,
    private val location: LocationPermissionHandler,
    private val premium: PremiumStatusCache,
) : ViewModel() {
    private val mutable = MutableStateFlow(CoinsWalletUiState())
    val state = mutable.asStateFlow()
    internal var now: () -> Instant = Instant::now

    /** The account that everything below belongs to. */
    private var owner: String? = null
    private var view: CoinsWalletView? = null
    private var entries: List<CoinsLedgerEntry> = emptyList()
    private var reading: Job? = null

    fun load() {
        mutable.update { it.copy(preciseLocation = location.hasPreciseLocationPermission(), today = coinDay(now())) }
        if (mutable.value.busy) return
        reading?.cancel()
        reading = viewModelScope.launch { read() }
    }

    private suspend fun read() {
        val asked = account.owner()
        if (asked != owner) {
            // The screen outlives a sign-in: nothing of one account may stay for the next.
            owner = asked
            entries = emptyList()
            mutable.update { CoinsWalletUiState(busy = it.busy, preciseLocation = it.preciseLocation, today = it.today) }
        }
        view = account.wallet()
        publish()
        if (mutable.value.content !is CoinsWalletContent.Wallet) return
        account.ledger().valueOrNull()?.let { page ->
            entries = page.entries
            mutable.update { it.copy(moreBefore = page.nextBefore) }
            // An exchange whose answer was lost: the ledger tells that it happened.
            account.confirmedExchange()?.let { until ->
                premium.clear()
                if (until.isAfter(now())) mutable.update { it.copy(message = CoinsWalletMessage.Exchanged(until)) }
            }
            publish()
        }
    }

    fun loadMore() {
        val before = mutable.value.moreBefore ?: return
        if (mutable.value.loadingMore) return
        mutable.update { it.copy(loadingMore = true) }
        viewModelScope.launch {
            when (val page = account.ledger(before)) {
                is CoinsResult.Ok -> {
                    entries = entries + page.value.entries
                    // A cursor that does not advance would repeat the page forever.
                    mutable.update { it.copy(moreBefore = page.value.nextBefore?.takeIf { next -> next < before }) }
                    publish()
                }
                is CoinsResult.Failed -> mutable.update { it.copy(message = CoinsWalletMessage.Failed(page.failure)) }
            }
            mutable.update { it.copy(loadingMore = false) }
        }
    }

    /** Only after the person confirmed the amount. */
    fun exchange() {
        val wallet = mutable.value.content as? CoinsWalletContent.Wallet ?: return
        val offer = wallet.exchange?.offer ?: return
        if (!wallet.canExchange) return
        command {
            when (val answer = account.redeem(offer.id)) {
                is CoinsResult.Ok -> {
                    // The Premium bundle changed now; the next screen must ask the server again.
                    premium.clear()
                    CoinsWalletMessage.Exchanged(answer.value.premiumUntil)
                }
                is CoinsResult.Failed -> if (answer.failure.transient) {
                    // The exchange may be done, and then Premium is already on.
                    premium.clear()
                    CoinsWalletMessage.ExchangeUncertain
                } else {
                    CoinsWalletMessage.Failed(answer.failure)
                }
            }
        }
    }

    fun leave() = command { account.leave().failureMessage() }

    fun showGuardian(show: Boolean) = command { account.showGuardian(show).failureMessage() }

    fun onMessageShown() = mutable.update { it.copy(message = null) }

    private fun CoinsResult<*>.failureMessage() = (this as? CoinsResult.Failed)?.let { CoinsWalletMessage.Failed(it.failure) }

    /** One command at a time, then the wallet as the server has it. */
    private fun command(run: suspend () -> CoinsWalletMessage?) {
        if (mutable.value.busy) return
        reading?.cancel()
        mutable.update { it.copy(busy = true, message = null) }
        viewModelScope.launch {
            val message = run()
            read()
            mutable.update { state ->
                val confirmed = message == CoinsWalletMessage.ExchangeUncertain && state.message is CoinsWalletMessage.Exchanged
                state.copy(busy = false, message = if (confirmed) state.message else message ?: state.message)
            }
        }
    }

    private fun publish() {
        val content = contentOf(view)
        mutable.update { it.copy(content = content, today = coinDay(now()), readAt = now()) }
    }

    private fun contentOf(view: CoinsWalletView?): CoinsWalletContent {
        if (view == null || view == CoinsWalletView.Failed(CoinsFailure.SESSION_REQUIRED)) return CoinsWalletContent.SignedOut
        val program = CoinsProgram.of(signedIn = true, wallet = view, missions = null)
        if (!program.hasWallet) {
            return when {
                program is CoinsProgram.NotJoined -> CoinsWalletContent.Invite(
                    left = mutable.value.content.let { it is CoinsWalletContent.Wallet || it == CoinsWalletContent.Invite(left = true) },
                )
                view is CoinsWalletView.Failed -> CoinsWalletContent.Failed(view.failure)
                else -> CoinsWalletContent.Failed(CoinsFailure.OFF)
            }
        }
        val stale = view as? CoinsWalletView.LastKnown
        val (details, balance, pendingCoins) = when (program) {
            is CoinsProgram.Joined -> Triple(program.wallet, program.balance, program.pendingCoins)
            is CoinsProgram.NotJoined -> Triple(program.wallet, program.balance, program.pendingCoins)
            is CoinsProgram.Paused -> Triple(program.wallet, program.balance, program.pendingCoins)
            CoinsProgram.Unavailable -> Triple(null, 0, 0)
        }
        return CoinsWalletContent.Wallet(
            balance = balance,
            pendingCoins = pendingCoins,
            joined = program is CoinsProgram.Joined || (program as? CoinsProgram.Paused)?.joined == true,
            details = details,
            exchange = details?.let { ExchangeCard.of(it, now()) },
            stationsToday = details?.stationsToday(now(), community.unpaid()),
            movements = CoinsMovements.of(details?.visits.orEmpty(), entries),
            lastKnownAt = stale?.at,
            staleBecause = stale?.failure,
            paused = program is CoinsProgram.Paused,
        )
    }
}
