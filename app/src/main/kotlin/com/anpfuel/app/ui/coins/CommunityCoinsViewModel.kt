package com.anpfuel.app.ui.coins

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.anpfuel.app.location.LocationPermissionHandler
import com.anpfuel.application.portable.AuthSessionStore
import com.anpfuel.application.usecase.coins.CoinsAccount
import com.anpfuel.application.usecase.coins.CommunityMissions
import com.anpfuel.application.usecase.community.GetCityCommunityFeedUseCase
import com.anpfuel.domain.coins.CoinsFailure
import com.anpfuel.domain.coins.CoinsProgram
import com.anpfuel.domain.coins.CoinsResult
import com.anpfuel.domain.coins.CoinsWalletView
import com.anpfuel.domain.coins.CommunityTab
import com.anpfuel.domain.coins.MissionList
import com.anpfuel.domain.coins.OwnStanding
import com.anpfuel.domain.coins.coinDay
import com.anpfuel.domain.coins.valueOrNull
import com.anpfuel.domain.community.FeedCity
import dagger.hilt.android.lifecycle.HiltViewModel
import java.time.Instant
import java.time.LocalDate
import javax.inject.Inject
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Job
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.launch

data class CommunityCoinsUiState(
    val tab: CommunityTab = CommunityTab.Today,
    /** The program is off and this person has a wallet in it: one quiet row leads there. */
    val paused: CoinsProgram.Paused? = null,
    /** No mission answer yet; false also when it failed, and then the usual invitation shows. */
    val missionsLoading: Boolean = false,
    val today: LocalDate = coinDay(Instant.now()),
)

/**
 * The part of Comunidade that belongs to Abastevo Coins. While the program is
 * off, unknown or not supported by the server, the state is
 * [CommunityTab.Today] and nothing on the tab changes. It never asks for a
 * permission, and it reads a position only after the program is known to be on.
 */
@HiltViewModel
class CommunityCoinsViewModel @Inject constructor(
    private val account: CoinsAccount,
    private val community: CommunityMissions,
    private val feed: GetCityCommunityFeedUseCase,
    private val sessions: AuthSessionStore,
    private val location: LocationPermissionHandler,
) : ViewModel() {
    private val mutable = MutableStateFlow(CommunityCoinsUiState())
    val state = mutable.asStateFlow()
    internal var now: () -> Instant = Instant::now

    private var reading: Job? = null
    private var foreground = false
    private var owner: String? = null
    private var wallet: CoinsWalletView? = null

    /** The last answer that tells whether missions pay; the only sign of the program without an account. */
    private var answer: CoinsResult<MissionList>? = null

    /** Missions that belong on the screen now. */
    private var shown: MissionList? = null
    private var standing: OwnStanding? = null
    private var standingCity: FeedCity? = null
    private var city: FeedCity? = null
    private var readWith: Pair<Boolean, Boolean>? = null

    fun setForeground(value: Boolean) {
        if (value == foreground) return
        foreground = value
        if (value) refresh() else reading?.cancel()
    }

    /** Android's question does not stop the tab; a permission that it changed is used at once. */
    fun onResumed() {
        if (foreground && permission() != readWith) refresh()
    }

    private fun permission() = location.hasLocationPermission() to location.hasPreciseLocationPermission()

    fun refresh() {
        if (!foreground) return
        reading?.cancel()
        begin()
        reading = viewModelScope.launch { read() }
    }

    /** What the phone already knows, before any network. */
    private fun begin() {
        val account = sessions.load()?.accountId?.takeIf { it.isNotBlank() }
        if (account != owner) {
            standing = null
            wallet = null
        }
        owner = account
        // Joining, leaving or an exchange on another screen shows at once; otherwise the last answer stays.
        this.account.lastKnown()?.takeUnless { it.sameAs(wallet) }?.let { wallet = it }
        community.recentMissions()?.let { recent ->
            answer = CoinsResult.Ok(recent)
            // A list without distances belongs to a city that may have changed since.
            if (shown == null) shown = recent.takeIf { list -> list.missions.any { it.distanceMeters != null } }
        }
        publish(loading = shown == null)
    }

    private suspend fun read() {
        readWith = permission()
        val chosen = try {
            feed.city()
        } catch (cancelled: CancellationException) {
            throw cancelled
        } catch (_: Exception) {
            null
        }
        if (chosen != city && shown?.missions?.any { it.distanceMeters != null } != true) shown = null
        city = chosen
        // After a sign-out the model is new; the missions of the same city are still true.
        if (shown == null) shown = community.recentMissions(chosen)
        if (owner != null) {
            wallet = account.wallet()
            publish(loading = shown == null)
        }
        var asked = false
        if (!program().isOn) {
            // Without a wallet only the missions of the chosen city can tell; no position is read for this.
            if (owner != null && wallet != CoinsWalletView.Failed(CoinsFailure.SESSION_REQUIRED)) {
                publish(loading = false)
                return
            }
            keep(community.missions(position = null, city = chosen))
            asked = true
            publish(loading = false)
            if (!program().isOn) return
        }
        coroutineScope {
            if (owner != null && chosen != null) launch {
                if (standingCity != chosen) standing = null
                community.standing(chosen).valueOrNull()?.let {
                    standing = it
                    standingCity = chosen
                }
                publish()
            }
            val position = position(POSITION_WAIT_MILLIS)
            if (position != null || !asked) keep(community.missions(position, chosen))
            publish(loading = false)
            // The first position of a phone takes longer; the list of the city stands until it comes.
            if (position == null) position(LATE_POSITION_WAIT_MILLIS)?.let {
                keep(community.missions(it, chosen))
                publish()
            }
        }
    }

    private suspend fun position(waitMillis: Long) =
        if (location.hasLocationPermission()) location.getCurrentLocation(waitMillis) else null

    private fun keep(result: CoinsResult<MissionList>?) {
        val failed = (result as? CoinsResult.Failed)?.failure
        // A network failure decides nothing: what was true a moment ago stays on the screen.
        if (result == null || failed?.transient == true) return
        answer = result
        shown = result.valueOrNull()
    }

    private fun CoinsWalletView.LastKnown.sameAs(view: CoinsWalletView?) = (view as? CoinsWalletView.Current)?.wallet?.let {
        it.membership.joined == snapshot.joined && it.balance == snapshot.balance && it.enabled == snapshot.enabled
    } == true

    private fun program() = CoinsProgram.of(owner != null, wallet, answer)

    private fun publish(loading: Boolean = mutable.value.missionsLoading) {
        val at = now()
        val program = program()
        mutable.value = CommunityCoinsUiState(
            tab = CommunityTab.of(program, shown, standing, at, community.sent(), community.unpaid()),
            paused = program as? CoinsProgram.Paused,
            missionsLoading = loading,
            today = coinDay(at),
        )
    }

    private companion object {
        const val POSITION_WAIT_MILLIS = 2_500L
        const val LATE_POSITION_WAIT_MILLIS = 30_000L
    }
}
