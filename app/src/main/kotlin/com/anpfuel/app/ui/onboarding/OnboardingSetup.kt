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
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowForward
import androidx.compose.material.icons.filled.Check
import androidx.compose.material.icons.filled.ExpandLess
import androidx.compose.material.icons.filled.ExpandMore
import androidx.compose.material.icons.outlined.CalendarMonth
import androidx.compose.material.icons.outlined.LocationOn
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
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
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import com.anpfuel.app.R
import com.anpfuel.app.mapper.AppErrorMapper
import com.anpfuel.app.mapper.SurveyWeekFormatter
import com.anpfuel.app.ui.accessibility.headingSemantics
import com.anpfuel.app.ui.components.ErrorState
import com.anpfuel.app.ui.components.LoadingState
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.OutlinedButton
import com.anpfuel.app.ui.designsystem.TextButton
import com.anpfuel.app.ui.theme.AbastevoSpacing
import com.anpfuel.app.ui.theme.AnpContainerDefaults
import com.anpfuel.app.ui.theme.LocalAbastevoChromeColors
import com.anpfuel.domain.model.SurveyWeekCatalogEntry
import com.anpfuel.domain.valueobject.SurveyWeek

@Composable
internal fun FirstSurveyStep(
    state: OnboardingUiState,
    onUseLatest: () -> Unit,
    onSelectWeek: (SurveyWeekCatalogEntry) -> Unit,
    onRetryCatalog: () -> Unit,
    onRetrySync: () -> Unit,
    onSkip: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val latest = state.catalog.firstOrNull()
    val locale = LocalConfiguration.current.locales[0]
    val list = rememberLazyListState()
    var expanded by rememberSaveable(state.error) { mutableStateOf(false) }
    BackHandler(enabled = expanded) { expanded = false }
    LaunchedEffect(expanded, state.error) { list.scrollToItem(0) }
    Box(modifier = modifier, contentAlignment = Alignment.TopCenter) {
        LazyColumn(
            state = list,
            modifier = Modifier.widthIn(max = 560.dp).fillMaxSize(),
            contentPadding = PaddingValues(AbastevoSpacing.screenGutter),
            verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.lg),
            horizontalAlignment = Alignment.CenterHorizontally,
        ) {
            item(key = "header") { SetupHeader(city = false, compact = expanded) }
            when {
                state.isLoadingCatalog -> item { LoadingState() }
                state.catalogError != null || latest == null -> item {
                    ErrorState(
                        message = stringResource(
                            state.catalogError?.let(AppErrorMapper::toStringRes) ?: R.string.onboarding_setup_empty,
                        ),
                        onRetry = onRetryCatalog,
                    )
                }
                else -> {
                    state.error?.let { error ->
                        item(key = "retry") {
                            val reason = stringResource(AppErrorMapper.toStringRes(error))
                            val week = state.pendingWeekSelection?.let {
                                stringResource(
                                    R.string.prices_survey_week_label,
                                    SurveyWeekFormatter.formatRangeCompact(it.surveyWeek, locale),
                                )
                            }
                            ErrorState(
                                message = listOfNotNull(week, reason).joinToString("\n"),
                                onRetry = onRetrySync,
                            )
                        }
                    }
                    item(key = "latest") { SetupWeekCard(latest.surveyWeek, onUseLatest) }
                    if (state.catalog.size > 1) {
                        item(key = "archive") {
                            OutlinedButton(onClick = { expanded = !expanded }, modifier = Modifier.fillMaxWidth()) {
                                SetupAction(
                                    stringResource(
                                        if (expanded) R.string.onboarding_setup_close else R.string.onboarding_setup_older,
                                    ),
                                    if (expanded) Icons.Default.ExpandLess else Icons.Default.ExpandMore,
                                )
                            }
                        }
                    }
                    if (expanded) {
                        items(state.catalog.drop(1), key = { it.surveyWeek.endDate.toString() }) { entry ->
                            OutlinedButton(onClick = { onSelectWeek(entry) }, modifier = Modifier.fillMaxWidth()) {
                                SetupAction(
                                    SurveyWeekFormatter.formatRangeCompact(entry.surveyWeek, locale),
                                    Icons.AutoMirrored.Filled.ArrowForward,
                                )
                            }
                        }
                    }
                }
            }
            if (!expanded) {
                item(key = "skip") {
                    TextButton(onClick = onSkip) { Text(stringResource(R.string.onboarding_action_skip)) }
                }
            }
        }
    }
}

