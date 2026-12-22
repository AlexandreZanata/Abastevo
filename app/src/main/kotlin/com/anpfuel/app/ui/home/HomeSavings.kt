package com.anpfuel.app.ui.home

import android.content.Intent
import androidx.compose.runtime.rememberCoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Share
import androidx.compose.material.icons.outlined.Calculate
import androidx.compose.material.icons.outlined.LocalGasStation
import androidx.compose.material.icons.outlined.LocationOn
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.FilledIconButton
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButtonDefaults
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawWithCache
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.tooling.preview.Preview
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.anpfuel.app.R
import com.anpfuel.app.mapper.FuelProductI18n
import com.anpfuel.app.mapper.PriceFormatter
import com.anpfuel.app.mapper.SurveyWeekFormatter
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.OutlinedButton
import com.anpfuel.app.ui.model.TankFillCostEstimateUiModel
import com.anpfuel.app.ui.theme.AnpFuelTheme
import com.anpfuel.domain.discovery.StationAddressFormatter
import com.anpfuel.domain.model.AveragePrice
import com.anpfuel.domain.rule.CitySavingsRule
import com.anpfuel.domain.rule.EthanolParityPosition
import com.anpfuel.domain.share.PublicWebLinks
import com.anpfuel.domain.valueobject.FuelProduct
import com.anpfuel.domain.valueobject.SurveyWeek
import com.anpfuel.domain.vehicleeconomy.ParityPrices
import java.util.Locale

/** Formatted view of [CitySavingsRule] for the displayed city and week. */
data class HomeSavingsUiModel(
    val fuelProduct: FuelProduct,
    val litres: Int,
    val amountFormatted: String,
    val lowestFormatted: String,
    val averageFormatted: String,
    val weekLabel: String,
    val ethanolPercent: Int? = null,
    val ethanolPosition: EthanolParityPosition? = null,
    val lowestInput: String = "",
    val averageInput: String = "",
    /** Same averages as [ethanolPercent], for a car with its own consumption. */
    val parityPrices: ParityPrices? = null,
)

internal object HomeSavingsUiMapper {
    fun toUiModel(prices: List<AveragePrice>, week: SurveyWeek, locale: Locale): HomeSavingsUiModel? {
        val saving = CitySavingsRule.saving(prices) ?: return null
        val parity = CitySavingsRule.ethanolParity(prices)
        return HomeSavingsUiModel(
            fuelProduct = saving.fuelProduct,
            litres = saving.litres,
            amountFormatted = PriceFormatter.formatAmount(saving.amount, locale) ?: return null,
            lowestFormatted = PriceFormatter.formatAmount(saving.lowest, locale) ?: return null,
            averageFormatted = PriceFormatter.formatAmount(saving.average, locale) ?: return null,
            lowestInput = saving.lowest.value.toPlainString().replace('.', ','),
            averageInput = saving.average.value.toPlainString().replace('.', ','),
            weekLabel = SurveyWeekFormatter.formatRangeCompact(week, locale),
            ethanolPercent = parity?.let { wholePercent(it.ratioTenths, it.position) },
            ethanolPosition = parity?.position,
            parityPrices = CitySavingsRule.parityPrices(prices),
        )
    }

    /** Never rounds 69.6% up or 70.4% down to the 70% the sentence compares with. */
    private fun wholePercent(tenths: Int, position: EthanolParityPosition): Int = when (position) {
        EthanolParityPosition.BELOW -> minOf((tenths + 5) / 10, 69)
        EthanolParityPosition.EVEN -> 70
        EthanolParityPosition.ABOVE -> maxOf((tenths + 5) / 10, 71)
    }
}

