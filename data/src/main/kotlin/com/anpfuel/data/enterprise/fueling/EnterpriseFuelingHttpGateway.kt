package com.anpfuel.data.enterprise.fueling

import com.anpfuel.application.enterprise.EnterpriseAccessError
import com.anpfuel.application.enterprise.EnterpriseAccessResult
import com.anpfuel.application.enterprise.EnterpriseContextSummary
import com.anpfuel.application.enterprise.fueling.FuelingAuthorReviewGateway
import com.anpfuel.data.enterprise.CompanyAccessClient
import com.anpfuel.data.enterprise.CompanyAccessClient.AuthorRoute
import com.anpfuel.data.enterprise.strictString
import com.anpfuel.domain.enterprise.EnterpriseTime
import com.anpfuel.domain.enterprise.EnterpriseValues
import com.anpfuel.domain.enterprise.fueling.FillLevel
import com.anpfuel.domain.enterprise.fueling.FuelProduct
import com.anpfuel.domain.enterprise.fueling.FuelingAuthorReview
import com.anpfuel.domain.enterprise.fueling.FuelingReviewState
import com.anpfuel.domain.enterprise.fueling.FuelingRevisionValues
import org.json.JSONObject

/** Author-only review status and the values of its revision. The reviewer route, attachments and notes are intentionally outside this contract. */
class EnterpriseFuelingHttpGateway(private val client: CompanyAccessClient) : FuelingAuthorReviewGateway {
    private val owner = CompanyAccessClient.Owner()

    override suspend fun read(context: EnterpriseContextSummary, fuelingId: String): EnterpriseAccessResult<FuelingAuthorReview> {
        return when (val result = client.postForAuthor(owner, context, fuelingId, AuthorRoute.READ_FUELING, JSONObject().put("include_values", true))) {
            is EnterpriseAccessResult.Err -> result
            is EnterpriseAccessResult.Ok -> try {
                val value = result.value
                require(value.keys().asSequence().toSet() == setOf("fueling_id", "state", "revision", "sequence", "reason", "recorded_at", "data_mode", "values"))
                if (value.strictString("fueling_id") != fuelingId || value.strictString("data_mode") != context.dataMode.name)
                    return EnterpriseAccessResult.Err(EnterpriseAccessError.ACCESS_DENIED)
                val current = value.getJSONObject("values")
                require(current.keys().asSequence().toSet() == setOf("product", "unit", "quantity", "paid_centavos", "fill"))
                val product = FuelProduct.valueOf(current.strictString("product"))
                require(current.strictString("unit") == product.unit.name)
                EnterpriseAccessResult.Ok(FuelingAuthorReview(fuelingId, FuelingReviewState.valueOf(value.strictString("state")),
                    value.counter("revision"), value.counter("sequence"), value.strictString("reason"),
                    EnterpriseTime.parseInstant(value.strictString("recorded_at")), FuelingRevisionValues(product,
                        EnterpriseValues.parseQuantityMilli(current.strictString("quantity")),
                        EnterpriseValues.parseCentavos(current.strictString("paid_centavos")), FillLevel.parse(current.strictString("fill")))))
            } catch (_: Exception) { EnterpriseAccessResult.Err(EnterpriseAccessError.UNAVAILABLE) }
        }
    }

    private fun JSONObject.counter(field: String) = when (val raw = get(field)) {
        is Int -> raw.toLong()
        is Long -> raw
        else -> throw IllegalArgumentException()
    }

    override fun toString(): String = "EnterpriseFuelingHttpGateway(redacted)"
}
