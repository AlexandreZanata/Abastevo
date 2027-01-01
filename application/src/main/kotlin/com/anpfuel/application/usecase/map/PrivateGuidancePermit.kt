package com.anpfuel.application.usecase.map

import java.time.Instant

/**
 * Only a private stop can issue this, and only for the lifetime of one foreground navigation.
 * The map never receives organization credentials. The issuer never receives a location.
 */
interface PrivateGuidancePermit {
    fun current(): Boolean
    suspend fun verify(): Boolean
    suspend fun confirmArrival(): Boolean
    suspend fun quickStop(): Boolean
    suspend fun recalculated(at: Instant, metres: Long, seconds: Int): Boolean
}
