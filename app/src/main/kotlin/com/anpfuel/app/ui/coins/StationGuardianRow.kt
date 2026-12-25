package com.anpfuel.app.ui.coins

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Shield
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.anpfuel.app.R
import com.anpfuel.app.ui.community.DriverRowName
import com.anpfuel.app.ui.theme.AbastevoSpacing
import com.anpfuel.domain.coins.StationGuardian
import com.anpfuel.domain.community.DriverProfile

/** B-BR-COIN-24: the public guardian on the page of the station. The whole row opens the public profile. */
@Composable
internal fun StationGuardianRow(
    guardian: StationGuardian,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    avatar: @Composable (driver: DriverProfile, size: Dp) -> Unit,
) {
    CoinsCard(modifier, onClick, onClickLabel = stringResource(R.string.drivers_public)) {
        Row(
            Modifier.fillMaxWidth().padding(14.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(AbastevoSpacing.md),
        ) {
            Box {
                Box(Modifier.padding(end = 8.dp, bottom = 6.dp)) { avatar(guardian.driver, 44.dp) }
                Box(Modifier.align(Alignment.BottomEnd)) { RoundBadge(Icons.Default.Shield, size = 20.dp) }
            }
            Column(Modifier.weight(1f)) {
                val muted = MaterialTheme.colorScheme.onSurfaceVariant
                Text(stringResource(R.string.coins_station_guardian), style = CoinsType.support, color = muted)
                DriverRowName(guardian.driver.shownName)
                Text(pluralStringResource(R.plurals.coins_guardian_days, guardian.days, guardian.days), style = CoinsType.support, color = muted)
            }
            RowChevron()
        }
    }
}
