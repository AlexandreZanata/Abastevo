package com.anpfuel.application.usecase.premium

import com.anpfuel.application.port.AdPlayback
import com.anpfuel.application.port.RewardedAdHost
import com.anpfuel.application.port.RewardedAdPlayer
import com.anpfuel.application.portable.AuthSessionStore
import com.anpfuel.domain.premium.AdRewardOffer
import com.anpfuel.domain.premium.AdRewardPollPolicy
import com.anpfuel.domain.premium.AdRewardRead
import com.anpfuel.domain.premium.AdRewardReason
import com.anpfuel.domain.premium.AdRewardRules
import com.anpfuel.domain.premium.AdRewardTicketState
import com.anpfuel.domain.premium.AdTicketIssue
import com.anpfuel.domain.repository.AdRewardGateway
import java.time.Duration
import java.time.Instant
import java.util.UUID
import kotlinx.coroutines.delay
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock

/** What one "Watch an ad" tap ended with (BUC-ADS-01..04). */
sealed interface AdRewardOutcome {
    /** The server credited the ticket; [earnedUntil] is the new ad-earned end. */
    data class Credited(val earnedUntil: Instant?, val minutes: Int, val offer: AdRewardOffer) : AdRewardOutcome

    /** The ad was watched but the server has not confirmed the credit yet. */
    data class Confirming(val offer: AdRewardOffer?) : AdRewardOutcome

    /** The server refused or let the ticket expire: nothing was credited. */
    data class Refused(val offer: AdRewardOffer) : AdRewardOutcome

    /** Closed before the reward: nothing earned. */
    data object NotEarned : AdRewardOutcome

    /** No consent, no ad or no ad shown: nothing earned and nothing lost. */
    data object NoAd : AdRewardOutcome

    /** A limit of B-BR-ADS-03/04 refused the ticket before any ad. */
    data class LimitReached(val reason: AdRewardReason, val resetsAt: Instant?, val offer: AdRewardOffer?) : AdRewardOutcome

    data object SignInRequired : AdRewardOutcome

    data object OwnerChanged : AdRewardOutcome

    data object Denied : AdRewardOutcome

    data object Unavailable : AdRewardOutcome
}

/**
 * B-BR-ADS-02: a server ticket first, then the ad with the ticket as SSV
 * custom data, then the ticket read back from the server. The SDK's reward
 * callback only starts the read; Premium time is reported only when the
 * server says the ticket was credited. The open ticket of an ad that did not
 * play serves the next tap (BUC-ADS-02), so keep one instance per process.
 */
class EarnPremiumWithAdUseCase(
    private val gateway: AdRewardGateway,
    private val player: RewardedAdPlayer,
    private val sessions: AuthSessionStore,
    private val newId: () -> String = { UUID.randomUUID().toString() },
    private val wait: suspend (Duration) -> Unit = { delay(it.toMillis()) },
    private val policy: AdRewardPollPolicy = AdRewardPollPolicy.DEFAULT,
    private val clock: () -> Instant = Instant::now,
) {
    /** A ticket whose ad did not play: nothing can credit it but a later ad. */
    private data class Unplayed(val owner: String, val ticketId: String, val expiresAt: Instant)

    private val lock = Mutex()
    private var unplayed: Unplayed? = null

    /** [onConfirming] runs once the ad was watched and the server read-back starts. */
    suspend operator fun invoke(host: RewardedAdHost, onConfirming: () -> Unit = {}): AdRewardOutcome =
        lock.withLock { earn(host, onConfirming) }

    private suspend fun earn(host: RewardedAdHost, onConfirming: () -> Unit): AdRewardOutcome {
        if (!player.available) return AdRewardOutcome.NoAd
        val owner = owner() ?: return AdRewardOutcome.SignInRequired
        val ticket = reuse(owner) ?: when (val issue = gateway.issueTicket(owner, newId())) {
            is AdTicketIssue.Issued -> Unplayed(owner, issue.ticketId, issue.expiresAt)
            is AdTicketIssue.Limited -> return limited(owner)
            AdTicketIssue.SignInRequired -> return AdRewardOutcome.SignInRequired
            AdTicketIssue.OwnerChanged -> return AdRewardOutcome.OwnerChanged
            AdTicketIssue.Denied -> return AdRewardOutcome.Denied
            AdTicketIssue.Unavailable,
            AdTicketIssue.Invalid,
            -> return AdRewardOutcome.Unavailable
        }
        if (owner() != owner) return AdRewardOutcome.OwnerChanged
        val playback = player.show(host, ticket.ticketId)
        if (owner() != owner) return AdRewardOutcome.OwnerChanged
        return when (playback) {
            AdPlayback.EARNED -> {
                // Its callback may still arrive, so the ticket is never reused.
                onConfirming()
                confirm(owner, ticket.ticketId)
            }
            AdPlayback.CLOSED -> {
                unplayed = ticket
                AdRewardOutcome.NotEarned
            }
            AdPlayback.UNAVAILABLE,
            AdPlayback.FAILED,
            -> {
                unplayed = ticket
                AdRewardOutcome.NoAd
            }
        }
    }

    private fun owner(): String? = sessions.load()?.accountId?.takeIf { it.isNotBlank() }

    /** The kept ticket, taken only when it is the owner's, has time left and the server still reads it open. */
    private suspend fun reuse(owner: String): Unplayed? {
        val kept = unplayed ?: return null
        unplayed = null
        if (kept.owner != owner || !AdRewardRules.reusable(kept.expiresAt, clock())) return null
        val read = gateway.offer(owner, kept.ticketId) as? AdRewardRead.Ok ?: return null
        val ticket = read.offer.ticket?.takeIf { it.id == kept.ticketId } ?: return null
        return kept.takeIf { ticket.state == AdRewardTicketState.OPEN }
    }

    /** The offer names the limit and when ads come back; an unreadable offer still shows no ad. */
    private suspend fun limited(owner: String): AdRewardOutcome {
        val read = gateway.offer(owner)
        val offer = (read as? AdRewardRead.Ok)?.offer
        val reason = offer?.reason?.takeIf { it != AdRewardReason.OK } ?: AdRewardReason.UNKNOWN
        return AdRewardOutcome.LimitReached(reason, offer?.dayResetsAt, offer)
    }

    private suspend fun confirm(owner: String, ticketId: String): AdRewardOutcome {
        var last: AdRewardOffer? = null
        repeat(policy.attempts) {
            wait(policy.interval)
            if (owner() != owner) return AdRewardOutcome.OwnerChanged
            when (val read = gateway.offer(owner, ticketId)) {
                is AdRewardRead.Ok -> {
                    last = read.offer
                    val ticket = read.offer.ticket?.takeIf { it.id == ticketId }
                    when (ticket?.state) {
                        AdRewardTicketState.CREDITED ->
                            return AdRewardOutcome.Credited(read.offer.earnedUntil, ticket.creditedMinutes, read.offer)
                        AdRewardTicketState.REFUSED,
                        AdRewardTicketState.EXPIRED,
                        -> return AdRewardOutcome.Refused(read.offer)
                        AdRewardTicketState.OPEN,
                        AdRewardTicketState.UNKNOWN,
                        null,
                        -> Unit
                    }
                }
                AdRewardRead.SignInRequired -> return AdRewardOutcome.SignInRequired
                AdRewardRead.OwnerChanged -> return AdRewardOutcome.OwnerChanged
                AdRewardRead.Denied -> return AdRewardOutcome.Denied
                AdRewardRead.Unavailable,
                AdRewardRead.Invalid,
                -> Unit
            }
        }
        return AdRewardOutcome.Confirming(last)
    }
}
