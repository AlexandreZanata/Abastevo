package com.anpfuel.app.ui.home

import android.content.Intent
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
import androidx.compose.material3.HorizontalDivider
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
import com.anpfuel.app.ui.components.FuelProductIcon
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
    return {
        val send = Intent(Intent.ACTION_SEND).setType("text/plain").putExtra(Intent.EXTRA_TEXT, text)
        context.startActivity(Intent.createChooser(send, null))
    }
}

/** ANP names cities in capitals; a message reads "São Paulo, SP". */
internal fun savingsCityLabel(municipality: String?, uf: String?): String =
    listOfNotNull(StationAddressFormatter.format(mapOf("city" to municipality.orEmpty())).ifEmpty { null }, uf)
        .joinToString(", ")

/** First answer of Explorar: what choosing the station changes, before any account or vehicle. */
@Composable
internal fun HomeSavingsCard(savings: HomeSavingsUiModel, onViewStations: () -> Unit, onShare: () -> Unit) {
    val chrome = LocalAbastevoChromeColors.current
    Card(
        modifier = Modifier.fillMaxWidth().testTag("home_savings"),
        shape = MaterialTheme.shapes.large,
        colors = CardDefaults.cardColors(containerColor = chrome.hero, contentColor = chrome.content),
    ) {
        Column(modifier = Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                Column(
                    modifier = Modifier.weight(1f).semantics(mergeDescendants = true) {},
                    verticalArrangement = Arrangement.spacedBy(4.dp),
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
                        style = MaterialTheme.typography.headlineMedium,
                        fontWeight = FontWeight.Bold,
                    )
                    Text(
                        stringResource(R.string.home_savings_detail, savings.lowestFormatted, savings.averageFormatted),
                        style = MaterialTheme.typography.bodyMedium,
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
            val percent = savings.ethanolPercent
            val position = savings.ethanolPosition
            if (percent != null && position != null) {
                HorizontalDivider(color = chrome.contentMuted.copy(alpha = 0.35f))
                Row(
                    modifier = Modifier.fillMaxWidth().semantics(mergeDescendants = true) {},
                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    FuelProductIcon(FuelProduct.ETHANOL, size = 28.dp, contentDescription = null)
                    Column(Modifier.weight(1f)) {
                        Text(
                            stringResource(R.string.home_savings_ethanol_ratio, percent),
                            style = MaterialTheme.typography.titleSmall,
                            fontWeight = FontWeight.Bold,
                        )
                        Text(
                            stringResource(
                                when (position) {
                                    EthanolParityPosition.BELOW -> R.string.home_savings_ethanol_below
                                    EthanolParityPosition.EVEN -> R.string.home_savings_ethanol_even
                                    EthanolParityPosition.ABOVE -> R.string.home_savings_ethanol_above
                                },
                            ),
                            style = MaterialTheme.typography.bodySmall,
                            color = chrome.contentMuted,
                        )
                    }
                }
            }
            Button(
                onClick = onViewStations,
                modifier = Modifier.fillMaxWidth(),
                colors = ButtonDefaults.buttonColors(
                    containerColor = chrome.selected,
                    contentColor = chrome.onSelected,
                ),
            ) {
                Text(
                    stringResource(R.string.home_savings_action),
                    modifier = Modifier.fillMaxWidth(),
                    textAlign = TextAlign.Center,
                    style = MaterialTheme.typography.labelLarge,
                )
            }
            Text(
                stringResource(R.string.home_savings_source, savings.weekLabel),
                style = MaterialTheme.typography.bodySmall,
                color = chrome.contentMuted,
            )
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