/** The same figures as the card, with their source, week and city page link, for a message the driver sends. */
@Composable
internal fun rememberHomeSavingsShare(savings: HomeSavingsUiModel, municipality: String?, uf: String?): () -> Unit {
    val context = LocalContext.current
    val text = stringResource(
        R.string.home_savings_share_text,
        stringResource(FuelProductI18n.toStringRes(savings.fuelProduct)),
        savingsCityLabel(municipality, uf),
        savings.lowestFormatted,
        savings.averageFormatted,
        savings.amountFormatted,
        savings.litres,
        savings.weekLabel,
        // B-BR-SHARE-01: the city price page, which also carries the Google Play button.
        PublicWebLinks.city(uf, municipality) ?: stringResource(R.string.app_share_url),
    )
    val scope = rememberCoroutineScope()
    val city = savingsCityLabel(municipality, uf)
    val fuel = stringResource(FuelProductI18n.toStringRes(savings.fuelProduct))
    val volume = stringResource(R.string.home_savings_overline, fuel, savings.litres)
    val amount = stringResource(R.string.home_savings_amount, savings.amountFormatted)
    val detail = stringResource(R.string.home_savings_detail, savings.lowestFormatted, savings.averageFormatted)
    val source = stringResource(R.string.home_savings_source, savings.weekLabel)
    val busy = androidx.compose.runtime.remember { mutableStateOf(false) }
    return {
        if (!busy.value) {
            busy.value = true
            scope.launch {
                try {
                    val send = withContext(Dispatchers.IO) {
                        SurveyShare.create(context, text, city, volume, amount, detail, source)
                    }
                    context.startActivity(Intent.createChooser(send, null))
                } finally {
                    busy.value = false
                }
            }
        }
    }
}

/** ANP names cities in capitals; a message reads "São Paulo, SP". */
internal fun savingsCityLabel(municipality: String?, uf: String?): String =
    listOfNotNull(StationAddressFormatter.format(mapOf("city" to municipality.orEmpty())).ifEmpty { null }, uf)
        .joinToString(", ")

private val SavingsCardBgStart = Color(0xFF0A0D0C)
private val SavingsCardBgMid = Color(0xFF071711)
private val SavingsCardBgEnd = Color(0xFF022A19)
private val SavingsCardBorder = Color(0xFF1A382A)
private val SavingsAccent = Color(0xFF51F898)
private val SavingsOnAccent = Color(0xFF071A10)
private val SavingsOverline = Color(0xFFF2F6F4)
private val SavingsSubtitle = Color(0xFFB3C0BA)
private val SavingsShareFill = Color.White.copy(alpha = 0.17f)
private val SavingsSecondaryFill = Color(0xFF151C1A)
private val SavingsSecondaryBorder = Color.White.copy(alpha = 0.26f)
private val SavingsContourColor = SavingsAccent.copy(alpha = 0.08f)

internal data class SavingsHeadlineRanges(
    val currencyPrefix: IntRange? = null,
    val numericAmount: IntRange? = null,
)

/** Splits the formatted headline so the currency prefix and digits of [amountFormatted] stay accent-colored in any locale. */
internal fun savingsHeadlineRanges(headline: String, amountFormatted: String): SavingsHeadlineRanges {
    if (amountFormatted.isEmpty()) return SavingsHeadlineRanges()
    val start = headline.indexOf(amountFormatted)
    if (start < 0) return SavingsHeadlineRanges()
    val digitOffset = amountFormatted.indexOfFirst { it.isDigit() }
    return if (digitOffset > 0) {
        SavingsHeadlineRanges(
            currencyPrefix = start until (start + digitOffset),
            numericAmount = (start + digitOffset) until (start + amountFormatted.length),
        )
    } else {
        SavingsHeadlineRanges(numericAmount = start until (start + amountFormatted.length))
    }
}

private fun buildSavingsHeadline(headline: String, amountFormatted: String): AnnotatedString {
    val ranges = savingsHeadlineRanges(headline, amountFormatted)
    return buildAnnotatedString {
        append(headline)
        ranges.currencyPrefix?.let { range ->
            addStyle(
                SpanStyle(color = SavingsAccent, fontSize = 21.sp, fontWeight = FontWeight.Bold),
                range.first,
                range.last + 1,
            )
        }
        ranges.numericAmount?.let { range ->
            addStyle(
                SpanStyle(color = SavingsAccent, fontSize = 28.sp, fontWeight = FontWeight.ExtraBold),
                range.first,
                range.last + 1,
            )
        }
    }
}

