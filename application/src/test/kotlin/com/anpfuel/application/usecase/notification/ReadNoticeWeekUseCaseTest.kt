package com.anpfuel.application.usecase.notification

import com.anpfuel.application.usecase.price.GetMunicipalityPricesUseCase
import com.anpfuel.domain.exception.DomainException
import com.anpfuel.domain.model.AveragePrice
import com.anpfuel.domain.model.PriceSurvey
import com.anpfuel.domain.model.UserPreferences
import com.anpfuel.domain.notification.AppNotificationContent.NewSurveyWeek
import com.anpfuel.domain.repository.AveragePriceRepository
import com.anpfuel.domain.repository.MunicipalityCatalogRepository
import com.anpfuel.domain.repository.PriceTableRepository
import com.anpfuel.domain.repository.UserPreferencesRepository
import com.anpfuel.domain.valueobject.BrazilianState
import com.anpfuel.domain.valueobject.DataAvailability
import com.anpfuel.domain.valueobject.DomainId
import com.anpfuel.domain.valueobject.FuelProduct
import com.anpfuel.domain.valueobject.GeographicScope
import com.anpfuel.domain.valueobject.PriceAmount
import com.anpfuel.domain.valueobject.SurveyWeek
import io.mockk.coEvery
import io.mockk.coVerify
import io.mockk.mockk
import java.time.Instant
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.test.runTest
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertSame
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.BeforeEach
import org.junit.jupiter.api.Test

class ReadNoticeWeekUseCaseTest {
    private val preferences = mockk<UserPreferencesRepository>()
    private val tables = mockk<PriceTableRepository>()
    private val averages = mockk<AveragePriceRepository>()
    private val catalog = mockk<MunicipalityCatalogRepository>()
    private val read = ReadNoticeWeekUseCase(
        preferences, tables, GetMunicipalityPricesUseCase(averages, catalog, tables, preferences),
    )
    private val notice = NewSurveyWeek("2026-11-22", "2026-11-28")
    private val week = SurveyWeek.fromIsoDates(notice.startIso, notice.endIso)
    private val selected = SurveyWeek.fromIsoDates("2026-11-15", "2026-11-21")
    private val state = BrazilianState.SAO_PAULO
    private val city = "São Paulo"
    private val local = UserPreferences(preferredState = state, preferredMunicipality = "  $city  ", activeSurveyWeek = selected)

    @BeforeEach fun setup() {
        coEvery { preferences.getPreferences() } returns local
        coEvery { tables.findPriceSurveyByWeek(week) } returns survey(week)
        coEvery { tables.countImportedSurveyWeeks() } returns 2
        coEvery { catalog.getOperationalNote(week) } returns "Local note"
    }

    private fun survey(period: SurveyWeek) = PriceSurvey.create(period).apply { markSummaryImported(Instant.EPOCH) }

    private fun row(
        period: SurveyWeek = week,
        uf: BrazilianState = state,
        municipality: String = "SAO PAULO",
        scope: GeographicScope = GeographicScope.MUNICIPALITY,
        average: PriceAmount? = PriceAmount.of("6.10"),
    ) = AveragePrice.create(
        DomainId.forSurveyWeek(period), period, uf, municipality, FuelProduct.GASOLINE_REGULAR,
        geographicScope = scope, average = average,
    )

    @Test fun `reads the notified week for one city snapshot without changing the active week`() = runTest {
        val municipal = row()
        coEvery { averages.getPricesByMunicipality(state, city, week) } returns listOf(
            row(scope = GeographicScope.STATE), row(scope = GeographicScope.NATIONAL), row(period = selected),
            row(uf = BrazilianState.PARANA), row(municipality = "SANTOS"), row(average = null), municipal,
        )
        val result = (read(notice) as NoticeWeek.Prices).result
        assertEquals(week, result.surveyWeek)
        assertEquals(state, result.state)
        assertEquals(city, result.municipality)
        assertEquals(listOf(municipal), result.prices)
        assertEquals("Local note", result.operationalNote)
        coVerify(exactly = 1) { preferences.getPreferences() }
        coVerify(exactly = 1) { tables.findPriceSurveyByWeek(week) }
        coVerify(exactly = 0) { tables.getImportedPriceSurveys() }
        coVerify(exactly = 0) { preferences.savePreferences(any()) }
    }

    @Test fun `bad dates reversed dates and oversized ranges never reach storage`() = runTest {
        for (invalid in listOf(
            notice.copy(startIso = ""), notice.copy(endIso = "2026-02-30"),
            notice.copy(startIso = "2026-11-29"), notice.copy(endIso = "2026-11-30"),
        )) {
            assertEquals(NoticeWeek.Unavailable, read(invalid))
        }
        coVerify(exactly = 0) { preferences.getPreferences() }
        coVerify(exactly = 0) { tables.findPriceSurveyByWeek(any()) }
    }

    @Test fun `purged missing summary and mismatched weeks never fall back to other prices`() = runTest {
        coEvery { tables.findPriceSurveyByWeek(week) } returnsMany listOf(null, PriceSurvey.create(week), survey(selected))
        repeat(3) { assertEquals(NoticeWeek.Unavailable, read(notice)) }
        coVerify(exactly = 3) { tables.findPriceSurveyByWeek(week) }
        coVerify(exactly = 0) { tables.getImportedPriceSurveys() }
        coVerify(exactly = 0) { averages.getPricesByMunicipality(any(), any(), any()) }
    }

    @Test fun `missing state missing city and blank city require a city selection`() = runTest {
        coEvery { preferences.getPreferences() } returnsMany listOf(
            local.copy(preferredState = null), local.copy(preferredMunicipality = null),
            local.copy(preferredMunicipality = "  "), local.copy(preferredMunicipality = "---"),
        )
        repeat(4) { assertEquals(NoticeWeek.MissingCity, read(notice)) }
        coVerify(exactly = 0) { averages.getPricesByMunicipality(any(), any(), any()) }
    }

    @Test fun `available week keeps an empty city result and the catalog reason`() = runTest {
        coEvery { averages.getPricesByMunicipality(state, city, week) } returns emptyList()
        coEvery { catalog.resolveDataAvailability(state, city, week) } returns DataAvailability.NEVER_IN_ANP
        val result = (read(notice) as NoticeWeek.Prices).result
        assertTrue(result.prices.isEmpty())
        assertEquals(DataAvailability.NEVER_IN_ANP, result.dataAvailability)
    }

    @Test fun `nonmunicipal rows and rows without averages cannot claim local coverage`() = runTest {
        coEvery { averages.getPricesByMunicipality(state, city, week) } returns listOf(
            row(scope = GeographicScope.REGION), row(scope = GeographicScope.STATION), row(average = null),
        )
        val result = (read(notice) as NoticeWeek.Prices).result
        assertTrue(result.prices.isEmpty())
        assertEquals(DataAvailability.NO_DATA_THIS_WEEK, result.dataAvailability)
    }

    @Test fun `read failures and cancellation propagate without being mistaken for bad dates`() = runTest {
        for (failure in listOf(DomainException("database"), CancellationException("cancelled"))) {
            coEvery { averages.getPricesByMunicipality(state, city, week) } throws failure
            assertSame(failure, runCatching { read(notice) }.exceptionOrNull())
        }
    }
}
