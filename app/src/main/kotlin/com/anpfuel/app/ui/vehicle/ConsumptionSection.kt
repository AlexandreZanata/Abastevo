package com.anpfuel.app.ui.vehicle

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import com.anpfuel.app.R
import com.anpfuel.app.ui.accessibility.headingSemantics
import com.anpfuel.app.ui.components.SkeletonLine
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.ModalBottomSheet
import com.anpfuel.app.ui.designsystem.OutlinedButton
import com.anpfuel.app.ui.theme.AnpContainerDefaults
import com.anpfuel.domain.valueobject.Propulsion
import com.anpfuel.domain.vehicleeconomy.FuelEconomyModel
import com.anpfuel.domain.vehicleeconomy.RoadEfficiency
import com.anpfuel.domain.vehicleeconomy.VehicleConsumption
import java.util.Locale

/** B-BR-ROAD-07: optional consumption, from the exact Inmetro version or typed by hand. */
@Composable
internal fun ConsumptionSection(form: VehicleFormState, locale: Locale, actions: ConsumptionActions) {
    val scheme = MaterialTheme.colorScheme
    val consumption = form.consumption
    Surface(
        modifier = Modifier.fillMaxWidth().testTag("vehicle_consumption"),
        color = scheme.surfaceContainerLow,
        border = AnpContainerDefaults.borderStroke(scheme.surfaceContainerLow),
        shape = AnpContainerDefaults.containerShape(),
    ) {
        Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            Text(
                stringResource(R.string.consumption_title),
                modifier = Modifier.headingSemantics(),
                style = MaterialTheme.typography.titleMedium,
                fontWeight = FontWeight.Bold,
            )
            Text(
                stringResource(
                    if (form.propulsion == Propulsion.BEV) R.string.consumption_hint_electric else R.string.consumption_hint,
                ),
                style = MaterialTheme.typography.bodyMedium,
                color = scheme.onSurfaceVariant,
            )
            val origin = consumption.official?.let { stringResource(R.string.consumption_official, it.label, it.edition) }
                ?: if (consumption.isEmpty) null else stringResource(R.string.consumption_typed)
            origin?.let { Text(it, style = MaterialTheme.typography.bodyMedium, fontWeight = FontWeight.SemiBold) }
            Button(onClick = actions.onOpenSearch, modifier = Modifier.fillMaxWidth()) {
                Text(stringResource(R.string.consumption_find))
            }
            val invalid = if (form.validationErrorKey == VehicleFormValidationError.CONSUMPTION_INVALID) {
                consumption.invalid()
            } else {
                emptySet()
            }
            form.consumptionFields.groupBy(::fuelName).forEach { (fuel, fields) ->
                ConsumptionFieldRow(fuel, fields, consumption, invalid, locale, actions.onTyped)
            }
            if (!consumption.isEmpty) {
                OutlinedButton(onClick = actions.onClear, modifier = Modifier.fillMaxWidth()) {
                    Text(stringResource(R.string.consumption_clear))
                }
            }
        }
    }
}

@Composable
private fun ConsumptionFieldRow(
    fuel: Int?,
    fields: List<ConsumptionField>,
    consumption: ConsumptionFormState,
    invalid: Set<ConsumptionField>,
    locale: Locale,
    onTyped: (ConsumptionField, String) -> Unit,
) {
    val fuelLabel = fuel?.let { stringResource(it) }
    if (fuelLabel != null) Text(fuelLabel, style = MaterialTheme.typography.titleSmall)
    val field = @Composable { item: ConsumptionField, modifier: Modifier ->
        val label = stringResource(roadLabel(item))
        OutlinedTextField(
            value = consumption.inputs[item].orEmpty(),
            onValueChange = { onTyped(item, it) },
            // Two fuels share the same labels: the reader hears which one it is.
            modifier = modifier.semantics { if (fuelLabel != null) contentDescription = "$fuelLabel. $label" },
            label = { Text(label) },
            singleLine = true,
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Decimal),
            isError = item in invalid,
            supportingText = if (item in invalid) {
                {
                    Text(
                        stringResource(
                            R.string.consumption_invalid,
                            formatTenths(item.tenths.first, locale),
                            formatTenths(item.tenths.last, locale),
                        ),
                    )
                }
            } else {
                null
            },
        )
    }
    if (fields.size == 1 || LocalDensity.current.fontScale > 1.15f) {
        fields.forEach { field(it, Modifier.fillMaxWidth()) }
    } else {
        Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) { fields.forEach { field(it, Modifier.weight(1f)) } }
    }
}

private fun fuelName(field: ConsumptionField): Int? = when (field) {
    ConsumptionField.ETHANOL_CITY, ConsumptionField.ETHANOL_HIGHWAY -> R.string.consumption_ethanol
    ConsumptionField.GASOLINE_CITY, ConsumptionField.GASOLINE_HIGHWAY -> R.string.consumption_gasoline
    ConsumptionField.DIESEL_CITY, ConsumptionField.DIESEL_HIGHWAY -> R.string.consumption_diesel
    ConsumptionField.KWH -> null
}

