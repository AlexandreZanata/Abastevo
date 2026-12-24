package com.anpfuel.application.usecase.notification

import com.anpfuel.application.usecase.mapsaved.SavedOwnerResolver
import com.anpfuel.application.usecase.premium.GetPremiumStatusUseCase
import com.anpfuel.domain.map.saved.SavedOwner
import com.anpfuel.domain.premium.permits
import com.anpfuel.domain.radar.PriceRadar
import com.anpfuel.domain.radar.PriceRadarRule
import com.anpfuel.domain.radar.PriceRadarStore
import com.anpfuel.domain.radar.PriceRadarWork
import com.anpfuel.domain.radar.RadarAccount
import java.time.Instant
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

/** The signed-in account of this device and its verified `alerts.advanced`. */
class PriceRadarAccount(
    private val owners: SavedOwnerResolver,
    private val premium: GetPremiumStatusUseCase,
    private val now: () -> Instant = Instant::now,
) : RadarAccount {
    override fun current(): SavedOwner? = owners.current().takeIf { it.owner != SavedOwner.GUEST }

    override suspend fun permitted(owner: SavedOwner): Boolean =
        premium().permits(owner.owner, now(), PriceRadarRule.CAPABILITY) && current() == owner
}

/** [FAILED] also means that Premium could not be verified; [NOT_PERMITTED] is an answer of the server or a guest. */
enum class RadarSave { SAVED, FULL, NOT_PERMITTED, FAILED }

/**
 * B-BR-NOTIF-11 — the radars of the signed-in account. Saving needs Premium;
 * removing never needs Premium, network or permission. The background check
 * exists only while the current account has a radar.
 */
class PriceRadars(
    private val store: PriceRadarStore,
    private val account: RadarAccount,
    private val work: PriceRadarWork,
) {
    /** Empty for a guest: another account's radars stay hidden. */
    suspend fun list(): List<PriceRadar> = withContext(Dispatchers.IO) { ofCurrentAccount() }

    /** Saves [radar], in the place of [edited] when the person changed a radar that exists. */
    suspend fun save(radar: PriceRadar, edited: PriceRadar? = null): RadarSave = withContext(Dispatchers.IO) {
        val owner = account.current() ?: return@withContext RadarSave.NOT_PERMITTED
        val permitted = try {
            account.permitted(owner)
        } catch (cancelled: CancellationException) {
            throw cancelled
        } catch (_: Exception) {
            return@withContext RadarSave.FAILED
        }
        if (!permitted) return@withContext RadarSave.NOT_PERMITTED
        val result = put(owner, radar, edited)
        if (result == RadarSave.SAVED) {
            work.start()
            work.checkSoon()
        }
        result
    }

    /** False only when the device could not store the change. */
    suspend fun remove(radar: PriceRadar): Boolean = withContext(Dispatchers.IO) {
        val owner = account.current() ?: return@withContext false
        val removed = drop(owner, radar)
        maintainWork()
        removed
    }

    /** Starts or stops the background check for the account that is signed in now. */
    fun maintainWork() {
        if (ofCurrentAccount().isEmpty()) work.stop() else work.start()
    }

    private fun ofCurrentAccount(): List<PriceRadar> = account.current()?.let(store::radars).orEmpty()

    @Synchronized
    private fun put(owner: SavedOwner, radar: PriceRadar, edited: PriceRadar?): RadarSave {
        val radars = PriceRadarRule.saved(store.radars(owner), radar, edited) ?: return RadarSave.FULL
        return if (store.saveRadars(owner, radars)) RadarSave.SAVED else RadarSave.FAILED
    }

    @Synchronized
    private fun drop(owner: SavedOwner, radar: PriceRadar): Boolean =
        store.saveRadars(owner, store.radars(owner).filterNot(radar::samePair))
}
