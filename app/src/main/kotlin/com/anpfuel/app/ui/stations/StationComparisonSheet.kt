package com.anpfuel.app.ui.stations

import android.content.ActivityNotFoundException
import android.content.Intent
import android.net.Uri
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import androidx.hilt.navigation.compose.hiltViewModel
import androidx.lifecycle.ViewModel
import com.anpfuel.app.R
import com.anpfuel.app.mapper.FuelProductI18n
import com.anpfuel.app.ui.designsystem.ModalBottomSheet
import com.anpfuel.app.ui.designsystem.OutlinedButton
import com.anpfuel.data.remote.ranking.StationComparisonClient
import com.anpfuel.domain.comparison.ComparisonState
import com.anpfuel.domain.comparison.StationComparison
import com.anpfuel.domain.share.PublicWebLinks
import com.anpfuel.domain.valueobject.FuelProduct
import dagger.hilt.android.lifecycle.HiltViewModel
import java.math.BigDecimal
import javax.inject.Inject

@HiltViewModel
internal class StationComparisonViewModel @Inject constructor(private val client: StationComparisonClient) : ViewModel() {
    suspend fun read(id: String, fuel: FuelProduct, uf: String?) = client.read(id, fuel, uf)
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun StationComparisonButton(id: String, fuel: FuelProduct, uf: String?) {
    val language = LocalConfiguration.current.locales[0].language
    stationHistoryLink(id, fuel, language)?.let { url -> StationHistoryButton(url) }
    var shown by remember { mutableStateOf(false) }
    OutlinedButton(onClick = { shown = true }, modifier = Modifier.fillMaxWidth()) {
        Text(stringResource(R.string.anp_comparison_compare))
    }
    if (!shown) return
    val model = hiltViewModel<StationComparisonViewModel>()
    var attempt by remember { mutableIntStateOf(0) }
    val state by produceState<ComparisonState>(ComparisonState.Loading, id, fuel, attempt) {
        value = ComparisonState.Loading
        value = model.read(id, fuel, uf)
    }
    ModalBottomSheet(onDismissRequest = { shown = false }) {
        StationComparisonContent(state, fuel) { attempt++ }
    }
}

internal fun stationHistoryLink(id: String, fuel: FuelProduct, language: String): String? =
    if (fuel == FuelProduct.GASOLINE_REGULAR) PublicWebLinks.stationHistory(id, language) else null

// Resolve a browser, since the app also handles verified /postos/ links.
internal fun openStationHistory(launchBrowser: () -> Unit): Boolean = try {
    launchBrowser()
    true
} catch (_: ActivityNotFoundException) {
    false
} catch (_: SecurityException) {
    false
}

@Composable
private fun StationHistoryButton(url: String) {
    val context = LocalContext.current
    var showLink by remember(url) { mutableStateOf(false) }
    OutlinedButton(
        onClick = {
            showLink = !openStationHistory {
                val browser = Intent(Intent.ACTION_MAIN).addCategory(Intent.CATEGORY_APP_BROWSER)
                context.startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(url)).apply { selector = browser })
            }
        },
        modifier = Modifier.fillMaxWidth().testTag("station_anp_history"),
    ) { Text(stringResource(R.string.anp_history_web)) }
    if (showLink) {
        SelectionContainer { Text(stringResource(R.string.anp_history_copy, url)) }
    }
}

@Composable
internal fun StationComparisonContent(state: ComparisonState, fuel: FuelProduct, retry: () -> Unit) {
    Column(
        modifier = Modifier.fillMaxWidth().verticalScroll(rememberScrollState()).padding(20.dp),
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        val unit = when (fuel) {
            FuelProduct.CNG -> "m³"
            FuelProduct.LPG_P13 -> "13 kg"
            else -> "L"
        }
        Text(stringResource(FuelProductI18n.toStringRes(fuel)) + " · R$ / " + unit, style = MaterialTheme.typography.titleLarge)
        Text(stringResource(R.string.anp_comparison_source))
        val week = stringResource(R.string.anp_comparison_week)
        when (state) {
            ComparisonState.Loading -> {
                val loading = stringResource(R.string.a11y_loading)
                LinearProgressIndicator(Modifier.fillMaxWidth().semantics { contentDescription = loading })
            }
            ComparisonState.Unavailable -> {
                Text(stringResource(R.string.anp_comparison_offline))
                OutlinedButton(onClick = retry, modifier = Modifier.fillMaxWidth()) { Text(stringResource(R.string.action_retry)) }
            }
            ComparisonState.Unsurveyed -> Text(stringResource(R.string.anp_comparison_missing))
            is ComparisonState.Premium -> {
                Text("$week ${state.day}")
                Text(stringResource(R.string.anp_comparison_locked))
            }
            is ComparisonState.Insufficient -> {
                Text("$week ${state.day}")
                Text(stringResource(R.string.anp_comparison_few))
            }
            is ComparisonState.Available -> ComparisonFigures(state.report)
        }
    }
}

@Composable
private fun ComparisonFigures(report: StationComparison) {
    val missing = stringResource(R.string.anp_comparison_few)
    fun price(value: Long?): String = value?.let { "R$ " + "%.3f".format(BigDecimal.valueOf(it, 3)) } ?: missing
    val week = stringResource(R.string.anp_comparison_week)
    val colors = MaterialTheme.colorScheme
    Column(Modifier.semantics(mergeDescendants = true) {}, verticalArrangement = Arrangement.spacedBy(4.dp)) {
        Text("$week ${report.cityDay}")
        Text(stringResource(R.string.anp_comparison_sample) + " · " + report.observations)
        report.meanMarker?.let { mean ->
            Canvas(Modifier.fillMaxWidth().height(32.dp).padding(horizontal = 10.dp)) {
                drawLine(colors.outline, Offset(0f, center.y), Offset(size.width, center.y), 3.dp.toPx())
                val x = size.width * mean
                drawLine(colors.onSurface, Offset(x, 0f), Offset(x, size.height), 3.dp.toPx())
                report.marker?.let { drawCircle(colors.primary, 8.dp.toPx(), Offset(it * size.width, center.y)) }
            }
        }
        report.minimum?.let { Text(stringResource(R.string.anp_comparison_low) + " · " + price(it)) }
        Text(stringResource(R.string.anp_comparison_mean) + " · " + price(report.mean))
        report.maximum?.let { Text(stringResource(R.string.anp_comparison_high) + " · " + price(it)) }
        if (report.day != report.cityDay) Text("$week ${report.day}")
        Text(stringResource(R.string.anp_comparison_station) + " · " + price(report.station),
            style = MaterialTheme.typography.titleLarge, color = colors.primary)
    }
    report.periods.forEach { period ->
        Column(Modifier.semantics(mergeDescendants = true) {}) {
            Text("${period.weeks} " + stringResource(R.string.anp_comparison_weeks), style = MaterialTheme.typography.titleMedium)
            Text(stringResource(R.string.anp_comparison_difference) + " · " + price(period.deviation))
            Text(stringResource(R.string.anp_comparison_trend) + " · " + price(period.change))
        }
    }
}
