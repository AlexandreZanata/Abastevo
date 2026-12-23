package com.anpfuel.data.remote.coins

import com.anpfuel.application.portable.AuthFlow
import com.anpfuel.data.remote.PhotoProofTransport
import com.anpfuel.data.remote.premium.StoreOwnerChanged
import com.anpfuel.data.remote.premium.StorePurchaseHttpClient
import com.anpfuel.domain.coins.CoinsFailure
import com.anpfuel.domain.coins.CoinsGateway
import com.anpfuel.domain.coins.CoinsLedgerPage
import com.anpfuel.domain.coins.CoinsMembership
import com.anpfuel.domain.coins.CoinsRedemption
import com.anpfuel.domain.coins.CoinsResult
import com.anpfuel.domain.coins.CoinsWallet
import java.util.UUID
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import org.json.JSONObject

/** The proofs of the account that asks. Both refuse when another account is active. */
internal interface CoinsOwnerProofs {
    /** `family_id` and `access_token` of a live session of [owner]. */
    suspend fun session(owner: String): JSONObject

    /** Sends [body] with the session and the signature of the device key of [owner]. */
    suspend fun signed(path: String, operationId: String, owner: String, body: JSONObject): JSONObject
    suspend fun isActive(owner: String): Boolean
}

/** Refreshes the session and signs exactly like a purchase verification. */
internal class AccountCoinsProofs(private val proof: PhotoProofTransport, private val auth: AuthFlow) : CoinsOwnerProofs {
    override suspend fun session(owner: String): JSONObject {
        val live = StorePurchaseHttpClient.liveSession(auth, owner)
        return JSONObject().put("family_id", live.familyId).put("access_token", live.accessToken)
    }

    override suspend fun signed(path: String, operationId: String, owner: String, body: JSONObject): JSONObject {
        val session = session(owner)
        val scope = proof.localScope()
        if (!scope.startsWith("account:$owner:")) throw StoreOwnerChanged()
        body.keys().forEach { session.put(it, body.get(it)) }
        return proof.post(path, operationId, session, scope)
    }

    override suspend fun isActive(owner: String): Boolean = withContext(Dispatchers.IO) {
        when (val state = auth.rehydrate()) {
            is AuthFlow.AuthState.Active -> state.session.accountId == owner
            is AuthFlow.AuthState.NeedsRefresh -> state.session.accountId == owner
            else -> false
        }
    }
}

/**
 * Owner routes of Abastevo Coins (docs/product/community/coins.md). The reads
 * carry the session proof; joining, leaving, the guardian title and the
 * exchange also carry the signature of the device. Nothing is repeated here:
 * a lost answer comes back as OFFLINE or UNAVAILABLE and the caller decides.
 */
class CoinsHttpClient internal constructor(
    private val http: CoinsHttp,
    private val proofs: CoinsOwnerProofs,
) : CoinsGateway {
    override suspend fun wallet(owner: String): CoinsResult<CoinsWallet> =
        owned(owner) { CoinsJson.wallet(http.post("$ROOT/wallet", proofs.session(owner))) }

    override suspend fun ledger(owner: String, before: Long?): CoinsResult<CoinsLedgerPage> = owned(owner) {
        val body = proofs.session(owner).put("limit", CoinsJson.MAX_LEDGER)
        if (before != null) body.put("before", before)
        CoinsJson.ledger(http.post("$ROOT/ledger", body), before)
    }

    override suspend fun join(owner: String, installationId: String, termsVersion: String): CoinsResult<CoinsMembership> =
        membership(owner, "join", JSONObject().put("installation_id", installationId).put("terms_version", termsVersion)) { it.joined }

    override suspend fun leave(owner: String): CoinsResult<CoinsMembership> = membership(owner, "leave", JSONObject()) { !it.joined }

    override suspend fun showGuardian(owner: String, show: Boolean): CoinsResult<CoinsMembership> =
        membership(owner, "settings", JSONObject().put("show_guardian", show)) { it.showGuardian == show }

    /** An answer that this version cannot read is no failure of the exchange, so it stays UNAVAILABLE and open. */
    override suspend fun redeem(owner: String, offerId: String, operationId: String): CoinsResult<CoinsRedemption> = owned(owner) {
        val body = JSONObject().put("operation_id", operationId).put("offer", offerId)
        CoinsJson.redemption(proofs.signed("$ROOT/redeem", operationId, owner, body), offerId, operationId)
    }

    /** [done] tells whether the answer shows what the command asked for. */
    private suspend fun membership(owner: String, route: String, body: JSONObject, done: (CoinsMembership) -> Boolean) = owned(owner) {
        CoinsJson.membership(proofs.signed("$ROOT/$route", UUID.randomUUID().toString(), owner, body))
            .also { if (!done(it)) throw CoinsMalformed("membership") }
    }

    /** An answer that arrives after the account changed belongs to nobody on the screen. */
    private suspend fun <T> owned(owner: String, call: suspend () -> T): CoinsResult<T> = ownedResult(proofs, owner, call)

    companion object {
        private const val ROOT = "/v1/coins"

        internal suspend fun <T> ownedResult(proofs: CoinsOwnerProofs, owner: String, call: suspend () -> T): CoinsResult<T> = coinsResult {
            if (owner.isBlank()) throw CoinsRefused(CoinsFailure.SESSION_REQUIRED)
            val answer = runCatching { call() }
            if (!proofs.isActive(owner)) throw CoinsRefused(CoinsFailure.SESSION_REQUIRED)
            answer.getOrThrow()
        }
    }
}
