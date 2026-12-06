package com.anpfuel.app.ui.onboarding

import android.Manifest
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.runtime.remember
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.text.rememberTextMeasurer
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.Dp
import androidx.annotation.StringRes
import androidx.compose.animation.core.animateDpAsState
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.CalendarMonth
import androidx.compose.material.icons.outlined.CloudOff
import androidx.compose.material.icons.outlined.LocalGasStation
import androidx.compose.material.icons.outlined.Map
import androidx.compose.material.icons.outlined.PhotoCamera
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.clearAndSetSemantics
import com.anpfuel.app.ui.theme.AnpContainerDefaults
import com.anpfuel.app.ui.designsystem.TextButton
import com.anpfuel.app.ui.theme.AbastevoSpacing
import com.anpfuel.app.ui.theme.LocalAbastevoChromeColors
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.pager.HorizontalPager
import androidx.compose.foundation.pager.rememberPagerState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import com.anpfuel.app.ui.components.AnpScaffold
import com.anpfuel.app.ui.components.AnpTopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.tooling.preview.Preview
import androidx.compose.ui.unit.dp
import androidx.hilt.navigation.compose.hiltViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.anpfuel.app.R
import com.anpfuel.app.ui.accessibility.headingSemantics
import com.anpfuel.app.ui.components.GeocodingAttributionFooter
import com.anpfuel.app.ui.components.LoadingState
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.OutlinedButton
import com.anpfuel.app.ui.theme.AnpFuelTheme
import com.anpfuel.app.ui.weekpicker.WeekPickerConfirmDialog
import com.anpfuel.app.ui.weekpicker.WeekPickerContent
import com.anpfuel.app.ui.weekpicker.WeekPickerUiState
import com.anpfuel.domain.model.SurveyWeekCatalogEntry
import com.anpfuel.domain.valueobject.SurveyWeek
import java.time.LocalDate
import kotlinx.coroutines.flow.distinctUntilChanged

