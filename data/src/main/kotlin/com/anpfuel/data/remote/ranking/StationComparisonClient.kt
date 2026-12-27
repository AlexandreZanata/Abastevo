package com.anpfuel.data.remote.ranking

import com.anpfuel.application.portable.AuthApiResult
import com.anpfuel.application.portable.AuthFlow
import com.anpfuel.application.portable.AuthSessionStore
import com.anpfuel.data.mapper.WireFuelMapper
import com.anpfuel.data.remote.OkHttpClientFactory
import com.anpfuel.data.remote.PhotoOperationRefused
import com.anpfuel.data.remote.PhotoProofTransport
import com.anpfuel.domain.comparison.ComparisonState
import com.anpfuel.domain.comparison.StationComparison
import com.anpfuel.domain.valueobject.FuelProduct
import java.math.BigDecimal
import java.math.RoundingMode
import java.time.LocalDate
import java.time.ZoneId
import java.util.UUID
import javax.inject.Inject
import javax.inject.Singleton
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import org.json.JSONArray
import org.json.JSONObject

@Singleton
class StationComparisonClient internal constructor(
    private val auth: AuthFlow,
    private val sessions: AuthSessionStore,
    private val proof: PhotoProofTransport,
    private val ranking: PriceRankingHttpClient,
    private val history: ComparisonHistory,
) {
    @Inject constructor(
        auth: AuthFlow,
        sessions: AuthSessionStore,
        proof: PhotoProofTransport,
        ranking: PriceRankingHttpClient,
    ) : this(auth, sessions, proof, ranking, ComparisonHistory(OkHttpClientFactory.createForApiReads(), proof.origin))

    suspend fun read(id: String, fuel: FuelProduct, uf: String?): ComparisonState = withContext(Dispatchers.IO) {
        try {
            require(UUID.fromString(id).toString() == id)
            val initial = sessions.load()
            val report = if (initial == null) null else {
                val live = checkNotNull((auth.refreshSession() as? AuthApiResult.Ok)?.value)
                check(live.accountId == initial.accountId && live.familyId == initial.familyId)
                val scope = proof.localScope()
                check(scope.startsWith("account:${initial.accountId}:"))
                val request = JSONObject().put("station_ids", JSONArray().put(id))
                    .put("family_id", live.familyId).put("access_token", live.accessToken)
                try {
                    val doc = proof.post("/v1/prices/comparison", UUID.randomUUID().toString(), request, scope)
                    decodeComparison(doc, id, fuel)
                } catch (e: PhotoOperationRefused) {
                    if (e.status != 403 || e.code != "official.capability-required") throw e
                    null
                }
            }
            val result = when (report) {
                null -> ComparisonState.preview(history.weeks(id, fuel), LocalDate.now(ZoneId.of("America/Sao_Paulo")))
                is ComparisonState.Available -> ComparisonState.Available(withBounds(report.report, fuel, uf))
                else -> report
            }
            check(sessions.load()?.familyId == initial?.familyId)
            result
        } catch (e: CancellationException) {
            throw e
        } catch (_: Exception) {
            ComparisonState.Unavailable
        }
    }

    private suspend fun withBounds(report: StationComparison, fuel: FuelProduct, uf: String?): StationComparison {
        if (report.mean == null || uf == null) return report
        return try {
            val page = ranking.rank(PriceRankingParams(
                fuel = WireFuelMapper.toWire(fuel), unit = fuel.unitWire, geography = "MUNICIPALITY",
                uf = uf, ibgeCode = report.municipality, metric = "AREA_MEAN", groupBy = "MUNICIPALITY",
                sort = "ASC", limit = 1, cursor = null, surveyWeekStart = report.cityDay.toString(),
            ))
            val area = page.areas.single()
            require(page.surveyWeekStart == report.cityDay.toString() && area.ibgeCode == report.municipality)
            require(area.state == uf && area.level == "MUNICIPALITY" && area.observations == report.observations.toLong())
            val average = BigDecimal(area.meanNumerator.toLong()).divide(BigDecimal(area.meanDenominator.toLong()), 0, RoundingMode.HALF_UP)
            require(average.longValueExact() == report.mean)
            report.withRange(area.minMilliBrl, area.maxMilliBrl)
        } catch (e: CancellationException) {
            throw e
        } catch (_: Exception) {
            report
        }
    }
}
