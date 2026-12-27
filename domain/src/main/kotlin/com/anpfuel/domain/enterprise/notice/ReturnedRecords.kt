package com.anpfuel.domain.enterprise.notice

import com.anpfuel.domain.enterprise.EnterprisePartition
import com.anpfuel.domain.enterprise.expense.ExpenseReviewValues
import com.anpfuel.domain.enterprise.fueling.FuelingRevisionValues
import com.anpfuel.domain.enterprise.notice.CompanyNoticeSubject.Decision.Record
import java.time.Instant

/** B-BR-EMP-854. Only the server distinguishes exactly 99 from more than 99. */
class UnreadNotices(val total: Int, val more: Boolean) {
    init { require(total in 0..99 && (!more || total == 99)) }
    val label: String? get() = when {
        total == 0 -> null
        more -> "99+"
        else -> total.toString()
    }
    override fun toString() = "UnreadNotices(redacted)"
}

/** A private author read. Never included in the notice or stored on the device. */
class ReturnedRecord(val id: String, val returnedAt: Instant, val reason: String) {
    init {
        EnterprisePartition.requireId(id)
        require(reason.isNotBlank() && reason.none(Char::isISOControl) && reason.codePointCount(0, reason.length) <= 280)
    }
    override fun toString() = "ReturnedRecord(redacted)"
}

class ReturnedPage(val kind: Record, items: List<ReturnedRecord>, val next: String?) {
    val items = items.toList()
    init {
        require(next == null || (this.items.isNotEmpty() && cursor.matches(next)))
        require(this.items.map { it.id }.toSet().size == this.items.size)
        require(this.items.zipWithNext().all { (a, b) -> a.id < b.id })
    }

    fun followedBy(other: ReturnedPage): ReturnedPage {
        require(kind == other.kind && next != null && next != other.next)
        return ReturnedPage(kind, items + other.items, other.next)
    }

    override fun toString() = "ReturnedPage(redacted)"
    private companion object { val cursor = Regex("[A-Za-z0-9_-]{1,2048}") }
}

/** Reconfirmed over the record's author route. No private attachment, person or vehicle crosses the inbox. */
class ReturnedReview(
    val record: ReturnedRecord,
    val revision: Long,
    val fueling: FuelingRevisionValues? = null,
    val expense: ExpenseReviewValues? = null,
) {
    init { require(revision > 0 && (fueling == null || expense == null)) }
    override fun toString() = "ReturnedReview(redacted)"
}
