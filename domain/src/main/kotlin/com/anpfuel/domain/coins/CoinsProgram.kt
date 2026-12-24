package com.anpfuel.domain.coins

import java.time.Duration
import java.time.Instant
import java.time.LocalDate
import java.time.temporal.ChronoUnit

/** What the program shows to this person now. */
sealed interface CoinsProgram {
    /** There is a wallet to open: a member, or someone who left and still has coins. */
    val hasWallet: Boolean
        get() = when (this) {
            is Joined, is Paused -> true
            is NotJoined -> balance > 0 || pendingCoins > 0
            Unavailable -> false
        }

    /** The program runs, so missions, amounts and invitations may show. */
    val isOn: Boolean get() = this is Joined || this is NotJoined

    /** Off, older server or not known yet: the app says nothing about coins. */
    data object Unavailable : CoinsProgram

    /**
     * Turned off for somebody who took part (B-BR-COIN-17, -19): the balance
     * stays, waiting visits finish and the person may leave. The app shows
     * only the wallet, and nothing else about coins.
     */
    data class Paused(
        val balance: Int,
        val pendingCoins: Int,
        val joined: Boolean,
        val wallet: CoinsWallet?,
        val lastKnownAt: Instant? = null,
    ) : CoinsProgram

    /**
     * The program is on and the person did not join, or left; also without an
     * account. Leaving keeps the balance and its exchange; [wallet] is null when
     * only the numbers of an earlier read are known, and then [lastKnownAt] is set.
     */
    data class NotJoined(
        val signedIn: Boolean,
        val wallet: CoinsWallet? = null,
        val balance: Int = wallet?.balance ?: 0,
        val pendingCoins: Int = wallet?.pendingCoins ?: 0,
        val lastKnownAt: Instant? = null,
    ) : CoinsProgram

    /** [lastKnownAt] is set when the numbers are not from a read that just worked. */
    data class Joined(
        val balance: Int,
        val pendingCoins: Int,
        val wallet: CoinsWallet?,
        val lastKnownAt: Instant? = null,
    ) : CoinsProgram

    companion object {
        /**
         * [wallet] is null without an account or before the first read. Only
         * the missions read tells a person without an account that the program
         * is on. A wallet that cannot be read never invites to join, because
         * the person may have joined already.
         */
        fun of(signedIn: Boolean, wallet: CoinsWalletView?, missions: CoinsResult<MissionList>?): CoinsProgram {
            val missionsPay = missions?.valueOrNull()?.coins != null
            if (!signedIn) return if (missionsPay) NotJoined(signedIn = false) else Unavailable
            return when (wallet) {
                null -> Unavailable
                is CoinsWalletView.Current -> wallet.wallet.let {
                    when {
                        !it.enabled -> paused(it.balance, it.pendingCoins, it.membership.joined, it)
                        it.membership.joined -> Joined(it.balance, it.pendingCoins, it)
                        else -> NotJoined(signedIn = true, wallet = it)
                    }
                }
                is CoinsWalletView.LastKnown -> wallet.snapshot.let {
                    when {
                        !it.enabled -> paused(it.balance, it.pendingCoins, it.joined, wallet.wallet, it.savedAt)
                        it.joined -> Joined(it.balance, it.pendingCoins, wallet.wallet, it.savedAt)
                        else -> NotJoined(signedIn = true, wallet.wallet, it.balance, it.pendingCoins, it.savedAt)
                    }
                }
                is CoinsWalletView.Failed ->
                    if (wallet.failure == CoinsFailure.SESSION_REQUIRED && missionsPay) NotJoined(signedIn = false) else Unavailable
            }
        }

        private fun paused(balance: Int, pendingCoins: Int, joined: Boolean, wallet: CoinsWallet?, lastKnownAt: Instant? = null) =
            if (joined || balance > 0 || pendingCoins > 0) Paused(balance, pendingCoins, joined, wallet, lastKnownAt) else Unavailable
    }
}

/** Stations that the person represents, as far as the wallet was read (B-BR-COIN-07). */
val CoinsProgram.ownStationIds: Set<String>
    get() = when (this) {
        is CoinsProgram.Joined -> wallet
        is CoinsProgram.NotJoined -> wallet
        is CoinsProgram.Paused, CoinsProgram.Unavailable -> null
    }?.ownStationIds.orEmpty()

/** How much more this person can earn now (B-BR-COIN-09). */
sealed interface EarningRoom {
    /** "You can still earn at [stations] stations today." */
    data class Open(val stations: Int) : EarningRoom
    data class DayFull(val resetsAt: Instant?) : EarningRoom
    data class WeekFull(val resetsAt: Instant?) : EarningRoom
    data object Suspended : EarningRoom

    companion object {
        /** [unpaid] as in [CoinsWallet.stationsToday], the count of every screen. */
        fun of(wallet: CoinsWallet, now: Instant, unpaid: Set<String> = emptySet()): EarningRoom = with(wallet) {
            val left = limits.dayLimit - stationsToday(now, unpaid)
            when {
                earningSuspended -> Suspended
                limits.weekCoinsLeft == 0 -> WeekFull(limits.weekResetsAt)
                left <= 0 -> DayFull(limits.dayResetsAt)
                else -> Open(left)
            }
        }
    }
}

