package com.anpfuel.data.local.preferences

import com.anpfuel.domain.exception.DomainException
import com.anpfuel.domain.valueobject.SurveyWeek
import java.time.format.DateTimeParseException

internal object ActiveSurveyWeekCodec {

    fun encode(week: SurveyWeek?): Pair<String, String>? =
        week?.let { it.startDate.toString() to it.endDate.toString() }

    fun decode(startDate: String?, endDate: String?): SurveyWeek? {
        if (startDate.isNullOrBlank() || endDate.isNullOrBlank()) {
            return null
        }
        return try {
            SurveyWeek.fromIsoDates(startDate, endDate)
        } catch (_: DateTimeParseException) {
            null
        } catch (_: DomainException) {
            null
        }
    }
}
