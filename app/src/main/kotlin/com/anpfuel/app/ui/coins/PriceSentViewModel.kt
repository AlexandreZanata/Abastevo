package com.anpfuel.app.ui.coins

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.anpfuel.app.location.LocationPermissionHandler
import com.anpfuel.application.port.PresenceEvidence
import com.anpfuel.application.usecase.coins.CoinsAccount
import com.anpfuel.application.usecase.coins.CommunityMissions
import com.anpfuel.application.usecase.community.GetCityCommunityFeedUseCase
import com.anpfuel.application.usecase.contribution.CheckContributionValidationUseCase
import com.anpfuel.domain.coins.CityGoal
import com.anpfuel.domain.coins.CoinsProgram
import com.anpfuel.domain.coins.CoinsResult
import com.anpfuel.domain.coins.CoinsWalletView
import com.anpfuel.domain.coins.MissionList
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
    /**
     * On the phone's queue; [retrying] after a first failure. [commandIds] are
     * the rows of the queue and [whenSent] what will be true once they arrive.
     */
    data class Queued(val retrying: Boolean, val commandIds: List<String> = emptyList(), val whenSent: Sent? = null) : PriceSending
    data class Sent(
        val stationId: String,
        val stationName: String?,
        val locationSent: Boolean,
        val externalCamera: Boolean,
        /** The server has the price and still validates it. */
        val stillValidating: Boolean = false,
        /** The rows of the queue that the price was made of. */
        val commandIds: List<String> = emptyList(),
    ) : PriceSending
    data object Other : PriceSending
}

/** What was true before the price left. */
internal data class PriceSentBefore(
    val program: CoinsProgram,
    val missions: MissionList?,
    val goal: CityGoal?,
    /** The city of the station, or null when it is not known. */
    val city: FeedCity?,
    val at: Instant,
    /** The server answered; without it a price only waits on the phone. */
    val online: Boolean,
)

/**
 * Compares [before] with the reads after the send. The celebration never waits
 * long: what is not read in time is left out. The server validates a price a
 * moment after it took it, and only then does the price count for the goal, the
 * visits and the coins, so [validation] is asked first.
 */
internal suspend fun celebration(
    community: CommunityMissions,
    validation: CheckContributionValidationUseCase,
    before: PriceSentBefore,
    sent: PriceSending.Sent,
    now: () -> Instant,
): PriceSent? {
    val stillValidating = sent.stillValidating && !validation.within(VALIDATION_ASKS, sent.commandIds)
    val (goalAfter, standing) = before.city?.let { here ->
        coroutineScope {
            val goal = async { withTimeoutOrNull(READ_WAIT_MILLIS) { community.goal(here).valueOrNull() } }
            val standing = async { withTimeoutOrNull(READ_WAIT_MILLIS) { community.standing(here).valueOrNull() } }
            goal.await() to standing.await()
        }
    } ?: (null to null)
    val summary = PriceSentSummary.of(
        PriceSentFacts(
            stationId = sent.stationId,
            program = before.program,
            missionsBefore = before.missions,
            locationSent = sent.locationSent,
            externalCamera = sent.externalCamera,
            goalBefore = before.goal,
            goalAfter = goalAfter,
            standingAfter = standing,
            now = now(),
            readAt = before.at,
            stillValidating = stillValidating,
            unpaid = community.unpaid(),
        ),
        community.sent(),
    ) ?: return null
    summary.coins?.let { community.markSent(SentStation(sent.stationId, it, summary.mission)) }
    return PriceSent(sent.stationId, summary.mission?.stationName ?: sent.stationName, summary)
}

private const val READ_WAIT_MILLIS = 4_000L

/** The waits before each question; all of them take at most [VALIDATION_WAIT_MILLIS]. */
private val VALIDATION_ASKS = listOf(700L, 1_300L, 2_000L)
private const val VALIDATION_WAIT_MILLIS = 5_000L

