package com.anpfuel.app.ui.monthly

import com.anpfuel.application.portable.AuthSessionStore
import com.anpfuel.application.usecase.ledger.GetMonthlyIndicatorsUseCase
import com.anpfuel.application.usecase.ledger.MonthlyIndicatorsCsv
import com.anpfuel.application.usecase.premium.GetPremiumStatusUseCase
import com.anpfuel.domain.premium.permits
import java.time.Instant
import java.time.YearMonth
import java.time.ZoneId
import javax.inject.Inject
import kotlinx.coroutines.CancellationException

/** Generate one owner-scoped report on request. No background export or upload. */
class MonthlyReport @Inject constructor(
    private val sessions: AuthSessionStore,
    private val premium: GetPremiumStatusUseCase,
    private val indicators: GetMonthlyIndicatorsUseCase,
) {
    suspend fun build(period: YearMonth, zone: ZoneId): String? {
        val session = sessions.load() ?: return null
        fun sameSession() = sessions.load()?.let { it.accountId == session.accountId && it.familyId == session.familyId } == true
        return try {
            val snapshot = premium()
            fun allowed() = sameSession() && snapshot.permits(session.accountId, Instant.now(), "professional.report")
            if (!allowed()) return null
            val rows = indicators(null, period.year, period.monthValue, zone.id)
            if (rows.none { it.recordCount > 0 } || rows.any {
                    it.year != period.year || it.month != period.monthValue || it.timezone != zone.id
                }
            ) return null
            val report = buildString {
                append("period,vehicle,metric,value\n")
                rows.forEach { row ->
                    val name = row.vehicleName.replace(Regex("[\\p{Cntrl}]"), " ").trim()
                    val csv = MonthlyIndicatorsCsv.build(name.ifBlank { "—" }, listOf(row))
                    csv.lineSequence().drop(1).filter { it.isNotBlank() }.forEach { line ->
                        append(period).append(',').appendLine(line)
                    }
                }
            }
            report.takeIf { allowed() }
        } catch (cancelled: CancellationException) {
            throw cancelled
        } catch (_: Exception) {
            null
        }
    }
}
