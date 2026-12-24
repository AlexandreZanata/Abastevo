package com.anpfuel.app.ui.notifications

import com.anpfuel.application.port.InboxArrivals
import com.anpfuel.application.usecase.notification.AccountFeedState
import com.anpfuel.application.usecase.notification.LoadNotificationsUseCase
import com.anpfuel.application.usecase.notification.MarkNotificationsReadUseCase
import com.anpfuel.application.usecase.notification.NoticeWeek
import com.anpfuel.application.usecase.notification.NotificationFeed
import com.anpfuel.application.usecase.notification.ReadNoticeWeekUseCase
import com.anpfuel.domain.notification.AppNotification
import com.anpfuel.domain.notification.AppNotificationContent
import com.anpfuel.domain.notification.AppNotificationSource
import com.anpfuel.domain.notification.FuelDrop
import com.anpfuel.domain.radar.RadarFuelPrices
import com.anpfuel.domain.radar.ReportedPrice
import com.anpfuel.domain.radar.SurveyedPrice
import com.anpfuel.domain.valueobject.FuelProduct
import com.anpfuel.domain.valueobject.SurveyWeek
import io.mockk.coEvery
import io.mockk.coVerify
import io.mockk.mockk
import java.io.IOException
import java.time.Instant
import java.time.LocalDate
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.test.setMain
import kotlinx.coroutines.withContext
import org.junit.jupiter.api.AfterEach
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.BeforeEach
import org.junit.jupiter.api.Test

/** B-BR-NOTIF-01 screen behavior. */
@OptIn(ExperimentalCoroutinesApi::class)
class NotificationsViewModelTest {

    private val dispatcher = StandardTestDispatcher()
    private val load = mockk<LoadNotificationsUseCase>()
    private val mark = mockk<MarkNotificationsReadUseCase>(relaxed = true)
    private val readWeek = mockk<ReadNoticeWeekUseCase>()
    private val arrived = MutableSharedFlow<Unit>()
    private val inbox = object : InboxArrivals { override val arrivals = arrived }

    private val reply = AppNotification("a1", AppNotificationSource.ACCOUNT,
        AppNotificationContent.ForumReply("7b0e2a54-0000-4000-8000-000000000001", "Topic", "Ana"), 30, read = false)
    private val drop = AppNotification("l1", AppNotificationSource.LOCAL,
        AppNotificationContent.VehiclePriceDrop("Gol", "R$ 6,47"), 20, read = false)
    private val decided = AppNotification("a2", AppNotificationSource.ACCOUNT,
        AppNotificationContent.ContributionDecided("Posto", null, true), 10, read = true)

    @BeforeEach fun setUp() { Dispatchers.setMain(dispatcher) }
    @AfterEach fun tearDown() { Dispatchers.resetMain() }

    private fun loaded(): NotificationsViewModel {
        coEvery { load() } returns NotificationFeed(listOf(reply, drop, decided), 2, AccountFeedState.FRESH)
        return NotificationsViewModel(load, mark, readWeek, inbox)
    }

    @Test
    fun `a notice that arrives shows in the open list`() = runTest(dispatcher) {
        val vm = loaded()
        advanceUntilIdle()
        assertTrue(vm.state.value.items.isEmpty())
        arrived.emit(Unit); advanceUntilIdle()
        assertEquals(3, vm.state.value.items.size)
    }

    @Test
    fun `a notice that arrives leaves the open page as it is until the list is read`() = runTest(dispatcher) {
        coEvery { load() } returns NotificationFeed(emptyList(), 0, AccountFeedState.FRESH)
        val vm = NotificationsViewModel(load, mark, readWeek, inbox)
        vm.refresh(); advanceUntilIdle()
        val slow = CompletableDeferred<NotificationFeed>()
        coEvery { load() } coAnswers { slow.await() }
        arrived.emit(Unit); runCurrent()
        assertEquals(false, vm.state.value.loading)

        coEvery { load() } returns NotificationFeed(listOf(drop), 1, AccountFeedState.FRESH)
        arrived.emit(Unit); advanceUntilIdle()
        slow.complete(NotificationFeed(emptyList(), 0, AccountFeedState.FRESH)); advanceUntilIdle()
        assertEquals(listOf(drop), vm.state.value.items, "the answer of an older reading never replaces a newer one")
    }

    @Test
    fun `refresh shows the merged feed`() = runTest(dispatcher) {
        val vm = loaded()
        vm.refresh(); advanceUntilIdle()

        assertEquals(3, vm.state.value.items.size)
        assertEquals(2, vm.state.value.unread)
        assertEquals(false, vm.state.value.loading)
    }

    @Test
    fun `opening an item marks it read and returns its target`() = runTest(dispatcher) {
        val vm = loaded()
        vm.refresh(); advanceUntilIdle()

        assertEquals(NotificationTarget.ForumTopic("7b0e2a54-0000-4000-8000-000000000001"), vm.open(reply))
        advanceUntilIdle()

        assertEquals(1, vm.state.value.unread)
        coVerify(exactly = 1) { mark.mark(listOf(reply)) }
        assertEquals(NotificationTarget.Contributions, vm.open(decided))
        assertEquals(NotificationTarget.Explore, vm.open(drop))
    }

    private val city = drop.copy(content = AppNotificationContent.CityAverageDrop(
        "Curitiba", "PR", listOf(FuelDrop(FuelProduct.ETHANOL, 4200, 160)),
    ))
    private val week = drop.copy(id = "l2", content = AppNotificationContent.NewSurveyWeek("2026-06-07", "2026-06-13"))

