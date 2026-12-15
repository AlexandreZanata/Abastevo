package com.anpfuel.app.ui.onboarding

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowForward
import androidx.compose.material.icons.filled.Check
import androidx.compose.material.icons.filled.ExpandLess
import androidx.compose.material.icons.filled.ExpandMore
import androidx.compose.material.icons.outlined.CalendarMonth
import androidx.compose.material.icons.outlined.MyLocation
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import com.anpfuel.app.R
import com.anpfuel.app.mapper.AppErrorMapper
import com.anpfuel.app.mapper.SurveyWeekFormatter
import com.anpfuel.app.ui.accessibility.headingSemantics
import com.anpfuel.app.ui.accessibility.liveRegionSemantics
import com.anpfuel.app.ui.components.LoadingState
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.OutlinedButton
import com.anpfuel.app.ui.designsystem.TextButton
import com.anpfuel.app.ui.theme.AbastevoSpacing
import com.anpfuel.app.ui.theme.AnpContainerDefaults
import com.anpfuel.app.ui.theme.LocalAbastevoChromeColors
import com.anpfuel.application.usecase.onboarding.FirstSurveyPhase
import com.anpfuel.application.usecase.onboarding.FirstSurveyState
import com.anpfuel.domain.model.SurveyWeekCatalogEntry

/** B-BR-FIRST-01: one question, the city. The survey downloads beside it and can be changed. */
@Composable
internal fun FirstSetupStep(
    state: OnboardingUiState,
    onUseDeviceLocation: () -> Unit,
    onChooseManualLocation: () -> Unit,
    onSelectWeek: (SurveyWeekCatalogEntry) -> Unit,
    onRetrySurvey: () -> Unit,
    onSkip: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val survey = state.survey
    val needsChoice = survey.phase == FirstSurveyPhase.NEEDS_CHOICE
    val list = rememberLazyListState()
    var expanded by rememberSaveable(survey.selected?.surveyWeek?.startDate?.toString()) { mutableStateOf(false) }
    val weeks = survey.catalog.filter { it != survey.selected }
    val showsWeeks = weeks.isNotEmpty() && (expanded || needsChoice)
    BackHandler(enabled = expanded) { expanded = false }
    LaunchedEffect(expanded) { list.animateScrollToItem(if (expanded) SURVEY_ITEM_INDEX else 0) }
    Box(modifier = modifier, contentAlignment = Alignment.TopCenter) {
        LazyColumn(
            state = list,
            modifier = Modifier.widthIn(max = 560.dp).fillMaxSize(),
            contentPadding = PaddingValues(AbastevoSpacing.screenGutter),
            verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.lg),
            horizontalAlignment = Alignment.CenterHorizontally,
        ) {
            item(key = "header") { SetupHeader() }
            item(key = "city") { CityQuestion(state, onUseDeviceLocation, onChooseManualLocation) }
            item(key = "survey") { SurveyCard(survey, onRetrySurvey) }
            if (weeks.isNotEmpty() && !needsChoice) {
                item(key = "change") {
                    OutlinedButton(onClick = { expanded = !expanded }, modifier = Modifier.fillMaxWidth()) {
                        SetupAction(
                            stringResource(if (expanded) R.string.onboarding_survey_keep else R.string.onboarding_survey_change),
                            if (expanded) Icons.Default.ExpandLess else Icons.Default.ExpandMore,
                        )
                    }
                }
            }
            if (showsWeeks) {
                items(weeks, key = { it.surveyWeek.endDate.toString() }) { entry ->
                    OutlinedButton(onClick = { onSelectWeek(entry) }, modifier = Modifier.fillMaxWidth()) {
                        SetupAction(weekLabel(entry, isLatest = entry == survey.catalog.first()), Icons.AutoMirrored.Filled.ArrowForward)
                    }
                }
            } else {
                item(key = "skip") {
                    TextButton(onClick = onSkip) { Text(stringResource(R.string.onboarding_action_skip)) }
                }
            }
        }
    }
}

@Composable
private fun SetupHeader() {
    Column(
        modifier = Modifier.fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.md),
    ) {
        Text(
            text = stringResource(R.string.onboarding_setup_city),
            style = MaterialTheme.typography.headlineMedium,
            fontWeight = FontWeight.Bold,
            modifier = Modifier.headingSemantics(),
        )
        Text(
            text = stringResource(R.string.onboarding_setup_city_hint),
            style = MaterialTheme.typography.bodyLarge,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
    }
}

