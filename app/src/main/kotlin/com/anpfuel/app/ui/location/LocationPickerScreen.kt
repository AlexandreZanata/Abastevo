package com.anpfuel.app.ui.location

import android.Manifest
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.ime
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items

import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.filled.MyLocation
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.ListItem
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import com.anpfuel.app.ui.components.AnpScaffold
import com.anpfuel.app.ui.components.AnpTopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.tooling.preview.Preview
import androidx.compose.ui.unit.dp
import androidx.hilt.navigation.compose.hiltViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.anpfuel.app.R
import com.anpfuel.app.mapper.BrazilianStateI18n
import com.anpfuel.app.mapper.DataAvailabilityI18n
import com.anpfuel.app.ui.designsystem.OutlinedButton
import com.anpfuel.application.usecase.location.CatalogMunicipalityItem
import com.anpfuel.app.ui.components.EmptyState
import com.anpfuel.app.ui.components.ErrorState
import com.anpfuel.app.ui.components.LoadingState
import com.anpfuel.app.ui.components.SkeletonCard
import com.anpfuel.app.ui.components.SkeletonGroup
import com.anpfuel.app.ui.theme.AnpFuelTheme
import com.anpfuel.app.ui.onboarding.FirstSurveyStatus
import com.anpfuel.app.ui.weekpicker.WeekPickerBottomSheet
import com.anpfuel.app.ui.weekpicker.WeekPickerViewModel
import com.anpfuel.domain.model.MunicipalitySearchResult
import com.anpfuel.domain.valueobject.BrazilianState

