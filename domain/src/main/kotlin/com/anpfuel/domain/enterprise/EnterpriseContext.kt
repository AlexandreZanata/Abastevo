package com.anpfuel.domain.enterprise

import java.time.Instant

enum class EnterpriseOrganizationState { PENDING_SETUP, ACTIVE, SUSPENDED, ARCHIVED }
enum class EnterpriseSuspensionReason { BILLING, TERMS, SECURITY, LEGAL, OWNER_REQUEST }

/** B-BR-EMP-171, SCR-ORG-12. This timestamp describes a lookup, never the start of a restriction. */
data class EnterpriseOrganizationStatus(
    val state: EnterpriseOrganizationState,
    val reason: EnterpriseSuspensionReason?,
    val observedAt: Instant,
) {
    init {
        when (state) {
            EnterpriseOrganizationState.PENDING_SETUP, EnterpriseOrganizationState.ACTIVE -> require(reason == null)
            EnterpriseOrganizationState.SUSPENDED -> require(reason != null)
            EnterpriseOrganizationState.ARCHIVED -> Unit // A prior suspension can still apply after restoration.
        }
    }

    override fun toString(): String = "EnterpriseOrganizationStatus(redacted)"
}

/** Account-bound selector metadata. It contains no credentials, permissions, or offline grant. */
data class EnterpriseContextSummary(
    val partition: EnterprisePartition,
    val membershipId: String,
    val organizationName: String,
    /**
     * The membership's own employee record from the selected context's read (EMP-TRIP-005, B-BR-EMP-380); memory only,
     * written only as the driver of the member's own trip start. Lists never carry it.
     */
    val employeeId: String? = null,
    /** Absent on servers predating the optional lifecycle fields. Never an authorization grant. */
    val status: EnterpriseOrganizationStatus? = null,
) {
    init {
        EnterprisePartition.requireId(membershipId)
        employeeId?.let(EnterprisePartition::requireId)
        require(organizationName.isNotBlank() && organizationName.codePointCount(0, organizationName.length) <= 120 &&
            organizationName.none { it.isISOControl() }) { "Invalid enterprise context metadata" }
    }
    /** Presentation hints only. Intake rechecks the actual dates, rights and grace period. */
    val offersNewWork: Boolean get() = status == null || status.state == EnterpriseOrganizationState.ACTIVE
    val offersFinish: Boolean get() = offersNewWork || status?.state == EnterpriseOrganizationState.SUSPENDED

    override fun toString(): String = "EnterpriseContextSummary(redacted)"
}

/** One bounded scan page. An empty eligible page can still have another scanned reference. */
class EnterpriseContextPage(contexts: List<EnterpriseContextSummary>, val nextAfterOrganizationId: String? = null, suspended: List<String> = emptyList()) {
    val contexts: List<EnterpriseContextSummary> = contexts.toList()
    /** B-BR-EMP-644: names of the companies that suspended this account's access; display only, nothing can be opened with them. */
    val suspended: List<String> = suspended.toList()
    init {
        require(this.suspended.size <= 20 && this.suspended.all { name ->
            name.isNotBlank() && name.codePointCount(0, name.length) <= 120 && name.none { it.isISOControl() } }) { "Invalid enterprise context page" }
        val first = this.contexts.firstOrNull()?.partition
        require(this.contexts.size <= 100 && this.contexts.map { it.partition.organizationId }.distinct().size == this.contexts.size &&
            this.contexts.all { first != null && it.partition.ownerAccount == first.ownerAccount && it.partition.origin == first.origin }) { "Invalid enterprise context page" }
        if (nextAfterOrganizationId != null) {
            EnterprisePartition.requireId(nextAfterOrganizationId)
            require(this.contexts.all { it.partition.organizationId <= nextAfterOrganizationId }) { "Invalid enterprise context cursor" }
        }
    }
    override fun toString(): String = "EnterpriseContextPage(redacted)"
}
