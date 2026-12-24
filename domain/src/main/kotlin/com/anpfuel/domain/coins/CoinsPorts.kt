package com.anpfuel.domain.coins

import com.anpfuel.domain.community.DriverRanking
import com.anpfuel.domain.community.FeedCity
import java.time.Instant

enum class CoinsFailure {
    /** The program is off, or the server is older than it (404). */
    OFF,
    NOT_JOINED,
    DEVICE_IN_USE,
    TERMS_OUTDATED,
    SUSPENDED,
    INSUFFICIENT_BALANCE,
    FIRST_EXCHANGE,
    PREMIUM_ACTIVE,
    PREMIUM_BANK_FULL,
    SESSION_REQUIRED,
    OFFLINE,
    UNAVAILABLE,
    ;

    /** Nothing was decided: the last known state stays valid and a retry may work. */
    val transient: Boolean get() = this == OFFLINE || this == UNAVAILABLE

    companion object {
        /** An exchange refused with a reason; null when the reason refuses nothing. */
        fun ofExchange(reason: CoinsExchangeReason): CoinsFailure? = when (reason) {
            CoinsExchangeReason.OK -> null
            CoinsExchangeReason.OFF -> OFF
            CoinsExchangeReason.SUSPENDED -> SUSPENDED
            CoinsExchangeReason.FIRST_EXCHANGE -> FIRST_EXCHANGE
            CoinsExchangeReason.INSUFFICIENT_BALANCE -> INSUFFICIENT_BALANCE
            CoinsExchangeReason.PREMIUM_ACTIVE -> PREMIUM_ACTIVE
            CoinsExchangeReason.PREMIUM_BANK_FULL -> PREMIUM_BANK_FULL
            CoinsExchangeReason.UNKNOWN -> UNAVAILABLE
        }
    }
}

sealed interface CoinsResult<out T> {
    data class Ok<T>(val value: T) : CoinsResult<T>
    data class Failed(val failure: CoinsFailure) : CoinsResult<Nothing>
}

fun <T> CoinsResult<T>.valueOrNull(): T? = (this as? CoinsResult.Ok)?.value

/**
 * Private routes of the program. [owner] is the signed-in account that asked;
 * an adapter answers SESSION_REQUIRED when another account is active. Every
 * expected failure comes back as a value, only cancellation is thrown.
 */
interface CoinsGateway {
    suspend fun wallet(owner: String): CoinsResult<CoinsWallet>

    /** Newest first, older than [before]; null starts with the newest. */
    suspend fun ledger(owner: String, before: Long?): CoinsResult<CoinsLedgerPage>
    suspend fun join(owner: String, installationId: String, termsVersion: String): CoinsResult<CoinsMembership>
    suspend fun leave(owner: String): CoinsResult<CoinsMembership>
    suspend fun showGuardian(owner: String, show: Boolean): CoinsResult<CoinsMembership>

    /** A repeated [operationId] returns the first result. */
    suspend fun redeem(owner: String, offerId: String, operationId: String): CoinsResult<CoinsRedemption>
}

/** Community reads that also work without joining. An older server answers OFF. */
interface CommunityMissionsGateway {
    suspend fun missions(query: MissionQuery): CoinsResult<MissionList>

    /** Null for a city without an active station, which has nothing to reach. */
    suspend fun goal(city: FeedCity): CoinsResult<CityGoal?>

    /** The current month of [area]. */
    suspend fun monthlyRanking(area: DriverRanking): CoinsResult<MonthlyRanking>

    /** Null when the station shows no guardian; the reason is never told. */
    suspend fun guardian(stationId: String): CoinsResult<StationGuardian?>
    suspend fun standing(owner: String, city: FeedCity): CoinsResult<OwnStanding>
}

/** The random identifier of B-BR-COIN-02, shared by the accounts of the phone. */
interface CoinsInstallation {
    /** Creates it on the first call, which only joining makes. Null when the phone cannot keep it. */
    fun forJoining(): String?
}

interface CoinsSnapshotStore {
    /** The snapshot of exactly this account, or null. */
    fun load(accountId: String): CoinsSnapshot?
    fun save(snapshot: CoinsSnapshot)

    /** Forgets it when the account leaves the phone. */
    fun clear()
}

/**
 * One exchange that was asked for. [operationId] makes a repetition return the
 * first result (B-BR-COIN-16). A newer exchange than [ledgerBefore], the last
 * entry of the ledger that the phone knew then, proves that it happened.
 */
data class CoinsExchange(
    val accountId: String,
    val offerId: String,
    val operationId: String,
    val ledgerBefore: Long? = null,
) {
    init {
        require(accountId.isNotBlank() && offerId.isNotBlank() && operationId.isNotBlank())
    }
}

/** Keeps the exchange without a clear answer until there is one, also when the app closes meanwhile. */
interface CoinsExchangeStore {
    fun load(): CoinsExchange?

    /** True only when it is on disk. */
    fun save(exchange: CoinsExchange): Boolean
    fun clear()
}

/** Whether the account joined, as far as this phone knows. Unknown counts as no. */
fun CoinsSnapshotStore.joined(accountId: String?): Boolean =
    accountId != null && load(accountId)?.let { it.enabled && it.joined } == true

/** A wallet answer, or what is left of an earlier one. */
sealed interface CoinsWalletView {
    data class Current(val wallet: CoinsWallet) : CoinsWalletView

    /** The read failed for now. [wallet] exists when this process already read it. */
    data class LastKnown(val snapshot: CoinsSnapshot, val wallet: CoinsWallet?, val failure: CoinsFailure) : CoinsWalletView {
        val at: Instant get() = snapshot.savedAt
    }

    data class Failed(val failure: CoinsFailure) : CoinsWalletView
}
