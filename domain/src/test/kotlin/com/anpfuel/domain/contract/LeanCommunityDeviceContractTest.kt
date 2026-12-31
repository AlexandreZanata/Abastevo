package com.anpfuel.domain.contract

import com.anpfuel.domain.notification.AppNotification
import com.anpfuel.domain.notification.AppNotificationContent
import com.anpfuel.domain.notification.AppNotificationSource
import com.anpfuel.domain.notification.NotificationFeedRule
import com.anpfuel.domain.rule.DriverEngagement
import com.anpfuel.domain.rule.DriverEngagementRule
import com.anpfuel.domain.rule.UpdateHighlight
import com.anpfuel.domain.rule.UpdateHighlightIcon
import com.anpfuel.domain.rule.UpdateNoticeRule
import com.anpfuel.domain.valueobject.FuelProduct
import com.anpfuel.domain.weather.WeatherAlert
import com.anpfuel.domain.weather.WeatherSeverity
import java.time.Instant
import java.time.LocalDate
import org.junit.jupiter.api.Test

/** What the phone shows and asks against contracts/lean/Abastevo/Rules/CommunityDevice.lean. Moments are days. */
class LeanCommunityDeviceContractTest {
    @Test
    fun theNotificationsScreen() = LeanContract.replay("community/device-feed") { input ->
        numbers(NotificationFeedRule.merge(notices(input["account"]), notices(input["phone"])))
    }

    @Test
    fun whatRingsInOneRun() = LeanContract.replay("community/device-post") { input ->
        val shown = (input["shown"] as List<*>).map { id(it as Long) }.toSet()
        val (post, more) = NotificationFeedRule.toPost(notices(input["items"]), shown)
        mapOf("post" to numbers(post), "more" to more.toLong())
    }

    @Test
    fun theInboxOfThePhone() = LeanContract.replay("community/device-inbox") { input ->
        numbers(NotificationFeedRule.boundLocal(notices(input["items"]), (input["now"] as Long) * DAY))
    }

    @Test
    fun theFuelsThatFell() = LeanContract.replay("community/device-drops") { input ->
        NotificationFeedRule.cityAverageDrops(averages(input["before"]), averages(input["now"]))
            .map { listOf(it.fuel.ordinal.toLong(), it.currentMilli, it.dropMilli) }
    }

    @Test
    fun theVisitsAndTheAlertOffer() = LeanContract.replay("community/device-visits") { input ->
        val before = DriverEngagement(
            visitDays = (input["days"] as Long).toInt(),
            lastVisit = date(input["last"]),
            alertOfferClosed = input["closed"] as Boolean,
        )
        val after = DriverEngagementRule.recordStationVisit(before, date(input["today"])!!)
        mapOf(
            "days" to after.visitDays.toLong(),
            "last" to after.lastVisit?.toEpochDay(),
            "offers" to DriverEngagementRule.offersAlert(after),
        )
    }

    @Test
    fun theRatingRequest() = LeanContract.replay("community/device-rating") { input ->
        DriverEngagementRule.mayRequestReview(
            DriverEngagement(visitDays = (input["days"] as Long).toInt(), reviewRequestedOn = date(input["asked"])),
            date(input["today"])!!,
        )
    }

    @Test
    fun theDayOfTheUpdateNotice() = LeanContract.replay("community/device-update-day") { input ->
        UpdateNoticeRule.isDue(date(input["last"]), date(input["today"])!!)
    }

    @Test
    fun theUpdateNotice() = LeanContract.replay("community/device-update") { input ->
        UpdateNoticeRule.notice(
            installedCode = (input["installed"] as Long).toInt(),
            installedName = "3.1.${input["patch"]}",
            availableCode = (input["available"] as Long).toInt(),
            published = (input["published"] as List<*>).map {
                UpdateHighlight((it as Long).toInt(), UpdateHighlightIcon.OTHER, mapOf("en" to "Synthetic"))
            },
        )?.let { notice ->
            check(notice.versionCode.toLong() == input["available"]) {
                "the notice names version ${notice.versionCode}"
            }
            mapOf(
                "patch" to notice.versionName!!.removePrefix("3.1.").toLong(),
                "highlights" to notice.highlights.map { it.sinceCode.toLong() },
            )
        }
    }

    /** Padded, so the order of the text is the order of the number. */
    private fun id(number: Long) = "%04d".format(number)

    private fun date(day: Any?): LocalDate? = (day as Long?)?.let(LocalDate::ofEpochDay)

    private fun notices(list: Any?): List<AppNotification> = (list as List<*>).map { entry ->
        val item = entry as Map<*, *>
        val ends = item["ends"] as Long?
        AppNotification(
            id = id(item["id"] as Long),
            source = if (item["account"] as Boolean) AppNotificationSource.ACCOUNT else AppNotificationSource.LOCAL,
            content = if (ends == null) WEEK
            else AppNotificationContent.WeatherWarning(weather(ends), "Synthetic", "SP"),
            createdAtMillis = (item["at"] as Long) * DAY,
            read = item["read"] as Boolean,
        )
    }

    private fun weather(ends: Long) = WeatherAlert(
        id = "1", event = "Synthetic", severity = WeatherSeverity.DANGER,
        startsAt = Instant.EPOCH, endsAt = Instant.ofEpochMilli(ends * DAY),
        risks = emptyList(), instructions = emptyList(), sourceUrl = null,
    )

    /** The number of each notice; those of the account have a hundred more. */
    private fun numbers(items: List<AppNotification>): List<Long> =
        items.map { it.id.toLong() + if (it.source == AppNotificationSource.ACCOUNT) 100 else 0 }

    private fun averages(week: Any?): Map<FuelProduct, Long> = (week as List<*>).associate {
        val (fuel, price) = it as List<*>
        FuelProduct.entries[(fuel as Long).toInt()] to price as Long
    }

    private companion object {
        const val DAY = 24L * 60 * 60 * 1000
        val WEEK = AppNotificationContent.NewSurveyWeek("2030-01-06", "2030-01-12")
    }
}
