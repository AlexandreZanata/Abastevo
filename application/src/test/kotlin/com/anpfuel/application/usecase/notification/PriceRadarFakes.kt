package com.anpfuel.application.usecase.notification

import com.anpfuel.domain.map.saved.SavedOwner
import com.anpfuel.domain.notification.AppNotification
import com.anpfuel.domain.notification.LocalNotificationInbox
import com.anpfuel.domain.notification.SystemNotificationPoster
import com.anpfuel.domain.radar.AnnouncedReport
import com.anpfuel.domain.radar.PriceRadar
import com.anpfuel.domain.radar.PriceRadarStore
import com.anpfuel.domain.radar.PriceRadarWork
import com.anpfuel.domain.radar.RadarAccount
import java.time.LocalDate

internal class MemoryRadars : PriceRadarStore {
    val radars = mutableMapOf<SavedOwner, List<PriceRadar>>()
    val surveys = mutableMapOf<Pair<SavedOwner, String>, LocalDate>()
    val reports = mutableMapOf<SavedOwner, List<AnnouncedReport>>()
    var writable = true

    override fun radars(owner: SavedOwner) = radars[owner].orEmpty()
    override fun saveRadars(owner: SavedOwner, radars: List<PriceRadar>): Boolean {
        if (writable) this.radars[owner] = radars
        return writable
    }
    override fun announcedSurvey(owner: SavedOwner, cityCode: String) = surveys[owner to cityCode]
    override fun rememberSurvey(owner: SavedOwner, cityCode: String, surveyEnd: LocalDate) { surveys[owner to cityCode] = surveyEnd }
    override fun announcedReports(owner: SavedOwner) = reports[owner].orEmpty()
    override fun saveAnnouncedReports(owner: SavedOwner, reports: List<AnnouncedReport>) { this.reports[owner] = reports }
    override fun erase(owner: SavedOwner) { radars.remove(owner); reports.remove(owner); surveys.keys.removeAll { it.first == owner } }
}

/** [permits] answers each verification in turn and then keeps the last answer; null means that it could not be verified. */
internal class MemoryAccount(var owner: SavedOwner?, vararg permits: Boolean? = arrayOf(true)) : RadarAccount {
    var permits = permits.toMutableList()
    var checks = 0

    override fun current() = owner
    override suspend fun permitted(owner: SavedOwner): Boolean {
        checks++
        val answer = if (permits.size > 1) permits.removeAt(0) else permits.single()
        return (answer ?: throw java.io.IOException("offline")) && owner == this.owner
    }
}

internal class RecordedWork : PriceRadarWork {
    val calls = mutableListOf<String>()
    override fun start() { calls += "start" }
    override fun stop() { calls += "stop" }
    override fun checkSoon() { calls += "check" }
}

/** Android notifications by id, as they stand in the shade. */
internal open class MemoryPoster : SystemNotificationPoster {
    val posted = mutableListOf<AppNotification>()
    override fun canPost() = true
    override suspend fun postAccount(owner: com.anpfuel.domain.notification.NotificationOwner, notification: AppNotification) = error("not an account notice")
    override suspend fun postAccountSummary(owner: com.anpfuel.domain.notification.NotificationOwner, moreCount: Int) = error("not an account notice")
    override suspend fun postLocal(notification: AppNotification) { posted += notification }
    override fun cancelLocal(id: String) { posted.removeAll { it.id == id } }
}

internal class MemoryInbox : LocalNotificationInbox {
    val items = mutableListOf<AppNotification>()
    override suspend fun list() = items.toList()
    override suspend fun add(notification: AppNotification) { items.removeAll { it.id == notification.id }; items += notification }
    override suspend fun remove(ids: Set<String>) { items.removeAll { it.id in ids } }
    override suspend fun markRead(ids: Set<String>) { items.replaceAll { if (it.id in ids) it.copy(read = true) else it } }
    override suspend fun markAllRead() { items.replaceAll { it.copy(read = true) } }
}