@Composable
fun OnboardingScreen(
    onNavigateToHome: () -> Unit,
    onNavigateToLocation: () -> Unit,
    modifier: Modifier = Modifier,
    viewModel: OnboardingViewModel = hiltViewModel(),
) {
    val uiState by viewModel.uiState.collectAsStateWithLifecycle()
    val locale = LocalConfiguration.current.locales[0]

    val permissionLauncher = rememberLauncherForActivityResult(
        contract = ActivityResultContracts.RequestMultiplePermissions(),
    ) { permissions ->
        val granted = permissions[Manifest.permission.ACCESS_FINE_LOCATION] == true ||
            permissions[Manifest.permission.ACCESS_COARSE_LOCATION] == true
        if (granted) {
            viewModel.onLocationPermissionGranted()
        } else {
            viewModel.onLocationPermissionDenied()
        }
    }

    LaunchedEffect(viewModel) {
        viewModel.locationPermissionRequest.collect {
            permissionLauncher.launch(
                arrayOf(
                    Manifest.permission.ACCESS_FINE_LOCATION,
                    Manifest.permission.ACCESS_COARSE_LOCATION,
                ),
            )
        }
    }

    LaunchedEffect(viewModel) {
        viewModel.navigation.collect { destination ->
            when (destination) {
                OnboardingNavigation.ToHome -> onNavigateToHome()
                OnboardingNavigation.ToLocation -> onNavigateToLocation()
            }
        }
    }

    OnboardingContent(
        uiState = uiState,
        onNextPage = viewModel::onNextPage,
        onPreviousPage = viewModel::onPreviousPage,
        onPageSelected = viewModel::onPageSelected,
        onSkipIntro = viewModel::onSkipIntro,
        onProceedToWeekPicker = viewModel::proceedToWeekPicker,
        onUseLatestWeekAndSync = viewModel::useLatestWeekAndSync,
        onSelectWeek = viewModel::selectWeekAndSync,
        onRetryCatalog = viewModel::retryCatalogDiscovery,
        onRetrySync = viewModel::retrySync,
        onSkipSync = viewModel::skipSync,
        onBackToIntro = viewModel::backToIntro,
        onUseDeviceLocation = viewModel::onUseDeviceLocationClick,
        onChooseManualLocation = viewModel::onChooseManualLocation,
        modifier = modifier,
    )

    uiState.pendingConfirmation?.let { entry ->
        WeekPickerConfirmDialog(
            entry = entry,
            locale = locale,
            onConfirm = viewModel::confirmPendingWeek,
            onDismiss = viewModel::dismissPendingConfirmation,
        )
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun OnboardingContent(
    uiState: OnboardingUiState,
    onNextPage: () -> Unit,
    onPreviousPage: () -> Unit,
    onPageSelected: (Int) -> Unit,
    onSkipIntro: () -> Unit,
    onProceedToWeekPicker: () -> Unit,
    onUseLatestWeekAndSync: () -> Unit,
    onSelectWeek: (SurveyWeekCatalogEntry) -> Unit,
    onRetryCatalog: () -> Unit,
    onRetrySync: () -> Unit,
    onSkipSync: () -> Unit,
    onBackToIntro: () -> Unit,
    onUseDeviceLocation: () -> Unit,
    onChooseManualLocation: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val titleRes = when (uiState.step) {
        OnboardingStep.INTRO -> R.string.onboarding_title_welcome
        OnboardingStep.LOCATION_PROMPT -> R.string.onboarding_location_top_title
        OnboardingStep.WEEK_PICKER, OnboardingStep.SYNCING -> R.string.week_picker_title
    }

    AnpScaffold(
        modifier = modifier.fillMaxSize(),
        topBar = {
            AnpTopAppBar(
                title = { Text(text = stringResource(titleRes)) },
                onNavigateUp = if (uiState.step == OnboardingStep.WEEK_PICKER && !uiState.isLoadingCatalog) {
                    onBackToIntro
                } else {
                    null
                },
            )
        },
        bottomBar = {
            if (uiState.step == OnboardingStep.LOCATION_PROMPT) {
                GeocodingAttributionFooter()
            }
        },
    ) { innerPadding ->
        when (uiState.step) {
            OnboardingStep.SYNCING -> {
                LoadingState(
                    message = stringResource(R.string.sync_progress_discovering),
                    modifier = Modifier
                        .fillMaxSize()
                        .padding(innerPadding),
                )
            }

            OnboardingStep.WEEK_PICKER -> {
                WeekPickerContent(
                    uiState = WeekPickerUiState(
                        catalog = uiState.catalog,
                        isLoadingCatalog = uiState.isLoadingCatalog,
                        catalogError = uiState.catalogError,
                        syncError = uiState.error,
                        showSkipAction = true,
                    ),
                    onUseLatestWeek = onUseLatestWeekAndSync,
                    onSelectWeek = onSelectWeek,
                    onRetryCatalog = onRetryCatalog,
                    onRetrySync = onRetrySync,
                    onSkip = onSkipSync,
                    modifier = Modifier
                        .fillMaxSize()
                        .padding(innerPadding),
                )
            }

            OnboardingStep.INTRO -> {
                OnboardingIntroContent(
                    uiState = uiState,
                    onNextPage = onNextPage,
                    onPreviousPage = onPreviousPage,
                    onPageSelected = onPageSelected,
                    onSkipIntro = onSkipIntro,
                    onProceedToWeekPicker = onProceedToWeekPicker,
                    onSkipSync = onSkipSync,
                    modifier = Modifier
                        .fillMaxSize()
                        .padding(innerPadding),
                )
            }

            OnboardingStep.LOCATION_PROMPT -> {
                LocationPromptStep(
                    isResolvingLocation = uiState.isResolvingLocation,
                    onUseDeviceLocation = onUseDeviceLocation,
                    onChooseManualLocation = onChooseManualLocation,
                    modifier = Modifier
                        .fillMaxSize()
                        .padding(innerPadding),
                )
            }
        }
    }
}

@Composable
private fun OnboardingIntroContent(
    uiState: OnboardingUiState,
    onNextPage: () -> Unit,
    onPreviousPage: () -> Unit,
    onPageSelected: (Int) -> Unit,
    onSkipIntro: () -> Unit,
    onProceedToWeekPicker: () -> Unit,
    onSkipSync: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val pagerState = rememberPagerState(
        initialPage = uiState.pageIndex,
        pageCount = { uiState.pageCount },
    )

    LaunchedEffect(uiState.pageIndex) {
        if (pagerState.currentPage != uiState.pageIndex) {
            pagerState.animateScrollToPage(uiState.pageIndex)
        }
    }

    // Settled page only: while Skip animates across several pages, the
    // intermediate pages must not be reported back and cancel the jump.
    LaunchedEffect(pagerState) {
        snapshotFlow { pagerState.settledPage }
            .distinctUntilChanged()
            .collect(onPageSelected)
    }

    Column(
        modifier = modifier
            .padding(horizontal = AbastevoSpacing.xl, vertical = AbastevoSpacing.lg),
        verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.lg),
    ) {
        OnboardingIntroHeader(
            pageIndex = uiState.pageIndex,
            pageCount = uiState.pageCount,
            showSkip = !uiState.isOnLastPage,
            onSkipIntro = onSkipIntro,
        )

        HorizontalPager(
            state = pagerState,
            modifier = Modifier
                .weight(1f)
                .fillMaxWidth(),
        ) { page ->
            OnboardingPageContent(page = OnboardingPage.entries[page])
        }

        OnboardingPageIndicator(
            pageIndex = uiState.pageIndex,
            pageCount = uiState.pageCount,
            modifier = Modifier.align(Alignment.CenterHorizontally),
        )

        OnboardingIntroActions(
            uiState = uiState,
            onNextPage = onNextPage,
            onPreviousPage = onPreviousPage,
            onProceedToWeekPicker = onProceedToWeekPicker,
            onSkipSync = onSkipSync,
        )
    }
}

/** Step counter on the left; on every page but the last, a bordered Skip on the right. */
@Composable
private fun OnboardingIntroHeader(
    pageIndex: Int,
    pageCount: Int,
    showSkip: Boolean,
    onSkipIntro: () -> Unit,
) {
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .heightIn(min = AbastevoSpacing.controlMinHeight),
        horizontalArrangement = Arrangement.SpaceBetween,
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(
            text = stringResource(R.string.onboarding_step_counter, pageIndex + 1, pageCount),
            style = MaterialTheme.typography.labelLarge,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
        if (showSkip) {
            TextButton(
                onClick = onSkipIntro,
                modifier = Modifier.testTag("onboarding-skip-intro"),
            ) {
                Text(text = stringResource(R.string.onboarding_action_skip_intro))
            }
        }
    }
}

private data class OnboardingPageCopy(
    val icon: ImageVector,
    @StringRes val title: Int,
    @StringRes val body: Int,
)

private fun OnboardingPage.pageCopy(): OnboardingPageCopy = when (this) {
    OnboardingPage.PRICES -> OnboardingPageCopy(
        icon = Icons.Outlined.LocalGasStation,
        title = R.string.onboarding_title_prices,
        body = R.string.onboarding_body_anp_source,
    )
    OnboardingPage.MAP -> OnboardingPageCopy(
        icon = Icons.Outlined.Map,
        title = R.string.onboarding_title_map,
        body = R.string.onboarding_body_map,
    )
    OnboardingPage.OFFLINE -> OnboardingPageCopy(
        icon = Icons.Outlined.CloudOff,
        title = R.string.onboarding_title_offline,
        body = R.string.onboarding_body_offline,
    )
    OnboardingPage.CONTRIBUTE -> OnboardingPageCopy(
        icon = Icons.Outlined.PhotoCamera,
        title = R.string.onboarding_title_contribute,
        body = R.string.onboarding_body_contribute,
    )
    OnboardingPage.WEEK_CHOICE -> OnboardingPageCopy(
        icon = Icons.Outlined.CalendarMonth,
        title = R.string.onboarding_title_ready,
        body = R.string.onboarding_body_ready,
    )
}

@Composable
private fun OnboardingPageContent(page: OnboardingPage) {
    val copy = page.pageCopy()
    val title = stringResource(copy.title)
    val body = stringResource(copy.body)
    val titleStyle = MaterialTheme.typography.headlineMedium.copy(textAlign = TextAlign.Center)
    val bodyStyle = MaterialTheme.typography.bodyLarge.copy(textAlign = TextAlign.Center)
    val textMeasurer = rememberTextMeasurer()
    val density = LocalDensity.current

    BoxWithConstraints(modifier = Modifier.fillMaxSize()) {
        val maxWidthPx = constraints.maxWidth
        val textHeight = remember(title, body, titleStyle, bodyStyle, maxWidthPx, density) {
            val textConstraints = Constraints(maxWidth = maxWidthPx)
            val titleHeight = textMeasurer.measure(title, titleStyle, constraints = textConstraints).size.height
            val bodyHeight = textMeasurer.measure(body, bodyStyle, constraints = textConstraints).size.height
            with(density) { (titleHeight + bodyHeight).toDp() }
        }
        val ringSize = OnboardingHeroSizing.ringSize(available = maxHeight, textHeight = textHeight)

        // Scrolling stays as the last resort for very large font scales.
        Column(
            modifier = Modifier
                .fillMaxSize()
                .verticalScroll(rememberScrollState()),
            verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.lg, Alignment.CenterVertically),
            horizontalAlignment = Alignment.CenterHorizontally,
        ) {
            if (ringSize != null) {
                OnboardingHero(icon = copy.icon, ringSize = ringSize)
            }
            Text(
                text = title,
                style = titleStyle,
                color = MaterialTheme.colorScheme.onBackground,
                modifier = Modifier
                    .padding(top = AbastevoSpacing.sm)
                    .headingSemantics(),
            )
            Text(
                text = body,
                style = bodyStyle,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
    }
}

/**
 * Page illustration: a white ring holding the brand hero circle with the
 * chrome accent icon, the same black-and-green pairing as the header pin.
 */
@Composable
private fun OnboardingHero(icon: ImageVector, ringSize: Dp) {
    val chrome = LocalAbastevoChromeColors.current
    val ringColor = MaterialTheme.colorScheme.surface
    Box(
        modifier = Modifier
            .size(ringSize)
            .border(AnpContainerDefaults.borderStroke(ringColor), CircleShape)
            .background(ringColor, CircleShape),
        contentAlignment = Alignment.Center,
    ) {
        Box(
            modifier = Modifier
                .size(OnboardingHeroSizing.badgeSize(ringSize))
                .background(chrome.hero, CircleShape),
            contentAlignment = Alignment.Center,
        ) {
            Icon(
                imageVector = icon,
                contentDescription = null,
                tint = chrome.accent,
                modifier = Modifier.size(OnboardingHeroSizing.iconSize(ringSize)),
            )
        }
    }
}

/** Decorative dots: the step counter above already announces the position. */
@Composable
private fun OnboardingPageIndicator(
    pageIndex: Int,
    pageCount: Int,
    modifier: Modifier = Modifier,
) {
    Row(
        modifier = modifier.clearAndSetSemantics {},
        horizontalArrangement = Arrangement.spacedBy(AbastevoSpacing.sm),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        repeat(pageCount) { index ->
            val selected = index == pageIndex
            val width by animateDpAsState(
                targetValue = if (selected) OnboardingDotSelectedWidth else OnboardingDotSize,
                label = "onboarding-dot-width",
            )
            Box(
                modifier = Modifier
                    .size(width = width, height = OnboardingDotSize)
                    .background(
                        color = if (selected) {
                            MaterialTheme.colorScheme.primary
                        } else {
                            MaterialTheme.colorScheme.outline
                        },
                        shape = CircleShape,
                    ),
            )
        }
    }
}

@Composable
private fun OnboardingIntroActions(
    uiState: OnboardingUiState,
    onNextPage: () -> Unit,
    onPreviousPage: () -> Unit,
    onProceedToWeekPicker: () -> Unit,
    onSkipSync: () -> Unit,
) {
    Column(
        modifier = Modifier.fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.sm),
    ) {
        if (uiState.isOnLastPage) {
            Button(
                onClick = onProceedToWeekPicker,
                modifier = Modifier.fillMaxWidth(),
            ) {
                Text(text = stringResource(R.string.onboarding_action_get_started))
            }
            OutlinedButton(
                onClick = onSkipSync,
                modifier = Modifier.fillMaxWidth(),
            ) {
                Text(text = stringResource(R.string.onboarding_action_skip))
            }
        } else {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(AbastevoSpacing.md),
            ) {
                if (uiState.pageIndex > 0) {
                    OutlinedButton(onClick = onPreviousPage, modifier = Modifier.weight(1f)) {
                        Text(text = stringResource(R.string.action_back))
                    }
                }
                Button(
                    onClick = onNextPage,
                    modifier = Modifier.weight(1f),
                ) {
                    Text(text = stringResource(R.string.action_next))
                }
            }
        }
    }
}

