package com.anpfuel.app.ui.coins

import androidx.lifecycle.SavedStateHandle
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.anpfuel.app.location.LocationPermissionHandler
import com.anpfuel.application.usecase.coins.CoinsAccount
import com.anpfuel.application.usecase.coins.CommunityMissions
import com.anpfuel.application.usecase.community.GetCityCommunityFeedUseCase
import com.anpfuel.domain.coins.CoinsFailure
import com.anpfuel.domain.coins.CoinsProgram
import com.anpfuel.domain.coins.CoinsResult
import com.anpfuel.domain.coins.CoinsWallet
import com.anpfuel.domain.coins.CoinsWalletView
import com.anpfuel.domain.coins.CommunityMission
import com.anpfuel.domain.coins.EarningRoom
import com.anpfuel.domain.coins.MissionBoard
import com.anpfuel.domain.coins.MissionList
import com.anpfuel.domain.coins.SentStation
import com.anpfuel.domain.coins.coinDay
import com.anpfuel.domain.coins.ownStationIds
import com.anpfuel.domain.coins.valueOrNull
import com.anpfuel.domain.community.FeedCity
import dagger.hilt.android.lifecycle.HiltViewModel
import java.time.Instant
import java.time.LocalDate
import javax.inject.Inject
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Job
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.launch

/** Places of the day that are used, as [CoinsWallet.stationsToday] counts them. */
data class DayUse(val stations: Int, val limit: Int)

data class MissionsMapUiState(
    val board: MissionBoard = MissionBoard.EMPTY,
    val selected: CommunityMission? = null,
    /** The station of the price that just left; the sheet then speaks about it and the next mission. */
    val sent: SentStation? = null,
    val day: DayUse? = null,
    val program: CoinsProgram = CoinsProgram.Unavailable,
    val loading: Boolean = true,
    val failure: CoinsFailure? = null,
    /** The program is not on: this screen has nothing to show. */
    val closed: Boolean = false,
    val today: LocalDate = coinDay(Instant.now()),
) {
    /** The station that the map centres. */
    val focus: CommunityMission? get() = sent?.mission ?: selected

    /** The missions below the selected one in the sheet. */
    val next: List<CommunityMission> get() = board.all.filter { it.stationId != selected?.stationId }
}

/** B-BR-COIN-22 on the map. It reads a position only with a permission given before and never asks for one. */
@HiltViewModel
class MissionsMapViewModel @Inject constructor(
    private val account: CoinsAccount,
    private val community: CommunityMissions,
    private val feed: GetCityCommunityFeedUseCase,
    private val location: LocationPermissionHandler,
    private val saved: SavedStateHandle,
) : ViewModel() {
    private val mutable = MutableStateFlow(MissionsMapUiState())
    val state = mutable.asStateFlow()
    internal var now: () -> Instant = Instant::now

    private var chosen: String? = saved[STATION]
    private var list: MissionList? = null
    private var wallet: CoinsWalletView? = null
    private var reading: Job? = null

    init {
        load()
    }

    /** Back from the wallet, a price or another app: balance, day and missions may have changed. */
    fun onResumed() {
        if (reading?.isActive != true) load()
    }

    fun load() {
        reading?.cancel()
        list = list ?: community.recentMissions()
        wallet = wallet ?: account.lastKnown()
        publish(loading = true)
        reading = viewModelScope.launch {
            wallet = account.wallet()
            val city = city()
            val answer = community.missions(position(), city)
            answer?.valueOrNull()?.let { list = it }
            val failure = (answer as? CoinsResult.Failed)?.failure
            val program = program()
            // Offline keeps what the phone knows; only a clear answer closes the screen.
            val off = failure == CoinsFailure.OFF || !program.isOn && failure?.transient != true
            publish(loading = false, failure = failure ?: CoinsFailure.UNAVAILABLE.takeIf { answer == null }, closed = off)
        }
    }

    /** A marker, a row or a pin of the map. Unknown stations change nothing. */
    fun select(stationId: String) {
        val mission = mutable.value.board.all.firstOrNull { it.stationId == stationId } ?: return
        chosen = mission.stationId
        saved[STATION] = chosen
        publish()
    }

    private suspend fun city(): FeedCity? = quietly { feed.city() }

    private suspend fun position() = quietly {
        if (location.hasLocationPermission()) location.getCurrentLocation(POSITION_WAIT_MILLIS) else null
    }

    private suspend fun <T> quietly(read: suspend () -> T?): T? = try {
        read()
    } catch (cancelled: CancellationException) {
        throw cancelled
    } catch (_: Exception) {
        null
    }

    private fun program() = CoinsProgram.of(account.signedIn, wallet, list?.let { CoinsResult.Ok(it) })

    private fun publish(
        loading: Boolean = mutable.value.loading,
        failure: CoinsFailure? = mutable.value.failure,
        closed: Boolean = mutable.value.closed,
    ) {
        val at = now()
        val program = program()
        // Numbers of another day would close or promise something that is not so any more.
        val current = (program as? CoinsProgram.Joined)?.takeIf { it.lastKnownAt == null }?.wallet
        val board = MissionBoard.of(
            list, community.sent() + program.ownStationIds, room = current?.let { EarningRoom.of(it, at, community.unpaid()) },
        )
        val sent = chosen?.let(community::lastSent)
        mutable.value = MissionsMapUiState(
            board = board,
            selected = board.all.firstOrNull { it.stationId == chosen } ?: board.hero,
            sent = sent,
            day = current?.use(at),
            program = program,
            loading = loading,
            failure = failure,
            closed = closed,
            today = coinDay(at),
        )
    }

    private fun CoinsWallet.use(at: Instant) = DayUse(stationsToday(at, community.unpaid()), limits.dayLimit).takeIf { it.limit > 0 }

    private companion object {
        const val STATION = "stationId"
        const val POSITION_WAIT_MILLIS = 2_500L
    }
}
