package com.anpfuel.app.ui.notifications

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.TrendingDown
import androidx.compose.material.icons.outlined.LocalGasStation
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.SheetValue
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import com.anpfuel.app.R
import com.anpfuel.app.mapper.FuelProductI18n
import com.anpfuel.app.notification.WeeklyAlertAccess
import com.anpfuel.app.ui.accessibility.headingSemantics
import com.anpfuel.app.ui.accessibility.liveRegionSemantics
import com.anpfuel.app.ui.components.FuelProductSelectorButton
import com.anpfuel.app.ui.components.FuelProductSelectorSheet
import com.anpfuel.app.ui.components.SettingsRow
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.ModalBottomSheet
import com.anpfuel.app.ui.designsystem.OutlinedButton
import com.anpfuel.app.ui.roadcost.CityField
import com.anpfuel.app.ui.theme.AnpContainerDefaults
import com.anpfuel.application.usecase.notification.RadarCoverage
import com.anpfuel.domain.radar.PriceRadar
import com.anpfuel.domain.radar.PriceRadarRule
import com.anpfuel.domain.roadcost.RoadCity
import com.anpfuel.domain.valueobject.FuelProduct

/** B-BR-NOTIF-11: the radars of the account, or what a radar does. [access] is of the channel that carries its notices. */
@Composable
internal fun PriceRadarCard(
    state: PriceRadarUiState,
    access: WeeklyAlertAccess,
    settingsMissing: Boolean,
    onAllow: () -> Unit,
    onCreate: () -> Unit,
    onEdit: (PriceRadar) -> Unit,
) {
    val container = MaterialTheme.colorScheme.surfaceContainerLow
    Surface(
        modifier = Modifier.fillMaxWidth().testTag("price_radar"),
        color = container,
        border = AnpContainerDefaults.borderStroke(container),
        shape = AnpContainerDefaults.containerShape(),
    ) {
        Column {
            Column(Modifier.padding(20.dp), verticalArrangement = Arrangement.spacedBy(14.dp)) {
                AlertCardTitle(Icons.AutoMirrored.Outlined.TrendingDown, stringResource(R.string.radar_title))
                if (state.radars.isEmpty()) {
                    Text(
                        stringResource(R.string.radar_intro),
                        style = MaterialTheme.typography.bodyMedium,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                } else if (state.paused) {
                    Text(stringResource(R.string.radar_paused), style = MaterialTheme.typography.bodyMedium)
                }
            }
            state.radars.forEach { radar ->
                HorizontalDivider()
                SettingsRow(
                    icon = Icons.Outlined.LocalGasStation,
                    title = radarRule(radar.fuel, radar.limitMilliBrl),
                    subtitle = "${radar.city.name}, ${radar.city.state.abbreviation}",
                    onClick = { onEdit(radar) },
                )
            }
            if (state.radars.isNotEmpty()) HorizontalDivider()
            Column(
                Modifier.fillMaxWidth()
                    .padding(start = 20.dp, end = 20.dp, bottom = 20.dp, top = if (state.radars.isEmpty()) 0.dp else 20.dp),
                verticalArrangement = Arrangement.spacedBy(14.dp),
            ) {
                if (state.full) {
                    Text(stringResource(R.string.radar_full, state.radars.size), style = MaterialTheme.typography.bodyMedium)
                } else {
                    val button = Modifier.fillMaxWidth().testTag("radar-create")
                    // Beside saved radars, another one is not the main step of the card.
                    if (state.radars.isEmpty()) {
                        Button(onClick = onCreate, modifier = button) { Text(stringResource(R.string.radar_create)) }
                    } else {
                        OutlinedButton(onClick = onCreate, modifier = button) { Text(stringResource(R.string.radar_create)) }
                    }
                }
                if (state.radars.isNotEmpty() && access != WeeklyAlertAccess.READY) {
                    val hint = when {
                        settingsMissing -> R.string.weekly_alert_settings_missing
                        access == WeeklyAlertAccess.CHANNEL_SETTINGS -> R.string.weekly_alert_channel_blocked
                        else -> R.string.radar_needs_permission
                    }
                    Text(stringResource(hint), style = MaterialTheme.typography.bodyMedium)
                    if (!settingsMissing) AlertAccessButton(access, onAllow)
                }
            }
        }
    }
}

internal class PriceRadarActions(
    val onClose: () -> Unit = {},
    val onLoadCities: () -> Unit = {},
    val onCity: (RoadCity) -> Unit = {},
    val onFuel: (FuelProduct) -> Unit = {},
    val onPrice: (String) -> Unit = {},
    val onReadCoverage: () -> Unit = {},
    val onSave: () -> Unit = {},
    val onRemove: () -> Unit = {},
    val onOpenPremium: () -> Unit = {},
)

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun PriceRadarSheet(state: PriceRadarUiState, draft: RadarDraft, actions: PriceRadarActions) {
    val busy by rememberUpdatedState(draft.busy)
    ModalBottomSheet(
        onDismissRequest = actions.onClose,
        // The sheet waits for the answer of a save.
        sheetState = rememberModalBottomSheetState(
            skipPartiallyExpanded = true,
            confirmValueChange = { it != SheetValue.Hidden || !busy },
        ),
        containerColor = MaterialTheme.colorScheme.surface,
    ) {
        PriceRadarEditor(state, draft, actions)
    }
}

/** Anybody can choose a city and a fuel and read what the ANP survey has. Only saving needs Premium. */
@Composable
internal fun PriceRadarEditor(state: PriceRadarUiState, draft: RadarDraft, actions: PriceRadarActions) {
    Column(
        Modifier.fillMaxWidth().imePadding().verticalScroll(rememberScrollState())
            .padding(horizontal = 20.dp).padding(bottom = 16.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Text(
            stringResource(if (draft.edited == null) R.string.radar_create else R.string.radar_edit),
            modifier = Modifier.headingSemantics(),
            style = MaterialTheme.typography.titleLarge,
            fontWeight = FontWeight.Bold,
        )
        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            CityField(
                label = R.string.map_city_label,
                chosen = draft.city?.let { "${it.name}, ${it.state.abbreviation}" },
                cities = state.cities,
                failed = state.citiesFailed,
                onLoad = actions.onLoadCities,
                modifier = Modifier.testTag("radar-city"),
                enabled = !draft.busy,
                onSelect = actions.onCity,
            )
        }
        FuelField(draft, actions.onFuel)
        PriceField(draft, actions.onPrice)
        if (draft.city != null) CoverageText(draft, draft.city.name, actions.onReadCoverage)
        draft.problem?.let { problem ->
            Text(
                when (problem) {
                    RadarProblem.NOT_SAVED -> stringResource(R.string.radar_save_failed)
                    RadarProblem.FULL -> stringResource(R.string.radar_full, state.radars.size)
                    RadarProblem.NOT_REMOVED -> stringResource(R.string.safety_error_generic)
                },
                modifier = Modifier.liveRegionSemantics(),
                style = MaterialTheme.typography.bodyMedium,
                color = MaterialTheme.colorScheme.error,
            )
        }
        if (state.premium == false) {
            Text(stringResource(R.string.radar_free_note), style = MaterialTheme.typography.bodyMedium)
            Button(onClick = actions.onOpenPremium, enabled = !draft.busy, modifier = Modifier.fillMaxWidth().testTag("radar-open-premium")) {
                Text(stringResource(R.string.radar_view_premium), textAlign = TextAlign.Center)
            }
        } else {
            Button(
                onClick = actions.onSave,
                enabled = draft.radar != null && !draft.busy,
                modifier = Modifier.fillMaxWidth().testTag("radar-save"),
            ) { Text(stringResource(R.string.radar_save), textAlign = TextAlign.Center) }
        }
        if (draft.edited != null) {
            OutlinedButton(onClick = actions.onRemove, enabled = !draft.busy, modifier = Modifier.fillMaxWidth().testTag("radar-remove")) {
                Text(stringResource(R.string.radar_remove), textAlign = TextAlign.Center)
            }
        }
        OutlinedButton(onClick = actions.onClose, enabled = !draft.busy, modifier = Modifier.fillMaxWidth()) {
            Text(stringResource(R.string.action_cancel), textAlign = TextAlign.Center)
        }
    }
}

@Composable
private fun FuelField(draft: RadarDraft, onSelect: (FuelProduct) -> Unit) {
    var selecting by rememberSaveable { mutableStateOf(false) }
    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Text(stringResource(R.string.history_fuel_product_label), style = MaterialTheme.typography.labelLarge)
        FuelProductSelectorButton(draft.fuel, { selecting = true }, Modifier.testTag("radar-fuel"), enabled = !draft.busy)
    }
    if (selecting) {
        FuelProductSelectorSheet(draft.fuel, { selecting = false; onSelect(it) }, { selecting = false }, products = PriceRadarRule.FUELS)
    }
}

