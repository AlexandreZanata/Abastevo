package com.anpfuel.app.ui.notifications

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.TrendingDown
import androidx.compose.material.icons.outlined.CalendarMonth
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import com.anpfuel.app.R
import com.anpfuel.app.mapper.FuelProductI18n
import com.anpfuel.app.mapper.PriceFormatter
import com.anpfuel.app.mapper.SurveyWeekFormatter
import com.anpfuel.app.ui.accessibility.headingSemantics
import com.anpfuel.app.ui.components.FuelProductIcon
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.ModalBottomSheet
import com.anpfuel.app.ui.designsystem.OutlinedButton
import com.anpfuel.app.ui.theme.AnpContainerDefaults
import com.anpfuel.application.usecase.notification.NoticeWeek
import com.anpfuel.application.usecase.price.MunicipalityPricesResult
import com.anpfuel.domain.notification.AppNotificationContent
import com.anpfuel.domain.valueobject.DataAvailability
import com.anpfuel.domain.valueobject.FuelProduct
import com.anpfuel.domain.valueobject.SurveyWeek

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun WeeklyNoticeSheet(
    detail: NoticeDetail,
    onClose: () -> Unit,
    onRetry: () -> Unit,
    onOpenStation: (String, FuelProduct) -> Unit,
) {
    val weather = (detail as? NoticeDetail.Weather)?.notice
    ModalBottomSheet(
        onDismissRequest = onClose,
        sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true),
        containerColor = MaterialTheme.colorScheme.surface,
    ) {
        Column(Modifier.fillMaxWidth().padding(horizontal = 20.dp)) {
            Column(
                Modifier.weight(1f, fill = false).verticalScroll(rememberScrollState()).padding(bottom = 16.dp),
                verticalArrangement = Arrangement.spacedBy(14.dp),
            ) {
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    Icon(
                        when {
                            weather != null -> weatherIcon(weather.alert.severity)
                            detail is NoticeDetail.Drop || detail is NoticeDetail.RadarSurvey || detail is NoticeDetail.RadarCommunity ->
                                Icons.AutoMirrored.Outlined.TrendingDown
                            else -> Icons.Outlined.CalendarMonth
                        },
                        contentDescription = null,
                        modifier = Modifier.size(22.dp),
                        tint = if (weather != null) MaterialTheme.colorScheme.onSurface else MaterialTheme.colorScheme.secondary,
                    )
                    Text(
                        stringResource(
                            when (detail) {
                                is NoticeDetail.Weather -> R.string.weather_heading
                                is NoticeDetail.Drop -> R.string.notice_drop_heading
                                is NoticeDetail.RadarSurvey -> R.string.radar_official_heading
                                is NoticeDetail.RadarCommunity -> R.string.radar_community_heading
                                else -> R.string.notice_city_heading
                            },
                        ),
                        style = MaterialTheme.typography.titleSmall,
                        modifier = Modifier.headingSemantics(),
                    )
                }
                when (detail) {
                    is NoticeDetail.Drop -> CityComparison(detail.notice)
                    is NoticeDetail.Weather -> WeatherAlertDetail(detail.notice)
                    is NoticeDetail.RadarSurvey -> {
                        CityPeriod(detail.notice.municipality, detail.notice.stateAbbreviation, detail.notice.survey)
                        RadarPrices(detail.notice.fuels, R.string.radar_official_note, onOpenStation)
                    }
                    is NoticeDetail.RadarCommunity -> {
                        CityName(detail.notice.municipality, detail.notice.stateAbbreviation)
                        RadarPrices(detail.notice.fuels, R.string.radar_community_note, onOpenStation)
                    }
                    is NoticeDetail.Week -> when (val data = detail.data) {
                        NoticeWeek.MissingCity -> Text(stringResource(R.string.notice_pick_city))
                        NoticeWeek.Unavailable -> Text(stringResource(R.string.notice_unavailable))
                        is NoticeWeek.Prices -> SurveyPrices(data.result)
                    }
                    is NoticeDetail.Failed -> {
                        Text(stringResource(R.string.notice_error))
                        Button(onClick = onRetry, modifier = Modifier.fillMaxWidth()) {
                            Text(stringResource(R.string.action_retry))
                        }
                    }
                    NoticeDetail.Loading -> Text(stringResource(R.string.state_loading))
                }
            }
            OutlinedButton(onClick = onClose, modifier = Modifier.fillMaxWidth().padding(bottom = 16.dp)) {
                Text(stringResource(R.string.feed_close))
            }
        }
    }
}

