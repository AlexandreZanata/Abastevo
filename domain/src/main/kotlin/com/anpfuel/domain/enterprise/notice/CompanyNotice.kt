package com.anpfuel.domain.enterprise.notice

import com.anpfuel.domain.enterprise.EnterprisePartition
import com.anpfuel.domain.enterprise.EnterpriseSuspensionReason
import java.time.Instant
import java.time.LocalDate

/*
 * B-BR-EMP-844: the member's own company notices. The server sends a kind and references, never a sentence, so the app
 * writes the text. Nothing here is stored on the device, and a notice never opens a page or gives access.
 */

/** What one notice says. A closed list, plus [Other] for a kind that this version of the app does not know yet. */
sealed interface CompanyNoticeSubject {
    data class Closure(val closesOn: LocalDate) : CompanyNoticeSubject
    /** BR-ORG-029: Abastevo suspended the company or ended the suspension. */
    data class Suspension(val reason: EnterpriseSuspensionReason, val ended: Boolean) : CompanyNoticeSubject
    /** BR-IDN-011: wrong codes ended an invitation that the member sent. */
    data object InvitationLocked : CompanyNoticeSubject
    data class Reimbursement(val reversed: Boolean) : CompanyNoticeSubject
    data class Advance(val change: Change) : CompanyNoticeSubject {
        enum class Change { GIVEN, SETTLEMENT, RETURN, REVERSAL }
    }
    /** A role that another person passed to the member for a limited time, or the early end of it. */
    data class Delegation(val role: Role, val ended: Boolean) : CompanyNoticeSubject {
        enum class Role { FLEET_MANAGER, SUPERVISOR, FINANCE, APPROVER }
    }
    /** B-BR-EMP-845: a record of the member that a reviewer sent back or refused. The reason stays in the record. */
    data class Decision(val record: Record, val rejected: Boolean) : CompanyNoticeSubject {
        enum class Record { FUELING, EXPENSE, TRIP }
    }
    data class Findings(val count: Long) : CompanyNoticeSubject { init { require(count > 0) } }
    /** How many vehicles or services began to need attention (B-BR-EMP-684, BR-MAINT-013, BR-MAINT-009). */
    data class Fleet(val need: Need, val count: Long) : CompanyNoticeSubject {
        enum class Need { TENURE_ENDED, SERVICE_OVERDUE, READING_MISSING }
        init { require(count > 0) }
    }
    data class PriceSeries(val rose: Boolean, val surveyEnd: LocalDate) : CompanyNoticeSubject
    data object Other : CompanyNoticeSubject
}

data class CompanyNotice(val id: String, val subject: CompanyNoticeSubject, val createdAt: Instant, val readAt: Instant?) {
    init {
        EnterprisePartition.requireId(id)
        require(readAt == null || !readAt.isBefore(createdAt))
    }
    val unread: Boolean get() = readAt == null
    override fun toString(): String = "CompanyNotice(redacted)"
}

/** Newest first, as the server ordered them. */
class CompanyNoticePage(items: List<CompanyNotice>, val next: String?) {
    private val values = items.toList()
    val items: List<CompanyNotice> get() = values.toList()
    init {
        require(values.map { it.id }.distinct().size == values.size)
        require(next == null || next.isNotEmpty() && values.isNotEmpty())
    }

    /** A repeated notice or cursor refuses the page. */
    fun followedBy(page: CompanyNoticePage): CompanyNoticePage {
        require(next != null && page.next != next)
        return CompanyNoticePage(values + page.values, page.next)
    }

    /** The server confirmed [notice] as read; a list of unread notices lets it go. */
    fun withRead(notice: CompanyNotice, unreadOnly: Boolean): CompanyNoticePage {
        val before = values.single { it.id == notice.id }
        require(!notice.unread && notice.subject == before.subject && notice.createdAt == before.createdAt)
        val kept = if (unreadOnly) values.filterNot { it.id == notice.id } else values.map { if (it.id == notice.id) notice else it }
        // Without items the cursor has nothing to continue; a new consultation starts from the newest again.
        return CompanyNoticePage(kept, next.takeIf { kept.isNotEmpty() })
    }
    override fun toString(): String = "CompanyNoticePage(redacted)"
}
