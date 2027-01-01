package com.anpfuel.application.usecase.auth

/** Capture the scope before sign-out. Purge only that scope even if the user changes. */
interface OwnerErasure {
    suspend fun currentScopeOrNull(): String?
    suspend fun purgeScope(ownerScope: String): OwnerPurgeSummary
}

interface OwnerPurgeSummary {
    val outboxPurged: Int
    val sessionsPurged: Int
    val cacheDeleted: Int
    val qualityErased: Boolean
}