    @Test
    fun `a weather alert opens its own detail`() = runTest(dispatcher) {
        val content = AppNotificationContent.WeatherWarning(
            com.anpfuel.domain.weather.WeatherAlert(
                "54321", "Tempestade", com.anpfuel.domain.weather.WeatherSeverity.DANGER,
                java.time.Instant.ofEpochMilli(1), java.time.Instant.ofEpochMilli(2), listOf("Granizo"), listOf("Ligue 199"), null,
            ),
            "CURITIBA", "PR",
        )
        val vm = loaded()

        assertNull(vm.open(drop.copy(id = "weather-54321", content = content)))
        assertEquals(NoticeDetail.Weather(content), vm.state.value.detail)
        vm.closeDetail()
        assertNull(vm.state.value.detail)
    }

    @Test
    fun `each radar notice opens its own detail and marks itself read`() = runTest(dispatcher) {
        val survey = AppNotificationContent.RadarSurveyPrices(
            "CUIABÁ", "MT", SurveyWeek.fromIsoDates("2026-12-13", "2026-12-19"),
            listOf(RadarFuelPrices(FuelProduct.ETHANOL, 3_990, listOf(SurveyedPrice("s1", "Alfa", 3_590, LocalDate.parse("2026-12-15"))))),
        )
        val community = AppNotificationContent.RadarCommunityPrices(
            "CUIABÁ", "MT",
            listOf(RadarFuelPrices(FuelProduct.ETHANOL, 3_990, listOf(ReportedPrice("s1", "Alfa", 3_590, Instant.EPOCH, Instant.MAX)))),
        )
        val vm = loaded()
        for ((content, detail) in listOf(survey to NoticeDetail.RadarSurvey(survey), community to NoticeDetail.RadarCommunity(community))) {
            val item = drop.copy(id = content.toString(), content = content)
            assertNull(vm.open(item))
            advanceUntilIdle()
            assertEquals(detail, vm.state.value.detail)
            coVerify(exactly = 1) { mark.mark(listOf(item)) }
        }
    }

    @Test
    fun `city notice stays in the inbox even when Explore could show another city`() = runTest(dispatcher) {
        val vm = loaded()
        assertNull(vm.open(city))
        advanceUntilIdle()
        assertEquals(city.content, (vm.state.value.detail as NoticeDetail.Drop).notice)
        coVerify(exactly = 0) { readWeek(any()) }
        coVerify(exactly = 1) { mark.mark(listOf(city)) }
        vm.closeDetail()
        assertNull(vm.state.value.detail)
    }

    @Test
    fun `survey notice never redirects to the active week on Explore`() = runTest(dispatcher) {
        val vm = loaded()
        coEvery { readWeek(any()) } returns NoticeWeek.Unavailable
        assertNull(vm.open(week))
        assertEquals(NoticeDetail.Loading, vm.state.value.detail)
        advanceUntilIdle()
        assertEquals(NoticeDetail.Week(NoticeWeek.Unavailable), vm.state.value.detail)
        coVerify(exactly = 1) { readWeek(week.content as AppNotificationContent.NewSurveyWeek) }
        coVerify(exactly = 1) { mark.mark(listOf(week)) }
    }

    @Test
    fun `retry reads the same survey once without marking the item again`() = runTest(dispatcher) {
        val vm = loaded()
        val notice = week.content as AppNotificationContent.NewSurveyWeek
        coEvery { readWeek(notice) } throws IOException("busy") andThen NoticeWeek.MissingCity
        vm.open(week)
        advanceUntilIdle()
        assertEquals(NoticeDetail.Failed(notice), vm.state.value.detail)
        vm.retryDetail()
        vm.retryDetail()
        advanceUntilIdle()
        assertEquals(NoticeDetail.Week(NoticeWeek.MissingCity), vm.state.value.detail)
        coVerify(exactly = 2) { readWeek(notice) }
        coVerify(exactly = 1) { mark.mark(listOf(week)) }
    }

    @Test
    fun `a late read cannot reopen the sheet or replace a different comparison`() = runTest(dispatcher) {
        for (replace in listOf(false, true)) {
            val vm = loaded()
            val delayed = CompletableDeferred<NoticeWeek>()
            coEvery { readWeek(any()) } coAnswers { withContext(NonCancellable) { delayed.await() } }
            vm.open(week)
            runCurrent()
            if (replace) vm.open(city) else vm.closeDetail()
            delayed.complete(NoticeWeek.MissingCity)
            advanceUntilIdle()
            if (replace) assertEquals(city.content, (vm.state.value.detail as NoticeDetail.Drop).notice)
            else assertNull(vm.state.value.detail)
        }
    }

    @Test
    fun `mark all reads everything and calls the server only with account items`() = runTest(dispatcher) {
        val vm = loaded()
        vm.refresh(); advanceUntilIdle()

        vm.markAllRead(); advanceUntilIdle()

        assertEquals(0, vm.state.value.unread)
        coVerify(exactly = 1) { mark.markAll(true) }
    }

    @Test
    fun `a failed server mark is reported and the feed reloads`() = runTest(dispatcher) {
        val vm = loaded()
        vm.refresh(); advanceUntilIdle()
        coEvery { mark.mark(any()) } throws IOException("offline")

        vm.open(reply); advanceUntilIdle()

        assertTrue(vm.state.value.markFailed)
        coVerify(atLeast = 2) { load() }
    }
}
