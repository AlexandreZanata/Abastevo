package com.anpfuel.app.ui.home

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.automirrored.outlined.HelpOutline
import androidx.compose.material.icons.filled.Cancel
import androidx.compose.material.icons.filled.CheckCircle
import androidx.compose.material.icons.filled.Info
import androidx.compose.material.icons.filled.KeyboardArrowDown
import androidx.compose.material.icons.filled.KeyboardArrowUp
import androidx.compose.material.icons.filled.RemoveCircle
import androidx.compose.material.icons.outlined.DirectionsCar
import androidx.compose.material.icons.outlined.LocalGasStation
import androidx.compose.material.icons.outlined.LocationOn
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material3.Text
import androidx.compose.material3.VerticalDivider
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawWithCache
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.anpfuel.app.R
import com.anpfuel.app.mapper.FuelProductI18n
import com.anpfuel.app.mapper.PriceFormatter
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.ModalBottomSheet
import com.anpfuel.app.ui.model.TankFillCostEstimateUiModel
import com.anpfuel.domain.rule.DetourResult
import com.anpfuel.domain.rule.DetourSavings
import com.anpfuel.domain.rule.EthanolParityPosition
import com.anpfuel.domain.valueobject.PriceAmount
import java.math.BigDecimal
import java.util.Locale
import kotlinx.coroutines.launch

internal enum class DetourOutcome {
    POSITIVE,
    NEGATIVE,
    NEUTRAL,
    INCOMPLETE,
}

internal fun detourOutcome(result: DetourResult?): DetourOutcome = when {
    result == null -> DetourOutcome.INCOMPLETE
    result.net > 0 -> DetourOutcome.POSITIVE
    result.net < 0 -> DetourOutcome.NEGATIVE
    else -> DetourOutcome.NEUTRAL
}

private data class DetourHeroTheme(
    val bgStart: Color,
    val bgMid: Color,
    val bgEnd: Color,
    val border: Color,
    val accent: Color,
    val icon: ImageVector,
    val titleRes: Int,
)

private fun heroThemeFor(outcome: DetourOutcome): DetourHeroTheme = when (outcome) {
    DetourOutcome.POSITIVE -> DetourHeroTheme(
        bgStart = Color(0xFF080D0B),
        bgMid = Color(0xFF061810),
        bgEnd = Color(0xFF022A19),
        border = Color(0xFF1A382A),
        accent = Color(0xFF51F898),
        icon = Icons.Filled.CheckCircle,
        titleRes = R.string.detour_status_positive,
    )
    DetourOutcome.NEGATIVE -> DetourHeroTheme(
        bgStart = Color(0xFF0D0909),
        bgMid = Color(0xFF1E0B0D),
        bgEnd = Color(0xFF310B10),
        border = Color(0xFF441D21),
        accent = Color(0xFFFF6B6B),
        icon = Icons.Filled.Cancel,
        titleRes = R.string.detour_status_negative,
    )
    DetourOutcome.NEUTRAL -> DetourHeroTheme(
        bgStart = Color(0xFF0D0B07),
        bgMid = Color(0xFF1E190A),
        bgEnd = Color(0xFF2E2408),
        border = Color(0xFF433716),
        accent = Color(0xFFFACC15),
        icon = Icons.Filled.RemoveCircle,
        titleRes = R.string.detour_status_neutral,
    )
    DetourOutcome.INCOMPLETE -> DetourHeroTheme(
        bgStart = Color(0xFF0D0E0F),
        bgMid = Color(0xFF16181A),
        bgEnd = Color(0xFF1F2326),
        border = Color(0xFF2F3438),
        accent = Color(0xFFB8C0C4),
        icon = Icons.Filled.Info,
        titleRes = R.string.detour_status_incomplete,
    )
}

private val DetourCtaBg = Color(0xFF51F898)
private val DetourCtaFg = Color(0xFF071A10)
private val DetourHeroLabel = Color(0xFFBDC6C2)
private val DetourHeroDivider = Color.White.copy(alpha = 0.14f)

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun SavingsSheet(
    savings: HomeSavingsUiModel,
    vehicles: List<TankFillCostEstimateUiModel>,
    onViewStations: (() -> Unit)? = null,
    dismiss: () -> Unit,
) {
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)
    ModalBottomSheet(
        onDismissRequest = dismiss,
        sheetState = sheetState,
        dragHandle = null,
        containerColor = MaterialTheme.colorScheme.background,
    ) {
        SavingsSheetContent(
            savings = savings,
            vehicles = vehicles,
            onViewStations = onViewStations?.let { action ->
                {
                    dismiss()
                    action()
                }
            },
            onClose = dismiss,
        )
    }
}

