package com.anpfuel.app.ui.driver.work

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.hilt.navigation.compose.hiltViewModel
import androidx.lifecycle.ViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewModelScope
import com.anpfuel.app.R
import com.anpfuel.app.ui.accessibility.headingSemantics
import com.anpfuel.app.ui.charging.formatDay
import com.anpfuel.app.ui.components.SkeletonLine
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.ModalBottomSheet
import com.anpfuel.app.ui.designsystem.OutlinedButton
import com.anpfuel.app.ui.theme.AnpContainerDefaults
import com.anpfuel.domain.motoroil.MotorOilBrand
import com.anpfuel.domain.motoroil.MotorOilReport
import com.anpfuel.domain.motoroil.MotorOilRule
import com.anpfuel.domain.motoroil.NonconformingOil
import com.anpfuel.domain.vehicleeconomy.DatedReference
import com.anpfuel.domain.vehicleeconomy.ReferenceSource
import dagger.hilt.android.lifecycle.HiltViewModel
import java.math.BigDecimal
import java.text.NumberFormat
import java.util.Locale
import javax.inject.Inject
import kotlinx.coroutines.Job
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.launch

data class MotorOilUiState(val loading: Boolean = true, val report: DatedReference<MotorOilReport>? = null)

@HiltViewModel
class MotorOilViewModel @Inject constructor(private val source: ReferenceSource<MotorOilReport>) : ViewModel() {
    private val _state = MutableStateFlow(MotorOilUiState())
    val state: StateFlow<MotorOilUiState> = _state.asStateFlow()
    private var job: Job? = null

    fun load() {
        if (job?.isActive == true) return
        job = viewModelScope.launch {
            _state.value = MotorOilUiState()
            val local = source.local()
            if (local != null) _state.value = MotorOilUiState(loading = false, report = local)
            _state.value = MotorOilUiState(loading = false, report = source.refresh() ?: local)
        }
    }
}

/** B-BR-ROAD-11: ANP's motor oil samples next to the oil change plan, as information only. */
@Composable
internal fun MotorOilCard() {
    var open by rememberSaveable { mutableStateOf(false) }
    val container = MaterialTheme.colorScheme.surfaceContainerLow
    Surface(
        modifier = Modifier.fillMaxWidth().testTag("motor_oil"),
        shape = AnpContainerDefaults.containerShape(),
        color = container,
        border = AnpContainerDefaults.borderStroke(container),
    ) {
        Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            Text(
                stringResource(R.string.motor_oil_title),
                style = MaterialTheme.typography.titleMedium,
                modifier = Modifier.headingSemantics(),
            )
            Text(
                stringResource(R.string.motor_oil_intro),
                style = MaterialTheme.typography.bodyMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
            OutlinedButton(onClick = { open = true }, modifier = Modifier.fillMaxWidth()) {
                Text(stringResource(R.string.motor_oil_open))
            }
        }
    }
    if (open) MotorOilHost { open = false }
}

@Composable
private fun MotorOilHost(viewModel: MotorOilViewModel = hiltViewModel(), onClose: () -> Unit) {
    val state by viewModel.state.collectAsStateWithLifecycle()
    LaunchedEffect(viewModel) { viewModel.load() }
    MotorOilSheet(state, onRetry = viewModel::load, onClose)
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun MotorOilSheet(state: MotorOilUiState, onRetry: () -> Unit, onClose: () -> Unit) {
    ModalBottomSheet(
        onDismissRequest = onClose,
        sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true),
        containerColor = MaterialTheme.colorScheme.surface,
    ) {
        MotorOilContent(state, LocalConfiguration.current.locales[0], onRetry, onClose)
    }
}