@Composable
internal fun SetupHeader(city: Boolean, compact: Boolean = false) {
    Column(
        modifier = Modifier.fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.md),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth().padding(bottom = AbastevoSpacing.sm),
            horizontalArrangement = Arrangement.spacedBy(AbastevoSpacing.md),
        ) {
            SetupStage(
                stringResource(R.string.onboarding_setup_step_week),
                if (city) Icons.Default.Check else Icons.Outlined.CalendarMonth,
                current = !city,
                complete = city,
            )
            SetupStage(stringResource(R.string.onboarding_setup_step_city), Icons.Outlined.LocationOn, current = city)
        }
        if (compact) return@Column
        Text(
            text = stringResource(if (city) R.string.onboarding_setup_city else R.string.onboarding_setup_week),
            style = MaterialTheme.typography.headlineMedium,
            fontWeight = FontWeight.Bold,
            modifier = Modifier.headingSemantics(),
        )
        Text(
            text = stringResource(if (city) R.string.onboarding_setup_city_hint else R.string.onboarding_setup_week_hint),
            style = MaterialTheme.typography.bodyLarge,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
    }
}

@Composable
private fun RowScope.SetupStage(label: String, icon: ImageVector, current: Boolean, complete: Boolean = false) {
    val colors = MaterialTheme.colorScheme
    Column(
        modifier = Modifier.weight(1f).semantics(mergeDescendants = true) { selected = current },
        verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.sm),
    ) {
        val color = if (current || complete) colors.secondary else colors.onSurfaceVariant
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(AbastevoSpacing.xs)) {
            Icon(icon, contentDescription = null, tint = color, modifier = Modifier.size(18.dp))
            Text(label, color = color, style = MaterialTheme.typography.labelLarge)
        }
        Box(
            Modifier.fillMaxWidth().height(4.dp)
                .background(if (current || complete) color else colors.outlineVariant, CircleShape),
        )
    }
}

@Composable
internal fun SetupWeekCard(week: SurveyWeek, onUseLatest: (() -> Unit)? = null) {
    val chrome = LocalAbastevoChromeColors.current
    val locale = LocalConfiguration.current.locales[0]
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
                    if (onUseLatest == null) Icons.Default.Check else Icons.Outlined.CalendarMonth,
                    contentDescription = null,
                    tint = chrome.accent,
                    modifier = Modifier.size(20.dp),
                )
                Text(
                    stringResource(if (onUseLatest == null) R.string.onboarding_setup_week_done else R.string.onboarding_setup_latest),
                    style = MaterialTheme.typography.titleMedium,
                    color = chrome.accent,
                )
            }
            Text(
                SurveyWeekFormatter.formatRangeCompact(week, locale),
                style = MaterialTheme.typography.headlineSmall,
                fontWeight = FontWeight.Bold,
            )
            if (onUseLatest != null) {
                Button(
                    onClick = onUseLatest,
                    modifier = Modifier.fillMaxWidth().padding(top = AbastevoSpacing.sm),
                    colors = ButtonDefaults.buttonColors(containerColor = chrome.selected, contentColor = chrome.onSelected),
                ) {
                    SetupAction(stringResource(R.string.onboarding_setup_use_week), Icons.AutoMirrored.Filled.ArrowForward)
                }
            }
        }
    }
}

@Composable
internal fun RowScope.SetupAction(label: String, icon: ImageVector) {
    Text(
        text = label,
        modifier = Modifier.weight(1f, fill = false).padding(end = AbastevoSpacing.sm),
        textAlign = TextAlign.Center,
    )
    Icon(icon, contentDescription = null, modifier = Modifier.size(20.dp))
}
