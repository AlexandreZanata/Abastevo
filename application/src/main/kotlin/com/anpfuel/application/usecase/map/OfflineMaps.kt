package com.anpfuel.application.usecase.map

import com.anpfuel.domain.map.NativeMapManifest
import com.anpfuel.domain.routing.RoutePoint
import kotlinx.coroutines.flow.Flow

interface MapPublication {
    val generation: String
    val complete: Boolean
}

interface VerifiedMapCandidate {
    val manifest: NativeMapManifest
}

interface OfflineMaps {
    suspend fun publishedState(forceVerify: Boolean = false): MapPublication?
    suspend fun importManifest(envelopeJson: String, trustedKeys: Map<String, ByteArray>): VerifiedMapCandidate
    suspend fun deleteGeneration(generation: String): Boolean
}

/** Guidance can pin an installed map but cannot start a download or remove it. */
interface MapGenerationLease {
    fun acquireGenerationLease(generation: String)
    fun releaseGenerationLease(generation: String)
}

fun interface ResolveRouteEntrance {
    suspend fun find(stationId: String, marker: RoutePoint, community: Boolean): RoutePoint?
}

fun interface MobileDataUsage {
    fun observeUsesMobileData(): Flow<Boolean>
}