private val OnboardingDotSize = 8.dp
private val OnboardingDotSelectedWidth = 24.dp

@Preview(showBackground = true)
@Composable
private fun OnboardingIntroContentPreview() {
    AnpFuelTheme {
        OnboardingContent(
            uiState = OnboardingUiState(pageIndex = 1),
            onNextPage = {},
            onPreviousPage = {},
            onPageSelected = {},
            onSkipIntro = {},
            onProceedToWeekPicker = {},
            onUseLatestWeekAndSync = {},
            onSelectWeek = {},
            onRetryCatalog = {},
            onRetrySync = {},
            onSkipSync = {},
            onBackToIntro = {},
            onUseDeviceLocation = {},
            onChooseManualLocation = {},
        )
    }
}

@Preview(showBackground = true)
@Composable
private fun OnboardingWeekPickerPreview() {
    val week = SurveyWeek.fromIsoDates("2026-06-07", "2026-06-13")
    AnpFuelTheme {
        OnboardingContent(
            uiState = OnboardingUiState(
                step = OnboardingStep.WEEK_PICKER,
                catalog = listOf(
                    SurveyWeekCatalogEntry.create(
                        surveyWeek = week,
                        summaryUrl = "https://example.com/summary.xlsx",
                        stationUrl = "https://example.com/station.xlsx",
                        publishedAt = LocalDate.parse("2026-06-12"),
                    ),
                ),
            ),
            onNextPage = {},
            onPreviousPage = {},
            onPageSelected = {},
            onSkipIntro = {},
            onProceedToWeekPicker = {},
            onUseLatestWeekAndSync = {},
            onSelectWeek = {},
            onRetryCatalog = {},
            onRetrySync = {},
            onSkipSync = {},
            onBackToIntro = {},
            onUseDeviceLocation = {},
            onChooseManualLocation = {},
        )
    }
}

@Preview(showBackground = true)
@Composable
private fun OnboardingLocationPromptPreview() {
    AnpFuelTheme {
        OnboardingContent(
            uiState = OnboardingUiState(step = OnboardingStep.LOCATION_PROMPT),
            onNextPage = {},
            onPreviousPage = {},
            onPageSelected = {},
            onSkipIntro = {},
            onProceedToWeekPicker = {},
            onUseLatestWeekAndSync = {},
            onSelectWeek = {},
            onRetryCatalog = {},
            onRetrySync = {},
            onSkipSync = {},
            onBackToIntro = {},
            onUseDeviceLocation = {},
            onChooseManualLocation = {},
        )
    }
}
