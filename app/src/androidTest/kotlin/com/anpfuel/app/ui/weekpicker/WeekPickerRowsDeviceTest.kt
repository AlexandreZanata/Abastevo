package com.anpfuel.app.ui.weekpicker

import androidx.compose.foundation.layout.height
import androidx.compose.runtime.mutableStateOf
import androidx.compose.ui.Modifier
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.hasAnyAncestor
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasScrollToIndexAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.isDialog
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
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
        val cancelled = mutableListOf<SurveyWeek>()
        val waiting = mutableStateOf<SurveyWeek?>(null)
        val shortDialog = mutableStateOf(false)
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
                    uiState = waiting.value?.let {
                        state.copy(isSyncing = true, pendingLocalWeek = it, syncError = null)
                    } ?: state,
                    onRetryCatalog = { actions += "catalog" },
                    onRetrySync = { actions += "sync" },
                    onSelectLocalWeek = {
                        check(local)
                        selected += it
                        waiting.value = it
                    },
                    onCancelSync = {
                        cancelled += checkNotNull(waiting.value)
                        waiting.value = null
                    },
                    onSelectWeek = { check(!local); selected += it.surveyWeek },
                    modifier = Modifier.height(260.dp),
                )
                // Dialog windows have their own constraints, independent of the 260 dp picker.
                if (shortDialog.value) {
                    WeekDownloadingDialog(
                        weekLabel = SurveyWeekFormatter.formatRange(weeks.first(), locale),
                        onCancel = { shortDialog.value = false },
                        modifier = Modifier.height(180.dp),
                        localSelection = true,
                    )
                }
            }
        }

        fun tap(label: String) {
            val target = hasText(label) and hasClickAction()
            compose.onNode(hasScrollToIndexAction()).performScrollToNode(target)
            compose.onNode(target).assertIsDisplayed().performClick()
        }
        fun cancelLocalWait(week: SurveyWeek) {
            val range = SurveyWeekFormatter.formatRange(week, locale)
            val inDialog = hasAnyAncestor(isDialog())
            compose.onNode(hasText(context.getString(R.string.state_loading)) and inDialog)
                .performScrollTo().assertIsDisplayed()
            compose.onNode(hasText(range) and inDialog).performScrollTo().assertIsDisplayed()
            compose.onNode(hasContentDescription(context.getString(R.string.a11y_loading)) and inDialog)
                .assertIsDisplayed()
            compose.onNode(hasText(context.getString(R.string.week_picker_downloading_title))).assertDoesNotExist()
            compose.onNode(hasText(context.getString(R.string.week_picker_downloading_message, range))).assertDoesNotExist()
            compose.onNode(hasText(context.getString(R.string.action_cancel)) and inDialog and hasClickAction())
                .assertIsDisplayed().performClick()
            compose.onNode(isDialog()).assertDoesNotExist()
        }

        weeks.forEach { week ->
            tap(SurveyWeekFormatter.formatRangeCompact(week, locale))
            if (local) cancelLocalWait(week)
        }
        tap(context.getString(R.string.action_retry))
        tap(context.getString(R.string.week_picker_retry_catalog))
        compose.runOnIdle {
            assertEquals(weeks, selected)
            assertEquals(if (local) weeks else emptyList<SurveyWeek>(), cancelled)
            assertEquals(listOf("sync", "catalog"), actions)
        }
        if (local) {
            compose.runOnIdle { shortDialog.value = true }
            cancelLocalWait(weeks.first())
        }
    }
}
