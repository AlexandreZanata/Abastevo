package com.anpfuel.domain.repository

import com.anpfuel.domain.premium.StoreCatalog

/** B-BR-STORE-14: anonymous read of what each store sells to everyone. */
interface PublicStoreCatalogGateway {
    /** Valid catalogs only; throws when the server cannot be read. */
    suspend fun catalogs(): List<StoreCatalog>
}
