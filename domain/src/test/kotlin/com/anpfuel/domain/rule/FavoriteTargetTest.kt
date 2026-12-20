package com.anpfuel.domain.rule

import com.anpfuel.domain.model.BackendCommunitySection
import com.anpfuel.domain.model.BackendPriceGroup
import com.anpfuel.domain.premium.PremiumState
import com.anpfuel.domain.premium.PremiumStatus
import com.anpfuel.domain.premium.PremiumStatusSnapshot
import java.time.Instant
import org.junit.jupiter.api.Assertions.*
import org.junit.jupiter.api.Test

class FavoriteTargetTest {
    private val now = Instant.parse("2026-12-01T15:00:00Z")
    private val id = "00000000-0000-4000-8000-000000000001"
    private val observation = "00000000-0000-4000-8000-000000000002"
    private val target = FavoriteTarget("ETHANOL", 4190)
    private val report = BackendCommunitySection(
        "COMMUNITY", "AVAILABLE", 4190, "BRL", "HIGH", "FRESH", 2, 1, observation,
        now.minusSeconds(60), now.plusSeconds(600), "v1", 1,
    )

    private fun group(
        row: BackendCommunitySection? = report, kind: String = "STANDARD", product: String = "ETHANOL",
    ) = BackendPriceGroup.create(id, product, "L", kind, null, row)

    @Test fun freshExactTargetOnly() {
        assertEquals(observation, target.match(id, listOf(group()), now))
        for (item in listOf(
            group(null), group(kind = "APP"), group(product = "GASOLINE_REGULAR"),
            group(report.copy(availability = "DISPUTED")), group(report.copy(freshness = "AGING")),
            group(report.copy(amountMilliBrl = 4191)), group(report.copy(expiresAt = now)),
            group(report.copy(lastReceivedAt = now.plusSeconds(1))), group(report.copy(representativeObservationId = null)),
        )) assertNull(target.match(id, listOf(item), now))
        assertNull(target.match(id, listOf(group(), group()), now))
        assertNull(target.match(observation, listOf(group()), now))
    }

    @Test fun subscriptionMustBeCurrentForThisOwnerAndExplicitCapability() {
        val active = PremiumStatus(
            1, PremiumState.ACTIVE, "paid", setOf("alerts.advanced"),
            now.plusSeconds(60).toString(), true, true, "",
        )
        fun allowed(status: PremiumStatus, owner: String = "customer") =
            FavoriteTarget.permitted(PremiumStatusSnapshot("customer", status), owner, now)
        assertTrue(allowed(active))
        assertFalse(allowed(active, "other"))
        assertFalse(allowed(active.copy(state = PremiumState.EXPIRED)))
        assertFalse(allowed(active.copy(capabilities = setOf("vehicles.multiple"))))
        assertFalse(allowed(active.copy(validUntil = null)))
        assertFalse(allowed(active.copy(validUntil = now.toString())))
        assertFalse(allowed(active.copy(validUntil = "bad-date")))
    }

    @Test fun exactBrlThreshold() {
        assertEquals(4190L, FavoriteTarget.parse("4,19"))
        assertEquals(4191L, FavoriteTarget.parse("4.191"))
        listOf("", "0", "0,000", "1e2", "-1", "3,0014", "1 2").forEach { assertNull(FavoriteTarget.parse(it)) }
    }
}
