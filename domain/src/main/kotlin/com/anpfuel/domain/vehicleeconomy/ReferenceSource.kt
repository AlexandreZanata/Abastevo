package com.anpfuel.domain.vehicleeconomy

/** A public reference and when this device last confirmed it with the server; null for the copy shipped with the app. */
data class DatedReference<T : Any>(val value: T, val checkedAtMillis: Long?)

/**
 * A public reference document of the road costs API: the copy already on the
 * device answers first, then the server when that copy is old.
 */
interface ReferenceSource<T : Any> {
    /** Never touches the network. Null before the first successful read. */
    suspend fun local(): DatedReference<T>?

    /** Null when the local copy is recent enough or the server could not answer. */
    suspend fun refresh(): DatedReference<T>?
}
