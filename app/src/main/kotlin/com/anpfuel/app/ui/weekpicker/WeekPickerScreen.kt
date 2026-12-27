package com.anpfuel.app.ui.weekpicker

import androidx.annotation.StringRes
import com.anpfuel.app.ui.designsystem.fitsDialogWindow
import com.anpfuel.app.ui.theme.AnpContainerDefaults
import com.anpfuel.app.ui.components.skeletonShimmer
import com.anpfuel.app.ui.components.SkeletonButton
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.material.icons.filled.Update
import androidx.compose.material.icons.filled.LocalGasStation
import androidx.compose.material.icons.filled.Check
import androidx.compose.material.icons.filled.CalendarMonth
import androidx.compose.material.icons.filled.BarChart
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.foundation.BorderStroke
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Download
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import com.anpfuel.app.ui.components.AnpScaffold
import com.anpfuel.app.ui.components.AnpTopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.ui.tooling.preview.Preview
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import androidx.hilt.navigation.compose.hiltViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.anpfuel.app.R
import com.anpfuel.app.mapper.AppErrorMapper
import com.anpfuel.app.mapper.SurveyWeekFormatter
import com.anpfuel.app.ui.accessibility.accessibilityDescription
import com.anpfuel.app.ui.accessibility.headingSemantics
import com.anpfuel.app.ui.components.ErrorState
import com.anpfuel.app.ui.components.SkeletonGroup
import com.anpfuel.app.ui.components.SkeletonText
import com.anpfuel.app.ui.components.skeletonLineHeight
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.OutlinedButton
import com.anpfuel.app.ui.designsystem.TextButton
import com.anpfuel.app.ui.theme.AnpFuelTheme
import com.anpfuel.domain.model.SurveyWeekCatalogEntry
import com.anpfuel.domain.valueobject.SurveyWeek
import java.time.LocalDate
import java.time.format.DateTimeFormatter
import java.time.format.FormatStyle
import java.util.Locale