@Composable
private fun CityQuestion(
    state: OnboardingUiState,
    onUseDeviceLocation: () -> Unit,
    onChooseManualLocation: () -> Unit,
) {
    if (state.isResolvingLocation) {
        LoadingState(
            message = if (state.isWaitingForSurvey) {
                firstSurveyProgressText(state.survey)
            } else {
                stringResource(R.string.onboarding_location_resolving)
            },
        )
        return
    }
    Column(verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.md)) {
        Button(onClick = onChooseManualLocation, modifier = Modifier.fillMaxWidth()) {
            SetupAction(stringResource(R.string.onboarding_setup_manual), Icons.AutoMirrored.Filled.ArrowForward)
        }
        OutlinedButton(onClick = onUseDeviceLocation, modifier = Modifier.fillMaxWidth()) {
            SetupAction(stringResource(R.string.onboarding_location_use_device), Icons.Outlined.MyLocation)
        }
    }
}

@Composable
private fun SurveyCard(survey: FirstSurveyState, onRetry: () -> Unit) {
    val chrome = LocalAbastevoChromeColors.current
    val locale = LocalConfiguration.current.locales[0]
    val ready = survey.phase == FirstSurveyPhase.READY
    Card(
        modifier = Modifier.fillMaxWidth(),
        shape = AnpContainerDefaults.containerShape(),
        border = AnpContainerDefaults.borderStroke(chrome.hero),
        colors = CardDefaults.cardColors(containerColor = chrome.hero, contentColor = chrome.content),
    ) {
        Column(
            modifier = Modifier.fillMaxWidth()
                .background(Brush.linearGradient(listOf(chrome.accent.copy(alpha = 0.14f), chrome.hero)))
                .padding(AbastevoSpacing.lg),
            verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.sm),
        ) {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(AbastevoSpacing.sm),
            ) {
                Icon(
                    if (ready) Icons.Default.Check else Icons.Outlined.CalendarMonth,
                    contentDescription = null,
                    tint = chrome.accent,
                    modifier = Modifier.size(20.dp),
                )
                val name = stringResource(R.string.onboarding_setup_week_done)
                val latest = stringResource(R.string.onboarding_setup_latest)
                Text(
                    if (survey.selected != null && survey.selected == survey.catalog.firstOrNull()) "$name · $latest" else name,
                    style = MaterialTheme.typography.titleMedium,
                    color = chrome.accent,
                )
            }
            val headline = survey.selected?.let { SurveyWeekFormatter.formatRangeCompact(it.surveyWeek, locale) }
                ?: stringResource(R.string.onboarding_setup_week).takeIf { survey.phase == FirstSurveyPhase.NEEDS_CHOICE }
            if (headline != null) {
                Text(headline, style = MaterialTheme.typography.headlineSmall, fontWeight = FontWeight.Bold)
            }
            SurveyStatus(survey)
            if (survey.phase == FirstSurveyPhase.FAILED) {
                Button(
                    onClick = onRetry,
                    modifier = Modifier.fillMaxWidth().padding(top = AbastevoSpacing.sm),
                    colors = ButtonDefaults.buttonColors(containerColor = chrome.selected, contentColor = chrome.onSelected),
                ) {
                    Text(stringResource(R.string.action_retry))
                }
            }
        }
    }
}

@Composable
private fun SurveyStatus(survey: FirstSurveyState) {
    val chrome = LocalAbastevoChromeColors.current
    val error = survey.error
    val text = when (survey.phase) {
        FirstSurveyPhase.IDLE, FirstSurveyPhase.DISCOVERING -> stringResource(R.string.onboarding_survey_finding)
        FirstSurveyPhase.NEEDS_CHOICE -> stringResource(R.string.onboarding_setup_week_hint)
        FirstSurveyPhase.IMPORTING -> stringResource(R.string.onboarding_survey_downloading)
        FirstSurveyPhase.READY -> stringResource(R.string.onboarding_survey_ready)
        FirstSurveyPhase.FAILED -> stringResource(error?.let(AppErrorMapper::toStringRes) ?: R.string.error_sync_network)
    }
    Row(
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(AbastevoSpacing.sm),
    ) {
        if (survey.isRunning) {
            CircularProgressIndicator(modifier = Modifier.size(16.dp), color = chrome.accent, strokeWidth = 2.dp)
        }
        Text(text, style = MaterialTheme.typography.bodyMedium, modifier = Modifier.liveRegionSemantics())
    }
}

@Composable
private fun weekLabel(entry: SurveyWeekCatalogEntry, isLatest: Boolean): String {
    val range = SurveyWeekFormatter.formatRangeCompact(entry.surveyWeek, LocalConfiguration.current.locales[0])
    return if (isLatest) "$range · ${stringResource(R.string.onboarding_setup_latest)}" else range
}

@Composable
private fun RowScope.SetupAction(label: String, icon: ImageVector) {
    Text(
        text = label,
        modifier = Modifier.weight(1f, fill = false).padding(end = AbastevoSpacing.sm),
        textAlign = TextAlign.Center,
    )
    Icon(icon, contentDescription = null, modifier = Modifier.size(20.dp))
}

/** Position of the survey card: header, city question, survey. */
private const val SURVEY_ITEM_INDEX = 2
