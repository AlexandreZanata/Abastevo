package com.anpfuel.application.usecase.notification

import com.anpfuel.domain.community.CityCommunityFeedReader
import com.anpfuel.domain.community.CommunityFeedPage
import com.anpfuel.domain.community.FeedQuery
import com.anpfuel.domain.community.FeedSort
import com.anpfuel.domain.map.saved.SavedOwner
import com.anpfuel.domain.notification.AppNotification
import com.anpfuel.domain.notification.AppNotificationContent
import com.anpfuel.domain.notification.AppNotificationSource
import com.anpfuel.domain.notification.LocalNotificationInbox
import com.anpfuel.domain.notification.SystemNotificationPoster
import com.anpfuel.domain.radar.AnnouncedReport
import com.anpfuel.domain.radar.CitySurveyReader
import com.anpfuel.domain.radar.PriceRadar
import com.anpfuel.domain.radar.PriceRadarRule
import com.anpfuel.domain.radar.PriceRadarStore
import com.anpfuel.domain.radar.RadarAccount
import com.anpfuel.domain.radar.RadarFuelPrices
import com.anpfuel.domain.radar.RadarPrice
import com.anpfuel.domain.radar.ReportedPrice
import java.time.Instant
import java.time.ZoneId
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext

/**
 * B-BR-NOTIF-11: looks for stations within the radars of the signed-in
 * account, in the latest ANP survey and in the community prices, one city at a
 * time. The questions carry only the city and the fuel. The two sources never
 * share a notice, and a failure in one of them waits for the next run.
 */
class CheckPriceRadarsUseCase(
    private val store: PriceRadarStore,
    private val account: RadarAccount,
    private val surveys: CitySurveyReader,
    private val feed: CityCommunityFeedReader,
    private val inbox: LocalNotificationInbox,
    private val poster: SystemNotificationPoster,
    private val now: () -> Instant = Instant::now,
    private val zone: ZoneId = ZoneId.systemDefault(),
) {
    // The periodic check and the one after a save may overlap: the second must see what the first announced.
    private val oneAtATime = Mutex()

    /**
     * False when a reading failed, so the caller looks again soon. Throws only when the entitlement
     * cannot be verified; no price is read then.
     */
    suspend operator fun invoke(): Boolean = withContext(Dispatchers.IO) {
        oneAtATime.withLock {
            val owner = account.current() ?: return@withLock true
            val saved = store.radars(owner)
            if (saved.isEmpty() || !account.permitted(owner)) return@withLock true
            saved.groupBy { it.city.code }.values.flatMap { radars ->
                listOf(separately { announceSurvey(owner, radars) }, separately { announceReports(owner, radars) })
            }.all { it }
        }
    }

    /** The two parts answer false when a reading failed. */
    private suspend fun announceSurvey(owner: SavedOwner, radars: List<PriceRadar>): Boolean {
        if (!unchanged(owner, radars)) return true
        val city = radars.first().city
        val readings = radars.map { it to surveys.latest(city, it.fuel) }
        // A new survey may be published between two answers.
        val week = readings.map { (_, survey) -> survey.week }.distinct().singleOrNull() ?: return false
        val instant = now()
        val lastAnnounced = store.announcedSurvey(owner, city.code)
        val fuels = readings.mapNotNull { (radar, survey) ->
            radar.fuelPrices(
                PriceRadarRule.official(radar.limitMilliBrl, instant.atZone(zone).toLocalDate(), week.endDate, lastAnnounced, survey.prices),
            )
        }
        if (fuels.isEmpty() || !stillWanted(owner, radars)) return true
        announce(
            id = "local.price_radar:${city.code}:${week.endDate}",
            content = AppNotificationContent.RadarSurveyPrices(city.name, city.state.abbreviation, week, fuels),
            at = instant,
        ) { store.rememberSurvey(owner, city.code, week.endDate) }
        return true
    }

    private suspend fun announceReports(owner: SavedOwner, radars: List<PriceRadar>): Boolean {
        if (!unchanged(owner, radars)) return true
        val city = radars.first().city
        // Unlike a survey, each report stands alone: a fuel that did not load does not hold the others.
        val readings = mutableListOf<Pair<PriceRadar, CommunityFeedPage>>()
        val complete = radars.map { radar ->
            separately {
                readings += radar to feed.read(FeedQuery(city, radar.fuel, FeedSort.CHEAPEST))
                true
            }
        }.all { it }
        val instant = now()
        val announced = store.announcedReports(owner).filter { PriceRadarRule.stillAnnounced(it, instant) }
        val news = readings.map { (radar, page) ->
            radar to PriceRadarRule.community(
                radar.limitMilliBrl, instant,
                announced = announced.filter { it.fuel == radar.fuel }.map { it.stationId to it.amountMilliBrl }.toSet(),
                reports = page.items.map { ReportedPrice(it.stationId, it.stationName, it.amountMilliBrl, it.updatedAt, it.expiresAt) },
            )
        }
        val fuels = news.mapNotNull { (radar, reports) -> radar.fuelPrices(reports.take(PriceRadarRule.DETAIL_STATIONS)) }
        if (fuels.isEmpty() || !stillWanted(owner, radars)) return complete
        announce(
            id = "local.price_radar_community:${city.code}:${instant.toEpochMilli()}",
            content = AppNotificationContent.RadarCommunityPrices(city.name, city.state.abbreviation, fuels),
            at = instant,
        ) {
            // The ones that the notice does not list were there too, so they are not news in the next run.
            val told = news.flatMap { (radar, reports) -> reports.map { AnnouncedReport(it.stationId, radar.fuel, it.amountMilliBrl, instant) } }
            store.saveAnnouncedReports(owner, (announced + told).takeLast(PriceRadarRule.MOST_REMEMBERED))
        }
        return complete
    }

    /**
     * Keeps the notice, then remembers it, then rings. When the process dies in between, the next run
     * replaces the same survey notice instead of adding a second one.
     */
    private suspend fun announce(id: String, content: AppNotificationContent, at: Instant, remember: () -> Unit) =
        withContext(NonCancellable) {
            val notice = AppNotification(id, AppNotificationSource.LOCAL, content, at.toEpochMilli(), read = false)
            inbox.add(notice)
            remember()
            if (poster.canPost()) poster.postLocal(notice)
        }

    /** Verified again after the lookup: the subscription, the account and the radars may have changed during it. */
    private suspend fun stillWanted(owner: SavedOwner, radars: List<PriceRadar>): Boolean =
        account.permitted(owner) && unchanged(owner, radars)

    private fun unchanged(owner: SavedOwner, radars: List<PriceRadar>): Boolean =
        account.current() == owner && store.radars(owner).filter { it.city.code == radars.first().city.code } == radars

    private fun <P : RadarPrice> PriceRadar.fuelPrices(stations: List<P>): RadarFuelPrices<P>? =
        if (stations.isEmpty()) null else RadarFuelPrices(fuel, limitMilliBrl, stations)

    private suspend fun separately(part: suspend () -> Boolean): Boolean = try {
        part()
    } catch (cancelled: CancellationException) {
        throw cancelled
    } catch (_: Exception) {
        // Nothing was remembered, so the next run looks again.
        false
    }
}
