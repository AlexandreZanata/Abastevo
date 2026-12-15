package com.anpfuel.application.usecase.notification

import com.anpfuel.application.usecase.price.GetMunicipalityPricesUseCase
import com.anpfuel.application.usecase.price.MunicipalityPricesResult
import com.anpfuel.domain.exception.DomainException
import com.anpfuel.domain.notification.AppNotificationContent
import com.anpfuel.domain.repository.PriceTableRepository
import com.anpfuel.domain.repository.UserPreferencesRepository
import com.anpfuel.domain.rule.MunicipalitySearchTextNormalizer
import com.anpfuel.domain.valueobject.DataAvailability
import com.anpfuel.domain.valueobject.GeographicScope
import com.anpfuel.domain.valueobject.SurveyWeek
import java.time.format.DateTimeParseException

sealed interface NoticeWeek {
    data object MissingCity : NoticeWeek
    data object Unavailable : NoticeWeek
    data class Prices(val result: MunicipalityPricesResult) : NoticeWeek
}

/** Reads the week named in a local notice without changing the week selected on Home. */
class ReadNoticeWeekUseCase(
    private val preferences: UserPreferencesRepository,
    private val priceTables: PriceTableRepository,
    private val municipalityPrices: GetMunicipalityPricesUseCase,
) {
    suspend operator fun invoke(notice: AppNotificationContent.NewSurveyWeek): NoticeWeek {
        val week = try {
            SurveyWeek.fromIsoDates(notice.startIso, notice.endIso)
        } catch (_: DateTimeParseException) {
            return NoticeWeek.Unavailable
        } catch (_: DomainException) {
            return NoticeWeek.Unavailable
        }

        val prefs = preferences.getPreferences()
        val state = prefs.preferredState ?: return NoticeWeek.MissingCity
        val city = prefs.preferredMunicipality?.trim()?.takeIf { it.isNotBlank() } ?: return NoticeWeek.MissingCity
        val cityKey = MunicipalitySearchTextNormalizer.normalize(city)
        if (cityKey.isBlank()) return NoticeWeek.MissingCity

        val survey = priceTables.findPriceSurveyByWeek(week)
        if (survey == null || survey.surveyWeek != week || !survey.hasSummaryData) return NoticeWeek.Unavailable

        val result = municipalityPrices(state, city, week)
        val prices = result.prices.filter { price ->
            price.average != null && price.geographicScope == GeographicScope.MUNICIPALITY &&
                price.surveyWeek == week && price.state == state &&
                MunicipalitySearchTextNormalizer.normalize(price.municipality) == cityKey
        }
        val availability = when {
            prices.isNotEmpty() -> DataAvailability.HAS_DATA
            result.dataAvailability == DataAvailability.HAS_DATA -> DataAvailability.NO_DATA_THIS_WEEK
            else -> result.dataAvailability
        }
        return NoticeWeek.Prices(result.copy(prices = prices, dataAvailability = availability))
    }
}
