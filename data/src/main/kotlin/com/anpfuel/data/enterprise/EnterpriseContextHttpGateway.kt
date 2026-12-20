package com.anpfuel.data.enterprise

import com.anpfuel.application.enterprise.*
import com.anpfuel.domain.enterprise.EnterpriseDataMode
import com.anpfuel.domain.enterprise.EnterprisePanelGuide
import com.anpfuel.domain.enterprise.EnterpriseOrganizationState
import com.anpfuel.domain.enterprise.EnterpriseOrganizationStatus
import com.anpfuel.domain.enterprise.EnterprisePartition
import com.anpfuel.domain.enterprise.EnterpriseSuspensionReason
import java.time.Instant
import org.json.JSONObject

/** Minimal account-context display metadata only. Web permission hints never become Android authority. */
class EnterpriseContextHttpGateway(
    private val client: CompanyAccessClient,
    private val now: () -> Instant = Instant::now,
) : EnterpriseContextGateway {
    private val owner = CompanyAccessClient.Owner()
    override fun currentBinding(): EnterpriseAccessBinding? = client.currentBinding()
    override suspend fun open(): EnterpriseAccessResult<EnterpriseAccessBinding> = client.open(owner)
    override fun invalidate() = client.invalidate(owner)

    override suspend fun list(binding: EnterpriseAccessBinding, afterOrganizationId: String?): EnterpriseAccessResult<EnterpriseContextPage> {
        val body = JSONObject().put("limit", 100)
        if (afterOrganizationId != null) {
            try { EnterprisePartition.requireId(afterOrganizationId) }
            catch (_: Exception) { return EnterpriseAccessResult.Err(EnterpriseAccessError.UNAVAILABLE) }
            body.put("after_org_id", afterOrganizationId)
        }
        return decode(client.post(owner, binding, PREFIX + "list", body), binding) { root ->
            val values = root.getJSONArray("organizations")
            require(values.length() <= 100)
            val observedAt = now()
            val contexts = (0 until values.length()).map { summary(values.getJSONObject(it), binding, observedAt) }
            require(contexts.zipWithNext().all { (a, b) -> a.partition.organizationId < b.partition.organizationId })
            require(afterOrganizationId == null || contexts.all { it.partition.organizationId > afterOrganizationId })
            val next = root.strictString("next_after_org_id").ifEmpty { null }
            require(next == null || afterOrganizationId == null || next > afterOrganizationId)
            // An older server sends no notice of suspended access.
            val suspended = if (root.has("suspended_memberships")) root.getJSONArray("suspended_memberships")
                .let { names -> (0 until names.length()).map { names.getJSONObject(it).strictString("name") } } else emptyList()
            EnterpriseContextPage(contexts, next, suspended)
        }
    }

    override suspend fun read(binding: EnterpriseAccessBinding, context: EnterpriseContextSummary): EnterpriseAccessResult<EnterpriseContextSummary> {
        if (context.partition.ownerAccount != binding.accountId || context.partition.origin != binding.origin) {
            return EnterpriseAccessResult.Err(EnterpriseAccessError.ACCESS_DENIED)
        }
        return decode(client.post(owner, binding, PREFIX + "read", JSONObject().put("organization_id", context.partition.organizationId)
            .put("membership_id", context.membershipId)), binding) { root ->
            summary(root.getJSONObject("organization"), binding, now()).also {
                if (it.partition != context.partition || it.membershipId != context.membershipId || it.dataMode != context.dataMode) throw BindingDenied()
            }.copy(employeeId = employee(root), panelGuide = panelGuide(root))
        }
    }

    private fun summary(value: JSONObject, binding: EnterpriseAccessBinding, observedAt: Instant) = EnterpriseContextSummary(
        EnterprisePartition.of(binding.accountId, binding.origin, value.strictString("id")),
        value.strictString("membership_id"), value.strictString("name"),
        status = status(value, observedAt),
        dataMode = try {
            if (value.has("data_mode")) EnterpriseDataMode.valueOf(value.strictString("data_mode"))
            else EnterpriseDataMode.SYNTHETIC
        } catch (_: Exception) { throw BindingDenied() },
    )

    private fun panelGuide(root: JSONObject): EnterprisePanelGuide? {
        val hints = root.optJSONArray("permissions") ?: return null
        val values = mutableSetOf<String>()
        for (index in 0 until hints.length()) values.add(hints.opt(index) as? String ?: return null)
        return EnterprisePanelGuide.fromHints(values)
    }

    private fun status(value: JSONObject, observedAt: Instant): EnterpriseOrganizationStatus? {
        if (!value.has("state") && !value.has("suspension_reason")) return null
        return try {
            val state = EnterpriseOrganizationState.valueOf(value.strictString("state"))
            val reason = if (value.has("suspension_reason")) value.strictString("suspension_reason").takeIf { it.isNotEmpty() }
                ?.let(EnterpriseSuspensionReason::valueOf) else null
            EnterpriseOrganizationStatus(state, reason, observedAt)
        } catch (_: Exception) {
            // A closed or inconsistent lifecycle must not retain an earlier active display on this device.
            throw BindingDenied()
        }
    }

    /** EMP-TRIP-005 (B-BR-EMP-380): the member's own employee record, canonical when present; an older server omits it. */
    private fun employee(root: JSONObject): String? =
        if (!root.has("employee_id")) null else EnterprisePartition.requireId(root.strictString("employee_id"))

    private class BindingDenied : IllegalArgumentException("Enterprise context response unavailable")

    private fun <T> decode(result: EnterpriseAccessResult<JSONObject>, binding: EnterpriseAccessBinding, parser: (JSONObject) -> T): EnterpriseAccessResult<T> = when (result) {
        is EnterpriseAccessResult.Err -> result
        is EnterpriseAccessResult.Ok -> try {
            if (result.value.strictString("account_id") != binding.accountId) throw BindingDenied()
            EnterpriseAccessResult.Ok(parser(result.value))
        } catch (_: BindingDenied) { EnterpriseAccessResult.Err(EnterpriseAccessError.ACCESS_DENIED) }
        catch (_: Exception) { EnterpriseAccessResult.Err(EnterpriseAccessError.UNAVAILABLE) }
    }

    override fun toString(): String = "EnterpriseContextHttpGateway(redacted)"
    companion object { private const val PREFIX = "/v1/org-access/contexts/" }
}
