package com.anpfuel.application.usecase.premium

import com.anpfuel.application.port.StoreBillingPort
import com.anpfuel.application.port.StoreLaunchResult
import com.anpfuel.application.port.StorePurchaseHost
import com.anpfuel.application.port.StorePurchaseUpdate
import com.anpfuel.application.port.StoreQueryResult
import com.anpfuel.domain.premium.StoreCatalog
import com.anpfuel.domain.premium.StorePlan
import com.anpfuel.domain.premium.StorePricePhase
import com.anpfuel.domain.premium.StoreProduct
import com.anpfuel.domain.premium.StoreProductDetails
import com.anpfuel.domain.premium.StoreProvider
import com.anpfuel.domain.premium.StorePurchase
import com.anpfuel.domain.premium.StoreSubscriptionOffer
import com.anpfuel.domain.repository.PublicStoreCatalogGateway
import java.io.IOException
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.emptyFlow
import kotlinx.coroutines.test.runTest
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import org.junit.jupiter.api.assertThrows

/** B-BR-STORE-14. */
class PublicStorePlansUseCaseTest {
    private val premium = StoreProduct("abastevo_premium", listOf("monthly"))
    private val monthly = StoreSubscriptionOffer("monthly", null, "base-monthly", listOf(StorePricePhase("R$ 10,00", "P1M", true)))

    @Test
    fun `plans come from the catalog of this app's own store`() = runTest {
        val store = FakeStore(StoreQueryResult.Ok(listOf(StoreProductDetails("abastevo_premium", listOf(monthly)))))
        val catalogs = FakeCatalogs(listOf(
            StoreCatalog(StoreProvider.APP_STORE, listOf(StoreProduct("com.anpfuel.app.premium.monthly", emptyList()))),
            StoreCatalog(StoreProvider.PLAY, listOf(premium)),
        ))

        val result = LoadPublicStorePlansUseCase(catalogs, store)()

        assertEquals(listOf("R$ 10,00"), (result as StoreQueryResult.Ok).value.map { it.formattedPrice })
        assertEquals(listOf(listOf("abastevo_premium")), store.queried)
    }

    @Test
    fun `no public catalog for this store lists no plans and never asks the store`() = runTest {
        val store = FakeStore(StoreQueryResult.Unavailable)

        val result = LoadPublicStorePlansUseCase(FakeCatalogs(emptyList()), store)()

        assertEquals(StoreQueryResult.Ok(emptyList<StorePlan>()), result)
        assertTrue(store.queried.isEmpty())
    }

    @Test
    fun `an unavailable store or server shows no plans`() = runTest {
        val catalogs = FakeCatalogs(listOf(StoreCatalog(StoreProvider.PLAY, listOf(premium))))
        assertEquals(StoreQueryResult.Unavailable, LoadPublicStorePlansUseCase(catalogs, FakeStore(StoreQueryResult.Unavailable))())
        val offline = FakeCatalogs(emptyList(), failure = IOException("offline"))
        assertThrows<IOException> { LoadPublicStorePlansUseCase(offline, FakeStore(StoreQueryResult.Unavailable))() }
    }

    private class FakeCatalogs(val value: List<StoreCatalog>, val failure: Exception? = null) : PublicStoreCatalogGateway {
        override suspend fun catalogs(): List<StoreCatalog> = failure?.let { throw it } ?: value
    }

    private class FakeStore(val details: StoreQueryResult<List<StoreProductDetails>>) : StoreBillingPort {
        val queried = mutableListOf<List<String>>()
        override val provider: StoreProvider = StoreProvider.PLAY
        override val purchaseUpdates: Flow<StorePurchaseUpdate> = emptyFlow()

        override suspend fun productDetails(productIds: List<String>): StoreQueryResult<List<StoreProductDetails>> {
            queried += productIds
            return details
        }

        override suspend fun launchPurchase(host: StorePurchaseHost, plan: StorePlan, accountBinding: String) =
            StoreLaunchResult.LAUNCHED

        override suspend fun ownedSubscriptions(): StoreQueryResult<List<StorePurchase>> = StoreQueryResult.Ok(emptyList())
    }
}
