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
            }.copy(employeeId = employee(root), panelGuide = panelGuide(root), fieldGpsUntil = gpsHint(root))
        }
    }

    internal suspend fun driver(binding: EnterpriseAccessBinding, context: EnterpriseContextSummary, task: DriverTask,
        operation: String?): EnterpriseAccessResult<JSONObject> {
        require(task.write == (operation != null))
        val body = JSONObject()
        if (operation != null) body.put("schema_version", 1).put("operation_id", EnterprisePartition.requireId(operation))
        fun window(period: DriverPeriod) {
            body.put("starts_at", period.start.toString()).put("ends_at", period.end.toString())
        }
        val path = when (task) {
            is DriverTask.Workshop -> {
                body.put("incident_id", task.report)
                "maintenance/requests/mine/" + if (task.request) "create" else "status"
            }
            is DriverTask.Schedule -> {
                window(DriverPeriod.day(task.day))
                "fleet/assets/${task.asset}/reservations/mine/list"
            }
            is DriverTask.Cancel -> {
                body.put("reservation_id", task.reservation)
                "fleet/assets/${task.asset}/reservations/mine/cancel"
            }
            is DriverTask.Reserve -> {
                window(task.period)
                body.put("purpose", task.purpose)
                "fleet/assets/${task.asset}/reservations/mine/request"
            }
            is DriverTask.Advances -> {
                body.put("limit", 5).put("history", true)
                if (task.cursor.isNotEmpty()) body.put("cursor", task.cursor)
                "advances/mine/list"
            }
            is DriverTask.Statement -> "advances/${task.advance}/mine/read"
            is DriverTask.Offer -> {
                body.put("revision", task.revision).put("expense_id", task.bill.id)
                    .put("expense_revision", task.bill.version).put("amount_centavos", task.amount.toString())
                "advances/${task.advance}/mine/propose"
            }
        }
        return client.post(owner, binding, "/v1/orgs/${context.partition.organizationId}/$path", body)
    }

    private fun gpsHint(root: JSONObject): Instant? {
        if (root.getJSONObject("organization").opt("data_mode") != "SYNTHETIC") return null
        val raw = root.opt("field_gps_until") as? String ?: return null
        val current = now()
        return runCatching { Instant.parse(raw) }.getOrNull()?.takeIf {
            raw.endsWith("Z") && it > current && it <= current.plusSeconds(300)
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
