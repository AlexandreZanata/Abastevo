package com.anpfuel.app.ui.roadcost

import androidx.compose.foundation.Image
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Call
import androidx.compose.material.icons.filled.Close
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import com.anpfuel.app.R
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.ModalBottomSheet
import com.anpfuel.app.ui.map.MapTollSelection
import com.anpfuel.app.ui.theme.AbastevoSpacing
import com.anpfuel.domain.roadcost.TollKind
import com.anpfuel.domain.roadcost.TollPriceStatus

/** One toll with everything that is published about it, its source and its date (B-BR-MAP-TOLL-01). */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun TollDetailSheet(selection: MapTollSelection, onDismiss: () -> Unit) {
    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true),
        containerColor = MaterialTheme.colorScheme.surface,
    ) {
        TollDetail(selection, onDismiss)
    }
}

@Composable
internal fun TollDetail(selection: MapTollSelection, onDismiss: () -> Unit) {
    val toll = selection.toll
    val context = LocalContext.current
    val locale = LocalConfiguration.current.locales[0]
    Column(
        Modifier.fillMaxWidth().verticalScroll(rememberScrollState()).navigationBarsPadding()
            .padding(horizontal = AbastevoSpacing.lg).padding(bottom = AbastevoSpacing.lg).testTag("toll-detail"),
        verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.md),
    ) {
        Row(
            horizontalArrangement = Arrangement.spacedBy(AbastevoSpacing.md),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Image(
                painterResource(
                    if (toll.kind == TollKind.FREE_FLOW) app.organicmaps.sdk.R.drawable.ic_map_toll_free_flow
                    else app.organicmaps.sdk.R.drawable.ic_map_toll_plaza,
                ),
                contentDescription = null,
                modifier = Modifier.size(44.dp),
            )
            Column(Modifier.weight(1f)) {
                Text(
                    tollName(toll),
                    modifier = Modifier.semantics { heading() },
                    style = MaterialTheme.typography.titleLarge,
                    fontWeight = FontWeight.Bold,
                )
                RoadNote(stringResource(tollKindRes(toll.kind)))
            }
            IconButton(onClick = onDismiss, modifier = Modifier.testTag("toll-close")) {
                Icon(Icons.Default.Close, stringResource(R.string.action_dismiss))
            }
        }
        val road = listOfNotNull(toll.road, toll.uf).joinToString(" · ").takeIf { it.isNotEmpty() }
        val operator = selection.operator?.name ?: toll.operator
        if (road != null || operator != null) {
            RoadCard {
                road?.let { Text(it, style = MaterialTheme.typography.titleMedium) }
                operator?.let {
                    Text(stringResource(R.string.road_operator, it), style = MaterialTheme.typography.bodyMedium)
                }
            }
        }
        RoadCard {
            @Composable
            fun price(centavos: Long?): String = when (centavos.takeIf { toll.priceStatus != TollPriceStatus.UNKNOWN }) {
                null -> stringResource(R.string.road_price_missing)
                0L -> stringResource(R.string.road_price_exempt)
                else -> formatCentavos(centavos ?: 0L, locale)
            }
            @Composable
            fun weekend(centavos: Long?): String? = centavos?.let { stringResource(R.string.road_price_weekend, price(it)) }
            if (toll.byDistance) {
                Text(stringResource(R.string.road_by_distance), style = MaterialTheme.typography.bodyMedium)
            } else {
                RoadValueRow(stringResource(R.string.road_price_car), price(toll.prices.car), detail = weekend(toll.weekendPrices.car))
                HorizontalDivider()
                RoadValueRow(stringResource(R.string.road_price_moto), price(toll.prices.moto), detail = weekend(toll.weekendPrices.moto))
                HorizontalDivider()
                RoadValueRow(stringResource(R.string.road_price_axle), price(toll.prices.axle), detail = weekend(toll.weekendPrices.axle))
            }
            Text(
                stringResource(tollStatusRes(toll.priceStatus)),
                style = MaterialTheme.typography.labelLarge,
                fontWeight = FontWeight.Bold,
                modifier = Modifier.testTag("toll-status"),
            )
            tollSourceLine(toll)?.let { RoadNote(it) }
        }
        if (toll.kind == TollKind.FREE_FLOW) {
            RoadCard { FreeFlowNotice(selection.freeFlowDueDays, listOfNotNull(selection.operator)) }
        }
        selection.operator?.phone?.let { phone ->
            Button(
                onClick = { context.dial(phone) },
                modifier = Modifier.fillMaxWidth().testTag("toll-help"),
            ) {
                Icon(Icons.Default.Call, contentDescription = null, modifier = Modifier.padding(end = AbastevoSpacing.sm).size(20.dp))
                // The number stays in one piece when the text wraps.
                Text(stringResource(R.string.road_help, phone.replace(' ', '\u00A0')), textAlign = TextAlign.Center)
            }
        }
        selection.attribution?.let { RoadNote(it) }
    }
}