@Composable
private fun CityName(city: String, state: String) {
    Text(
        "$city, $state",
        style = MaterialTheme.typography.headlineSmall,
        fontWeight = FontWeight.Bold,
        modifier = Modifier.headingSemantics(),
    )
}

@Composable
private fun CityPeriod(city: String, state: String, current: SurveyWeek?, previous: SurveyWeek? = null) {
    val locale = LocalConfiguration.current.locales[0]
    Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
        CityName(city, state)
        Text(
            current?.let { SurveyWeekFormatter.formatRangeCompact(it, locale) } ?: stringResource(R.string.notice_undated),
            style = MaterialTheme.typography.bodyLarge,
        )
        if (previous != null) {
            Text(
                stringResource(R.string.notice_compared, SurveyWeekFormatter.formatRangeCompact(previous, locale)),
                style = MaterialTheme.typography.bodyMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
    }
}

@Composable
private fun CityComparison(notice: AppNotificationContent.CityAverageDrop) {
    val locale = LocalConfiguration.current.locales[0]
    CityPeriod(notice.municipality, notice.stateAbbreviation, notice.currentWeek, notice.previousWeek)
    PricesGroup {
        notice.drops.forEachIndexed { index, drop ->
            if (index > 0) HorizontalDivider()
            AverageRow(
                drop.fuel,
                NotificationTextFormatter.milliBrl(drop.currentMilli, locale),
                stringResource(R.string.notice_decrease, NotificationTextFormatter.milliBrl(drop.dropMilli, locale)),
            )
        }
    }
}

@Composable
private fun SurveyPrices(result: MunicipalityPricesResult) {
    val locale = LocalConfiguration.current.locales[0]
    CityPeriod(result.municipality, result.state.abbreviation, result.surveyWeek)
    if (result.isEmpty) {
        Text(
            stringResource(
                if (result.dataAvailability == DataAvailability.NEVER_IN_ANP) R.string.prices_empty_never_in_anp
                else R.string.prices_empty_no_data_this_week,
            ),
        )
    } else {
        PricesGroup {
            result.prices.forEachIndexed { index, price ->
                if (index > 0) HorizontalDivider()
                AverageRow(price.fuelProduct, PriceFormatter.formatAmount(price.average, locale).orEmpty())
            }
        }
    }
    result.operationalNote?.takeIf { it.isNotBlank() }?.let { Text(it, style = MaterialTheme.typography.bodyMedium) }
}

@Composable
private fun PricesGroup(rows: @Composable () -> Unit) {
    val container = MaterialTheme.colorScheme.surfaceContainerLow
    Surface(
        modifier = Modifier.fillMaxWidth(),
        shape = AnpContainerDefaults.containerShape(),
        color = container,
        border = AnpContainerDefaults.borderStroke(container),
    ) {
        Column(Modifier.padding(horizontal = 14.dp)) { rows() }
    }
    Text(
        stringResource(R.string.notice_explanation),
        style = MaterialTheme.typography.bodySmall,
        color = MaterialTheme.colorScheme.onSurfaceVariant,
    )
}

@Composable
private fun AverageRow(product: FuelProduct, amount: String, decrease: String? = null) {
    val unit = when (product) {
        FuelProduct.CNG -> R.string.notice_cubic
        FuelProduct.LPG_P13 -> R.string.notice_cylinder
        else -> R.string.notice_litre
    }
    val price = stringResource(unit, amount)
    val stack = LocalDensity.current.fontScale > 1.15f || LocalConfiguration.current.screenWidthDp < 360
    Row(
        Modifier.fillMaxWidth().semantics(mergeDescendants = true) {}.padding(vertical = 14.dp),
        horizontalArrangement = Arrangement.spacedBy(10.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        FuelProductIcon(product, contentDescription = null)
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(3.dp)) {
            Text(stringResource(FuelProductI18n.toStringRes(product)), style = MaterialTheme.typography.bodyMedium)
            if (stack) PriceLabel(price)
            if (decrease != null) {
                Text(
                    decrease,
                    style = MaterialTheme.typography.labelLarge,
                    color = MaterialTheme.colorScheme.secondary,
                    fontWeight = FontWeight.Bold,
                )
            }
        }
        if (!stack) PriceLabel(price)
    }
}

@Composable
internal fun PriceLabel(price: String) {
    Text(price, style = MaterialTheme.typography.titleMedium, fontWeight = FontWeight.Bold)
}
