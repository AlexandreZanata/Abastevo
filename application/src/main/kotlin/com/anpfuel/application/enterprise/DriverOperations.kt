package com.anpfuel.application.enterprise

import com.anpfuel.domain.enterprise.EnterprisePartition
import java.math.BigDecimal
import java.time.Instant
import java.time.LocalDate
import java.time.LocalTime
import java.time.ZoneId
import java.util.UUID
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.asStateFlow

/** Local clock input: reject impossible dates and ambiguous daylight-saving offsets. */
data class DriverPeriod(val start: Instant, val end: Instant) {
    init { require(start < end) }
    override fun toString() = "DriverPeriod(redacted)"
    companion object {
        fun parse(day: String, from: String, to: String, zone: ZoneId = ZoneId.systemDefault()): DriverPeriod? = runCatching {
            val date = LocalDate.parse(day)
            fun at(raw: String): Instant {
                require(raw.matches(Regex("[0-9]{2}:[0-9]{2}")))
                val local = date.atTime(LocalTime.parse(raw))
                return local.toInstant(zone.rules.getValidOffsets(local).single())
            }
            DriverPeriod(at(from), at(to))
        }.getOrNull()
        fun day(date: LocalDate, zone: ZoneId = ZoneId.systemDefault()) =
            DriverPeriod(date.atStartOfDay(zone).toInstant(), date.plusDays(1).atStartOfDay(zone).toInstant())
    }
}

data class AdvanceBill(val id: String, val day: LocalDate, val category: String, val left: Long, val version: Long) {
    fun cents(input: String, available: Long): Long? {
        if (!input.matches(Regex("[0-9]{1,11}([.,][0-9]{1,2})?"))) return null
        return BigDecimal(input.replace(',', '.')).movePointRight(2).longValueExact().takeIf { it in 1..minOf(available, left) }
    }
    override fun toString() = "AdvanceBill(redacted)"
}

sealed class DriverTask(val write: Boolean, val resource: String?) {
    init { resource?.let(EnterprisePartition::requireId) }
    data class Workshop(val report: String, val request: Boolean) : DriverTask(request, report)
    data class Schedule(val asset: String, val day: LocalDate) : DriverTask(false, asset)
    data class Reserve(val asset: String, val period: DriverPeriod, val purpose: String) : DriverTask(true, asset) {
        init { require(purpose.isNotBlank() && purpose.length <= 140 && purpose.none(Char::isISOControl)) }
    }
    data class Cancel(val asset: String, val reservation: String) : DriverTask(true, asset) {
        init { EnterprisePartition.requireId(reservation) }
    }
    data class Advances(val cursor: String = "") : DriverTask(false, null) {
        init { require(cursor.length <= 8192) }
    }
    data class Statement(val advance: String) : DriverTask(false, advance)
    data class Offer(val advance: String, val revision: Long, val bill: AdvanceBill, val amount: Long) : DriverTask(true, advance) {
        init { EnterprisePartition.requireId(bill.id); require(revision > 0 && amount in 1..bill.left && bill.version > 0) }
    }
    final override fun toString() = "DriverTask(redacted)"
}

sealed class DriverReply {
    class Order(val report: String, val state: String, val number: Long?, val hold: Boolean) : DriverReply()
    class Schedule(val asset: String, val free: List<DriverPeriod>, val own: List<Booking>, val observed: Instant) : DriverReply()
    class Booking(val id: String, val period: DriverPeriod, val state: String)
    class Advances(val list: List<Advance>, val next: String, val open: String) : DriverReply()
    class Advance(val id: String, val issued: LocalDate, val revision: Long, val given: Long, val balance: Long,
        val movements: List<Movement>)
    class Movement(val kind: String, val day: LocalDate, val amount: Long, val expense: String?, val category: String?)
    class Statement(val advance: Advance, val costs: List<AdvanceBill>, val proposals: List<Proposal>, val more: Boolean) : DriverReply()
    class Proposal(val expense: String, val state: String, val amount: Long)
    class Receipt(val state: String) : DriverReply()
    final override fun toString() = "DriverReply(redacted)"
}

interface DriverGateway {
    suspend fun execute(context: EnterpriseContextSummary, task: DriverTask, operation: String?): EnterpriseAccessResult<DriverReply>
    fun invalidate()
}

class DriverViewState(
    val company: EnterpriseContextSummary? = null, val epoch: Long = -1,
    val task: DriverTask? = null, val busy: Boolean = false,
    val result: DriverReply? = null, val error: EnterpriseAccessError? = null,
) {
    override fun toString() = "DriverViewState(redacted)"
}

/** One in-memory transaction at a time. An unknown outcome retains the intent
 * and the same id for a deliberate retry, never another company's operation. */
class DriverOperations(private val gateway: DriverGateway, private val fence: EnterpriseSessionFence) {
    private val current = MutableStateFlow(DriverViewState())
    val state = current.asStateFlow()
    private var retryId: String? = null

    fun withdraw() {
        current.value = DriverViewState()
        retryId = null
        gateway.invalidate()
    }

    suspend fun run(company: EnterpriseContextSummary, epoch: Long, task: DriverTask) {
        val old = current.value
        if (epoch != fence.epoch || company.employeeId == null || task.write && !company.offersNewWork || old.busy) return
        val retry = old.epoch == epoch && old.company == company && old.task == task
        val id = if (task.write) retryId?.takeIf { retry } ?: UUID.randomUUID().toString() else null
        val attempt = DriverViewState(company, epoch, task, busy = true)
        if (!current.compareAndSet(old, attempt)) return
        retryId = id
        val reply = try { gateway.execute(company, task, id) }
        catch (cancelled: CancellationException) { throw cancelled }
        catch (_: Exception) { EnterpriseAccessResult.Err(EnterpriseAccessError.UNAVAILABLE) }
        if (current.value !== attempt) return
        if (epoch != fence.epoch) { withdraw(); return }
        val error = (reply as? EnterpriseAccessResult.Err)?.error
        if (error !in setOf(EnterpriseAccessError.UNAVAILABLE, EnterpriseAccessError.RATE_LIMITED)) retryId = null
        current.value = DriverViewState(company, epoch, task, result = (reply as? EnterpriseAccessResult.Ok)?.value, error = error)
    }
}