/** Subtle emerald gradient and topographic contour curves framing the right side of the card. */
private fun Modifier.savingsHeroBackground(): Modifier = drawWithCache {
    val w = size.width
    val h = size.height
    val gradient = Brush.linearGradient(
        0.0f to SavingsCardBgStart,
        0.48f to SavingsCardBgMid,
        1.0f to SavingsCardBgEnd,
        start = Offset.Zero,
        end = Offset(w, h * 0.65f),
    )
    val contours = listOf(
        Path().apply {
            moveTo(w * 0.67f, -h * 0.10f)
            cubicTo(w * 0.59f, h * 0.16f, w * 0.77f, h * 0.34f, w * 0.71f, h * 0.60f)
            cubicTo(w * 0.65f, h * 0.84f, w * 0.75f, h * 0.96f, w * 0.77f, h * 1.10f)
        },
        Path().apply {
            moveTo(w * 0.75f, -h * 0.08f)
            cubicTo(w * 0.68f, h * 0.14f, w * 0.84f, h * 0.30f, w * 0.79f, h * 0.54f)
            cubicTo(w * 0.74f, h * 0.76f, w * 0.86f, h * 0.90f, w * 0.95f, h * 1.08f)
        },
        Path().apply {
            moveTo(w * 0.83f, -h * 0.08f)
            cubicTo(w * 0.76f, h * 0.12f, w * 0.90f, h * 0.27f, w * 0.87f, h * 0.46f)
            cubicTo(w * 0.84f, h * 0.62f, w * 0.96f, h * 0.72f, w * 1.06f, h * 0.80f)
        },
        Path().apply {
            moveTo(w * 0.91f, -h * 0.08f)
            cubicTo(w * 0.85f, h * 0.12f, w * 0.95f, h * 0.24f, w * 1.06f, h * 0.34f)
        },
        Path().apply {
            moveTo(w * 0.81f, h * 1.08f)
            cubicTo(w * 0.79f, h * 0.80f, w * 0.90f, h * 0.66f, w * 1.06f, h * 0.68f)
        },
        Path().apply {
            moveTo(w * 0.87f, h * 1.08f)
            cubicTo(w * 0.86f, h * 0.86f, w * 0.94f, h * 0.76f, w * 1.06f, h * 0.78f)
        },
    )
    val stroke = Stroke(width = 1.dp.toPx(), cap = StrokeCap.Round)
    onDrawBehind {
        drawRect(gradient)
        contours.forEach { path ->
            drawPath(path = path, color = SavingsContourColor, style = stroke)
        }
    }
}

