package com.anpfuel.app.ui.onboarding

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.material3.Text
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.res.stringResource
import com.anpfuel.app.R
import com.anpfuel.app.mapper.AppErrorMapper
import com.anpfuel.app.mapper.SurveyWeekFormatter
import com.anpfuel.app.ui.accessibility.liveRegionSemantics
import com.anpfuel.app.ui.components.ErrorState
import com.anpfuel.app.ui.components.LoadingState
import com.anpfuel.app.ui.designsystem.OutlinedButton
import com.anpfuel.app.ui.theme.AbastevoSpacing
import com.anpfuel.application.usecase.onboarding.FirstSurveyPhase
import com.anpfuel.application.usecase.onboarding.FirstSurveyState

/** B-BR-FIRST-01: the first download as seen by a screen that waits for it, with its week and retry. */
@Composable
internal fun FirstSurveyStatus(
    survey: FirstSurveyState,
    onRetry: () -> Unit,
    onChooseWeek: (() -> Unit)?,
    modifier: Modifier = Modifier,
) {
    if (survey.phase != FirstSurveyPhase.FAILED) {
        LoadingState(message = firstSurveyProgressText(survey), modifier = modifier.liveRegionSemantics())
        return
    }
    val week = survey.selected?.let {
        stringResource(
            R.string.prices_survey_week_label,
            SurveyWeekFormatter.formatRangeCompact(it.surveyWeek, LocalConfiguration.current.locales[0]),
        )
    }
    val reason = stringResource(survey.error?.let(AppErrorMapper::toStringRes) ?: R.string.error_sync_network)
    Column(modifier = modifier.fillMaxWidth(), horizontalAlignment = Alignment.CenterHorizontally) {
        ErrorState(
            message = listOfNotNull(week, reason).joinToString("\n"),
            onRetry = onRetry,
            modifier = Modifier.liveRegionSemantics(),
        )
        // Without a known week there is nothing to change; the retry finds the list again.
        if (onChooseWeek != null && week != null) {
            OutlinedButton(onClick = onChooseWeek, modifier = Modifier.padding(bottom = AbastevoSpacing.lg)) {
                Text(stringResource(R.string.onboarding_survey_change))
            }
        }
    }
}

@Composable
internal fun firstSurveyProgressText(survey: FirstSurveyState): String = survey.selected?.let {
    stringResource(
        R.string.onboarding_setup_import,
        SurveyWeekFormatter.formatRangeCompact(it.surveyWeek, LocalConfiguration.current.locales[0]),
    )
} ?: stringResource(R.string.onboarding_survey_finding)
