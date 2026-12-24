package com.anpfuel.data.remote.coins

import com.anpfuel.application.portable.AuthFlow
import com.anpfuel.data.remote.PhotoProofTransport
import com.anpfuel.domain.coins.CityGoal
import com.anpfuel.domain.coins.CoinsFailure
import com.anpfuel.domain.coins.CoinsGateway
import com.anpfuel.domain.coins.CoinsMembership
import com.anpfuel.domain.coins.CoinsRedemption
import com.anpfuel.domain.coins.CoinsResult
import com.anpfuel.domain.coins.CoinsWallet
import com.anpfuel.domain.coins.CommunityMissionsGateway
import com.anpfuel.domain.coins.MissionList
import com.anpfuel.domain.coins.MissionQuery
import com.anpfuel.domain.coins.MonthlyRanking
import com.anpfuel.domain.coins.OwnStanding
import com.anpfuel.domain.coins.StationGuardian
import com.anpfuel.domain.community.DriverRanking
import com.anpfuel.domain.community.FeedCity
import java.time.Duration
import java.time.Instant
import okhttp3.OkHttpClient

/**
 * Keeps the answer "the program is off" for [CLOSED_FOR], so a server without
 * it, or with it switched off, is not asked again on each return to a screen.
 * It never keeps an answer of an open program, a failure of the network or a
 * position, and every command goes to the server. Use one instance for both
 * gateways of the process.
 */
class CoinsClosedMemory internal constructor(
    private val coins: CoinsGateway,
    private val community: CommunityMissionsGateway,
    private val clock: () -> Instant = Instant::now,
) : CoinsGateway by coins, CommunityMissionsGateway by community {
    private val wallet = Closed<CoinsWallet> { !it.enabled }
    private val missions = Closed<MissionList> { it.coins == null }
    private val goal = Closed<CityGoal?>()
    private val ranking = Closed<MonthlyRanking>()
    private val guardian = Closed<StationGuardian?>()
    private val standing = Closed<OwnStanding>()

    override suspend fun wallet(owner: String) = wallet.read(owner) { coins.wallet(owner) }

    override suspend fun missions(query: MissionQuery) =
        missions.read((query as? MissionQuery.InCity)?.city?.code) { community.missions(query) }

    override suspend fun goal(city: FeedCity) = goal.read(null) { community.goal(city) }

    override suspend fun monthlyRanking(area: DriverRanking) = ranking.read(null) { community.monthlyRanking(area) }

    override suspend fun guardian(stationId: String) = guardian.read(null) { community.guardian(stationId) }

    override suspend fun standing(owner: String, city: FeedCity) = standing.read(null) { community.standing(owner, city) }

    override suspend fun join(owner: String, installationId: String, termsVersion: String): CoinsResult<CoinsMembership> =
        command { coins.join(owner, installationId, termsVersion) }

    override suspend fun leave(owner: String): CoinsResult<CoinsMembership> = command { coins.leave(owner) }

    override suspend fun showGuardian(owner: String, show: Boolean): CoinsResult<CoinsMembership> = command { coins.showGuardian(owner, show) }

    override suspend fun redeem(owner: String, offerId: String, operationId: String): CoinsResult<CoinsRedemption> =
        command { coins.redeem(owner, offerId, operationId) }

    /** A person who acted wants to see what the server says now. */
    private suspend fun <T> command(call: suspend () -> T): T {
        listOf(wallet, missions, goal, ranking, guardian, standing).forEach { it.forget() }
        return call()
    }

    /** One route. [says] tells whether a good answer means that the program is off. */
    private inner class Closed<T>(private val says: (T) -> Boolean = { false }) {
        private inner class Kept(val at: Instant, val subject: String?, val answer: CoinsResult<T>)

        @Volatile private var kept: Kept? = null

        /** A refusal stands for every request, a good answer only for the same [subject]; null keeps no good answer. */
        suspend fun read(subject: String?, ask: suspend () -> CoinsResult<T>): CoinsResult<T> {
            kept?.takeIf { Duration.between(it.at, clock()) in Duration.ZERO..CLOSED_FOR }
                ?.takeIf { it.answer is CoinsResult.Failed || it.subject == subject }
                ?.let { return it.answer }
            val answer = ask()
            val closed = when (answer) {
                is CoinsResult.Ok -> subject != null && says(answer.value)
                is CoinsResult.Failed -> answer.failure == CoinsFailure.OFF
            }
            kept = if (closed) Kept(clock(), subject, answer) else null
            return answer
        }

        fun forget() {
            kept = null
        }
    }

    companion object {
        val CLOSED_FOR: Duration = Duration.ofMinutes(10)

        fun create(http: OkHttpClient, baseUrl: String, proof: PhotoProofTransport, auth: AuthFlow): CoinsClosedMemory {
            val transport = CoinsHttp(http, baseUrl)
            val proofs = AccountCoinsProofs(proof, auth)
            return CoinsClosedMemory(CoinsHttpClient(transport, proofs), CommunityMissionsHttpClient(transport, proofs))
        }
    }
}
