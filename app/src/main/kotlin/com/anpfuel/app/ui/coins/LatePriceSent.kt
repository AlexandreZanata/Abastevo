package com.anpfuel.app.ui.coins

import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.rememberUpdatedState
import androidx.hilt.navigation.compose.hiltViewModel
import androidx.lifecycle.ViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.anpfuel.application.usecase.coins.CoinsAccount
import com.anpfuel.application.usecase.coins.CommunityMissions
import com.anpfuel.application.usecase.contribution.CheckContributionValidationUseCase
import com.anpfuel.application.usecase.contribution.GetOwnedContributionsUseCase
import com.anpfuel.domain.contribution.ContributionState
import dagger.hilt.android.lifecycle.HiltViewModel
import java.time.Duration
import java.time.Instant
import javax.inject.Inject
import javax.inject.Singleton
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.launch

/**
 * The celebration of a price whose screen was left before the answer of the
 * server. It lives in the memory of the process, belongs to the account that
 * sent the price, and shows once.
 */
@Singleton
class LatePriceSent internal constructor(
    private val account: CoinsAccount,
    private val community: CommunityMissions,
    private val contributions: GetOwnedContributionsUseCase,
    private val validation: CheckContributionValidationUseCase,
    private val scope: CoroutineScope,
    private val now: () -> Instant,
) {
    @Inject constructor(
        account: CoinsAccount,
        community: CommunityMissions,
        contributions: GetOwnedContributionsUseCase,
        validation: CheckContributionValidationUseCase,
    ) : this(account, community, contributions, validation, CoroutineScope(SupervisorJob() + Dispatchers.Main), Instant::now)

    internal class Ready(val owner: String?, val at: Instant, val sent: PriceSent)

    private val mutable = MutableStateFlow<Ready?>(null)
    internal val changes = mutable.asStateFlow()
    private var following: Job? = null

    /** What to show now. An old answer is news no more, and another account never sees it. */
    fun ready(): PriceSent? = mutable.value?.takeIf {
        it.owner == account.owner() && Duration.between(it.at, now()) in Duration.ZERO..NEWS
    }?.sent

    /** Watches the rows of the phone's queue. A newer price takes the place of an older one. */
    internal fun follow(commandIds: List<String>, before: PriceSentBefore, sent: PriceSending.Sent) {
        if (commandIds.isEmpty()) return
        start {
            repeat(CHECKS) {
                val states = try {
                    contributions.invoke().filter { it.commandId in commandIds }.map { it.state }
                } catch (cancelled: CancellationException) {
                    throw cancelled
                } catch (_: Exception) {
                    emptyList()
                }
                if (states.any { it == ContributionState.Rejected }) return@start null
                if (states.size == commandIds.size && states.all { it == ContributionState.Accepted || it == ContributionState.Pending }) {
                    return@start celebrated(before, sent.copy(stillValidating = ContributionState.Pending in states, commandIds = commandIds))
                }
                delay(CHECK_MILLIS)
            }
            null
        }
    }

    internal fun celebrate(before: PriceSentBefore, sent: PriceSending.Sent) = start { celebrated(before, sent) }

    private suspend fun celebrated(before: PriceSentBefore, sent: PriceSending.Sent) = celebration(community, validation, before, sent, now)

    fun shown() {
        mutable.value = null
    }

    private fun start(read: suspend () -> PriceSent?) {
        following?.cancel()
        mutable.value = null
        val owner = account.owner()
        following = scope.launch {
            val sent = read()
            if (sent != null && account.owner() == owner) mutable.value = Ready(owner, now(), sent)
        }
    }

    private companion object {
        /** As long as the capture screen itself watches. */
        const val CHECKS = 300
        const val CHECK_MILLIS = 2_000L
        val NEWS: Duration = Duration.ofMinutes(10)
    }
}

@HiltViewModel
class LatePriceSentViewModel @Inject constructor(internal val late: LatePriceSent) : ViewModel()

/** Comunidade, or first the celebration of a price that arrived after its screen was left. */
@Composable
internal fun WithLatePriceSent(
    onNextMission: (sentStationId: String) -> Unit,
    onJoin: () -> Unit,
    onHideTabs: (Boolean) -> Unit,
    viewModel: LatePriceSentViewModel = hiltViewModel(),
    community: @Composable () -> Unit,
) {
    val change by viewModel.late.changes.collectAsStateWithLifecycle()
    val sent = change?.let { viewModel.late.ready() }
    val hideTabs by rememberUpdatedState(onHideTabs)
    DisposableEffect(sent != null) {
        hideTabs(sent != null)
        onDispose { hideTabs(false) }
    }
    if (sent == null) {
        community()
    } else {
        PriceSentScreen(
            sent,
            onNextMission = { viewModel.late.shown(); onNextMission(sent.stationId) },
            onDone = viewModel.late::shown,
            onJoin = { viewModel.late.shown(); onJoin() },
        )
    }
}
