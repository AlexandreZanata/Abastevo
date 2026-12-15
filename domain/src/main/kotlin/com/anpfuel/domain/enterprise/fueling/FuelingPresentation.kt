package com.anpfuel.domain.enterprise.fueling

import com.anpfuel.domain.enterprise.EnterprisePartition
import com.anpfuel.domain.enterprise.review.ReviewState
import com.anpfuel.domain.enterprise.sync.EnterpriseQueueEntry
import com.anpfuel.domain.enterprise.sync.EnterpriseSyncProjection
import com.anpfuel.domain.enterprise.sync.EnterpriseSyncStatus
import java.math.BigInteger
import java.time.Instant

/*
 * What the fueling screen may state (EMP-FUEL-011, B-BR-EMP-458, EDR-295): facts from the immutable operation, the
 * sync state from its own retained receipt, and only the review state that receipt proves.
 */

typealias FuelingReviewState = ReviewState

/** The company's current revision of a fueling in exact units: milli-units and centavos. */
data class FuelingRevisionValues(val product: FuelProduct, val quantity: Long, val paid: Long, val fill: FillLevel) {
    init { ProductQuantity.parse(product.name, product.unit.name, quantity.toString()); RecordedAmounts.parse(paid.toString()) }
    override fun toString(): String = "FuelingRevisionValues(redacted)"
}

/** A private company decision. Neither the delivery receipt nor the file status proves this state. */
data class FuelingAuthorReview(val fuelingId: String, val state: FuelingReviewState, val revision: Long,
    val sequence: Long, val reason: String, val recordedAt: Instant, val values: FuelingRevisionValues? = null) {
    init {
        EnterprisePartition.requireId(fuelingId)
        require(revision > 0 && sequence >= revision && state != ReviewState.DRAFT)
        val needsReason = state == ReviewState.RETURNED || state == ReviewState.REJECTED
        require(if (needsReason) reason.isNotBlank() else reason.isEmpty())
        require(reason.codePointCount(0, reason.length) <= 280 && reason.none { it.isISOControl() })
    }
    override fun toString(): String = "FuelingAuthorReview(redacted)"
}

/** The review line (BR-REV-002): awaiting approval only after the fueling's own ACCEPTED receipt. */
enum class FuelingReviewLine { NOT_SENT, AWAITING_APPROVAL, NEEDS_REVIEW, REFUSED, CANCELLED }

/** One author change with the state proved by its own receipt. */
class FuelingChangeView(val change: FuelingAuthorChange, val sync: EnterpriseSyncStatus, val code: String?, val receivedAt: Instant?) {
    val accepted: Boolean get() = sync == EnterpriseSyncStatus.ACCEPTED
    /** The company still has to answer this exact attempt. */
    val waiting: Boolean get() = sync != EnterpriseSyncStatus.ACCEPTED && sync != EnterpriseSyncStatus.NEEDS_REVIEW && sync != EnterpriseSyncStatus.REJECTED
    override fun toString(): String = "EnterpriseFuelingChangeView(redacted)"
}

/** [changes] are the author's own corrections and cancellation of this fueling, latest first. */
class FuelingView(val fact: FuelingFact, val sync: EnterpriseSyncStatus, val code: String?, val receivedAt: Instant?, val review: FuelingReviewLine,
    val changes: List<FuelingChangeView> = emptyList()) {
    /** The values the company holds for this author: the latest accepted correction, or the original entry. */
    val corrected: FuelingAuthorChange.Correction? get() = changes.firstNotNullOfOrNull { own -> (own.change as? FuelingAuthorChange.Correction)?.takeIf { own.accepted } }
    /** Attempts the company already answered. A new answer makes an older reading of the decision obsolete. */
    val answered: Set<String> get() = changes.filterNot { it.waiting }.map { it.change.operationId }.toSet()
    /** The decision that still describes this fueling; an accepted change of the same revision replaces an older reading. */
    fun current(decision: FuelingAuthorReview?): FuelingAuthorReview? = decision?.takeIf {
        review == FuelingReviewLine.AWAITING_APPROVAL && it.fuelingId == fact.fuelingId &&
            changes.none { own -> own.accepted && own.change.expectedRevision >= it.revision }
    }
    private fun open(decision: FuelingAuthorReview?): FuelingAuthorReview? = current(decision)?.takeIf { changes.none { own -> own.waiting } }
    /** UC-FUEL-03: only a returned revision whose values the author has read. */
    fun canCorrect(decision: FuelingAuthorReview?): Boolean =
        open(decision)?.let { it.state == ReviewState.RETURNED && it.values?.product == fact.quantity.product } == true
    /** UC-FUEL-04: before the analysis starts or after a return. */
    fun canCancel(decision: FuelingAuthorReview?): Boolean =
        open(decision)?.let { it.state == ReviewState.SUBMITTED || it.state == ReviewState.RETURNED } == true
    override fun toString(): String = "EnterpriseFuelingView(redacted)"
}