/** What still separates the person from an exchange; several may apply. */
sealed interface ExchangeStep {
    data class MissingCoins(val coins: Int) : ExchangeStep
    data class AccountAge(val readyAt: Instant, val daysLeft: Int) : ExchangeStep
    data class Visits(val done: Int, val needed: Int, val days: Int, val daysNeeded: Int) : ExchangeStep
    data object PremiumActive : ExchangeStep
    data object PremiumBankFull : ExchangeStep
    data class Suspended(val until: Instant?) : ExchangeStep
    data object ProgramOff : ExchangeStep

    /** The server refuses for a reason that this version does not know. */
    data object Unknown : ExchangeStep
}

/** The exchange card. [possible] only when the server allows it and nothing here contradicts it. */
data class ExchangeCard(val offer: CoinsOffer, val balance: Int, val steps: List<ExchangeStep>) {
    val possible: Boolean get() = steps.isEmpty()
    val missingCoins: Int get() = (offer.coins - balance).coerceAtLeast(0)
    val fraction: Float get() = (balance.toFloat() / offer.coins).coerceIn(0f, 1f)

    companion object {
        /** Null when the server offers nothing. */
        fun of(wallet: CoinsWallet, now: Instant): ExchangeCard? {
            val offer = wallet.mainOffer ?: return null
            val first = wallet.firstExchange
            val steps = buildList {
                if (!wallet.enabled || offer.reason == CoinsExchangeReason.OFF) add(ExchangeStep.ProgramOff)
                if (wallet.earningSuspended) {
                    add(ExchangeStep.Suspended(wallet.membership.suspendedUntil))
                }
                if (offer.reason == CoinsExchangeReason.PREMIUM_ACTIVE) add(ExchangeStep.PremiumActive)
                if (offer.reason == CoinsExchangeReason.PREMIUM_BANK_FULL) add(ExchangeStep.PremiumBankFull)
                if (wallet.balance < offer.coins) add(ExchangeStep.MissingCoins(offer.coins - wallet.balance))
                if (!first.ready) {
                    first.accountReadyAt?.takeIf { now.isBefore(it) }?.let { add(ExchangeStep.AccountAge(it, daysUntil(now, it))) }
                    if (first.visits < first.visitsNeeded || first.days < first.daysNeeded) {
                        add(ExchangeStep.Visits(first.visits, first.visitsNeeded, first.days, first.daysNeeded))
                    }
                }
                if (isEmpty() && !(offer.available && offer.reason == CoinsExchangeReason.OK)) add(ExchangeStep.Unknown)
            }
            return ExchangeCard(offer, wallet.balance, steps)
        }

        private fun daysUntil(now: Instant, end: Instant): Int =
            ((ChronoUnit.SECONDS.between(now, end) + SECONDS_PER_DAY - 1) / SECONDS_PER_DAY).toInt()

        private const val SECONDS_PER_DAY = 86_400L
    }
}

/** What a row of the wallet says about one visit. */
sealed interface CoinVisitStory {
    /** The server waits for the other prices of the board. */
    data object Checking : CoinVisitStory

    /**
     * Coins on the way ([credited] false) or in the balance; [line] is null
     * when the week limit cut them. [held] when the 48 hours passed and a
     * dispute or a suspension keeps them waiting (B-BR-COIN-12).
     */
    data class Earned(
        val coins: Int,
        val credited: Boolean,
        val inReview: Boolean,
        val line: EarningLine?,
        val held: Boolean = false,
    ) : CoinVisitStory
    data class NoCoins(val reason: CoinVisitReason) : CoinVisitStory

    /** A state of a newer server. */
    data object Unknown : CoinVisitStory

    companion object {
        /** The server releases in passes of one minute; until this passed nothing is late. */
        private val RELEASE_MARGIN = Duration.ofMinutes(10)

        fun of(visit: CoinVisit, now: Instant): CoinVisitStory = when (visit.state) {
            CoinVisitState.OPEN -> Checking
            CoinVisitState.PENDING, CoinVisitState.CREDITED -> Earned(
                visit.coins,
                credited = visit.state == CoinVisitState.CREDITED,
                inReview = visit.inReview && visit.state == CoinVisitState.PENDING,
                line = EarningLine.of(visit.coins),
                held = visit.state == CoinVisitState.PENDING && !visit.inReview &&
                    visit.releaseAt?.plus(RELEASE_MARGIN)?.isBefore(now) == true,
            )
            CoinVisitState.CLOSED -> NoCoins(visit.reason ?: CoinVisitReason.UNKNOWN)
            CoinVisitState.UNKNOWN -> Unknown
        }
    }
}

/** The line of the amounts table (policy `coins-v1`), read from the coins paid. */
enum class EarningLine(val coins: Int) {
    STALE_STATION(CoinsPolicyV1.STALE_STATION_COINS),
    UPDATED_PRICE(CoinsPolicyV1.UPDATED_PRICE_COINS),
    CONFIRMATION(CoinsPolicyV1.CONFIRMATION_COINS),
    ;

    companion object {
        fun of(coins: Int): EarningLine? = entries.firstOrNull { it.coins == coins }
    }
}

/** The coin day of an instant, which is a calendar day of Brasília. */
fun coinDay(at: Instant): LocalDate = at.atZone(COINS_ZONE).toLocalDate()
