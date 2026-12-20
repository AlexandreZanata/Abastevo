package com.anpfuel.app.notification

import android.Manifest
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import androidx.core.app.NotificationCompat
import androidx.core.content.ContextCompat
import androidx.hilt.work.HiltWorker
import androidx.work.Constraints
import androidx.work.CoroutineWorker
import androidx.work.ExistingPeriodicWorkPolicy
import androidx.work.NetworkType
import androidx.work.PeriodicWorkRequestBuilder
import androidx.work.WorkManager
import androidx.work.WorkerParameters
import com.anpfuel.app.MainActivity
import com.anpfuel.app.R
import com.anpfuel.app.mapper.FuelProductI18n
import com.anpfuel.application.usecase.mapsaved.ListSavedUseCase
import com.anpfuel.application.usecase.mapsaved.SavedOwnerResolver
import com.anpfuel.application.usecase.premium.GetPremiumStatusUseCase
import com.anpfuel.data.mapper.WireFuelMapper
import com.anpfuel.data.notification.PriceDropNotificationChannel
import com.anpfuel.domain.map.saved.SavedOwner
import com.anpfuel.domain.map.saved.SavedPlace
import com.anpfuel.domain.repository.BackendPriceHttpGateway
import com.anpfuel.domain.rule.FavoriteTarget
import com.anpfuel.domain.share.PublicWebLinks
import dagger.assisted.Assisted
import dagger.assisted.AssistedInject
import dagger.hilt.android.qualifiers.ApplicationContext
import java.security.MessageDigest
import java.time.Instant
import java.util.concurrent.TimeUnit
import javax.inject.Inject
import javax.inject.Singleton
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

