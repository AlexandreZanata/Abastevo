package com.anpfuel.app.ui.roadcost

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowForward
import androidx.compose.material.icons.outlined.AccountBalanceWallet
import androidx.compose.material.icons.outlined.BookmarkBorder
import androidx.compose.material.icons.outlined.LocalGasStation
import androidx.compose.material.icons.outlined.Route
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.LineBreak
import androidx.compose.ui.unit.dp
import com.anpfuel.app.R
import com.anpfuel.app.ui.components.SkeletonButton
import com.anpfuel.app.ui.components.SkeletonCard
import com.anpfuel.app.ui.components.SkeletonGroup
import com.anpfuel.app.ui.components.SkeletonText
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.OutlinedButton
import com.anpfuel.app.ui.premium.PremiumHeroAccent
import com.anpfuel.app.ui.premium.PremiumHeroBenefitRow
import com.anpfuel.app.ui.premium.PremiumHeroBgStart
import com.anpfuel.app.ui.premium.PremiumHeroBorder
import com.anpfuel.app.ui.premium.PremiumHeroBrandRow
import com.anpfuel.app.ui.premium.PremiumHeroDivider
import com.anpfuel.app.ui.premium.PremiumHeroNote
import com.anpfuel.app.ui.premium.PremiumHeroOnAccent
import com.anpfuel.app.ui.premium.PremiumHeroPriceSuffix
import com.anpfuel.app.ui.premium.PremiumHeroSubtitle
import com.anpfuel.app.ui.premium.PremiumTeaser
import com.anpfuel.app.ui.premium.premiumHeroBackground
import com.anpfuel.app.ui.premium.premiumPlanPriceSuffix
import com.anpfuel.app.ui.premium.premiumTeaserActionRes
import com.anpfuel.app.ui.premium.premiumTeaserLine
import com.anpfuel.app.ui.theme.AbastevoSpacing
import com.anpfuel.app.ui.theme.AnpContainerDefaults

/** Why the calculator is closed and the one way in; the free toll total of a route is never touched. */
@Composable
internal fun TripLockedContent(ui: TripCalculatorUi, actions: TripCalculatorActions) {
    TripPremiumCard(ui, actions)
    FreeTollsCard()
}

@Composable
private fun TripPremiumCard(ui: TripCalculatorUi, actions: TripCalculatorActions) {
    Card(
        modifier = Modifier.fillMaxWidth().testTag("trip-access"),
        shape = MaterialTheme.shapes.large,
        border = BorderStroke(1.dp, PremiumHeroBorder),
        colors = CardDefaults.cardColors(containerColor = PremiumHeroBgStart, contentColor = Color.White),
    ) {
        Column(
            Modifier.fillMaxWidth().premiumHeroBackground().padding(AbastevoSpacing.lg),
            verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.lg),
        ) {
            PremiumHeroBrandRow()
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text(
                    stringResource(R.string.road_locked_title),
                    modifier = Modifier.weight(1f).semantics { heading() },
                    style = MaterialTheme.typography.headlineLarge.copy(lineBreak = LineBreak.Heading),
                    fontWeight = FontWeight.Bold,
                )
                // With large text the title needs the whole width.
                if (LocalConfiguration.current.fontScale <= LARGE_TEXT) RouteDrawing(Modifier.size(88.dp, 76.dp))
            }
            Column(verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.md)) {
                PremiumHeroBenefitRow(
                    Icons.Outlined.LocalGasStation,
                    stringResource(R.string.road_benefit_fuel_tolls_title),
                    stringResource(R.string.road_benefit_fuel_tolls_body),
                )
                PremiumHeroBenefitRow(
                    Icons.Outlined.AccountBalanceWallet,
                    stringResource(R.string.road_benefit_extras_title),
                    stringResource(R.string.road_benefit_extras_body),
                )
                PremiumHeroBenefitRow(
                    Icons.Outlined.BookmarkBorder,
                    stringResource(R.string.road_benefit_saved_title),
                    stringResource(R.string.road_benefit_saved_body),
                )
            }
            HorizontalDivider(color = PremiumHeroDivider)
            if (ui.access == TripAccess.OFFLINE) {
                Text(stringResource(R.string.road_access_offline), style = MaterialTheme.typography.bodyMedium)
                MintButton(actions.onRetryAccess, Modifier.fillMaxWidth()) {
                    Text(stringResource(R.string.driver_hub_retry))
                }
            } else {
                ui.teaser?.let { TripPrice(it) }
                MintButton(actions.onOpenPremium, Modifier.fillMaxWidth().testTag("trip-open-premium")) {
                    Text(stringResource(premiumTeaserActionRes(ui.teaser)))
                    Spacer(Modifier.width(AbastevoSpacing.sm))
                    Icon(Icons.AutoMirrored.Filled.ArrowForward, contentDescription = null, modifier = Modifier.size(20.dp))
                }
                if (ui.access == TripAccess.SIGNED_OUT) {
                    Text(
                        stringResource(R.string.road_signed_out),
                        style = MaterialTheme.typography.bodySmall,
                        color = PremiumHeroNote,
                    )
                    OutlinedButton(
                        onClick = actions.onSignIn,
                        modifier = Modifier.fillMaxWidth().testTag("trip-sign-in"),
                        colors = ButtonDefaults.outlinedButtonColors(contentColor = Color.White),
                        border = BorderStroke(1.5.dp, Color.White.copy(alpha = 0.6f)),
                    ) {
                        Text(stringResource(R.string.driver_hub_sign_in))
                    }
                }
            }
        }
    }
}

