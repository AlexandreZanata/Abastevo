package com.anpfuel.application.usecase.notification

import com.anpfuel.application.portable.AuthApiResult
import com.anpfuel.application.usecase.mapsaved.SavedOwnerResolver
import com.anpfuel.application.usecase.premium.GetPremiumStatusUseCase
import com.anpfuel.domain.map.saved.SavedOwner
import com.anpfuel.domain.notification.AppNotificationContent
import com.anpfuel.domain.notification.LocalNotificationInbox
import com.anpfuel.domain.notification.SystemNotificationPoster
import com.anpfuel.domain.portable.PortableAuth
import com.anpfuel.domain.premium.PremiumStatusException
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
    /** Renews the short access when it ended. In the background no screen does it. */
    private val renewSession: () -> AuthApiResult<PortableAuth.Session?>,
    private val now: () -> Instant = Instant::now,
) : RadarAccount {
    override fun current(): SavedOwner? = owners.current().takeIf { it.owner != SavedOwner.GUEST }

    override suspend fun permitted(owner: SavedOwner): Boolean {
        val session = when (val renewed = withContext(Dispatchers.IO) { renewSession() }) {
            is AuthApiResult.Ok -> renewed.value
            is AuthApiResult.Err -> throw PremiumStatusException.Unavailable("premium.session-unavailable")
        }
        if (session?.accountId != owner.owner) return false
        return premium().permits(owner.owner, now(), PriceRadarRule.CAPABILITY) && current() == owner
    }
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
    private val inbox: LocalNotificationInbox,
    private val poster: SystemNotificationPoster,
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
        put(owner, radar, edited).also { if (it == RadarSave.SAVED) work.start() }
    }

    /** After a save, once the person has answered the question about notifications: a notice before it would not ring. */
    suspend fun checkSoon() = withContext(Dispatchers.IO) { if (ofCurrentAccount().isNotEmpty()) work.checkSoon() }

    /** False only when the device could not store the change. */
    suspend fun remove(radar: PriceRadar): Boolean = withContext(Dispatchers.IO) {
        val owner = account.current() ?: return@withContext false
        val removed = drop(owner, radar)
        maintainWork()
        removed
    }

    /** The inbox and the shade are of the device: the city, the fuel and the limit of one account are not for the next one. */
    suspend fun accountChanged() {
        val notices = inbox.list().filter {
            it.content is AppNotificationContent.RadarSurveyPrices || it.content is AppNotificationContent.RadarCommunityPrices
        }.map { it.id }
        notices.forEach(poster::cancelLocal)
        if (notices.isNotEmpty()) inbox.remove(notices.toSet())
        maintainWork()
    }

    /** At the start of the app. It never stops the check, because the session may be unreadable at that moment. */
    fun ensureWork() {
        if (ofCurrentAccount().isNotEmpty()) work.start()
    }

    private fun maintainWork() {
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
