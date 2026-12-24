package com.anpfuel.app.ui.notifications

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.ChevronRight
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.unit.dp
import com.anpfuel.app.R
import com.anpfuel.app.mapper.LastSyncFormatter
import com.anpfuel.app.ui.accessibility.headingSemantics
import com.anpfuel.app.ui.theme.AnpContainerDefaults
import com.anpfuel.domain.radar.RadarFuelPrices
import com.anpfuel.domain.radar.RadarPrice
import com.anpfuel.domain.radar.ReportedPrice
import com.anpfuel.domain.radar.SurveyedPrice
import com.anpfuel.domain.valueobject.FuelProduct

/** B-BR-NOTIF-11: every station of a radar notice with its price and its date. A tap opens the page of the station. */
@Composable
internal fun RadarPrices(fuels: List<RadarFuelPrices<*>>, note: Int, onOpenStation: (String, FuelProduct) -> Unit) {
    fuels.forEach { row ->
        Text(
            radarRule(row.fuel, row.limitMilliBrl),
            style = MaterialTheme.typography.titleSmall,
            modifier = Modifier.headingSemantics(),
        )
        val container = MaterialTheme.colorScheme.surfaceContainerLow
        Surface(
            modifier = Modifier.fillMaxWidth(),
            shape = AnpContainerDefaults.containerShape(),
            color = container,
            border = AnpContainerDefaults.borderStroke(container),
        ) {
            Column {
                row.stations.forEachIndexed { index, station ->
                    if (index > 0) HorizontalDivider()
                    StationRow(station, row.fuel) { onOpenStation(station.stationId, row.fuel) }
                }
            }
        }
    }
    Text(
        stringResource(note),
        style = MaterialTheme.typography.bodySmall,
        color = MaterialTheme.colorScheme.onSurfaceVariant,
    )
}

@Composable
private fun StationRow(station: RadarPrice, fuel: FuelProduct, onOpen: () -> Unit) {
    val locale = LocalConfiguration.current.locales[0]
    val price = NotificationTextFormatter.fuelPrice(LocalContext.current, fuel, station.amountMilliBrl, locale)
    // Never today's price: the day of the ANP visit, or when a driver reported it.
    val seen = when (station) {
        is SurveyedPrice -> stringResource(R.string.radar_visited, NotificationTextFormatter.mediumDate(station.collectedOn, locale))
        is ReportedPrice -> stringResource(R.string.radar_reported, LastSyncFormatter.format(station.reportedAt, locale).orEmpty())
    }
    // "R$ 104,90 per cylinder" would leave no room for the name beside it.
    val stack = fuel == FuelProduct.LPG_P13 || LocalDensity.current.fontScale > 1.15f || LocalConfiguration.current.screenWidthDp < 360
    Row(
        Modifier.fillMaxWidth()
            .clickable(onClickLabel = stringResource(R.string.radar_open_station, station.stationName), role = Role.Button, onClick = onOpen)
            .heightIn(min = 48.dp)
            .padding(14.dp),
        horizontalArrangement = Arrangement.spacedBy(10.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(3.dp)) {
            Text(station.stationName, style = MaterialTheme.typography.bodyMedium)
            if (stack) PriceLabel(price)
            Text(seen, style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
        if (!stack) PriceLabel(price)
        Icon(Icons.Filled.ChevronRight, contentDescription = null)
    }
}
