package com.anpfuel.app.ui.weekpicker

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.ui.unit.dp
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.res.stringResource
import androidx.hilt.navigation.compose.hiltViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.anpfuel.app.R
import com.anpfuel.app.ui.accessibility.headingSemantics
import com.anpfuel.app.ui.components.SurveyWeekChip
import com.anpfuel.app.ui.components.SurveyWeekChipPlaceholder
import com.anpfuel.app.ui.components.rememberRawSystemBottomPadding
import com.anpfuel.app.ui.designsystem.ModalBottomSheet
import com.anpfuel.domain.valueobject.SurveyWeek
import java.util.UUID

@Composable
fun SurveyWeekChipAction(
    onWeekChanged: () -> Unit,
    modifier: Modifier = Modifier,
    hasTrailingAction: Boolean = false,
    /** The week that the screen shows; without it, the one of the averages. A new one reads the chip again. */
    shownWeek: SurveyWeek? = null,
    activeSurveyWeekViewModel: ActiveSurveyWeekViewModel = hiltViewModel(),
    trigger: @Composable (
        surveyWeek: SurveyWeek,
        isLatest: Boolean,
        isStale: Boolean,
        onClick: () -> Unit,
        modifier: Modifier,
    ) -> Unit = { surveyWeek, isLatest, isStale, onClick, triggerModifier ->
        SurveyWeekChip(
            surveyWeek = surveyWeek,
            isLatest = isLatest,
            onClick = onClick,
            modifier = triggerModifier,
            isStale = isStale,
        )
    },
    placeholder: @Composable (modifier: Modifier) -> Unit = { placeholderModifier ->
        SurveyWeekChipPlaceholder(modifier = placeholderModifier)
    },
) {
    val uiState by activeSurveyWeekViewModel.uiState.collectAsStateWithLifecycle()
    var sheetVisible by rememberSaveable { mutableStateOf(false) }

    LaunchedEffect(shownWeek) {
        activeSurveyWeekViewModel.load()
    }

    val chipModifier = if (hasTrailingAction) {
        modifier
    } else {
        modifier.padding(end = 12.dp)
    }

    // Hold the trigger's space while the active week loads, so the bar never jumps.
    if (!uiState.isLoaded) {
        placeholder(chipModifier)
    } else {
        val sameWeek = shownWeek == null || shownWeek == uiState.surveyWeek
        (shownWeek ?: uiState.surveyWeek)?.let { surveyWeek ->
            trigger(surveyWeek, sameWeek && uiState.isLatest, sameWeek && uiState.isStale, { sheetVisible = true }, chipModifier)
        }
    }

    // Defer catalog discovery until the user opens the picker.
    if (sheetVisible) {
        WeekPickerBottomSheet(
            visible = true,
            onDismiss = { sheetVisible = false },
            onWeekSelected = {
                sheetVisible = false
                activeSurveyWeekViewModel.load()
                onWeekChanged()
            },
        )
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun WeekPickerBottomSheet(
    visible: Boolean,
    onDismiss: () -> Unit,
    onWeekSelected: () -> Unit,
    modifier: Modifier = Modifier,
    viewModel: WeekPickerViewModel = hiltViewModel(),
) {
    val uiState by viewModel.uiState.collectAsStateWithLifecycle()
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = false)
    val maxSheetHeight = LocalConfiguration.current.screenHeightDp.dp * 0.92f
    val bottomSafePadding = rememberRawSystemBottomPadding()

    if (visible) {
        // Retained by rotation, discarded on an actual dismissal.
        val sheetId = rememberSaveable { UUID.randomUUID().toString() }
        LaunchedEffect(viewModel, sheetId, uiState.isSyncing) {
            if (!uiState.isSyncing) viewModel.onSheetOpened(sheetId)
        }
        LaunchedEffect(viewModel) {
            viewModel.navigation.collect { destination ->
                when (destination) {
                    WeekPickerNavigation.Completed -> onWeekSelected()
                }
            }
        }
        ModalBottomSheet(
            onDismissRequest = {
                viewModel.cancelSync()
                onDismiss()
            },
            sheetState = sheetState,
            modifier = modifier,
            contentWindowInsets = { WindowInsets(0) },
        ) {
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .heightIn(max = maxSheetHeight)
                    .fillMaxHeight()
                    .padding(bottom = 16.dp + bottomSafePadding),
            ) {
                Text(
                    text = stringResource(R.string.week_picker_title),
                    style = MaterialTheme.typography.titleLarge,
                    color = MaterialTheme.colorScheme.onSurface,
                    modifier = Modifier
                        .padding(horizontal = 16.dp, vertical = 12.dp)
                        .headingSemantics(),
                )
                WeekPickerContent(
                    uiState = uiState,
                    onRetryCatalog = viewModel::loadCatalog,
                    onUseLatestWeek = viewModel::useLatestWeek,
                    onSelectWeek = viewModel::onWeekRowTapped,
                    onSelectLocalWeek = viewModel::onLocalWeekTapped,
                    onDownloadWeek = viewModel::downloadWeek,
                    onRetrySync = viewModel::retrySync,
                    onCancelSync = viewModel::cancelSync,
                    modifier = Modifier
                        .fillMaxWidth()
                        .weight(1f),
                )
            }
        }
    }
}
