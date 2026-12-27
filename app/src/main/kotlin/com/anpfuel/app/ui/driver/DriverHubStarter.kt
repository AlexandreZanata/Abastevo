package com.anpfuel.app.ui.driver

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowForward
import androidx.compose.material.icons.filled.ChevronRight
import androidx.compose.material.icons.outlined.Calculate
import androidx.compose.material.icons.outlined.Info
import androidx.compose.material.icons.outlined.Lock
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.LineBreak
import androidx.compose.ui.unit.dp
import com.anpfuel.app.R
import com.anpfuel.app.ui.components.SkeletonButton
import com.anpfuel.app.ui.components.SkeletonCard
import com.anpfuel.app.ui.components.SkeletonGroup
import com.anpfuel.app.ui.components.SkeletonLine
import com.anpfuel.app.ui.components.SkeletonText
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.premium.PremiumHeroAccent
import com.anpfuel.app.ui.premium.PremiumHeroBgStart
import com.anpfuel.app.ui.premium.PremiumHeroBorder
import com.anpfuel.app.ui.premium.PremiumHeroSubtitle
import com.anpfuel.app.ui.premium.premiumBrandTitle
import com.anpfuel.app.ui.premium.premiumHeroBackground
import com.anpfuel.app.ui.theme.AbastevoSpacing
import com.anpfuel.app.ui.theme.AnpContainerDefaults
import com.anpfuel.app.ui.theme.LocalAnpDarkTheme

/**
 * The hub before the first car, without a verified subscription: what is free comes first, then the
 * trip calculator and what Premium adds. With a car or a verified subscription the hub is unchanged.
 */
@Composable
internal fun DriverHubStarter(
    access: DriverHubAccess,
    onOpenVehicles: () -> Unit,
    onOpenTripCalculator: () -> Unit,
    onOpenPremium: () -> Unit,
    onSignIn: () -> Unit,
    onRetry: () -> Unit,
) {
    FirstVehicleCard(onOpenVehicles)
    TripsSection(onOpenTripCalculator)
    CompactPremiumCard(access, onOpenPremium, onSignIn, onRetry)
    StarterNotes()
}

@Composable
private fun FirstVehicleCard(onOpenVehicles: () -> Unit) {
    val surface = MaterialTheme.colorScheme.surface
    val contour = MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.45f)
    // The car sits beside the text only while both still have room.
    val sideBySide = LocalConfiguration.current.screenWidthDp >= MIN_SIDE_BY_SIDE_DP &&
        LocalConfiguration.current.fontScale <= LARGE_TEXT_SCALE
    Card(
        modifier = Modifier.fillMaxWidth(),
        shape = MaterialTheme.shapes.large,
        colors = CardDefaults.cardColors(containerColor = surface),
        border = AnpContainerDefaults.borderStroke(surface),
    ) {
        Column(
            Modifier.fillMaxWidth().drawBehind {
                val w = size.width
                val stroke = Stroke(width = 1.dp.toPx())
                listOf(0f, 14.dp.toPx(), 28.dp.toPx()).forEach { shift ->
                    drawPath(
                        Path().apply {
                            moveTo(w * 0.52f + shift, 104.dp.toPx())
                            quadraticTo(w * 0.70f + shift, 20.dp.toPx(), w * 1.02f + shift, 10.dp.toPx())
                        },
                        contour,
                        style = stroke,
                    )
                }
            }.padding(AbastevoSpacing.lg),
            verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.lg),
        ) {
            if (sideBySide) {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    FirstVehicleText(Modifier.weight(1.05f))
                    // Both halves of the card; the drawing leans into the margin, as its shadow is wide.
                    CarPicture(Modifier.weight(1f).offset(x = AbastevoSpacing.sm))
                }
            } else {
                FirstVehicleText(Modifier.fillMaxWidth())
                CarPicture(Modifier.width(220.dp).align(Alignment.CenterHorizontally))
            }
            Button(onClick = onOpenVehicles, modifier = Modifier.fillMaxWidth()) {
                Text(stringResource(R.string.driver_hub_add_vehicle))
                Spacer(Modifier.width(AbastevoSpacing.sm))
                Icon(Icons.AutoMirrored.Filled.ArrowForward, contentDescription = null, modifier = Modifier.size(20.dp))
            }
        }
    }
}

@Composable
private fun FirstVehicleText(modifier: Modifier) {
    Column(modifier, verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.sm)) {
        Text(
            stringResource(R.string.driver_hub_free_vehicle_title),
            modifier = Modifier.semantics { heading() },
            style = MaterialTheme.typography.titleLarge.copy(lineBreak = LineBreak.Heading),
            fontWeight = FontWeight.Bold,
        )
        Text(
            stringResource(R.string.driver_hub_free_vehicle_body),
            style = MaterialTheme.typography.bodyMedium,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
    }
}

