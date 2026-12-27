package com.anpfuel.app.ui.weekpicker

import androidx.compose.foundation.layout.height
import androidx.compose.ui.Modifier
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasScrollToIndexAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollToNode
import androidx.compose.ui.unit.dp
import androidx.test.platform.app.InstrumentationRegistry
import com.anpfuel.app.R
import com.anpfuel.app.mapper.SurveyWeekFormatter
import com.anpfuel.app.ui.theme.AnpFuelTheme
import com.anpfuel.application.error.AppError
import com.anpfuel.domain.model.SurveyWeekCatalogEntry
import com.anpfuel.domain.valueobject.SurveyWeek
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test

/** BUC-NAV-06. Both ranges and both retry actions must be reachable on a short screen. */
class WeekPickerRowsDeviceTest {
    @get:Rule val compose = createComposeRule()

    private val weeks = listOf(
        SurveyWeek.fromIsoDates("2026-11-22", "2026-11-28"),
        SurveyWeek.fromIsoDates("2026-11-23", "2026-11-28"),
    )

    @Test
    fun savedWeeksWithTheSameEndDateKeepTheirOwnSelection() = checkRows(local = true)

    @Test
    fun catalogWeeksWithTheSameEndDateKeepTheirOwnSelection() = checkRows(local = false)

    private fun checkRows(local: Boolean) {
        val context = InstrumentationRegistry.getInstrumentation().targetContext
        val locale = context.resources.configuration.locales[0]
        val selected = mutableListOf<SurveyWeek>()
        val actions = mutableListOf<String>()
        val catalog = weeks.map {
            SurveyWeekCatalogEntry.create(
                it,
                "https://example.invalid/${it.startDate}-summary.xlsx",
                "https://example.invalid/${it.startDate}-station.xlsx",
            )
        }
        val state = WeekPickerUiState(
            catalog = if (local) emptyList() else catalog,
            downloadedWeeks = weeks.toSet(),
            catalogError = if (local) AppError.SyncNetworkError else null,
            syncError = AppError.SyncNetworkError,
        )
        compose.setContent {
            AnpFuelTheme {
                WeekPickerContent(
                    uiState = state,
                    onRetryCatalog = { actions += "catalog" },
                    onRetrySync = { actions += "sync" },
                    onSelectLocalWeek = { check(local); selected += it },
                    onSelectWeek = { check(!local); selected += it.surveyWeek },
                    modifier = Modifier.height(260.dp),
                )
            }
        }

        fun tap(label: String) {
            val target = hasText(label) and hasClickAction()
            compose.onNode(hasScrollToIndexAction()).performScrollToNode(target)
            compose.onNode(target).assertIsDisplayed().performClick()
        }
        weeks.forEach { tap(SurveyWeekFormatter.formatRangeCompact(it, locale)) }
        tap(context.getString(R.string.action_retry))
        tap(context.getString(R.string.week_picker_retry_catalog))
        compose.runOnIdle {
            assertEquals(weeks, selected)
            assertEquals(listOf("sync", "catalog"), actions)
        }
    }
}