private fun roadLabel(field: ConsumptionField): Int = when (field) {
    ConsumptionField.ETHANOL_CITY, ConsumptionField.GASOLINE_CITY, ConsumptionField.DIESEL_CITY -> R.string.consumption_city
    ConsumptionField.ETHANOL_HIGHWAY, ConsumptionField.GASOLINE_HIGHWAY, ConsumptionField.DIESEL_HIGHWAY -> R.string.consumption_highway
    ConsumptionField.KWH -> R.string.consumption_kwh
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun ModelSearchSheet(search: ModelSearchState, locale: Locale, actions: ConsumptionActions) {
    ModalBottomSheet(
        onDismissRequest = actions.onCloseSearch,
        sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true),
        containerColor = MaterialTheme.colorScheme.surface,
    ) {
        ModelSearchContent(search, locale, actions)
    }
}

@Composable
internal fun ModelSearchContent(search: ModelSearchState, locale: Locale, actions: ConsumptionActions) {
    val scheme = MaterialTheme.colorScheme
    val uriHandler = LocalUriHandler.current
    Column(
        Modifier.fillMaxWidth().imePadding().padding(horizontal = 20.dp).padding(bottom = 16.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Text(
            stringResource(R.string.consumption_search_title),
            modifier = Modifier.headingSemantics(),
            style = MaterialTheme.typography.titleLarge,
            fontWeight = FontWeight.Bold,
        )
        OutlinedTextField(
            value = search.query,
            onValueChange = actions.onQueryChanged,
            modifier = Modifier.fillMaxWidth().testTag("consumption_search"),
            label = { Text(stringResource(R.string.consumption_search_hint)) },
            singleLine = true,
        )
        LazyColumn(Modifier.weight(1f, fill = false), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            when {
                search.loading -> item { SkeletonLine() }
                search.edition == null -> item { SearchNote(stringResource(R.string.consumption_search_unavailable)) }
                search.query.isBlank() -> item { SearchNote(stringResource(R.string.consumption_search_start)) }
                search.results.isEmpty() -> item { SearchNote(stringResource(R.string.consumption_search_empty)) }
                else -> {
                    items(search.results, key = { it.id }) { ModelRow(it, search.edition, locale) { actions.onPick(it) } }
                    if (search.matches > search.results.size) {
                        item {
                            SearchNote(stringResource(R.string.consumption_search_more, search.results.size, search.matches))
                        }
                    }
                }
            }
        }
        search.edition?.let {
            Text(
                stringResource(R.string.consumption_source, it),
                style = MaterialTheme.typography.bodySmall,
                color = scheme.onSurfaceVariant,
            )
        }
        search.sourceUrl?.let { url ->
            OutlinedButton(onClick = { runCatching { uriHandler.openUri(url) } }, modifier = Modifier.fillMaxWidth()) {
                Text(stringResource(R.string.consumption_source_open))
            }
        }
        OutlinedButton(onClick = actions.onCloseSearch, modifier = Modifier.fillMaxWidth()) {
            Text(stringResource(R.string.feed_close))
        }
    }
}

@Composable
private fun SearchNote(text: String) {
    Text(text, style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
}

@Composable
private fun ModelRow(model: FuelEconomyModel, edition: String, locale: Locale, onClick: () -> Unit) {
    val container = MaterialTheme.colorScheme.surfaceContainerLow
    Surface(
        onClick = onClick,
        modifier = Modifier.fillMaxWidth().heightIn(min = 48.dp),
        shape = AnpContainerDefaults.containerShape(),
        color = container,
        border = AnpContainerDefaults.borderStroke(container),
    ) {
        Column(Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            Text(model.name, style = MaterialTheme.typography.titleSmall, fontWeight = FontWeight.Bold)
            val detail = listOf(if (model.namedByEngine) "" else model.engine, model.transmission, model.category)
                .filter { it.any(Char::isLetterOrDigit) }
            if (detail.isNotEmpty()) {
                Text(
                    detail.joinToString(" · "),
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
            model.consumption(edition)?.let { ConsumptionLines(it, locale) }
        }
    }
}

@Composable
private fun ConsumptionLines(consumption: VehicleConsumption, locale: Locale) {
    @Composable
    fun line(fuel: Int, value: RoadEfficiency?) {
        if (value == null) return
        Text(
            stringResource(
                R.string.consumption_row_fuel,
                stringResource(fuel),
                value.cityTenths?.let { formatTenths(it, locale) } ?: "–",
                value.highwayTenths?.let { formatTenths(it, locale) } ?: "–",
            ),
            style = MaterialTheme.typography.bodyMedium,
        )
    }
    line(R.string.consumption_ethanol, consumption.ethanol)
    line(R.string.consumption_gasoline, consumption.gasoline)
    line(R.string.consumption_diesel, consumption.diesel)
    consumption.kwhPer100KmTenths?.let {
        Text(stringResource(R.string.consumption_row_kwh, formatTenths(it, locale)), style = MaterialTheme.typography.bodyMedium)
    }
}