object FuelingPresentation {
    private fun change(entry: EnterpriseQueueEntry): FuelingChangeView {
        val receipt = entry.acknowledgement
        return FuelingChangeView(FuelingAuthorOperations.read(entry.operation), EnterpriseSyncProjection.status(EnterpriseSyncProjection.item(entry)),
            receipt?.code, receipt?.receivedAt)
    }

    /** A waiting attempt is the latest one; answered attempts follow in the order the company received them. */
    fun view(entry: EnterpriseQueueEntry, changes: List<EnterpriseQueueEntry> = emptyList()): FuelingView {
        val fact = FuelingOperations.read(entry.operation)
        val own = changes.map(::change).filter { it.change.fuelingId == fact.fuelingId }
            .sortedWith(compareByDescending<FuelingChangeView> { it.waiting }.thenByDescending { it.receivedAt }.thenByDescending { it.change.declared.occurredAt })
        val sync = EnterpriseSyncProjection.status(EnterpriseSyncProjection.item(entry))
        val cancelled = own.any { it.accepted && it.change is FuelingAuthorChange.Cancellation }
        val review = if (cancelled) FuelingReviewLine.CANCELLED else when (sync) {
            EnterpriseSyncStatus.ACCEPTED -> FuelingReviewLine.AWAITING_APPROVAL
            EnterpriseSyncStatus.NEEDS_REVIEW -> FuelingReviewLine.NEEDS_REVIEW
            EnterpriseSyncStatus.REJECTED -> FuelingReviewLine.REFUSED
            else -> FuelingReviewLine.NOT_SENT
        }
        val receipt = entry.acknowledgement
        return FuelingView(fact, sync, receipt?.code, receipt?.receivedAt, review, own)
    }

    /** One row per `fueling.submit`, with the author's own changes; newest declared first, equal instants by fueling identifier. */
    fun views(entries: List<EnterpriseQueueEntry>): List<FuelingView> = entries.filter { it.operation.type == FuelingOperations.TYPE }
        .map { entry -> view(entry, entries.filter { it.operation.type in FuelingAuthorOperations.TYPES && it.operation.entity.reference.id == entry.operation.entity.reference.id }) }
        .sortedWith(compareByDescending<FuelingView> { it.fact.declared.occurredAt }.thenBy { it.fact.fuelingId })
}

/**
 * Exact conversion of what the driver typed (EDR-296): digits with at most one decimal comma or point and no grouping;
 * quantities and unit prices keep three decimals, money two. Null when the text does not fit; bounds stay the
 * builder's (the FUEL-001 profile), so no value is ever rounded or guessed.
 */
object FuelingEntry {
    private fun scaled(raw: String, decimals: Int): String? {
        val text = raw.trim()
        if (text.isEmpty() || text.length > 24) return null
        val parts = text.replace(',', '.').split('.')
        if (parts.size > 2) return null
        val whole = parts[0]
        val fraction = parts.getOrElse(1) { "" }
        if (whole.isEmpty() && fraction.isEmpty() || parts.size == 2 && fraction.isEmpty()) return null
        if (fraction.length > decimals || (whole + fraction).any { it !in '0'..'9' }) return null
        val value = BigInteger((whole.ifEmpty { "0" }) + fraction.padEnd(decimals, '0'))
        return value.toString()
    }
    /** Litres, cubic metres or kilowatt-hours with up to three decimals → milli-units. */
    fun quantity(raw: String): String? = scaled(raw, 3)
    /** Reais with up to two decimals → centavos. */
    fun money(raw: String): String? = scaled(raw, 2)
    /** Reais per unit with up to three decimals → milli-BRL. */
    fun unitPrice(raw: String): String? = scaled(raw, 3)
}