@Composable
private fun CarPicture(modifier: Modifier) {
    Image(
        painter = painterResource(R.drawable.driver_hub_car),
        contentDescription = null,
        modifier = modifier,
        contentScale = ContentScale.FillWidth,
    )
}

@Composable
private fun TripsSection(onOpenTripCalculator: () -> Unit) {
    val surface = MaterialTheme.colorScheme.surface
    val dark = LocalAnpDarkTheme.current
    Column(verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.sm)) {
        Text(
            stringResource(R.string.road_hub_group),
            modifier = Modifier.semantics { heading() },
            style = MaterialTheme.typography.titleMedium,
            fontWeight = FontWeight.Bold,
        )
        Card(
            onClick = onOpenTripCalculator,
            modifier = Modifier.fillMaxWidth().semantics { role = Role.Button },
            shape = MaterialTheme.shapes.medium,
            colors = CardDefaults.cardColors(containerColor = surface),
            border = AnpContainerDefaults.borderStroke(surface),
        ) {
            Row(
                Modifier.fillMaxWidth().heightIn(min = 72.dp).padding(AbastevoSpacing.lg),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(AbastevoSpacing.md),
            ) {
                Box(
                    Modifier.size(48.dp).background(
                        if (dark) Color(0xFF2B2E30) else Color(0xFFF0F0EE),
                        MaterialTheme.shapes.small,
                    ),
                    contentAlignment = Alignment.Center,
                ) {
                    Icon(Icons.Outlined.Calculate, contentDescription = null)
                }
                Column(Modifier.weight(1f)) {
                    Text(
                        stringResource(R.string.road_open_calculator),
                        style = MaterialTheme.typography.titleMedium,
                        fontWeight = FontWeight.Bold,
                    )
                    Text(
                        stringResource(R.string.road_calculator_summary),
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
                // This layout only shows without a verified subscription, so the calculator is closed.
                Icon(
                    Icons.Outlined.Lock,
                    contentDescription = stringResource(R.string.premium_section_title),
                    tint = MaterialTheme.colorScheme.onSurfaceVariant,
                    modifier = Modifier.size(20.dp),
                )
                Icon(
                    Icons.Default.ChevronRight,
                    contentDescription = null,
                    tint = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
        }
    }
}

/** The subscription state and the one thing to do about it, on the Premium look. */
@Composable
private fun CompactPremiumCard(
    access: DriverHubAccess,
    onOpenPremium: () -> Unit,
    onSignIn: () -> Unit,
    onRetry: () -> Unit,
) {
    val status: Int
    val body: Int?
    val action: Int
    val onAction: () -> Unit
    when (access) {
        DriverHubAccess.SIGNED_OUT -> {
            status = R.string.driver_hub_status_signed_out_title
            body = R.string.driver_hub_status_signed_out_body
            action = R.string.driver_hub_sign_in
            onAction = onSignIn
        }
        DriverHubAccess.OFFLINE -> {
            status = R.string.driver_hub_status_offline_title
            body = R.string.driver_hub_status_offline_body
            action = R.string.driver_hub_retry
            onAction = onRetry
        }
        DriverHubAccess.UNAVAILABLE -> {
            status = R.string.driver_hub_status_unavailable_title
            body = R.string.driver_hub_status_unavailable_body
            action = R.string.driver_hub_retry
            onAction = onRetry
        }
        DriverHubAccess.LAPSED, DriverHubAccess.VERIFIED -> {
            status = R.string.driver_hub_status_lapsed_title
            body = null
            action = R.string.driver_hub_open_premium
            onAction = onOpenPremium
        }
    }
    Card(
        onClick = onAction,
        modifier = Modifier.fillMaxWidth().semantics { role = Role.Button },
        shape = MaterialTheme.shapes.large,
        border = BorderStroke(1.dp, PremiumHeroBorder),
        colors = CardDefaults.cardColors(containerColor = PremiumHeroBgStart, contentColor = Color.White),
    ) {
        Column(
            Modifier.fillMaxWidth().premiumHeroBackground().padding(AbastevoSpacing.lg),
            verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.md),
        ) {
            Row(horizontalArrangement = Arrangement.spacedBy(AbastevoSpacing.sm)) {
                Column(Modifier.weight(1f)) {
                    Text(
                        premiumBrandTitle(),
                        modifier = Modifier.semantics { heading() },
                        style = MaterialTheme.typography.headlineSmall,
                        fontWeight = FontWeight.ExtraBold,
                    )
                    Text(stringResource(status), style = MaterialTheme.typography.bodyMedium, color = PremiumHeroSubtitle)
                }
                Image(
                    painter = painterResource(R.drawable.ic_premium_crown_3d),
                    contentDescription = null,
                    modifier = Modifier.size(58.dp),
                )
            }
            Text(
                stringResource(R.string.driver_hub_premium_vehicles),
                style = MaterialTheme.typography.titleMedium,
                fontWeight = FontWeight.Bold,
            )
            body?.let {
                Text(stringResource(it), style = MaterialTheme.typography.bodySmall, color = PremiumHeroSubtitle)
            }
            Row(
                Modifier.heightIn(min = 32.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(AbastevoSpacing.sm),
            ) {
                Text(
                    stringResource(action),
                    style = MaterialTheme.typography.titleSmall,
                    fontWeight = FontWeight.Bold,
                    color = PremiumHeroAccent,
                )
                Icon(
                    Icons.AutoMirrored.Filled.ArrowForward,
                    contentDescription = null,
                    tint = PremiumHeroAccent,
                    modifier = Modifier.size(20.dp),
                )
            }
        }
    }
}

@Composable
private fun StarterNotes() {
    Row(
        Modifier.padding(horizontal = AbastevoSpacing.xs),
        horizontalArrangement = Arrangement.spacedBy(AbastevoSpacing.md),
    ) {
        val muted = MaterialTheme.colorScheme.onSurfaceVariant
        Icon(Icons.Outlined.Info, contentDescription = null, tint = muted, modifier = Modifier.size(20.dp))
        Column(verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.xs)) {
            Text(stringResource(R.string.driver_hub_retained_note), style = MaterialTheme.typography.bodySmall, color = muted)
            Text(stringResource(R.string.driver_hub_no_reputation), style = MaterialTheme.typography.bodySmall, color = muted)
        }
    }
}

/** The page while the garage and the subscription load, in the shape of the hub: card, row, Premium, notes. */
@Composable
internal fun DriverHubSkeleton(modifier: Modifier = Modifier) {
    val surface = MaterialTheme.colorScheme.surface
    SkeletonGroup(modifier) {
        Card(
            modifier = Modifier.fillMaxWidth(),
            shape = MaterialTheme.shapes.large,
            colors = CardDefaults.cardColors(containerColor = surface),
            border = AnpContainerDefaults.borderStroke(surface),
        ) {
            Column(
                Modifier.padding(AbastevoSpacing.lg),
                verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.lg),
            ) {
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(AbastevoSpacing.md),
                ) {
                    Column(Modifier.weight(1f)) {
                        SkeletonText(MaterialTheme.typography.titleLarge, 140.dp)
                        SkeletonText(MaterialTheme.typography.titleLarge, 100.dp)
                        SkeletonText(MaterialTheme.typography.bodyMedium, 150.dp)
                        SkeletonText(MaterialTheme.typography.bodyMedium, 120.dp)
                    }
                    SkeletonCard(Modifier.width(140.dp), height = 72.dp)
                }
                SkeletonButton()
            }
        }
        SkeletonText(MaterialTheme.typography.titleMedium, 80.dp)
        Card(
            modifier = Modifier.fillMaxWidth(),
            shape = MaterialTheme.shapes.medium,
            colors = CardDefaults.cardColors(containerColor = surface),
            border = AnpContainerDefaults.borderStroke(surface),
        ) {
            Row(
                Modifier.padding(AbastevoSpacing.lg),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(AbastevoSpacing.md),
            ) {
                SkeletonCard(Modifier.width(48.dp), height = 48.dp)
                Column(Modifier.weight(1f)) {
                    SkeletonText(MaterialTheme.typography.titleMedium, 160.dp)
                    SkeletonText(MaterialTheme.typography.bodySmall, 200.dp)
                }
            }
        }
        Card(
            modifier = Modifier.fillMaxWidth(),
            shape = MaterialTheme.shapes.large,
            colors = CardDefaults.cardColors(containerColor = surface),
            border = AnpContainerDefaults.borderStroke(surface),
        ) {
            Column(
                Modifier.padding(AbastevoSpacing.lg),
                verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.md),
            ) {
                Row(horizontalArrangement = Arrangement.spacedBy(AbastevoSpacing.md)) {
                    Column(Modifier.weight(1f)) {
                        SkeletonText(MaterialTheme.typography.headlineSmall, 190.dp)
                        SkeletonText(MaterialTheme.typography.bodyMedium, 130.dp)
                    }
                    SkeletonCard(Modifier.width(52.dp), height = 52.dp)
                }
                SkeletonText(MaterialTheme.typography.titleMedium, 240.dp)
                SkeletonText(MaterialTheme.typography.titleSmall, 160.dp)
            }
        }
        SkeletonLine(height = 12.dp)
        SkeletonLine(width = 220.dp, height = 12.dp)
    }
}

private const val MIN_SIDE_BY_SIDE_DP = 360
private const val LARGE_TEXT_SCALE = 1.3f
