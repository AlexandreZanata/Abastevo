package com.anpfuel.app.ui.roadcost

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.ExposedDropdownMenuBox
import androidx.compose.material3.ExposedDropdownMenuDefaults
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import com.anpfuel.app.R
import com.anpfuel.app.ui.designsystem.OutlinedButton
import com.anpfuel.app.ui.theme.AbastevoSpacing
import com.anpfuel.app.ui.theme.AnpContainerDefaults
import com.anpfuel.domain.roadcost.RoadOperator
import com.anpfuel.domain.roadcost.TollVehicleClass

@Composable
internal fun RoadCard(modifier: Modifier = Modifier, content: @Composable ColumnScope.() -> Unit) {
    val surface = MaterialTheme.colorScheme.surfaceContainerLow
    Card(
        modifier = modifier.fillMaxWidth(),
        shape = AnpContainerDefaults.containerShape(),
        colors = CardDefaults.cardColors(containerColor = surface),
        border = AnpContainerDefaults.borderStroke(surface),
    ) {
        Column(
            Modifier.padding(AbastevoSpacing.lg),
            verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.sm),
            content = content,
        )
    }
}

@Composable
internal fun RoadValueRow(label: String, value: String, modifier: Modifier = Modifier, detail: String? = null) {
    Row(
        modifier.fillMaxWidth(),
        horizontalArrangement = Arrangement.spacedBy(AbastevoSpacing.md),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Column(Modifier.weight(1f)) {
            Text(label, style = MaterialTheme.typography.bodyMedium)
            detail?.let { RoadNote(it) }
        }
        Text(value, style = MaterialTheme.typography.titleMedium, fontWeight = FontWeight.SemiBold)
    }
}

@Composable
internal fun RoadNote(text: String, modifier: Modifier = Modifier) {
    Text(
        text,
        modifier = modifier,
        style = MaterialTheme.typography.bodySmall,
        color = MaterialTheme.colorScheme.onSurfaceVariant,
    )
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun <T> RoadChoiceField(
    label: String,
    options: List<T>,
    selected: T,
    optionLabel: @Composable (T) -> String,
    onSelect: (T) -> Unit,
    modifier: Modifier = Modifier,
) {
    var expanded by remember { mutableStateOf(false) }
    ExposedDropdownMenuBox(expanded = expanded, onExpandedChange = { expanded = it }, modifier = modifier) {
        OutlinedTextField(
            value = optionLabel(selected),
            onValueChange = {},
            readOnly = true,
            singleLine = true,
            label = { Text(label) },
            trailingIcon = { ExposedDropdownMenuDefaults.TrailingIcon(expanded = expanded) },
            modifier = Modifier.menuAnchor().fillMaxWidth(),
        )
        ExposedDropdownMenu(expanded = expanded, onDismissRequest = { expanded = false }) {
            options.forEach { option ->
                DropdownMenuItem(
                    text = { Text(optionLabel(option)) },
                    onClick = {
                        expanded = false
                        onSelect(option)
                    },
                )
            }
        }
    }
}

@Composable
internal fun TollClassField(selected: TollVehicleClass, onSelect: (TollVehicleClass) -> Unit) {
    RoadChoiceField(
        label = stringResource(R.string.road_class),
        options = TollVehicleClass.entries,
        selected = selected,
        optionLabel = { tollClassLabel(it) },
        onSelect = onSelect,
        modifier = Modifier.testTag("road-toll-class"),
    )
}

/**
 * B-BR-ROAD-08: no booth, the deadline and only the operator's own payment page.
 * Abastevo never takes the payment.
 */
@Composable
internal fun FreeFlowNotice(dueDays: Int?, operators: List<RoadOperator>) {
    val context = LocalContext.current
    Column(
        Modifier.fillMaxWidth().testTag("road-free-flow"),
        verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.sm),
    ) {
        Text(stringResource(R.string.road_free_flow_title), style = MaterialTheme.typography.titleSmall)
        Text(
            if (dueDays != null) stringResource(R.string.road_free_flow_body, dueDays)
            else stringResource(R.string.road_free_flow_body_no_days),
            style = MaterialTheme.typography.bodyMedium,
        )
        operators.forEach { operator ->
            operator.paymentUrl?.let { url ->
                OutlinedButton(
                    onClick = { context.openOfficialPage(url) },
                    modifier = Modifier.fillMaxWidth().testTag("road-pay-${operator.id}"),
                ) { Text(stringResource(R.string.road_free_flow_pay, operator.name)) }
            }
        }
    }
}