/** The store's own price (B-BR-STORE-15), with the free month and renewal terms when it has one. */
@Composable
private fun TripPrice(teaser: PremiumTeaser) {
    val suffix = premiumPlanPriceSuffix(teaser.billingPeriod)
    val period = suffix.count?.let { stringResource(suffix.res, it) } ?: stringResource(suffix.res)
    Column {
        Row(horizontalArrangement = Arrangement.spacedBy(AbastevoSpacing.sm)) {
            Text(
                teaser.formattedPrice,
                modifier = Modifier.alignByBaseline(),
                style = MaterialTheme.typography.headlineLarge,
                fontWeight = FontWeight.ExtraBold,
            )
            Text(
                period,
                modifier = Modifier.alignByBaseline(),
                style = MaterialTheme.typography.titleMedium,
                color = PremiumHeroPriceSuffix,
            )
        }
        if (teaser.freeMonth) {
            Text(premiumTeaserLine(teaser), style = MaterialTheme.typography.bodySmall, color = PremiumHeroSubtitle)
        }
    }
}

@Composable
private fun MintButton(onClick: () -> Unit, modifier: Modifier, content: @Composable () -> Unit) {
    Button(
        onClick = onClick,
        modifier = modifier,
        colors = ButtonDefaults.buttonColors(containerColor = PremiumHeroAccent, contentColor = PremiumHeroOnAccent),
    ) { content() }
}

/** A road from one place to another, drawn in the card's accent. */
@Composable
private fun RouteDrawing(modifier: Modifier) {
    Canvas(modifier) {
        val w = size.width
        val h = size.height
        val start = Offset(w * 0.14f, h * 0.14f)
        val end = Offset(w * 0.86f, h * 0.86f)
        drawPath(
            Path().apply {
                moveTo(start.x, start.y)
                cubicTo(w * 0.22f, h * 0.60f, w * 0.52f, h * 0.30f, w * 0.64f, h * 0.48f)
                cubicTo(w * 0.72f, h * 0.60f, w * 0.68f, h * 0.84f, end.x, end.y)
            },
            PremiumHeroAccent,
            style = Stroke(width = 2.dp.toPx(), cap = StrokeCap.Round),
        )
        drawCircle(PremiumHeroAccent, radius = 5.dp.toPx(), center = start)
        drawCircle(PremiumHeroAccent, radius = 5.dp.toPx(), center = end)
    }
}

@Composable
private fun FreeTollsCard() {
    val surface = MaterialTheme.colorScheme.surface
    Card(
        modifier = Modifier.fillMaxWidth(),
        shape = MaterialTheme.shapes.medium,
        colors = CardDefaults.cardColors(containerColor = surface),
        border = AnpContainerDefaults.borderStroke(surface),
    ) {
        Row(
            Modifier.padding(AbastevoSpacing.lg),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(AbastevoSpacing.lg),
        ) {
            Box(
                Modifier.size(56.dp).background(MaterialTheme.colorScheme.secondaryContainer, MaterialTheme.shapes.small),
                contentAlignment = Alignment.Center,
            ) {
                Icon(
                    Icons.Outlined.Route,
                    contentDescription = null,
                    tint = MaterialTheme.colorScheme.onSecondaryContainer,
                    modifier = Modifier.size(30.dp),
                )
            }
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.xs)) {
                Text(
                    stringResource(R.string.road_free_tolls_title),
                    modifier = Modifier.semantics { heading() },
                    style = MaterialTheme.typography.titleMedium,
                    fontWeight = FontWeight.Bold,
                )
                Text(
                    stringResource(R.string.road_free_tolls_body),
                    style = MaterialTheme.typography.bodyMedium,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
        }
    }
}

/** While access is checked: the shape of the page, a title, three rows, a button and a second card. */
@Composable
internal fun TripCalculatorSkeleton(modifier: Modifier = Modifier) {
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
                Column {
                    SkeletonText(MaterialTheme.typography.headlineLarge, 220.dp)
                    SkeletonText(MaterialTheme.typography.headlineLarge, 160.dp)
                }
                repeat(3) {
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(AbastevoSpacing.md),
                    ) {
                        SkeletonCard(Modifier.width(40.dp), height = 40.dp)
                        Column {
                            SkeletonText(MaterialTheme.typography.titleMedium, 140.dp)
                            SkeletonText(MaterialTheme.typography.bodySmall, 220.dp)
                        }
                    }
                }
                SkeletonButton()
            }
        }
        Card(
            modifier = Modifier.fillMaxWidth(),
            shape = MaterialTheme.shapes.medium,
            colors = CardDefaults.cardColors(containerColor = surface),
            border = AnpContainerDefaults.borderStroke(surface),
        ) {
            Row(
                Modifier.padding(AbastevoSpacing.lg),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(AbastevoSpacing.lg),
            ) {
                SkeletonCard(Modifier.width(56.dp), height = 56.dp)
                Column {
                    SkeletonText(MaterialTheme.typography.titleMedium, 160.dp)
                    SkeletonText(MaterialTheme.typography.bodyMedium, 220.dp)
                    SkeletonText(MaterialTheme.typography.bodyMedium, 180.dp)
                }
            }
        }
    }
}