@Composable
fun LocationPickerScreen(
    onNavigateToHome: () -> Unit,
    onNavigateBack: (() -> Unit)? = null,
    modifier: Modifier = Modifier,
    viewModel: LocationPickerViewModel = hiltViewModel(),
) {
    val uiState by viewModel.uiState.collectAsStateWithLifecycle()

    val locationPermissionLauncher = rememberLauncherForActivityResult(
        contract = ActivityResultContracts.RequestMultiplePermissions(),
    ) { permissions ->
        val granted = permissions.values.any { it }
        if (granted) {
            viewModel.onLocationPermissionGranted()
        } else {
            viewModel.onLocationPermissionDenied()
        }
    }

    LaunchedEffect(viewModel) {
        viewModel.locationPermissionRequest.collect {
            locationPermissionLauncher.launch(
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
                LocationPickerNavigation.ToHome -> onNavigateToHome()
            }
        }
    }

    LocationPickerContent(
        uiState = uiState,
        onNavigateBack = onNavigateBack,
        onStateSelected = viewModel::onStateSelected,
        onMunicipalitySelected = viewModel::onMunicipalitySelected,
        onBackToStates = viewModel::onBackToStates,
        onRetry = viewModel::loadStates,
        onStateSearchQueryChange = viewModel::onStateSearchQueryChange,
        onMunicipalitySearchQueryChange = viewModel::onMunicipalitySearchQueryChange,
        onUseCurrentLocation = viewModel::onUseCurrentLocationClick,
        onRetryFirstSurvey = viewModel::retryFirstSurvey,
        onChooseWeekInstead = viewModel::chooseWeekInstead,
        onStopAwaitingFirstSurvey = viewModel::stopAwaitingFirstSurvey,
        onCityMatchSelected = viewModel::onCityMatchSelected,
        modifier = modifier,
    )

    // The week picker loads its catalog on construction, only create it for a pending city.
    if (uiState.municipalityAwaitingWeek != null) {
        val weekPicker: WeekPickerViewModel = hiltViewModel()
        WeekPickerBottomSheet(
            visible = true,
            onDismiss = {
                weekPicker.cancelSync()
                viewModel.onWeekPickerDismissed()
            },
            onWeekSelected = viewModel::onWeekSelected,
            viewModel = weekPicker,
        )
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun LocationPickerContent(
    uiState: LocationPickerUiState,
    onNavigateBack: (() -> Unit)? = null,
    onStateSelected: (BrazilianState) -> Unit,
    onMunicipalitySelected: (String) -> Unit,
    onBackToStates: () -> Unit,
    onRetry: () -> Unit,
    onStateSearchQueryChange: (String) -> Unit,
    onMunicipalitySearchQueryChange: (String) -> Unit,
    onUseCurrentLocation: () -> Unit,
    modifier: Modifier = Modifier,
    onRetryFirstSurvey: () -> Unit = {},
    onChooseWeekInstead: () -> Unit = {},
    onStopAwaitingFirstSurvey: () -> Unit = {},
    onCityMatchSelected: (MunicipalitySearchResult) -> Unit = {},
) {
    val step = uiState.step
    val onBack = when {
        uiState.isAwaitingFirstSurvey -> onStopAwaitingFirstSurvey
        step is LocationPickerStep.MunicipalityList -> onBackToStates
        else -> null
    }
    BackHandler(enabled = onBack != null) { onBack?.invoke() }

    AnpScaffold(
        modifier = modifier.fillMaxSize(),
        containerColor = MaterialTheme.colorScheme.background,
        topBar = {
            AnpTopAppBar(
                title = {
                    Text(text = stringResource(R.string.location_picker_title))
                },
                navigationIcon = {
                    (onBack ?: onNavigateBack)?.let { navigateUp ->
                        IconButton(onClick = navigateUp) {
                            Icon(
                                imageVector = Icons.AutoMirrored.Filled.ArrowBack,
                                contentDescription = stringResource(R.string.action_back),
                            )
                        }
                    }
                },
            )
        },
    ) { innerPadding ->
        Box(
            modifier = Modifier
                .fillMaxSize()
                .padding(innerPadding),
        ) {
            when {
                uiState.isAwaitingFirstSurvey -> {
                    FirstSurveyStatus(
                        survey = uiState.firstSurvey,
                        onRetry = onRetryFirstSurvey,
                        onChooseWeek = onChooseWeekInstead.takeIf { step is LocationPickerStep.MunicipalityList },
                        modifier = Modifier.align(Alignment.Center),
                    )
                }

                uiState.errorMessage != null && uiState.states.isEmpty() -> {
                    ErrorState(
                        message = uiState.errorMessage,
                        modifier = Modifier.align(Alignment.Center),
                        onRetry = onRetry,
                    )
                }

                uiState.isLoading && uiState.states.isEmpty() -> {
                    LocationLoadingSkeleton(rows = 5)
                }

                step is LocationPickerStep.StateList -> {
                    StateListContent(
                        states = uiState.states,
                        searchQuery = uiState.stateSearchQuery,
                        cityMatches = uiState.cityMatches,
                        isSearchingCities = uiState.isSearchingCities,
                        onCityMatchSelected = onCityMatchSelected,
                        preferredLocation = uiState.preferredLocation,
                        isResolvingLocation = uiState.isResolvingLocation,
                        locationResolveError = uiState.locationResolveError,
                        onStateSelected = onStateSelected,
                        onSearchQueryChange = onStateSearchQueryChange,
                        onUseCurrentLocation = onUseCurrentLocation,
                    )
                }

                step is LocationPickerStep.MunicipalityList -> {
                    MunicipalityListContent(
                        state = step.state,
                        municipalities = uiState.municipalities,
                        searchQuery = uiState.municipalitySearchQuery,
                        isLoading = uiState.isLoading,
                        isEmpty = uiState.municipalitiesEmpty,
                        preferredMunicipality = uiState.preferredLocation
                            ?.takeIf { it.state == step.state }
                            ?.municipality,
                        onMunicipalitySelected = onMunicipalitySelected,
                        onRetry = { onStateSelected(step.state) },
                        onSearchQueryChange = onMunicipalitySearchQueryChange,
                        errorMessage = uiState.errorMessage,
                    )
                }
            }

            if (uiState.isSaving) {
                LoadingState(modifier = Modifier.align(Alignment.Center))
            }
        }
    }
}

@Composable
private fun LocationLoadingSkeleton(rows: Int) {
    SkeletonGroup(modifier = Modifier.fillMaxWidth()) {
        SkeletonCard(height = 56.dp)
        repeat(rows) { SkeletonCard(height = 60.dp) }
    }
}

@Composable
private fun StateListContent(
    states: List<BrazilianState>,
    searchQuery: String,
    cityMatches: List<MunicipalitySearchResult>,
    isSearchingCities: Boolean,
    onCityMatchSelected: (MunicipalitySearchResult) -> Unit,
    preferredLocation: com.anpfuel.application.usecase.location.PreferredLocation?,
    isResolvingLocation: Boolean,
    locationResolveError: String?,
    onStateSelected: (BrazilianState) -> Unit,
    onSearchQueryChange: (String) -> Unit,
    onUseCurrentLocation: () -> Unit,
) {
    // MEX-06: display labels resolve in composition for the visible rows;
    // the filter itself only recomputes when its inputs change. remember
    // compares map keys structurally, so locale changes still refresh it.
    val displayLabels = states.associateWith { state ->
        stringResource(BrazilianStateI18n.toStringRes(state))
    }
    val filteredStates = remember(states, searchQuery, displayLabels) {
        LocationPickerFilter.filterStates(
            states = states,
            query = searchQuery,
            stateLabel = displayLabels::getValue,
        )
    }

    Column(modifier = Modifier.fillMaxSize()) {
        // Keep the results reachable above the IME, including at large font scales.
        val typing = WindowInsets.ime.getBottom(LocalDensity.current) > 0
        if (!typing) {
            OutlinedButton(
                onClick = onUseCurrentLocation,
                enabled = !isResolvingLocation,
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 16.dp, vertical = 8.dp),
            ) {
                if (isResolvingLocation) {
                    CircularProgressIndicator(
                        modifier = Modifier.height(18.dp),
                        strokeWidth = 2.dp,
                    )
                    Spacer(modifier = Modifier.height(8.dp))
                    Text(text = stringResource(R.string.location_resolving_current))
                } else {
                    Icon(
                        imageVector = Icons.Default.MyLocation,
                        contentDescription = null,
                        modifier = Modifier.padding(end = 8.dp),
                    )
                    Text(text = stringResource(R.string.location_use_current))
                }
            }
        }
        if (locationResolveError != null) {
            Text(
                text = stringResource(R.string.location_current_failed),
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.error,
                modifier = Modifier.padding(horizontal = 16.dp, vertical = 4.dp),
            )
        }
        LocationPickerSearchField(
            value = searchQuery,
            onValueChange = onSearchQueryChange,
            label = stringResource(R.string.location_search_state_hint),
        )
        if (!typing && filteredStates.isNotEmpty()) {
            Text(
                text = stringResource(R.string.location_state_label),
                style = MaterialTheme.typography.titleSmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                modifier = Modifier.padding(horizontal = 16.dp, vertical = 8.dp),
            )
        }
        if (!typing && preferredLocation != null) {
            Text(
                text = stringResource(
                    R.string.location_current_selection,
                    preferredLocation.municipality,
                    preferredLocation.state.abbreviation,
                ),
                style = MaterialTheme.typography.bodyMedium,
                color = MaterialTheme.colorScheme.primary,
                modifier = Modifier.padding(horizontal = 16.dp, vertical = 4.dp),
            )
        }
        if (filteredStates.isEmpty() && cityMatches.isEmpty()) {
            if (!isSearchingCities) {
                EmptyState(
                    message = stringResource(R.string.location_search_no_matches),
                    modifier = Modifier.fillMaxWidth(),
                )
            }
        } else {
            LazyColumn(modifier = Modifier.fillMaxSize()) {
                items(filteredStates, key = { it.name }) { state ->
                    ListItem(
                        headlineContent = {
                            Text(text = displayLabels.getValue(state))
                        },
                        supportingContent = {
                            Text(text = state.abbreviation)
                        },
                        modifier = Modifier
                            .fillMaxWidth()
                            .clickable { onStateSelected(state) },
                    )
                    HorizontalDivider()
                }
                items(cityMatches, key = { "${it.state.name}/${it.municipality}" }) { match ->
                    ListItem(
                        headlineContent = { Text(text = match.municipality) },
                        supportingContent = {
                            Text("${stringResource(BrazilianStateI18n.toStringRes(match.state))} · ${match.state.abbreviation}")
                        },
                        modifier = Modifier
                            .fillMaxWidth()
                            .clickable { onCityMatchSelected(match) },
                    )
                    HorizontalDivider()
                }
            }
        }
    }
}

@Composable
private fun LocationPickerSearchField(
    value: String,
    onValueChange: (String) -> Unit,
    label: String,
    modifier: Modifier = Modifier,
) {
    OutlinedTextField(
        value = value,
        onValueChange = onValueChange,
        modifier = modifier
            .fillMaxWidth()
            .padding(horizontal = 16.dp, vertical = 8.dp),
        label = { Text(text = label) },
        singleLine = true,
    )
}

@Composable
internal fun MunicipalityListContent(
    state: BrazilianState,
    municipalities: List<CatalogMunicipalityItem>,
    searchQuery: String,
    isLoading: Boolean,
    isEmpty: Boolean,
    preferredMunicipality: String?,
    onMunicipalitySelected: (String) -> Unit,
    onRetry: () -> Unit,
    onSearchQueryChange: (String) -> Unit,
    errorMessage: String?,
) {
    // MEX-06: normalized names are computed once per loaded list; each
    // keystroke then costs one query normalization plus substring checks.
    val filterIndex = remember(municipalities) {
        LocationPickerFilter.indexMunicipalities(municipalities)
    }
    val filteredMunicipalities = remember(filterIndex, searchQuery) {
        LocationPickerFilter.filterIndexed(filterIndex, searchQuery)
    }

    Column(modifier = Modifier.fillMaxSize()) {
        LocationPickerSearchField(
            value = searchQuery,
            onValueChange = onSearchQueryChange,
            label = stringResource(R.string.location_search_municipality_hint),
        )
        if (WindowInsets.ime.getBottom(LocalDensity.current) == 0) {
            Text(
                text = stringResource(
                    R.string.location_municipality_label,
                    stringResource(BrazilianStateI18n.toStringRes(state)),
                ),
                style = MaterialTheme.typography.titleSmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                modifier = Modifier.padding(horizontal = 16.dp, vertical = 8.dp),
            )
        }

        when {
            errorMessage != null -> {
                ErrorState(
                    message = errorMessage,
                    modifier = Modifier.fillMaxWidth(),
                    onRetry = onRetry,
                )
            }

            isLoading -> {
                LocationLoadingSkeleton(rows = 4)
            }

            isEmpty -> {
                EmptyState(
                    message = stringResource(R.string.location_empty_state),
                    modifier = Modifier.fillMaxWidth(),
                )
            }

            filteredMunicipalities.isEmpty() -> {
                EmptyState(
                    message = stringResource(R.string.location_search_no_matches),
                    modifier = Modifier.fillMaxWidth(),
                )
            }

            else -> {
                val sections = remember(filteredMunicipalities) {
                    groupMunicipalitiesBySectionLetter(filteredMunicipalities)
                }
                LazyColumn(modifier = Modifier.fillMaxSize()) {
                    sections.forEach { section ->
                        item(key = "header-${section.letter}") {
                            Surface(color = MaterialTheme.colorScheme.surfaceContainerHigh, modifier = Modifier.fillMaxWidth()) {
                                Text(section.letter.toString(), style = MaterialTheme.typography.titleSmall, color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.padding(horizontal = 16.dp, vertical = 4.dp))
                            }
                        }
                        items(section.items, key = { it.municipality }) { item ->
                            val subtitleRes = DataAvailabilityI18n.toLocationSubtitleStringRes(item.dataAvailability)
                            ListItem(
                                headlineContent = { Text(item.municipality, color = if (item.municipality == preferredMunicipality) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurface) },
                                supportingContent = if (subtitleRes != null) { { Text(stringResource(subtitleRes), style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant) } } else null,
                                modifier = Modifier.fillMaxWidth().clickable { onMunicipalitySelected(item.municipality) },
                            )
                            HorizontalDivider()
                        }
                    }
                }
            }
        }
    }
}

@Preview(showBackground = true)
@Composable
private fun LocationPickerStatesPreview() {
    AnpFuelTheme {
        LocationPickerContent(
            uiState = LocationPickerUiState(
                isLoading = false,
                states = listOf(BrazilianState.PARANA, BrazilianState.SAO_PAULO),
            ),
            onNavigateBack = {},
            onStateSelected = {},
            onMunicipalitySelected = {},
            onBackToStates = {},
            onRetry = {},
            onStateSearchQueryChange = {},
            onMunicipalitySearchQueryChange = {},
            onUseCurrentLocation = {},
        )
    }
}