/** First answer of Explorar: what choosing the station changes, before any account or vehicle. */
@Composable
internal fun HomeSavingsCard(
    savings: HomeSavingsUiModel,
    onViewStations: () -> Unit,
    onShare: () -> Unit,
    vehicles: List<TankFillCostEstimateUiModel> = emptyList(),
    city: String? = null,
) {
    val showComparison = rememberSaveable(city, savings) { mutableStateOf(false) }
    if (showComparison.value) {
        key(city, savings) {
            SavingsSheet(
                savings = savings,
                vehicles = vehicles,
                onViewStations = onViewStations,
                dismiss = { showComparison.value = false },
            )
        }
    }
    Card(
        modifier = Modifier.fillMaxWidth().testTag("home_savings"),
        shape = MaterialTheme.shapes.large,
        border = BorderStroke(1.dp, SavingsCardBorder),
        colors = CardDefaults.cardColors(containerColor = SavingsCardBgStart, contentColor = Color.White),
    ) {
        Box(modifier = Modifier.fillMaxWidth().savingsHeroBackground()) {
            Column(
                modifier = Modifier.padding(horizontal = 14.dp, vertical = 12.dp),
                verticalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                Row(
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    verticalAlignment = Alignment.Top,
                ) {
                    Column(
                        modifier = Modifier.weight(1f).semantics(mergeDescendants = true) {},
                        verticalArrangement = Arrangement.spacedBy(2.dp),
                    ) {
                        Row(
                            horizontalArrangement = Arrangement.spacedBy(6.dp),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Icon(
                                imageVector = Icons.Outlined.LocalGasStation,
                                contentDescription = null,
                                modifier = Modifier.size(18.dp),
                                tint = SavingsAccent,
                            )
                            Text(
                                stringResource(
                                    R.string.home_savings_overline,
                                    stringResource(FuelProductI18n.toStringRes(savings.fuelProduct)),
                                    savings.litres,
                                ),
                                style = MaterialTheme.typography.titleSmall,
                                color = SavingsOverline,
                            )
                        }
                        val headlineText = stringResource(R.string.home_savings_amount, savings.amountFormatted)
                        Text(
                            text = buildSavingsHeadline(headlineText, savings.amountFormatted),
                            style = MaterialTheme.typography.headlineSmall.copy(
                                fontSize = 21.sp,
                                lineHeight = 32.sp,
                                fontWeight = FontWeight.Bold,
                            ),
                            color = Color.White,
                        )
                    }
                    FilledIconButton(
                        onClick = onShare,
                        modifier = Modifier.size(48.dp).testTag("home_savings_share"),
                        colors = IconButtonDefaults.filledIconButtonColors(
                            containerColor = SavingsShareFill,
                            contentColor = Color.White,
                        ),
                    ) {
                        Icon(Icons.Default.Share, stringResource(R.string.home_savings_share), Modifier.size(20.dp))
                    }
                }
                Text(
                    stringResource(R.string.detour_basis, savings.weekLabel),
                    style = MaterialTheme.typography.bodySmall,
                    color = SavingsSubtitle,
                )
                Spacer(modifier = Modifier.height(6.dp))
                Row(
                    modifier = Modifier.fillMaxWidth().height(IntrinsicSize.Min),
                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    val padding = PaddingValues(horizontal = 8.dp, vertical = 8.dp)
                    Button(
                        onClick = onViewStations,
                        modifier = Modifier.weight(1f).fillMaxHeight(),
                        colors = ButtonDefaults.buttonColors(
                            containerColor = SavingsAccent,
                            contentColor = SavingsOnAccent,
                        ),
                        elevation = ButtonDefaults.buttonElevation(defaultElevation = 0.dp, pressedElevation = 0.dp),
                        contentPadding = padding,
                    ) {
                        Icon(
                            imageVector = Icons.Outlined.LocationOn,
                            contentDescription = null,
                            modifier = Modifier.size(18.dp),
                        )
                        Spacer(modifier = Modifier.width(6.dp))
                        Text(
                            stringResource(R.string.detour_stations),
                            fontWeight = FontWeight.Bold,
                            textAlign = TextAlign.Center,
                        )
                    }
                    OutlinedButton(
                        onClick = { showComparison.value = true },
                        modifier = Modifier.weight(1f).fillMaxHeight().testTag("home_simulate"),
                        colors = ButtonDefaults.outlinedButtonColors(
                            containerColor = SavingsSecondaryFill,
                            contentColor = Color.White,
                        ),
                        border = BorderStroke(1.dp, SavingsSecondaryBorder),
                        contentPadding = padding,
                    ) {
                        Icon(
                            imageVector = Icons.Outlined.Calculate,
                            contentDescription = null,
                            modifier = Modifier.size(18.dp),
                            tint = Color.White,
                        )
                        Spacer(modifier = Modifier.width(6.dp))
                        Text(
                            stringResource(R.string.detour_short),
                            fontWeight = FontWeight.Bold,
                            textAlign = TextAlign.Center,
                            color = Color.White,
                        )
                    }
                }
            }
        }
    }
}

@Preview(showBackground = true)
@Composable
private fun HomeSavingsCardPreview() {
    AnpFuelTheme(darkTheme = false, dynamicColor = false) {
        HomeSavingsCard(
            HomeSavingsUiModel(
                FuelProduct.GASOLINE_REGULAR, 50, "R$ 21,50", "R$ 5,82", "R$ 6,25", "13–19 dez. 2026",
                65, EthanolParityPosition.BELOW,
            ),
            onViewStations = {},
            onShare = {},
        )
    }
}