@Composable
internal fun SavingsSheetContent(
    savings: HomeSavingsUiModel,
    vehicles: List<TankFillCostEstimateUiModel>,
    onViewStations: (() -> Unit)?,
    onClose: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val scrollState = rememberScrollState()
    val scope = rememberCoroutineScope()
    var near by rememberSaveable { mutableStateOf(savings.averageInput) }
    var other by rememberSaveable { mutableStateOf(savings.lowestInput) }
    var litres by rememberSaveable { mutableStateOf(savings.litres.toString()) }
    var kmPerLitre by rememberSaveable { mutableStateOf("") }
    var extra by rememberSaveable { mutableStateOf("") }
    var showExplanation by rememberSaveable { mutableStateOf(false) }

    val matchingVehicles = remember(vehicles, savings.fuelProduct) {
        vehicles.filter { it.fuelProduct == savings.fuelProduct }
    }
    var selectedVehicleIndex by rememberSaveable { mutableIntStateOf(0) }
    val activeVehicle = matchingVehicles.getOrNull(selectedVehicleIndex.coerceIn(0, (matchingVehicles.size - 1).coerceAtLeast(0)))

    val result = DetourSavings.compare(near, other, litres, kmPerLitre, extra)

    Column(
        modifier = modifier
            .fillMaxWidth()
            .navigationBarsPadding()
            .imePadding()
            .verticalScroll(scrollState)
            .padding(horizontal = 16.dp, vertical = 12.dp),
        verticalArrangement = Arrangement.spacedBy(14.dp),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(4.dp),
        ) {
            IconButton(onClick = onClose) {
                Icon(
                    imageVector = Icons.AutoMirrored.Filled.ArrowBack,
                    contentDescription = stringResource(R.string.feed_close),
                )
            }
            Text(
                text = stringResource(R.string.detour_title),
                modifier = Modifier.weight(1f).semantics { heading() },
                style = MaterialTheme.typography.titleLarge,
                color = MaterialTheme.colorScheme.onBackground,
            )
            IconButton(
                onClick = {
                    showExplanation = true
                    scope.launch { scrollState.animateScrollTo(scrollState.maxValue) }
                },
            ) {
                Icon(
                    imageVector = Icons.AutoMirrored.Outlined.HelpOutline,
                    contentDescription = stringResource(R.string.detour_help),
                    tint = MaterialTheme.colorScheme.onBackground,
                )
            }
        }

        DetourResultHeroCard(result = result)

        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Icon(
                imageVector = Icons.Outlined.LocalGasStation,
                contentDescription = null,
                modifier = Modifier.size(20.dp),
                tint = MaterialTheme.colorScheme.onBackground,
            )
            Text(
                text = stringResource(FuelProductI18n.toStringRes(savings.fuelProduct)),
                modifier = Modifier.weight(1f),
                style = MaterialTheme.typography.titleMedium.copy(fontWeight = FontWeight.Bold),
                color = MaterialTheme.colorScheme.onBackground,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            Text(
                text = stringResource(R.string.detour_basis_short, savings.weekLabel),
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }

        Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            DetourInputField(
                displayLabel = R.string.detour_near_short,
                testTagLabel = R.string.detour_near,
                value = near,
                onValueChange = { near = it },
                modifier = Modifier.weight(1f),
                prefix = "R$",
                suffix = "/L",
            )
            DetourInputField(
                displayLabel = R.string.detour_other_short,
                testTagLabel = R.string.detour_other,
                value = other,
                onValueChange = { other = it },
                modifier = Modifier.weight(1f),
                prefix = "R$",
                suffix = "/L",
            )
        }

        HorizontalDivider(color = MaterialTheme.colorScheme.outlineVariant)

        if (activeVehicle != null) {
            DetourVehicleRow(
                vehicles = matchingVehicles,
                selected = activeVehicle,
                onSelect = { index, vehicle ->
                    selectedVehicleIndex = index
                    litres = vehicle.tankCapacityLiters.toString()
                },
            )
        }

        Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            DetourInputField(
                displayLabel = R.string.detour_volume_short,
                testTagLabel = R.string.detour_volume,
                value = litres,
                onValueChange = { litres = it },
                modifier = Modifier.weight(1f),
                suffix = "L",
            )
            DetourInputField(
                displayLabel = R.string.detour_consumption_short,
                testTagLabel = R.string.detour_consumption,
                value = kmPerLitre,
                onValueChange = { kmPerLitre = it },
                modifier = Modifier.weight(1f),
                suffix = "km/L",
            )
        }

        DetourInputField(
            displayLabel = R.string.detour_distance_short,
            testTagLabel = R.string.detour_distance,
            value = extra,
            onValueChange = { extra = it },
            modifier = Modifier.fillMaxWidth(),
            suffix = "km",
        )

        val ownParity = remember(savings.parityPrices, activeVehicle, vehicles) {
            OwnCarParityUiModel.from(savings.parityPrices, activeVehicle, vehicles)
        }
        if (ownParity != null) OwnCarParityCard(ownParity)

        HorizontalDivider(color = MaterialTheme.colorScheme.outlineVariant)

        Column(modifier = Modifier.fillMaxWidth()) {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .heightIn(min = 48.dp)
                    .clickable { showExplanation = !showExplanation }
                    .padding(vertical = 4.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Text(
                    text = stringResource(R.string.detour_how_it_works),
                    modifier = Modifier.weight(1f),
                    style = MaterialTheme.typography.titleMedium.copy(fontWeight = FontWeight.Bold),
                    color = MaterialTheme.colorScheme.onBackground,
                )
                Icon(
                    imageVector = if (showExplanation) Icons.Default.KeyboardArrowUp else Icons.Default.KeyboardArrowDown,
                    contentDescription = null,
                    tint = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
            AnimatedVisibility(visible = showExplanation) {
                Column(
                    modifier = Modifier.padding(top = 6.dp, bottom = 4.dp),
                    verticalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    Text(
                        text = stringResource(R.string.home_savings_detail, savings.lowestFormatted, savings.averageFormatted),
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                    Text(
                        text = stringResource(R.string.home_savings_source, savings.weekLabel),
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                    val percent = savings.ethanolPercent
                    val position = savings.ethanolPosition
                    if (ownParity == null && percent != null && position != null) {
                        Text(
                            text = stringResource(R.string.home_savings_ethanol_ratio, percent),
                            style = MaterialTheme.typography.titleSmall,
                            color = MaterialTheme.colorScheme.onBackground,
                        )
                        Text(
                            text = stringResource(
                                when (position) {
                                    EthanolParityPosition.BELOW -> R.string.home_savings_ethanol_below
                                    EthanolParityPosition.EVEN -> R.string.home_savings_ethanol_even
                                    EthanolParityPosition.ABOVE -> R.string.home_savings_ethanol_above
                                },
                            ),
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                        Text(
                            text = stringResource(
                                R.string.own_parity_general,
                                stringResource(R.string.vehicle_screen_title),
                            ),
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    }
                    Text(
                        text = stringResource(R.string.detour_hint),
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                    Text(
                        text = stringResource(R.string.detour_missing),
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
            }
        }

        Button(
            onClick = onViewStations ?: onClose,
            modifier = Modifier.fillMaxWidth().heightIn(min = 52.dp),
            shape = RoundedCornerShape(14.dp),
            colors = ButtonDefaults.buttonColors(
                containerColor = DetourCtaBg,
                contentColor = DetourCtaFg,
            ),
            elevation = ButtonDefaults.buttonElevation(defaultElevation = 0.dp, pressedElevation = 0.dp),
        ) {
            if (onViewStations != null) {
                Icon(
                    imageVector = Icons.Outlined.LocationOn,
                    contentDescription = null,
                    modifier = Modifier.size(20.dp),
                )
                Spacer(modifier = Modifier.width(8.dp))
                Text(
                    text = stringResource(R.string.detour_stations),
                    style = MaterialTheme.typography.titleMedium.copy(fontWeight = FontWeight.Bold),
                    textAlign = TextAlign.Center,
                )
            } else {
                Text(
                    text = stringResource(R.string.feed_close),
                    style = MaterialTheme.typography.titleMedium.copy(fontWeight = FontWeight.Bold),
                    textAlign = TextAlign.Center,
                )
            }
        }
    }
}

private fun Modifier.detourHeroBackground(theme: DetourHeroTheme): Modifier = drawWithCache {
    val w = size.width
    val h = size.height
    val gradient = Brush.linearGradient(
        0.0f to theme.bgStart,
        0.5f to theme.bgMid,
        1.0f to theme.bgEnd,
        start = Offset.Zero,
        end = Offset(w, h * 0.65f),
    )
    val contourColor = theme.accent.copy(alpha = 0.09f)
    val contours = listOf(
        Path().apply {
            moveTo(w * 0.67f, -h * 0.10f)
            cubicTo(w * 0.59f, h * 0.16f, w * 0.77f, h * 0.34f, w * 0.71f, h * 0.60f)
            cubicTo(w * 0.65f, h * 0.84f, w * 0.75f, h * 0.96f, w * 0.77f, h * 1.10f)
        },
        Path().apply {
            moveTo(w * 0.76f, -h * 0.08f)
            cubicTo(w * 0.69f, h * 0.14f, w * 0.85f, h * 0.30f, w * 0.80f, h * 0.54f)
            cubicTo(w * 0.75f, h * 0.76f, w * 0.86f, h * 0.90f, w * 0.95f, h * 1.08f)
        },
        Path().apply {
            moveTo(w * 0.85f, -h * 0.08f)
            cubicTo(w * 0.78f, h * 0.12f, w * 0.92f, h * 0.27f, w * 0.89f, h * 0.46f)
            cubicTo(w * 0.86f, h * 0.62f, w * 0.96f, h * 0.72f, w * 1.06f, h * 0.80f)
        },
        Path().apply {
            moveTo(w * 0.81f, h * 1.08f)
            cubicTo(w * 0.79f, h * 0.80f, w * 0.90f, h * 0.66f, w * 1.06f, h * 0.68f)
        },
    )
    val stroke = Stroke(width = 1.dp.toPx(), cap = StrokeCap.Round)
    onDrawBehind {
        drawRect(gradient)
        contours.forEach { path ->
            drawPath(path = path, color = contourColor, style = stroke)
        }
    }
}

@Composable
private fun DetourResultHeroCard(result: DetourResult?) {
    val outcome = detourOutcome(result)
    val theme = heroThemeFor(outcome)
    Card(
        modifier = Modifier.fillMaxWidth(),
        shape = MaterialTheme.shapes.large,
        border = BorderStroke(1.dp, theme.border),
        colors = CardDefaults.cardColors(containerColor = theme.bgStart, contentColor = Color.White),
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .detourHeroBackground(theme)
                .padding(horizontal = 16.dp, vertical = 14.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Icon(
                    imageVector = theme.icon,
                    contentDescription = null,
                    tint = theme.accent,
                    modifier = Modifier.size(22.dp),
                )
                Text(
                    text = stringResource(theme.titleRes),
                    style = MaterialTheme.typography.titleMedium.copy(fontWeight = FontWeight.Bold),
                    color = Color.White,
                )
            }
            if (result != null) {
                val amount = when (outcome) {
                    DetourOutcome.POSITIVE -> money(result.net)
                    DetourOutcome.NEGATIVE -> money(-result.net)
                    DetourOutcome.NEUTRAL -> money(0L)
                    DetourOutcome.INCOMPLETE -> ""
                }
                val suffix = stringResource(
                    when (outcome) {
                        DetourOutcome.POSITIVE -> R.string.detour_net_saving_suffix
                        DetourOutcome.NEGATIVE -> R.string.detour_net_loss_suffix
                        DetourOutcome.NEUTRAL, DetourOutcome.INCOMPLETE -> R.string.detour_net_tie_suffix
                    },
                )
                val fullText = "$amount $suffix"
                val ranges = savingsHeadlineRanges(fullText, amount)
                Text(
                    text = buildAnnotatedString {
                        append(fullText)
                        ranges.currencyPrefix?.let { range ->
                            addStyle(
                                SpanStyle(color = theme.accent, fontSize = 24.sp, fontWeight = FontWeight.Bold),
                                range.first,
                                range.last + 1,
                            )
                        }
                        ranges.numericAmount?.let { range ->
                            addStyle(
                                SpanStyle(color = theme.accent, fontSize = 32.sp, fontWeight = FontWeight.ExtraBold),
                                range.first,
                                range.last + 1,
                            )
                        }
                    },
                    modifier = Modifier.testTag("detour_result"),
                    style = MaterialTheme.typography.titleMedium.copy(
                        fontSize = 18.sp,
                        lineHeight = 36.sp,
                        fontWeight = FontWeight.Bold,
                    ),
                    color = Color.White,
                )
            } else {
                Text(
                    text = stringResource(R.string.detour_incomplete_hint),
                    style = MaterialTheme.typography.bodyMedium,
                    color = DetourHeroLabel,
                )
            }
            HorizontalDivider(color = DetourHeroDivider)
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                    Text(
                        text = stringResource(R.string.detour_gross_label),
                        style = MaterialTheme.typography.bodySmall,
                        color = DetourHeroLabel,
                    )
                    Text(
                        text = result?.let { money(it.gross) } ?: "—",
                        style = MaterialTheme.typography.titleLarge.copy(fontWeight = FontWeight.Bold),
                        color = Color.White,
                    )
                }
                VerticalDivider(modifier = Modifier.height(36.dp), color = DetourHeroDivider)
                Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                    Text(
                        text = stringResource(R.string.detour_fuel_cost_label),
                        style = MaterialTheme.typography.bodySmall,
                        color = DetourHeroLabel,
                    )
                    Text(
                        text = result?.let { money(it.fuel) } ?: "—",
                        style = MaterialTheme.typography.titleLarge.copy(fontWeight = FontWeight.Bold),
                        color = Color.White,
                    )
                }
            }
        }
    }
}

@Composable
private fun DetourVehicleRow(
    vehicles: List<TankFillCostEstimateUiModel>,
    selected: TankFillCostEstimateUiModel,
    onSelect: (Int, TankFillCostEstimateUiModel) -> Unit,
) {
    var expanded by remember { mutableStateOf(false) }
    Box(modifier = Modifier.fillMaxWidth()) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .heightIn(min = 40.dp)
                .clickable {
                    if (vehicles.size > 1) expanded = true else onSelect(0, selected)
                },
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Icon(
                imageVector = Icons.Outlined.DirectionsCar,
                contentDescription = null,
                modifier = Modifier.size(20.dp),
                tint = MaterialTheme.colorScheme.onBackground,
            )
            Text(
                text = buildAnnotatedString {
                    pushStyle(SpanStyle(fontWeight = FontWeight.Bold, color = MaterialTheme.colorScheme.onBackground))
                    append(selected.displayName)
                    pop()
                    append(" · ")
                    pushStyle(SpanStyle(color = MaterialTheme.colorScheme.onSurfaceVariant))
                    append("${selected.tankCapacityLiters} L")
                    pop()
                },
                style = MaterialTheme.typography.titleMedium,
            )
            if (vehicles.size > 1) {
                Icon(
                    imageVector = Icons.Default.KeyboardArrowDown,
                    contentDescription = null,
                    modifier = Modifier.size(20.dp),
                    tint = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
        }
        if (vehicles.size > 1) {
            DropdownMenu(expanded = expanded, onDismissRequest = { expanded = false }) {
                vehicles.forEachIndexed { index, vehicle ->
                    DropdownMenuItem(
                        text = { Text(stringResource(R.string.home_savings_overline, vehicle.displayName, vehicle.tankCapacityLiters)) },
                        onClick = {
                            expanded = false
                            onSelect(index, vehicle)
                        },
                    )
                }
            }
        }
    }
}

private fun money(cents: Long) =
    PriceFormatter.formatAmount(PriceAmount.of(BigDecimal.valueOf(cents, 2)), Locale.ROOT).orEmpty()

@Composable
private fun DetourInputField(
    displayLabel: Int,
    testTagLabel: Int,
    value: String,
    onValueChange: (String) -> Unit,
    modifier: Modifier = Modifier,
    prefix: String? = null,
    suffix: String? = null,
) {
    Column(modifier = modifier, verticalArrangement = Arrangement.spacedBy(4.dp)) {
        Text(
            text = stringResource(displayLabel),
            style = MaterialTheme.typography.bodySmall.copy(fontWeight = FontWeight.Medium),
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
        OutlinedTextField(
            value = value,
            onValueChange = onValueChange,
            modifier = Modifier.fillMaxWidth().testTag("detour_" + stringResource(testTagLabel)),
            singleLine = true,
            shape = RoundedCornerShape(12.dp),
            textStyle = MaterialTheme.typography.titleMedium.copy(fontWeight = FontWeight.Bold),
            prefix = prefix?.let { p ->
                {
                    Text(
                        text = "$p ",
                        style = MaterialTheme.typography.titleMedium.copy(fontWeight = FontWeight.Bold),
                        color = MaterialTheme.colorScheme.onSurface,
                    )
                }
            },
            suffix = suffix?.let { s ->
                {
                    Text(
                        text = s,
                        style = MaterialTheme.typography.bodyMedium,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
            },
            colors = OutlinedTextFieldDefaults.colors(
                focusedContainerColor = MaterialTheme.colorScheme.surface,
                unfocusedContainerColor = MaterialTheme.colorScheme.surface,
                focusedBorderColor = MaterialTheme.colorScheme.onBackground,
                unfocusedBorderColor = MaterialTheme.colorScheme.outlineVariant,
            ),
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Decimal),
        )
    }
}