@Singleton
class FavoriteWatches @Inject constructor(
    @ApplicationContext private val context: Context,
    private val owners: SavedOwnerResolver,
    private val list: ListSavedUseCase,
    private val premium: GetPremiumStatusUseCase,
    private val prices: BackendPriceHttpGateway,
    private val channel: PriceDropNotificationChannel,
) {
    private val prefs = context.getSharedPreferences("favorite-targets", Context.MODE_PRIVATE)
    private val notifications = context.getSystemService(NotificationManager::class.java)

    private fun key(owner: SavedOwner, place: SavedPlace): String {
        val input = listOf(owner.origin, owner.owner, place.id, place.stationId).joinToString("\u0000")
        return android.util.Base64.encodeToString(MessageDigest.getInstance("SHA-256").digest(input.toByteArray()), android.util.Base64.NO_WRAP)
    }

    fun read(place: SavedPlace): FavoriteTarget? {
        val value = prefs.getString(key(owners.current(), place), null)?.split(':') ?: return null
        return runCatching { FavoriteTarget(value.first(), value.last().toLong()) }.getOrNull()
    }

    private fun allowed() = notifications?.areNotificationsEnabled() == true &&
        (android.os.Build.VERSION.SDK_INT < 33 ||
            ContextCompat.checkSelfPermission(context, Manifest.permission.POST_NOTIFICATIONS) == PackageManager.PERMISSION_GRANTED) &&
        notifications.getNotificationChannel(PriceDropNotificationChannel.CHANNEL_ID)?.importance != NotificationManager.IMPORTANCE_NONE

    private suspend fun current(owner: SavedOwner, place: SavedPlace): Boolean {
        if (owner != owners.current() || owner.owner == SavedOwner.GUEST) return false
        val saved = list()
        return saved.owner == owner && saved.places.any { it.id == place.id && it.stationId == place.stationId }
    }

    private suspend fun verified(owner: SavedOwner): Boolean =
        FavoriteTarget.permitted(premium(), owner.owner, Instant.now()) && owners.current() == owner

    @Synchronized
    fun disable(place: SavedPlace) {
        val id = key(owners.current(), place)
        prefs.edit().remove(id).remove("seen-$id").apply()
        notifications?.cancel(id, 1)
    }

    suspend fun enable(place: SavedPlace, target: FavoriteTarget): Boolean = withContext(Dispatchers.IO) {
        val owner = owners.current()
        if (!allowed() || !current(owner, place) || !verified(owner) || !current(owner, place)) return@withContext false
        val request = PeriodicWorkRequestBuilder<FavoriteWatchWorker>(3, TimeUnit.HOURS)
            .setConstraints(Constraints.Builder().setRequiredNetworkType(NetworkType.CONNECTED).setRequiresBatteryNotLow(true).build())
            .build()
        val id = key(owner, place)
        synchronized(this@FavoriteWatches) {
            if (owners.current() != owner || !allowed()) return@withContext false
            if (!prefs.edit().putString(id, "${target.product}:${target.milliBrl}").commit()) return@withContext false
        }
        WorkManager.getInstance(context).enqueueUniquePeriodicWork("favorite-targets", ExistingPeriodicWorkPolicy.KEEP, request)
        true
    }

    suspend fun evaluate() = withContext(Dispatchers.IO) {
        if (!allowed() || prefs.all.isEmpty()) return@withContext
        val saved = list()
        val owner = saved.owner
        if (owner.owner == SavedOwner.GUEST) return@withContext
        val targets = saved.places.mapNotNull { place ->
            if (place.stationId == null) null else read(place)?.let { place to it }
        }
        if (targets.isEmpty() || !verified(owner)) return@withContext
        for ((place, target) in targets) {
            val station = place.stationId ?: continue
            if (owners.current() != owner || !allowed()) break
            try {
                val groups = prices.fetchGroups(station, WireFuelMapper.fromWire(target.product).getOrThrow())
                val id = key(owner, place)
                val observation = target.match(station, groups.groups, Instant.now()) ?: continue
                if (observation == prefs.getString("seen-$id", null)) continue
                if (!verified(owner) || !current(owner, place)) continue
                synchronized(this@FavoriteWatches) {
                    if (owner == owners.current() && target == read(place) && allowed() &&
                        target.match(station, groups.groups, Instant.now()) == observation &&
                        observation != prefs.getString("seen-$id", null)
                    ) {
                        notifyTarget(id, station, target)
                        prefs.edit().putString("seen-$id", observation).commit()
                    }
                }
            } catch (cancelled: CancellationException) {
                throw cancelled
            } catch (_: Exception) {
                // Retry this station at the next interval, without suppressing other favourites.
            }
        }
    }

    private fun notifyTarget(id: String, station: String, target: FavoriteTarget) {
        channel.ensureChannelCreated()
        val intent = Intent(Intent.ACTION_VIEW, Uri.parse(requireNotNull(PublicWebLinks.station(station))), context, MainActivity::class.java)
        val tap = PendingIntent.getActivity(context, 0, intent, PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
        val product = context.getString(FuelProductI18n.toStringRes(WireFuelMapper.fromWire(target.product).getOrThrow()))
        val notification = NotificationCompat.Builder(context, PriceDropNotificationChannel.CHANNEL_ID)
            .setSmallIcon(android.R.drawable.ic_dialog_info)
            .setContentTitle(context.getString(R.string.watch_found, product))
            .setContentText(context.getString(R.string.watch_check))
            .setContentIntent(tap).setAutoCancel(true).setVisibility(NotificationCompat.VISIBILITY_PRIVATE).build()
        notifications?.notify(id, 1, notification)
    }
}

@HiltWorker
class FavoriteWatchWorker @AssistedInject constructor(
    @Assisted context: Context,
    @Assisted parameters: WorkerParameters,
    private val watches: FavoriteWatches,
) : CoroutineWorker(context, parameters) {
    override suspend fun doWork(): Result = try {
        watches.evaluate()
        Result.success()
    } catch (cancelled: CancellationException) {
        throw cancelled
    } catch (_: Exception) {
        Result.retry()
    }
}
