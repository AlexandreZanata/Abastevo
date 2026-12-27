package com.anpfuel.app.ui.components

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.ChevronRight
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedCard
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import com.anpfuel.app.R
import com.anpfuel.app.mapper.FuelProductI18n
import com.anpfuel.app.ui.designsystem.ChoiceSheet
import com.anpfuel.domain.valueobject.FuelProduct

/**
 * Full-width fuel selector entry: the current fuel stays visible, options
 * open in a single-choice sheet and apply through the same callback.
 */
@Composable
fun FuelProductSelectorButton(
    selected: FuelProduct,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
) {
    OutlinedCard(
        onClick = onClick,
        modifier = modifier.fillMaxWidth(),
        enabled = enabled,
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 16.dp, vertical = 12.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            FuelProductIcon(
                product = selected,
                size = 20.dp,
                contentDescription = null,
            )
            Text(
                text = stringResource(FuelProductI18n.toStringRes(selected)),
                style = MaterialTheme.typography.bodyLarge,
                modifier = Modifier.weight(1f),
            )
            Icon(
                imageVector = Icons.Default.ChevronRight,
                contentDescription = null,
                tint = MaterialTheme.colorScheme.outline,
            )
        }
    }
}

@Composable
fun FuelProductSelectorSheet(
    selected: FuelProduct,
    onSelect: (FuelProduct) -> Unit,
    onDismiss: () -> Unit,
    modifier: Modifier = Modifier,
    products: List<FuelProduct> = FuelProduct.entries,
) {
    ChoiceSheet(
        title = stringResource(R.string.history_fuel_product_label),
        options = products,
        selected = selected,
        onSelect = onSelect,
        onDismiss = onDismiss,
        label = { stringResource(FuelProductI18n.toStringRes(it)) },
        modifier = modifier,
    ) { product ->
        FuelProductIcon(
            product = product,
            modifier = Modifier.testTag("fuel-selector-icon-${product.name}"),
            size = 32.dp,
            contentDescription = null,
        )
    }
}
