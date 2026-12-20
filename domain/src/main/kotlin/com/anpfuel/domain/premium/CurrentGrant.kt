package com.anpfuel.domain.premium

import java.time.Instant
import java.time.format.DateTimeParseException

/** A previously fetched snapshot never extends a paid-through date. */
fun PremiumStatusSnapshot.permits(owner: String, now: Instant, vararg required: String): Boolean {
    if (owner.isBlank() || owner != accountId || !status.canUsePaidCapabilities ||
        required.isEmpty() || !required.all(status::hasCapability)
    ) return false
    val expiry = status.validUntil ?: return status.tiers.any { it.source == PremiumSource.ADMIN && it.validUntil == null }
    return try {
        Instant.parse(expiry).isAfter(now)
    } catch (_: DateTimeParseException) {
        false
    }
}
