package com.anpfuel.application.usecase.vehicle

import com.anpfuel.application.portable.AuthSessionStore
import com.anpfuel.application.usecase.premium.GetPremiumStatusUseCase
import com.anpfuel.domain.portable.PortableAuth
import com.anpfuel.domain.premium.AdmissionAuthority
import com.anpfuel.domain.premium.PremiumSource
import com.anpfuel.domain.premium.PremiumStatus
import com.anpfuel.domain.premium.PremiumStatusException
import com.anpfuel.domain.premium.VehicleAdmissionRule
import com.anpfuel.domain.premium.VehicleCapabilityLease
import com.anpfuel.domain.repository.VehicleAdmissionGuard
import com.anpfuel.domain.repository.VehicleAdmissionRepository
import java.io.IOException
import java.time.Instant
import java.time.format.DateTimeParseException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext

/**
 * Shared by extra-slot previews and commits. Serialize the status read, lease
 * update and local admission so an older reply cannot undo a later revocation.
 * Free registrations and edits bypass this path entirely.
 */
class VehiclePremiumAccess(
    private val repository: VehicleAdmissionRepository,
    private val sessions: AuthSessionStore,
    private val origin: String,
    private val premiumStatus: GetPremiumStatusUseCase,
    private val now: () -> Instant = Instant::now,
) {
    private val lock = Mutex()

    internal suspend fun <T> withGuard(block: suspend (VehicleAdmissionGuard?) -> T): T =
        withContext(Dispatchers.IO) {
            val owner = sessions.load() ?: return@withContext block(null)
            lock.withLock {
                if (!isCurrent(owner)) return@withLock block(null)
                val lease = refresh(owner) ?: return@withLock block(null)
                block(VehicleAdmissionGuard {
                    isCurrent(owner) &&
                        VehicleAdmissionRule.resolveLocalAuthority(lease, owner.accountId, origin, now()) ==
                        AdmissionAuthority.LOCAL_VALID_LEASE
                })
            }
        }

    private fun isCurrent(owner: PortableAuth.Session): Boolean {
        val current = sessions.load() ?: return false
        return owner.accountId.isNotBlank() && owner.familyId.isNotBlank() &&
            current.accountId == owner.accountId && current.familyId == owner.familyId &&
            now().epochSecond < current.absoluteExpiresAt
    }

    private suspend fun refresh(owner: PortableAuth.Session): VehicleCapabilityLease? {
        val snapshot = try {
            premiumStatus()
        } catch (_: IOException) {
            return repository.loadLease(owner.accountId, origin)
        } catch (_: PremiumStatusException.Unavailable) {
            return repository.loadLease(owner.accountId, origin)
        } catch (_: PremiumStatusException) {
            null
        }
        if (!isCurrent(owner)) return null
        val lease = snapshot?.takeIf { it.accountId == owner.accountId }
            ?.status?.vehicleLease(owner.accountId, now())
        if (lease == null) {
            repository.clearLease(owner.accountId, origin)
        } else {
            repository.saveLease(lease)
        }
        return lease
    }

    private fun PremiumStatus.vehicleLease(accountId: String, verifiedAt: Instant): VehicleCapabilityLease? {
        if (!canUsePaidCapabilities || !hasCapability(VehicleCapabilityLease.CAPABILITY)) return null
        val end = try {
            when {
                validUntil != null -> Instant.parse(validUntil)
                // Only explicit open-ended admin grants have no paid-through date.
                tiers.any { it.source == PremiumSource.ADMIN && it.validUntil == null } ->
                    verifiedAt.plus(VehicleCapabilityLease.OFFLINE_LEASE)
                else -> return null
            }
        } catch (_: DateTimeParseException) {
            return null
        }
        if (!verifiedAt.isBefore(end)) return null
        return VehicleCapabilityLease(
            version = VehicleCapabilityLease.POLICY_VERSION,
            accountId = accountId,
            origin = origin,
            capability = VehicleCapabilityLease.CAPABILITY,
            verifiedAt = verifiedAt,
            paidThrough = end,
            revoked = false,
        )
    }
}
