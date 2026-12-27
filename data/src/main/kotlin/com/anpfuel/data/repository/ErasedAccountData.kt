package com.anpfuel.data.repository

import android.content.Context
import android.content.SharedPreferences
import com.anpfuel.data.local.AccountRows
import com.anpfuel.data.local.AnpFuelDatabase
import com.anpfuel.data.local.preferences.DriverDayStore
import com.anpfuel.data.local.saved.InterruptedRoutePlan
import com.anpfuel.data.remote.ApiEnvironment
import com.anpfuel.domain.map.saved.SavedOwner
import com.anpfuel.domain.map.saved.SavedPrivateStore
import com.anpfuel.domain.radar.PriceRadarStore
import com.anpfuel.domain.repository.LedgerSyncAckStore
import dagger.hilt.android.qualifiers.ApplicationContext
import javax.inject.Inject
import javax.inject.Named
import javax.inject.Singleton
import kotlinx.coroutines.runBlocking

/**
 * What this phone keeps for one account: price alerts, day estimates, saved places, route plans, recorded trips,
 * driver records, entries that were still to be sent, sync receipts and the plan of an interrupted trip. It goes away
 * only when the server erased the account. Signing out keeps it.
 */
@Singleton
class ErasedAccountData internal constructor(
    private val origin: String,
    private val unfinished: () -> SharedPreferences,
    private val parts: List<suspend (SavedOwner) -> Unit>,
) {
    @Inject
    constructor(
        @ApplicationContext context: Context,
        @Named("apiOrigin") environment: ApiEnvironment,
        radars: PriceRadarStore,
        saved: SavedPrivateStore,
        database: AnpFuelDatabase,
        receipts: LedgerSyncAckStore,
    ) : this(
        environment.origin,
        { context.getSharedPreferences("erased_accounts_v1", Context.MODE_PRIVATE) },
        listOf(
            { owner -> radars.erase(owner) },
            { owner -> check(DriverDayStore.erase(context, owner.owner)) { "day estimates kept" } },
            { owner -> saved.clearOwner(owner) },
            { owner -> AccountRows.erase(database, owner.owner, owner.origin) },
            { owner -> receipts.clearOwner(owner.owner, owner.origin) },
            { owner -> check(InterruptedRoutePlan.erase(context, owner.owner)) { "interrupted route kept" } },
        ),
    )

    /** One part that fails never stops the others. The account stays noted until all of them ended. */
    @Synchronized
    fun erase(accountId: String) {
        note(waiting() + accountId)
        val owner = SavedOwner(accountId, origin)
        val ended = parts.map { part -> runCatching { runBlocking { part(owner) } }.isSuccess }
        if (ended.all { it }) note(waiting() - accountId)
    }

    /** Ends what a failure or a closed app interrupted. The session is gone by then, so nothing else would. */
    fun finishInterrupted() = waiting().forEach(::erase)

    private fun waiting(): Set<String> = unfinished().getStringSet(origin, null).orEmpty()

    private fun note(accounts: Set<String>) {
        unfinished().edit().putStringSet(origin, accounts).commit()
    }
}