@Composable
fun WeekPickerRoute(
    onNavigateBack: (() -> Unit)?,
    onWeekSelected: () -> Unit = { onNavigateBack?.invoke() },
    modifier: Modifier = Modifier,
    viewModel: WeekPickerViewModel = hiltViewModel(),
) {
    val uiState by viewModel.uiState.collectAsStateWithLifecycle()

    LaunchedEffect(viewModel) {
        viewModel.navigation.collect { destination ->
            when (destination) {
                WeekPickerNavigation.Completed -> onWeekSelected()
            }
        }
    }

    WeekPickerScreen(
        uiState = uiState,
        onRetryCatalog = viewModel::loadCatalog,
        onUseLatestWeek = viewModel::useLatestWeek,
        onSelectWeek = viewModel::onWeekRowTapped,
        onSelectLocalWeek = viewModel::onLocalWeekTapped,
        onDownloadWeek = viewModel::downloadWeek,
        onRetrySync = viewModel::retrySync,
        onCancelSync = viewModel::cancelSync,
        onNavigateBack = onNavigateBack,
        modifier = modifier,
    )
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun WeekPickerScreen(
    uiState: WeekPickerUiState,
    onRetryCatalog: () -> Unit,
    onNavigateBack: (() -> Unit)? = null,
    onUseLatestWeek: (() -> Unit)? = null,
    onSelectWeek: ((SurveyWeekCatalogEntry) -> Unit)? = null,
    onSelectLocalWeek: ((SurveyWeek) -> Unit)? = null,
    onDownloadWeek: ((SurveyWeekCatalogEntry) -> Unit)? = null,
    onRetrySync: (() -> Unit)? = null,
    onCancelSync: (() -> Unit)? = null,
    onSkip: (() -> Unit)? = null,
    modifier: Modifier = Modifier,
) {
    AnpScaffold(
        modifier = modifier.fillMaxSize(),
        topBar = {
            AnpTopAppBar(
                title = { Text(text = stringResource(R.string.week_picker_title)) },
                onNavigateUp = onNavigateBack,
            )
        },
    ) { innerPadding ->
        WeekPickerContent(
            uiState = uiState,
            onRetryCatalog = onRetryCatalog,
            onUseLatestWeek = onUseLatestWeek,
            onSelectWeek = onSelectWeek,
            onSelectLocalWeek = onSelectLocalWeek,
            onDownloadWeek = onDownloadWeek,
            onRetrySync = onRetrySync,
            onCancelSync = onCancelSync,
            onSkip = onSkip,
            modifier = Modifier
                .fillMaxSize()
                .padding(innerPadding),
        )
    }
}

@Composable
fun WeekPickerContent(
    uiState: WeekPickerUiState,
    onRetryCatalog: () -> Unit,
    onUseLatestWeek: (() -> Unit)? = null,
    onSelectWeek: ((SurveyWeekCatalogEntry) -> Unit)? = null,
    onSelectLocalWeek: ((SurveyWeek) -> Unit)? = null,
    onDownloadWeek: ((SurveyWeekCatalogEntry) -> Unit)? = null,
    onRetrySync: (() -> Unit)? = null,
    onCancelSync: (() -> Unit)? = null,
    onSkip: (() -> Unit)? = null,
    modifier: Modifier = Modifier,
) {
    val locale = LocalConfiguration.current.locales[0]
    val sections = groupSurveyWeekCatalogByYear(uiState.catalog)
    val latestWeek = uiState.catalog.firstOrNull()?.surveyWeek
    val localWeeks = uiState.localWeeks
    // Put new errors and their actions in view, while restoring the same list across rotation.
    val listState = key(uiState.syncError != null, uiState.catalogError != null) { rememberLazyListState() }

    Column(
        modifier = modifier
            .fillMaxHeight()
            .padding(horizontal = 16.dp, vertical = 8.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        when {
            uiState.isLoadingCatalog -> {
                WeekPickerLoadingSkeleton(showLatestAction = uiState.showLatestCta && onUseLatestWeek != null)
            }

            localWeeks.isNotEmpty() && onSelectLocalWeek != null -> {
                LazyColumn(
                    state = listState,
                    modifier = Modifier.weight(1f),
                    verticalArrangement = Arrangement.spacedBy(WeekListSpacing),
                    contentPadding = PaddingValues(bottom = 16.dp),
                ) {
                    item(key = "local-status") {
                        Text(
                            text = stringResource(R.string.week_picker_local_hint),
                            style = MaterialTheme.typography.bodyLarge,
                            modifier = Modifier.headingSemantics(),
                        )
                    }
                    if (uiState.syncError != null && onRetrySync != null) {
                        item(key = "selection-error") {
                            ErrorState(
                                message = stringResource(AppErrorMapper.toStringRes(uiState.syncError)),
                                onRetry = onRetrySync,
                            )
                        }
                    }
                    item(key = "retry-catalog") {
                        OutlinedButton(
                            onClick = onRetryCatalog,
                            enabled = !uiState.isSyncing,
                            modifier = Modifier.fillMaxWidth(),
                        ) {
                            Text(stringResource(R.string.week_picker_retry_catalog))
                        }
                    }
                    items(items = localWeeks, key = { "saved-${it.startDate}-${it.endDate}" }) { week ->
                        WeekPickerRow(
                            surveyWeek = week,
                            isLatest = false,
                            isDownloaded = true,
                            locale = locale,
                            onClick = if (uiState.isSyncing) null else ({ onSelectLocalWeek(week) }),
                        )
                    }
                }
            }

            uiState.catalogError != null -> {
                ErrorState(
                    message = stringResource(AppErrorMapper.toStringRes(uiState.catalogError)),
                    onRetry = onRetryCatalog,
                    modifier = Modifier.fillMaxWidth().verticalScroll(rememberScrollState()),
                )
            }

            else -> {
                if (
                    uiState.showLatestCta &&
                    onUseLatestWeek != null &&
                    uiState.catalog.isNotEmpty()
                ) {
                    Button(
                        onClick = onUseLatestWeek,
                        enabled = !uiState.isSyncing,
                        modifier = Modifier.fillMaxWidth(),
                    ) {
                        Icon(
                            imageVector = Icons.Default.Update,
                            contentDescription = null,
                            modifier = Modifier.size(20.dp),
                        )
                        Text(
                            text = stringResource(R.string.week_picker_latest),
                            modifier = Modifier.padding(start = 8.dp),
                        )
                    }
                }

                LazyColumn(
                    state = listState,
                    modifier = Modifier.weight(1f),
                    verticalArrangement = Arrangement.spacedBy(WeekListSpacing),
                    contentPadding = PaddingValues(bottom = 16.dp),
                ) {
                    if (uiState.syncError != null && onRetrySync != null) {
                        item(key = "selection-error") {
                            ErrorState(
                                message = stringResource(AppErrorMapper.toStringRes(uiState.syncError)),
                                onRetry = onRetrySync,
                            )
                        }
                        item(key = "retry-catalog") {
                            OutlinedButton(
                                onClick = onRetryCatalog,
                                enabled = !uiState.isSyncing,
                                modifier = Modifier.fillMaxWidth(),
                            ) {
                                Text(stringResource(R.string.week_picker_retry_catalog))
                            }
                        }
                    }
                    // Every week holds the same two datasets: say it once, not per row.
                    item(key = "contents") {
                        WeekContentsCard()
                    }
                    sections.forEach { section ->
                        item(key = "year-${section.year}") {
                            Text(
                                text = section.year.toString(),
                                style = MaterialTheme.typography.titleSmall,
                                fontWeight = FontWeight.Bold,
                                color = MaterialTheme.colorScheme.onSurface,
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .padding(start = 4.dp, top = 8.dp)
                                    .headingSemantics(),
                            )
                        }

                        itemsIndexed(
                            items = section.entries,
                            key = { index, entry ->
                                val week = entry.surveyWeek
                                "catalog-${week.startDate}-${week.endDate}-$index"
                            },
                        ) { _, entry ->
                            WeekPickerRow(
                                surveyWeek = entry.surveyWeek,
                                publishedAt = entry.publishedAt,
                                onlyFileText = entry.onlyFileText(),
                                operationalNote = entry.operationalNote,
                                isLatest = entry.surveyWeek == latestWeek,
                                isDownloaded = entry.surveyWeek in uiState.downloadedWeeks,
                                locale = locale,
                                onClick = onSelectWeek?.let { callback -> { callback(entry) } },
                                onDownload = onDownloadWeek?.let { callback -> { callback(entry) } },
                            )
                        }
                    }
                }

                if (uiState.showSkipAction && onSkip != null) {
                    OutlinedButton(
                        onClick = onSkip,
                        modifier = Modifier.fillMaxWidth(),
                    ) {
                        Text(text = stringResource(R.string.onboarding_action_skip))
                    }
                }
            }
        }

        if (uiState.isSyncing && onCancelSync != null) {
            val localWeek = uiState.pendingLocalWeek
            (localWeek ?: uiState.pendingWeekSelection?.surveyWeek)?.let { week ->
                WeekDownloadingDialog(
                    weekLabel = SurveyWeekFormatter.formatRange(week, locale),
                    onCancel = onCancelSync,
                    localSelection = localWeek != null,
                )
            }
        }
    }
}

/**
 * Mirrors the loaded list piece by piece so nothing moves when the catalog
 * arrives: the action button (only where it will appear), the static contents
 * card as is, a year header and week cards with the row's own paddings,
 * badge, two text lines and action pill.
 */
@Composable
private fun WeekPickerLoadingSkeleton(showLatestAction: Boolean) {
    SkeletonGroup(modifier = Modifier.fillMaxWidth()) {
        if (showLatestAction) SkeletonButton()
        Column(verticalArrangement = Arrangement.spacedBy(WeekListSpacing)) {
            WeekContentsCard()
            SkeletonText(
                style = MaterialTheme.typography.titleSmall,
                width = 40.dp,
                modifier = Modifier.padding(start = 4.dp, top = 8.dp),
            )
            repeat(SKELETON_WEEK_ROWS) { WeekPickerRowSkeleton() }
        }
    }
}

@Composable
private fun WeekPickerRowSkeleton() {
    val tagHeight = skeletonLineHeight(MaterialTheme.typography.labelLarge) + WeekTagVerticalPadding * 2
    WeekCardFrame {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(16.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Box(Modifier.size(BadgeSize).then(skeletonShimmer(cornerRadius = BadgeSize / 2)))
            Column(
                modifier = Modifier.weight(1f),
                verticalArrangement = Arrangement.spacedBy(2.dp),
            ) {
                SkeletonText(style = MaterialTheme.typography.titleMedium, width = 128.dp)
                SkeletonText(style = MaterialTheme.typography.bodySmall, width = 112.dp)
            }
            Box(
                Modifier
                    .size(width = 104.dp, height = tagHeight)
                    .then(skeletonShimmer(cornerRadius = tagHeight / 2)),
            )
        }
    }
}

private const val SKELETON_WEEK_ROWS = 5
private val BadgeSize = 40.dp
private val WeekListSpacing = 10.dp
private val WeekTagVerticalPadding = 6.dp

/** White outlined week card shared by rows and their skeleton. */
@Composable
private fun WeekCardFrame(
    modifier: Modifier = Modifier,
    content: @Composable () -> Unit,
) {
    val containerColor = MaterialTheme.colorScheme.surfaceContainerLow
    Surface(
        modifier = modifier.fillMaxWidth(),
        shape = AnpContainerDefaults.containerShape(),
        color = containerColor,
        border = AnpContainerDefaults.borderStroke(containerColor),
    ) {
        content()
    }
}

/** What every survey week contains, shown once above the list. */
@Composable
private fun WeekContentsCard() {
    WeekCardFrame {
        Column(
            modifier = Modifier.padding(16.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Text(
                text = stringResource(R.string.week_picker_contents_title),
                style = MaterialTheme.typography.titleSmall,
                fontWeight = FontWeight.Bold,
                color = MaterialTheme.colorScheme.onSurface,
            )
            WeekContentsLine(Icons.Default.BarChart, stringResource(R.string.week_picker_weekly_summary_line))
            WeekContentsLine(Icons.Default.LocalGasStation, stringResource(R.string.week_picker_station_detail_line))
        }
    }
}

@Composable
private fun WeekContentsLine(icon: ImageVector, text: String) {
    Row(
        verticalAlignment = Alignment.Top,
        horizontalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        Icon(
            imageVector = icon,
            contentDescription = null,
            tint = MaterialTheme.colorScheme.onSurface,
            modifier = Modifier.size(18.dp),
        )
        Text(
            text = text,
            style = MaterialTheme.typography.bodyMedium,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
    }
}

/**
 * Pill tag sharing one standard across Atual/Baixada/Baixar: black filled for
 * the action and the current week, black outline for a downloaded week.
 */
@Composable
private fun WeekTag(
    label: String,
    icon: ImageVector?,
    filled: Boolean,
    onClick: (() -> Unit)?,
    modifier: Modifier = Modifier,
    compact: Boolean = false,
) {
    val scheme = MaterialTheme.colorScheme
    // A passive status inside a selectable card must not consume taps or present a disabled action.
    if (compact && onClick == null && icon == null) {
        Text(
            text = label,
            color = scheme.onPrimary,
            style = MaterialTheme.typography.labelSmall,
            modifier = modifier.background(scheme.primary, CircleShape).padding(horizontal = 8.dp, vertical = 2.dp),
        )
        return
    }
    Surface(
        onClick = onClick ?: {},
        enabled = onClick != null,
        modifier = modifier,
        shape = CircleShape,
        color = if (filled) scheme.primary else Color.Transparent,
        contentColor = if (filled) scheme.onPrimary else scheme.onSurface,
        border = if (filled) null else BorderStroke(1.dp, scheme.onSurface),
    ) {
        Row(
            modifier = Modifier.padding(
                horizontal = if (compact) 8.dp else 12.dp,
                vertical = if (compact) 2.dp else WeekTagVerticalPadding,
            ),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(4.dp),
        ) {
            icon?.let {
                Icon(
                    imageVector = it,
                    contentDescription = null,
                    modifier = Modifier.size(16.dp),
                )
            }
            Text(
                text = label,
                style = if (compact) MaterialTheme.typography.labelSmall else MaterialTheme.typography.labelLarge,
                softWrap = true,
            )
        }
    }
}

@Composable
fun WeekDownloadingDialog(
    weekLabel: String,
    onCancel: () -> Unit,
    modifier: Modifier = Modifier,
    localSelection: Boolean = false,
) {
    Dialog(
        onDismissRequest = onCancel,
        properties = DialogProperties(usePlatformDefaultWidth = false),
    ) {
        Surface(
            modifier = modifier
                .fitsDialogWindow()
                .fillMaxWidth()
                .padding(horizontal = 24.dp),
            shape = MaterialTheme.shapes.extraLarge,
        ) {
            Column(
                modifier = Modifier.padding(24.dp),
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.spacedBy(16.dp),
            ) {
                // Keep cancellation in reach while long dates and large text scroll independently.
                Column(
                    modifier = Modifier.weight(1f, fill = false).verticalScroll(rememberScrollState()),
                    horizontalAlignment = Alignment.CenterHorizontally,
                    verticalArrangement = Arrangement.spacedBy(16.dp),
                ) {
                    if (!localSelection) {
                        Surface(
                            shape = CircleShape,
                            color = MaterialTheme.colorScheme.primary,
                            contentColor = MaterialTheme.colorScheme.onPrimary,
                        ) {
                            Icon(
                                imageVector = Icons.Default.Download,
                                contentDescription = null,
                                modifier = Modifier
                                    .padding(16.dp)
                                    .size(32.dp),
                            )
                        }
                    }
                    Text(
                        text = stringResource(
                            if (localSelection) R.string.state_loading else R.string.week_picker_downloading_title,
                        ),
                        style = MaterialTheme.typography.titleLarge,
                        color = MaterialTheme.colorScheme.onSurface,
                        textAlign = TextAlign.Center,
                    )
                    Text(
                        text = if (localSelection) weekLabel else
                            stringResource(R.string.week_picker_downloading_message, weekLabel),
                        style = MaterialTheme.typography.bodyMedium,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                        textAlign = TextAlign.Center,
                    )
                }
                LinearProgressIndicator(
                    modifier = Modifier
                        .fillMaxWidth()
                        .accessibilityDescription(stringResource(R.string.a11y_loading)),
                    color = MaterialTheme.colorScheme.primary,
                    trackColor = MaterialTheme.colorScheme.surfaceVariant,
                )
                TextButton(onClick = onCancel) {
                    Text(text = stringResource(R.string.action_cancel))
                }
            }
        }
    }
}

@Composable
fun WeekPickerConfirmDialog(
    entry: SurveyWeekCatalogEntry,
    locale: Locale,
    onConfirm: () -> Unit,
    onDismiss: () -> Unit,
) {
    val weekLabel = SurveyWeekFormatter.formatRange(entry.surveyWeek, locale)

    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(text = stringResource(R.string.week_picker_confirm_title)) },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
                Text(text = stringResource(R.string.week_picker_confirm_message, weekLabel))
                entry.operationalNote?.let { note ->
                    OperationalNoteBanner(note = note)
                }
            }
        },
        confirmButton = {
            TextButton(onClick = onConfirm) {
                Text(text = stringResource(R.string.week_picker_download_week))
            }
        },
        dismissButton = {
            TextButton(onClick = onDismiss) {
                Text(text = stringResource(R.string.action_cancel))
            }
        },
    )
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
fun WeekPickerRow(
    surveyWeek: SurveyWeek,
    isLatest: Boolean,
    locale: Locale,
    onClick: (() -> Unit)?,
    modifier: Modifier = Modifier,
    isDownloaded: Boolean = false,
    onDownload: (() -> Unit)? = null,
    publishedAt: LocalDate? = null,
    @StringRes onlyFileText: Int? = null,
    operationalNote: String? = null,
) {
    val scheme = MaterialTheme.colorScheme
    WeekCardFrame(modifier = modifier) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .then(if (onClick != null) Modifier.clickable(onClick = onClick) else Modifier)
                .padding(16.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                // Black badge marks weeks already on the device.
                Surface(
                    shape = CircleShape,
                    color = if (isDownloaded) scheme.primary else Color.Transparent,
                    contentColor = if (isDownloaded) scheme.onPrimary else scheme.onSurface,
                    border = if (isDownloaded) null else BorderStroke(1.dp, scheme.outlineVariant),
                    modifier = Modifier.size(BadgeSize),
                ) {
                    Box(contentAlignment = Alignment.Center) {
                        Icon(
                            imageVector = Icons.Default.CalendarMonth,
                            contentDescription = null,
                            modifier = Modifier.size(20.dp),
                        )
                    }
                }
                Column(
                    modifier = Modifier.weight(1f),
                    verticalArrangement = Arrangement.spacedBy(2.dp),
                ) {
                    FlowRow(
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                        verticalArrangement = Arrangement.spacedBy(4.dp),
                    ) {
                        Text(
                            text = SurveyWeekFormatter.formatRangeCompact(surveyWeek, locale),
                            style = MaterialTheme.typography.titleMedium,
                            fontWeight = FontWeight.Bold,
                            color = scheme.onSurface,
                        )
                        if (isLatest) {
                            WeekTag(
                                label = stringResource(R.string.active_week_label),
                                icon = null,
                                filled = true,
                                onClick = null,
                                compact = true,
                                modifier = Modifier.align(Alignment.CenterVertically),
                            )
                        }
                    }
                    publishedAt?.let { date ->
                        val formatter = DateTimeFormatter.ofLocalizedDate(FormatStyle.MEDIUM).withLocale(locale)
                        Text(
                            text = stringResource(R.string.week_picker_updated_at, date.format(formatter)),
                            style = MaterialTheme.typography.bodySmall,
                            color = scheme.onSurfaceVariant,
                        )
                    }
                }
            }
            Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.End) {
                if (isDownloaded) {
                    WeekTag(
                        label = stringResource(R.string.week_picker_downloaded_tag),
                        icon = Icons.Default.Check,
                        filled = false,
                        onClick = onClick,
                    )
                } else {
                    WeekTag(
                        label = stringResource(R.string.week_picker_download_tag),
                        icon = Icons.Default.Download,
                        filled = true,
                        onClick = onDownload ?: onClick,
                    )
                }
            }
            onlyFileText?.let { text ->
                Text(text = stringResource(text), style = MaterialTheme.typography.bodyMedium, color = scheme.onSurfaceVariant)
            }
            operationalNote?.let { note ->
                OperationalNoteBanner(note = note)
            }
        }
    }
}

