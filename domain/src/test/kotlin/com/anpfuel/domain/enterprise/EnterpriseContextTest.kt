package com.anpfuel.domain.enterprise

import org.junit.jupiter.api.Assertions.*
import org.junit.jupiter.api.Test

class EnterpriseContextTest {
    private val a = "7b0e2a54-0000-4000-8000-000000000001"
    private val b = "7b0e2a54-0000-4000-8000-000000000002"
    private fun summary(owner: String = a, organization: String = a, origin: String = "https://api.example.invalid") =
        EnterpriseContextSummary(EnterprisePartition.of(owner, origin, organization), b, "Synthetic company")

    @Test fun `approved pilot is explicit and old selectors default to synthetic`() {
        assertEquals(EnterpriseDataMode.SYNTHETIC, summary().dataMode)
        assertEquals(EnterpriseDataMode.PILOT, EnterpriseDataMode.valueOf("PILOT"))
        for (invalid in listOf("pilot", "PILOT ", "", "LIVE")) {
            assertThrows(IllegalArgumentException::class.java) { EnterpriseDataMode.valueOf(invalid) }
        }
    }

    @Test fun `only panel management hints offer a guide and never change field lifecycle`() {
        assertNull(EnterprisePanelGuide.fromHints(emptySet()))
        assertNull(EnterprisePanelGuide.fromHints(setOf("exp.expense.record", "idn.employee.read", "untrusted.manage")))
        assertEquals(EnterprisePanelGuide.REVIEW, EnterprisePanelGuide.fromHints(setOf("trip.trip.review")))
        assertEquals(EnterprisePanelGuide.REVIEW, EnterprisePanelGuide.fromHints(setOf("audit.event.read")))
        assertEquals(EnterprisePanelGuide.FLEET, EnterprisePanelGuide.fromHints(setOf("trip.trip.review", "fleet.asset.manage")))
        val manager = EnterprisePanelGuide.fromHints(setOf("idn.invitation.manage", "fleet.asset.manage"))
        assertEquals(EnterprisePanelGuide.TEAM, manager)
        val selected = summary().copy(panelGuide = manager)
        assertEquals(summary().offersNewWork, selected.offersNewWork)
        assertEquals(summary().offersFinish, selected.offersFinish)
        assertFalse(selected.toString().contains("TEAM"))
    }

    @Test fun `context metadata is typed redacted and never membership authority`() {
        val value = summary()
        assertEquals(a, value.partition.ownerAccount)
        assertEquals(a, value.partition.organizationId)
        assertEquals(b, value.membershipId)
        assertEquals("Synthetic company", value.organizationName)
        assertFalse(value.toString().contains(a))
        assertFalse(value.toString().contains("Synthetic"))
        assertThrows(IllegalArgumentException::class.java) { EnterpriseContextSummary(value.partition, "foreign", "Company") }
        for (name in listOf("", " ", "Private\nCompany", "x".repeat(121))) {
            assertThrows(IllegalArgumentException::class.java) { EnterpriseContextSummary(value.partition, b, name) }
        }
        assertEquals(120, EnterpriseContextSummary(value.partition, b, "🚚".repeat(120)).organizationName.codePointCount(0, 240))
    }

    @Test fun `SCR-ORG-12 read-only context keeps pending work and suspension permits finishing an open trip`() {
        val at = java.time.Instant.parse("2026-11-10T12:00:00Z")
        fun context(state: EnterpriseOrganizationState, reason: EnterpriseSuspensionReason? = null) =
            summary().copy(status = EnterpriseOrganizationStatus(state, reason, at))
        assertTrue(context(EnterpriseOrganizationState.ACTIVE).offersNewWork)
        assertFalse(context(EnterpriseOrganizationState.PENDING_SETUP).offersNewWork)
        assertFalse(context(EnterpriseOrganizationState.ARCHIVED).offersFinish)
        for (reason in EnterpriseSuspensionReason.entries) {
            val suspended = context(EnterpriseOrganizationState.SUSPENDED, reason)
            assertFalse(suspended.offersNewWork)
            assertTrue(suspended.offersFinish)
            assertFalse(context(EnterpriseOrganizationState.ARCHIVED, reason).offersNewWork)
            assertFalse(suspended.status.toString().contains(reason.name))
            assertThrows(IllegalArgumentException::class.java) { context(EnterpriseOrganizationState.ACTIVE, reason) }
        }
        assertThrows(IllegalArgumentException::class.java) { context(EnterpriseOrganizationState.SUSPENDED) }
    }

    @Test fun `a bounded page freezes metadata and permits empty scanned pages with a next cursor`() {
        val values = mutableListOf(summary())
        val page = EnterpriseContextPage(values, b)
        values.clear()
        assertEquals(1, page.contexts.size)
        assertEquals(b, page.nextAfterOrganizationId)
        assertTrue(EnterpriseContextPage(emptyList(), b).contexts.isEmpty())
        assertNull(EnterpriseContextPage(emptyList()).nextAfterOrganizationId)
        assertFalse(page.toString().contains(a))
    }

    @Test fun `duplicate foreign oversized and backward pages refuse`() {
        assertThrows(IllegalArgumentException::class.java) { EnterpriseContextPage(listOf(summary(), summary())) }
        assertThrows(IllegalArgumentException::class.java) { EnterpriseContextPage(listOf(summary(), summary(owner = b, organization = b))) }
        assertThrows(IllegalArgumentException::class.java) { EnterpriseContextPage(listOf(summary(), summary(organization = b, origin = "https://other.example.invalid"))) }
        assertThrows(IllegalArgumentException::class.java) { EnterpriseContextPage(List(101) { summary() }) }
        assertThrows(IllegalArgumentException::class.java) { EnterpriseContextPage(listOf(summary(organization = b)), a) }
        assertThrows(IllegalArgumentException::class.java) { EnterpriseContextPage(emptyList(), "") }
    }
}
