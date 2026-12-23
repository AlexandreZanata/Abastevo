package com.anpfuel.app.ui.coins

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.anpfuel.app.location.LocationPermissionHandler
import com.anpfuel.application.usecase.coins.CoinsAccount
import com.anpfuel.application.usecase.coins.CommunityMissions
import com.anpfuel.domain.coins.CityGoal
import com.anpfuel.domain.coins.CoinsProgram
import com.anpfuel.domain.coins.CoinsResult
import com.anpfuel.domain.coins.MissionList
import com.anpfuel.domain.coins.OwnStanding
import com.anpfuel.domain.coins.PriceSentFacts
import com.anpfuel.domain.coins.PriceSentSummary
import com.anpfuel.domain.coins.SentStation
import com.anpfuel.domain.coins.valueOrNull
import com.anpfuel.domain.community.FeedCity
import dagger.hilt.android.lifecycle.HiltViewModel
import java.time.Instant
import javax.inject.Inject
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Deferred
import kotlinx.coroutines.Job
import kotlinx.coroutines.async
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.launch
import kotlinx.coroutines.withTimeoutOrNull

/** What the screen shows after a price arrived while the program is on. */
data class PriceSent(val stationId: String, val stationName: String?, val summary: PriceSentSummary)

data class PriceSentUiState(
    /** The price is on its way and the usual feedback waits a moment for the answer. */
    val waiting: Boolean = false,
    val sent: PriceSent? = null,
)

/** The state of one send as the capture screen knows it. */
sealed interface PriceSending {
    /** On the phone's queue; [retrying] after a first failure. */
    data class Queued(val retrying: Boolean) : PriceSending
    data class Sent(val stationId: String, val stationName: String?, val locationSent: Boolean, val externalCamera: Boolean) : PriceSending
    data object Other : PriceSending
}

/**
 * "Price sent" (docs/product/community/coins.md). It reads program, missions
 * and city goal while the person reviews the prices, and compares them with
 * the reads after the send. While the program is unavailable it stays silent
 * and today's feedback is the only one.
 */
@HiltViewModel
class PriceSentViewModel @Inject constructor(
    private val account: CoinsAccount,
    private val community: CommunityMissions,
    private val location: LocationPermissionHandler,
) : ViewModel() {
    private data class Before(val program: CoinsProgram, val missions: MissionList?, val goal: CityGoal?)
    private data class Key(val stationId: String, val cityCode: String?)

    private val mutable = MutableStateFlow(PriceSentUiState())
    val state = mutable.asStateFlow()
    internal var now: () -> Instant = Instant::now

    private var key: Key? = null
    private var city: FeedCity? = null
    private var before: Deferred<Before>? = null
    private var step: Job? = null
    private var last: PriceSending = PriceSending.Other

    /**
     * The review of a photo is open. [city] is the one of the station, or null
     * when it is not known. [sendStarted] means that a read now is already late
     * and proves nothing about the moment before.
     */
    fun prepare(stationId: String, city: FeedCity?, sendStarted: Boolean) {
        val next = Key(stationId, city?.code)
        if (next == key || sendStarted && before != null) return
        key = next
        this.city = city
        before?.cancel()
        before = viewModelScope.async { read(city, late = sendStarted) }
    }

    fun onSending(sending: PriceSending) {
        if (sending == last) return
        last = sending
        step?.cancel()
        when (sending) {
            is PriceSending.Queued -> if (sending.retrying) mutable.value = PriceSentUiState() else step = viewModelScope.launch {
                if (knownBefore()?.program.available) {
                    mutable.value = PriceSentUiState(waiting = true)
                    delay(ANSWER_WAIT_MILLIS)
                    mutable.value = PriceSentUiState()
                }
            }
            is PriceSending.Sent -> step = viewModelScope.launch { finish(sending) }
            PriceSending.Other -> mutable.value = PriceSentUiState()
        }
    }

    private suspend fun read(city: FeedCity?, late: Boolean): Before {
        val wallet = account.wallet()
        val signedIn = account.signedIn
        if (signedIn && CoinsProgram.of(true, wallet, null) is CoinsProgram.Unavailable) return Before(CoinsProgram.Unavailable, null, null)
        // Read again: another driver may have been at the station since the list was drawn.
        val answer = community.missions(position(), city).takeIf { it is CoinsResult.Ok }
            ?: community.recentMissions()?.let { CoinsResult.Ok(it) }
        val program = CoinsProgram.of(signedIn, wallet, answer)
        if (program is CoinsProgram.Unavailable) return Before(program, null, null)
        return Before(program, answer?.valueOrNull().takeIf { !late }, city?.takeIf { !late }?.let { community.goal(it).valueOrNull() })
    }

    /** Only with a permission given before; a position never leaves this request. */
    private suspend fun position() = try {
        if (location.hasLocationPermission()) location.getCurrentLocation(POSITION_WAIT_MILLIS) else null
    } catch (cancelled: CancellationException) {
        throw cancelled
    } catch (_: Exception) {
        null
    }

    private suspend fun knownBefore(): Before? = before?.let { reading ->
        withTimeoutOrNull(READ_WAIT_MILLIS) {
            try {
                reading.await()
            } catch (cancelled: CancellationException) {
                // Another station took the place of this read; this step itself goes on.
                if (reading.isCancelled) null else throw cancelled
            }
        }
    }

    private suspend fun finish(sent: PriceSending.Sent) {
        val known = knownBefore()
        if (known == null || !known.program.available) {
            mutable.value = PriceSentUiState()
            return
        }
        mutable.value = PriceSentUiState(waiting = true)
        val (goal, standing) = after()
        val summary = PriceSentSummary.of(
            PriceSentFacts(
                stationId = sent.stationId,
                program = known.program,
                missionsBefore = known.missions,
                locationSent = sent.locationSent,
                externalCamera = sent.externalCamera,
                goalBefore = known.goal,
                goalAfter = goal,
                standingAfter = standing,
                now = now(),
            ),
            community.sent(),
        )
        summary?.coins?.let { community.markSent(SentStation(sent.stationId, it, summary.mission)) }
        mutable.value = PriceSentUiState(sent = summary?.let { PriceSent(sent.stationId, it.mission?.stationName ?: sent.stationName, it) })
    }

    /** The celebration never waits long: what is not read in time is left out. */
    private suspend fun after(): Pair<CityGoal?, OwnStanding?> {
        val here = city ?: return null to null
        return coroutineScope {
            val goal = async { withTimeoutOrNull(READ_WAIT_MILLIS) { community.goal(here).valueOrNull() } }
            val standing = async { withTimeoutOrNull(READ_WAIT_MILLIS) { community.standing(here).valueOrNull() } }
            goal.await() to standing.await()
        }
    }

    private val CoinsProgram?.available: Boolean get() = this != null && this !is CoinsProgram.Unavailable

    private companion object {
        const val POSITION_WAIT_MILLIS = 2_500L
        const val READ_WAIT_MILLIS = 4_000L

        /** A price that takes longer than this is told as saved on the phone, as always. */
        const val ANSWER_WAIT_MILLIS = 8_000L
    }
}
