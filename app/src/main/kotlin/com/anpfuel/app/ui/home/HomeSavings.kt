package com.anpfuel.app.ui.home

import android.content.Intent
import androidx.compose.runtime.rememberCoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Share
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.FilledIconButton
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButtonDefaults
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.tooling.preview.Preview
import androidx.compose.ui.unit.dp
import com.anpfuel.app.R
import com.anpfuel.app.mapper.FuelProductI18n
import com.anpfuel.app.mapper.PriceFormatter
import com.anpfuel.app.mapper.SurveyWeekFormatter
import com.anpfuel.app.ui.designsystem.OutlinedButton
import com.anpfuel.app.ui.model.TankFillCostEstimateUiModel
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.height
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.key
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.theme.AnpFuelTheme
import com.anpfuel.app.ui.theme.LocalAbastevoChromeColors
import com.anpfuel.domain.discovery.StationAddressFormatter
import com.anpfuel.domain.model.AveragePrice
import com.anpfuel.domain.rule.CitySavingsRule
import com.anpfuel.domain.rule.EthanolParityPosition
import com.anpfuel.domain.share.PublicWebLinks
import com.anpfuel.domain.valueobject.FuelProduct
import com.anpfuel.domain.valueobject.SurveyWeek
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
        key(city, savings) { SavingsSheet(savings, vehicles) { showComparison.value = false } }
    }
    val chrome = LocalAbastevoChromeColors.current
    Card(
        modifier = Modifier.fillMaxWidth().testTag("home_savings"),
        shape = MaterialTheme.shapes.large,
        colors = CardDefaults.cardColors(containerColor = chrome.hero, contentColor = chrome.content),
    ) {
        Column(modifier = Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
                Column(
                    modifier = Modifier.weight(1f).semantics(mergeDescendants = true) {},
                    verticalArrangement = Arrangement.spacedBy(2.dp),
                ) {
                    Text(
                        stringResource(
                            R.string.home_savings_overline,
                            stringResource(FuelProductI18n.toStringRes(savings.fuelProduct)),
                            savings.litres,
                        ),
                        style = MaterialTheme.typography.labelMedium,
                        color = chrome.contentMuted,
                    )
                    Text(
                        stringResource(R.string.home_savings_amount, savings.amountFormatted),
                        style = MaterialTheme.typography.headlineSmall,
                        fontWeight = FontWeight.Bold,
                    )
                }
                FilledIconButton(
                    onClick = onShare,
                    modifier = Modifier.size(48.dp).testTag("home_savings_share"),
                    colors = IconButtonDefaults.filledIconButtonColors(
                        containerColor = chrome.control,
                        contentColor = chrome.content,
                    ),
                ) {
                    Icon(Icons.Default.Share, stringResource(R.string.home_savings_share), Modifier.size(20.dp))
                }
            }
            Text(
                stringResource(R.string.detour_basis, savings.weekLabel),
                style = MaterialTheme.typography.bodySmall,
                color = chrome.contentMuted,
            )
            Row(Modifier.fillMaxWidth().height(IntrinsicSize.Min), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                val padding = PaddingValues(horizontal = 6.dp, vertical = 8.dp)
                Button(
                    onClick = onViewStations,
                    modifier = Modifier.weight(1f).fillMaxHeight(),
                    colors = ButtonDefaults.buttonColors(containerColor = chrome.selected, contentColor = chrome.onSelected),
                    contentPadding = padding,
                ) {
                    Text(stringResource(R.string.detour_stations), textAlign = TextAlign.Center)
                }
                OutlinedButton(
                    onClick = { showComparison.value = true },
                    modifier = Modifier.weight(1f).fillMaxHeight().testTag("home_simulate"),
                    contentPadding = padding,
                ) {
                    Text(stringResource(R.string.detour_short), textAlign = TextAlign.Center, color = chrome.content)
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
                FuelProduct.GASOLINE_REGULAR, 50, "R$ 42,50", "R$ 5,49", "R$ 6,34", "8–14 nov. 2026",
                65, EthanolParityPosition.BELOW,
            ),
            onViewStations = {},
            onShare = {},
        )
    }
}