/** What a week has when ANP lists only one of its two files. */
@StringRes
internal fun SurveyWeekCatalogEntry.onlyFileText(): Int? = when {
    stationUrl == null -> R.string.week_picker_only_averages
    summaryUrl == null -> R.string.week_picker_only_stations
    else -> null
}

@Preview(showBackground = true)
@Composable
private fun WeekPickerContentPreview() {
    val week = SurveyWeek.fromIsoDates("2026-06-07", "2026-06-13")
    val olderWeek = SurveyWeek.fromIsoDates("2025-12-28", "2026-01-03")
    AnpFuelTheme {
        WeekPickerScreen(
            uiState = WeekPickerUiState(
                catalog = listOf(
                    SurveyWeekCatalogEntry.create(
                        surveyWeek = week,
                        summaryUrl = "https://example.com/summary-latest.xlsx",
                        stationUrl = "https://example.com/station-latest.xlsx",
                        publishedAt = LocalDate.parse("2026-06-12"),
                    ),
                    SurveyWeekCatalogEntry.create(
                        surveyWeek = olderWeek,
                        summaryUrl = "https://example.com/summary-older.xlsx",
                        stationUrl = "https://example.com/station-older.xlsx",
                        publishedAt = LocalDate.parse("2026-01-02"),
                        operationalNote =
                            "Os preços médios de Belo Horizonte não foram publicados entre 26/04/2026 e 16/05/2026.",
                    ),
                ),
            ),
            onRetryCatalog = {},
            onNavigateBack = {},
            onUseLatestWeek = {},
        )
    }
}

@Preview(showBackground = true, name = "Week picker loading")
@Composable
private fun WeekPickerLoadingPreview() {
    AnpFuelTheme {
        WeekPickerScreen(
            uiState = WeekPickerUiState(isLoadingCatalog = true),
            onRetryCatalog = {},
            onNavigateBack = {},
            onUseLatestWeek = {},
        )
    }
}
