package com.anpfuel.domain.premium

import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNotNull
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Test

/** B-BR-STORE-14: the public catalog a signed-out user may see. */
class StoreCatalogTest {
    private val premium = StoreProduct("abastevo_premium", listOf("monthly", "yearly"))

    @Test
    fun `a public catalog keeps the store product rules without any binding`() {
        assertNotNull(StoreCatalog.parseOrNull(StoreProvider.PLAY, listOf(premium)))
        assertNotNull(StoreCatalog.parseOrNull(StoreProvider.APP_STORE, listOf(StoreProduct("com.anpfuel.app.premium.monthly", emptyList()))))
        assertNull(StoreCatalog.parseOrNull(StoreProvider.PLAY, emptyList()))
        assertNull(StoreCatalog.parseOrNull(StoreProvider.PLAY, listOf(premium, premium)))
        assertNull(StoreCatalog.parseOrNull(StoreProvider.PLAY, listOf(StoreProduct("Abastevo Premium", listOf("monthly")))))
        assertNull(StoreCatalog.parseOrNull(StoreProvider.PLAY, listOf(StoreProduct("abastevo_premium", emptyList()))))
        assertNull(StoreCatalog.parseOrNull(StoreProvider.PLAY, listOf(StoreProduct("abastevo_premium", listOf("Monthly")))))
        assertNull(StoreCatalog.parseOrNull(StoreProvider.PLAY, listOf(StoreProduct("abastevo_premium", listOf("monthly", "monthly")))))
    }

    @Test
    fun `public plans match the plans of an owner offer for the same products`() {
        val offer = StoreOffer(StoreProvider.PLAY, listOf(premium), "a".repeat(64), "https://play.google.com/store/account/subscriptions")
        val monthly = StoreSubscriptionOffer("monthly", null, "base-monthly", listOf(StorePricePhase("R$ 10,00", "P1M", true, 10_000_000, 0)))
        val trial = monthly.copy(
            offerId = "mes-gratis",
            offerToken = "trial-monthly",
            phases = listOf(StorePricePhase("Grátis", "P1M", false, 0, 1)) + monthly.phases,
        )
        val yearly = StoreSubscriptionOffer("yearly", null, "base-yearly", listOf(StorePricePhase("R$ 100,00", "P1Y", true, 100_000_000, 0)))
        val details = listOf(StoreProductDetails("abastevo_premium", listOf(yearly, monthly, trial)))

        val public = selectStorePlans(StoreCatalog(StoreProvider.PLAY, listOf(premium)), details)

        assertEquals(selectStorePlans(offer, details), public)
        assertEquals(listOf(true, false), public.map { it.hasOneMonthFreeTrial })
        assertEquals(listOf("R$ 10,00", "R$ 100,00"), public.map { it.formattedPrice })
    }
}