@Composable
internal fun MotorOilContent(state: MotorOilUiState, locale: Locale, onRetry: () -> Unit, onClose: () -> Unit) {
    var query by rememberSaveable { mutableStateOf("") }
    val report = state.report?.value
    val brands = remember(report, query) { report?.let { MotorOilRule.find(it, query) }.orEmpty() }
    Column(
        Modifier.fillMaxWidth().imePadding().padding(horizontal = 20.dp).padding(bottom = 16.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Text(
            stringResource(R.string.motor_oil_title),
            style = MaterialTheme.typography.titleLarge,
            fontWeight = FontWeight.Bold,
            modifier = Modifier.headingSemantics(),
        )
        when {
            report != null -> {
                OutlinedTextField(
                    value = query,
                    onValueChange = { query = it },
                    modifier = Modifier.fillMaxWidth(),
                    label = { Text(stringResource(R.string.motor_oil_search)) },
                    singleLine = true,
                )
                LazyColumn(Modifier.weight(1f, fill = false), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    item { MotorOilPeriod(report, locale) }
                    if (brands.isEmpty()) item { Text(stringResource(R.string.motor_oil_empty)) }
                    items(brands) { BrandRow(it, MotorOilRule.failuresOf(report, it), locale) }
                }
                state.report.checkedAtMillis?.let {
                    Text(
                        stringResource(R.string.motor_oil_source, formatDay(it, locale)),
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
            }
            state.loading -> SkeletonLine()
            else -> {
                Text(stringResource(R.string.motor_oil_unavailable), style = MaterialTheme.typography.bodyMedium)
                Button(onClick = onRetry, modifier = Modifier.fillMaxWidth()) { Text(stringResource(R.string.action_retry)) }
            }
        }
        OutlinedButton(onClick = onClose, modifier = Modifier.fillMaxWidth()) { Text(stringResource(R.string.feed_close)) }
    }
}

@Composable
private fun MotorOilPeriod(report: MotorOilReport, locale: Locale) {
    Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
        report.period?.let {
            Text(
                stringResource(R.string.motor_oil_period, it.first.toString(), it.last.toString()),
                style = MaterialTheme.typography.titleSmall,
            )
        }
        report.years.forEach { year ->
            Text("${year.year}: ${sampleText(year.samples, year.nonconforming, locale)}", style = MaterialTheme.typography.bodyMedium)
        }
        Text(
            stringResource(R.string.motor_oil_note),
            style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
    }
}

@Composable
private fun BrandRow(brand: MotorOilBrand, failures: List<NonconformingOil>, locale: Locale) {
    val container = MaterialTheme.colorScheme.surfaceContainerLow
    val muted = MaterialTheme.colorScheme.onSurfaceVariant
    Surface(
        modifier = Modifier.fillMaxWidth().semantics(mergeDescendants = true) {},
        shape = AnpContainerDefaults.containerShape(),
        color = container,
        border = AnpContainerDefaults.borderStroke(container),
    ) {
        Column(Modifier.heightIn(min = 48.dp).padding(14.dp), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            Text(brand.brand, style = MaterialTheme.typography.titleSmall, fontWeight = FontWeight.Bold)
            brand.holder?.let { Text(it, style = MaterialTheme.typography.bodySmall, color = muted) }
            Text(sampleText(brand.samples, brand.nonconforming, locale), style = MaterialTheme.typography.bodyMedium)
            brand.lastYear?.let {
                Text(stringResource(R.string.motor_oil_last_year, it.toString()), style = MaterialTheme.typography.bodySmall, color = muted)
            }
            if (failures.isNotEmpty()) {
                Text(
                    stringResource(R.string.motor_oil_failures),
                    style = MaterialTheme.typography.labelLarge,
                    modifier = Modifier.padding(top = 6.dp),
                )
                failures.forEach { Text(failureText(it), style = MaterialTheme.typography.bodySmall) }
            }
        }
    }
}

/** Counts always; the rate only from five samples on. */
@Composable
private fun sampleText(samples: Int, nonconforming: Int, locale: Locale): String {
    val count = NumberFormat.getIntegerInstance(locale)
    val rate = MotorOilRule.nonconformingTenths(samples, nonconforming)
        ?: return stringResource(R.string.motor_oil_counts, count.format(nonconforming), count.format(samples))
    val percent = NumberFormat.getPercentInstance(locale).apply { maximumFractionDigits = 1 }.format(BigDecimal.valueOf(rate.toLong(), 3))
    return stringResource(R.string.motor_oil_rate, count.format(nonconforming), count.format(samples), percent)
}

@Composable
private fun failureText(oil: NonconformingOil): String = listOfNotNull(
    oil.year?.toString(),
    listOfNotNull(oil.grade, oil.level).joinToString(" ").ifEmpty { null },
    oil.batch?.let { stringResource(R.string.motor_oil_batch, it) },
    // Published as "1º BOLETIM": it already names itself.
    oil.bulletin,
    oil.summary,
).joinToString(" · ")