/** The label stands above the field, because a long one does not fit in its border with large text. */
@Composable
private fun PriceField(draft: RadarDraft, onChange: (String) -> Unit) {
    val label = stringResource(if (draft.fuel == FuelProduct.CNG) R.string.radar_price_cubic else R.string.watch_amount)
    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Text(label, style = MaterialTheme.typography.labelLarge)
        OutlinedTextField(
            value = draft.price,
            onValueChange = onChange,
            modifier = Modifier.fillMaxWidth().testTag("radar-price").semantics { contentDescription = label },
            enabled = !draft.busy,
            isError = draft.priceInvalid,
            supportingText = if (draft.priceInvalid) { { Text(stringResource(R.string.radar_price_invalid)) } } else null,
            singleLine = true,
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Decimal),
        )
    }
}

/** What the latest ANP survey has for the city and the fuel. Free, and readable without an account. */
@Composable
private fun CoverageText(draft: RadarDraft, city: String, onRetry: () -> Unit) {
    val context = LocalContext.current
    val locale = LocalConfiguration.current.locales[0]
    val text = when (val coverage = draft.coverage) {
        null -> stringResource(R.string.radar_coverage_loading)
        is RadarCoverage.Found -> stringResource(
            R.string.radar_coverage_found,
            NotificationTextFormatter.mediumDate(coverage.survey.startDate, locale),
            NotificationTextFormatter.mediumDate(coverage.survey.endDate, locale),
            coverage.stations,
            NotificationTextFormatter.fuelPrice(context, draft.fuel, coverage.lowestMilliBrl),
        )
        RadarCoverage.None -> stringResource(R.string.radar_coverage_none, city)
        RadarCoverage.Failed -> stringResource(R.string.radar_coverage_failed)
    }
    Text(text, Modifier.testTag("radar-coverage").liveRegionSemantics(), style = MaterialTheme.typography.bodyMedium)
    if (draft.coverage == RadarCoverage.Failed) {
        OutlinedButton(onClick = onRetry, modifier = Modifier.fillMaxWidth()) {
            Text(stringResource(R.string.action_retry), textAlign = TextAlign.Center)
        }
    }
}

/** For example "Ethanol up to R$ 3.99/L". The word joiner keeps a line from ending between the price and its unit. */
@Composable
internal fun radarRule(fuel: FuelProduct, limitMilliBrl: Long): String = stringResource(
    R.string.radar_rule,
    stringResource(FuelProductI18n.toStringRes(fuel)),
    NotificationTextFormatter.fuelPrice(LocalContext.current, fuel, limitMilliBrl).replace("/", "/\u2060"),
)
