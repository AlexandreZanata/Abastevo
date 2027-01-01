package com.anpfuel.data.enterprise

import com.anpfuel.application.enterprise.*
import com.anpfuel.domain.enterprise.EnterprisePartition
import java.time.Instant
import java.time.LocalDate
import kotlinx.coroutines.CancellationException
import org.json.JSONObject

/** Each transaction verifies the selected member on the same cookie channel
 * first. The server separately enforces assignment, ownership and permissions. */
class DriverHttpGateway(client: CompanyAccessClient) : DriverGateway {
    private val contexts = EnterpriseContextHttpGateway(client)
    override fun invalidate() = contexts.invalidate()

    override suspend fun execute(context: EnterpriseContextSummary, task: DriverTask, operation: String?): EnterpriseAccessResult<DriverReply> {
        val employee = context.employeeId ?: return EnterpriseAccessResult.Err(EnterpriseAccessError.ACCESS_DENIED)
        val binding = when (val r = contexts.open()) {
            is EnterpriseAccessResult.Err -> return r
            is EnterpriseAccessResult.Ok -> r.value
        }
        when (val r = contexts.read(binding, context)) {
            is EnterpriseAccessResult.Err -> return r
            is EnterpriseAccessResult.Ok -> if (r.value.employeeId != employee || task.write && !r.value.offersNewWork)
                return EnterpriseAccessResult.Err(EnterpriseAccessError.ACCESS_DENIED)
        }
        return try {
            when (val r = contexts.driver(binding, context, task, operation)) {
                is EnterpriseAccessResult.Err -> r
                is EnterpriseAccessResult.Ok -> EnterpriseAccessResult.Ok(DriverWire.decode(task, employee, operation, r.value))
            }
        } catch (e: CancellationException) { throw e }
        catch (_: Exception) { EnterpriseAccessResult.Err(EnterpriseAccessError.UNAVAILABLE) }
    }
}

internal object DriverWire {
    private fun JSONObject.id(key: String) = EnterprisePartition.requireId(strictString(key))
    private fun JSONObject.date(key: String) = LocalDate.parse(strictString(key))
    private fun JSONObject.instant(key: String) = Instant.parse(strictString(key))
    private fun JSONObject.period() = DriverPeriod(instant("starts_at"), instant("ends_at"))
    private fun JSONObject.state(vararg allowed: String) = strictString("state").also { require(it in allowed) }
    private fun JSONObject.positive(key: String) = get(key).let {
        require(it is Int || it is Long)
        it.toString().toLong().also { n -> require(n > 0) }
    }
    private fun JSONObject.cents(key: String): Long = strictString(key).let {
        val n = it.toLong()
        require(n in 0..1_000_000_000_000 && it == n.toString())
        n
    }
    private fun <T> JSONObject.list(key: String, max: Int, read: (JSONObject) -> T): List<T> {
        val a = getJSONArray(key)
        require(a.length() <= max)
        return List(a.length()) { read(a.getJSONObject(it)) }
    }
    private fun JSONObject.advance(employee: String): DriverReply.Advance {
        require(id("employee_id") == employee)
        val given = cents("given_centavos")
        val balance = cents("open_centavos")
        require(balance + cents("returned_centavos") + cents("settled_centavos") == given)
        val entries = list("entries", 500) {
            val expense = if (it.has("expense_id")) it.id("expense_id") else null
            DriverReply.Movement(it.strictString("kind").also { kind -> require(kind in setOf("GIVEN", "RETURN", "SETTLEMENT", "REVERSAL")) },
                it.date("happened_on"), it.cents("amount_centavos"), expense, if (expense != null) it.strictString("category") else null)
        }
        val revision = positive("revision")
        require(entries.size.toLong() == revision && entries.first().kind == "GIVEN")
        return DriverReply.Advance(id("advance_id"), date("given_on"), revision, given, balance, entries)
    }

    fun decode(task: DriverTask, employee: String, operation: String?, root: JSONObject): DriverReply = when (task) {
        is DriverTask.Workshop -> {
            require(root.id("incident_id") == task.report)
            val status = root.state("AVAILABLE", "ENDED", "REQUESTED", "QUOTED", "APPROVED", "SCHEDULED", "IN_EXECUTION",
                "COMPLETED", "CLOSED", "REJECTED", "CANCELLED")
            val number = if (status in setOf("AVAILABLE", "ENDED")) null else root.positive("number")
            DriverReply.Order(task.report, status, number, root.strictBoolean("hold_open"))
        }
        is DriverTask.Schedule -> {
            require(root.id("asset_id") == task.asset)
            val range = DriverPeriod.day(task.day)
            val free = root.list("free", 201) { it.period().also { p -> require(p.start >= range.start && p.end <= range.end) } }
            require(free.zipWithNext().all { (a, b) -> a.end <= b.start })
            val items = root.list("items", 100) {
                val period = it.period()
                require(period.start < range.end && period.end > range.start)
                DriverReply.Booking(it.id("reservation_id"), period,
                    it.state("REQUESTED", "CONFIRMED", "DECLINED", "CANCELLED", "EXPIRED", "NO_SHOW", "FULFILLED"))
            }
            require(items.distinctBy { it.id }.size == items.size)
            DriverReply.Schedule(task.asset, free, items, root.instant("evaluated_at"))
        }
        is DriverTask.Reserve, is DriverTask.Cancel -> {
            require(root.id("asset_id") == task.resource)
            val id = root.id("reservation_id")
            if (task is DriverTask.Cancel) require(id == task.reservation)
            DriverReply.Receipt(root.state(if (task is DriverTask.Cancel) "CANCELLED" else "REQUESTED"))
        }
        is DriverTask.Advances -> {
            val items = root.list("items", 5) { it.advance(employee) }
            require(items.distinctBy { it.id }.size == items.size)
            val next = root.strictString("next_cursor").also { require(it.length <= 8192 && (it.isEmpty() || it != task.cursor)) }
            val open = root.strictString("open_centavos").also { require(it.matches(Regex("[0-9]{1,30}"))) }
            DriverReply.Advances(items, next, open)
        }
        is DriverTask.Statement -> {
            val advance = root.advance(employee)
            require(advance.id == task.advance)
            val costs = root.list("costs", 100) {
                AdvanceBill(it.id("expense_id"), it.date("reporting_day"), it.strictString("category"),
                    it.cents("remaining_centavos"), it.positive("revision"))
            }
            val proposals = if (!root.has("proposals")) emptyList() else root.list("proposals", 100) {
                DriverReply.Proposal(it.id("expense_id"), it.state("PENDING", "ACCEPTED", "REVERSED", "STALE", "DECLINED"),
                    it.cents("amount_centavos"))
            }
            DriverReply.Statement(advance, costs, proposals, root.strictBoolean("more_costs"))
        }
        is DriverTask.Offer -> {
            require(root.id("advance_id") == task.advance && root.id("proposal_id") == operation)
            DriverReply.Receipt("PENDING")
        }
    }
}