/** False when the server did not say in time that the price is valid; without the program nobody asks. */
private suspend fun CheckContributionValidationUseCase.within(waits: List<Long>, commandIds: List<String>): Boolean =
    withTimeoutOrNull(VALIDATION_WAIT_MILLIS) { waits.any { delay(it); invoke(commandIds) } } == true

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
    private val presence: PresenceEvidence,
    private val late: LatePriceSent,
    private val feed: GetCityCommunityFeedUseCase,
    private val validation: CheckContributionValidationUseCase,
) : ViewModel() {
    private data class Key(val stationId: String, val cityCode: String?)

    private val mutable = MutableStateFlow(PriceSentUiState())
    val state = mutable.asStateFlow()
    internal var now: () -> Instant = Instant::now

    private var key: Key? = null
    private var before: Deferred<PriceSentBefore>? = null

    /** The answer of [before]; it outlives the scope of this model. */
    private var known: PriceSentBefore? = null
    private var step: Job? = null
    private var last: PriceSending = PriceSending.Other

    /**
     * The person is about to take a photo. A member whom this phone does not
     * know as one, as after a new sign-in, joining on another phone or a pause
     * of the program, would send it without the location that the visit needs
     * (B-BR-COIN-03). The camera does not wait for this.
     */
    fun onCaptureOpened() {
        val member = account.lastKnown()?.snapshot?.let { it.enabled && it.joined } == true
        if (account.signedIn && !member) viewModelScope.launch { account.wallet() }
    }

    /** B-BR-LOC-05: runs while the camera is on the screen. */
    suspend fun whileCameraOpen() = presence.whileCameraOpen()

    /**
     * The review of a photo is open. [city] is the one of the station, or null
     * when the screen does not know it, as after the process ended during the
     * review; the chosen city then stands in when it has the [cityCode] of the
     * station. [sendStarted] means that a read now is already late and proves
     * nothing about the moment before.
     */
    fun prepare(stationId: String, city: FeedCity?, sendStarted: Boolean, cityCode: String? = city?.code) {
        val next = Key(stationId, cityCode)
        if (next == key || sendStarted && before != null) return
        key = next
        before?.cancel()
        known = null
        before = viewModelScope.async { read(city ?: chosenCity(cityCode), late = sendStarted).also { known = it } }
    }

    private suspend fun chosenCity(code: String?): FeedCity? = if (code == null) null else try {
        feed.city()?.takeIf { it.code == code }
    } catch (cancelled: CancellationException) {
        throw cancelled
    } catch (_: Exception) {
        null
    }

    fun onSending(sending: PriceSending) {
        if (sending == last) return
        last = sending
        step?.cancel()
        when (sending) {
            is PriceSending.Queued -> if (sending.retrying) mutable.value = PriceSentUiState() else step = viewModelScope.launch {
                if (knownBefore()?.let { it.online && it.program.isOn } == true) {
                    mutable.value = PriceSentUiState(waiting = true)
                    delay(ANSWER_WAIT_MILLIS)
                    mutable.value = PriceSentUiState()
                }
            }
            is PriceSending.Sent -> step = viewModelScope.launch { finish(sending) }
            PriceSending.Other -> mutable.value = PriceSentUiState()
        }
    }

    private suspend fun read(city: FeedCity?, late: Boolean): PriceSentBefore {
        val wallet = account.wallet()
        val signedIn = account.signedIn
        val closed = PriceSentBefore(CoinsProgram.Unavailable, null, null, city, now(), online = false)
        if (signedIn && !CoinsProgram.of(true, wallet, null).isOn) return closed
        // Without a wallet only the missions of the city can tell that the program is on; no position is read for this.
        val open = if (signedIn) null else community.missions(position = null, city)
        val recent = community.recentMissions()?.let { CoinsResult.Ok(it) }
        if (!signedIn && CoinsProgram.of(false, null, open as? CoinsResult.Ok ?: recent).isOn.not()) return closed
        // Read again: another driver may have been at the station since the list was drawn.
        val position = position()
        val fresh = (if (position != null || open == null) community.missions(position, city) else open) as? CoinsResult.Ok
        val answer = fresh ?: open as? CoinsResult.Ok ?: recent
        val program = CoinsProgram.of(signedIn, wallet, answer)
        return PriceSentBefore(
            program = program,
            missions = answer?.valueOrNull().takeIf { !late },
            goal = city?.takeIf { !late }?.let { community.goal(it).valueOrNull() },
            city = city,
            at = now(),
            online = if (signedIn) wallet is CoinsWalletView.Current else fresh != null,
        )
    }

    /** Only with a permission given before; a position never leaves this request. */
    private suspend fun position() = try {
        if (location.hasLocationPermission()) location.getCurrentLocation(POSITION_WAIT_MILLIS) else null
    } catch (cancelled: CancellationException) {
        throw cancelled
    } catch (_: Exception) {
        null
    }

    private suspend fun knownBefore(): PriceSentBefore? = before?.let { reading ->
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
        if (known == null || !known.program.isOn) {
            mutable.value = PriceSentUiState()
            return
        }
        mutable.value = PriceSentUiState(waiting = true)
        mutable.value = PriceSentUiState(sent = celebration(community, validation, known, sent, now))
    }

    /** The person left before the answer: it is told once in Comunidade. */
    override fun onCleared() {
        val before = known?.takeIf { it.program.isOn } ?: return
        when (val sending = last) {
            is PriceSending.Queued -> sending.whenSent?.let { late.follow(sending.commandIds, before, it) }
            is PriceSending.Sent -> if (mutable.value.sent == null) late.celebrate(before, sending)
            PriceSending.Other -> Unit
        }
    }

    private companion object {
        const val POSITION_WAIT_MILLIS = 2_500L
        /** A price that takes longer than this is told as saved on the phone, as always. */
        const val ANSWER_WAIT_MILLIS = 8_000L
    }
}
