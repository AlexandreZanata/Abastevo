package com.anpfuel.application.usecase.notification

import com.anpfuel.domain.model.UserPreferences
import com.anpfuel.domain.notification.AppNotification
import com.anpfuel.domain.notification.AppNotificationContent.WeatherWarning
import com.anpfuel.domain.notification.LocalNotificationInbox
import com.anpfuel.domain.notification.SystemNotificationPoster
import com.anpfuel.domain.repository.MunicipalityCatalogRepository
import com.anpfuel.domain.repository.UserPreferencesRepository
import com.anpfuel.domain.valueobject.BrazilianState
import com.anpfuel.domain.valueobject.MunicipalityCatalogEntry
import com.anpfuel.domain.weather.WeatherAlert
import com.anpfuel.domain.weather.WeatherAlertGateway
import com.anpfuel.domain.weather.WeatherAlertSwitch
import com.anpfuel.domain.weather.WeatherSeverity
import io.mockk.coEvery
import io.mockk.coVerify
import io.mockk.mockk
import java.io.IOException
import java.time.Instant
import kotlinx.coroutines.test.runTest
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import org.junit.jupiter.api.assertThrows

/** B-BR-NOTIF-10. */
class CheckWeatherAlertsUseCaseTest {

    private class MemoryInbox : LocalNotificationInbox {
        val items = mutableListOf<AppNotification>()
        override suspend fun list() = items.toList()
        override suspend fun add(notification: AppNotification) { items.removeAll { it.id == notification.id }; items += notification }
        override suspend fun remove(ids: Set<String>) { items.removeAll { it.id in ids } }
        override suspend fun markRead(ids: Set<String>) { items.replaceAll { if (it.id in ids) it.copy(read = true) else it } }
        override suspend fun markAllRead() { items.replaceAll { it.copy(read = true) } }
    }

    private class MemorySwitch(var on: Boolean) : WeatherAlertSwitch {
        override fun isOn() = on
        override fun set(on: Boolean) { this.on = on }
    }

    private val now = Instant.parse("2026-12-21T15:00:00Z")
    private val storm = WeatherAlert(
        "54321", "Tempestade", WeatherSeverity.DANGER, now.minusSeconds(3_600), now.plusSeconds(3_600),
        listOf("Granizo"), listOf("Ligue 199"), null,
    )
    private val switch = MemorySwitch(on = true)
    private val inbox = MemoryInbox()
    private val gateway = mockk<WeatherAlertGateway>()
    private val poster = mockk<SystemNotificationPoster>(relaxed = true)
    private val preferences = mockk<UserPreferencesRepository>()
    private val municipalities = mockk<MunicipalityCatalogRepository>()
    private val state = BrazilianState.fromAbbreviation("PR")!!
    private val check = CheckWeatherAlertsUseCase(switch, preferences, municipalities, gateway, inbox, poster) { now }

    init {
        coEvery { preferences.getPreferences() } returns
            UserPreferences(localeTag = "pt-BR").copy(preferredState = state, preferredMunicipality = "CURITIBA")
        coEvery { municipalities.findCatalogEntry(state, "CURITIBA") } returns MunicipalityCatalogEntry(state, "CURITIBA", "4106902")
    }

    @Test
    fun `an alert is told once for the chosen municipality`() = runTest {
        coEvery { gateway.alerts("4106902") } returns listOf(storm)

        check()
        check()

        val notice = inbox.items.single()
        assertEquals(WeatherWarning(storm, "CURITIBA", "PR"), notice.content)
        assertEquals("weather-54321", notice.id)
        coVerify(exactly = 1) { poster.postLocal(notice) }
    }

    @Test
    fun `a corrected alert updates the notice without ringing or turning it unread`() = runTest {
        val extended = storm.copy(endsAt = storm.endsAt.plusSeconds(7_200))
        coEvery { gateway.alerts(any()) } returnsMany listOf(listOf(storm), listOf(extended))
        check()
        inbox.markAllRead()

        check()

        val notice = inbox.items.single()
        assertEquals(extended, (notice.content as WeatherWarning).alert)
        assertTrue(notice.read)
        coVerify(exactly = 1) { poster.postLocal(any()) }
    }

    @Test
    fun `off, without a municipality or without its code nothing is read`() = runTest {
        switch.on = false
        check()
        switch.on = true
        coEvery { municipalities.findCatalogEntry(state, "CURITIBA") } returns MunicipalityCatalogEntry(state, "CURITIBA", null)
        check()
        coEvery { preferences.getPreferences() } returns UserPreferences(localeTag = "pt-BR")
        check()

        coVerify(exactly = 0) { gateway.alerts(any()) }
        assertTrue(inbox.items.isEmpty())
    }

    @Test
    fun `turning it off during the read tells nothing`() = runTest {
        coEvery { gateway.alerts(any()) } coAnswers { switch.on = false; listOf(storm) }

        check()

        assertTrue(inbox.items.isEmpty())
        coVerify(exactly = 0) { poster.postLocal(any()) }
    }

    @Test
    fun `a failed read reaches the worker and keeps the inbox`() = runTest {
        coEvery { gateway.alerts(any()) } throws IOException("offline")

        assertThrows<IOException> { check() }
        assertTrue(inbox.items.isEmpty())
    }
}
