package com.anpfuel.app.ui.charging

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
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
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.hilt.navigation.compose.hiltViewModel
import androidx.lifecycle.ViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewModelScope
import com.anpfuel.app.R
import com.anpfuel.app.ui.accessibility.headingSemantics
import com.anpfuel.app.ui.components.SkeletonLine
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.ModalBottomSheet
import com.anpfuel.app.ui.designsystem.OutlinedButton
import com.anpfuel.app.ui.theme.AnpContainerDefaults
import com.anpfuel.app.ui.vehicle.formatBatteryKwh
import com.anpfuel.app.ui.vehicle.formatTenths
import com.anpfuel.application.usecase.vehicle.ListVehiclesUseCase
import com.anpfuel.domain.energy.EnergyDistributor
import com.anpfuel.domain.energy.HomeChargingRule
import com.anpfuel.domain.energy.HomeEnergyChoice
import com.anpfuel.domain.energy.HomeEnergyChoiceStore
import com.anpfuel.domain.energy.HomeEnergyPrice
import com.anpfuel.domain.energy.HomeEnergyReference
import com.anpfuel.domain.rule.MunicipalitySearchTextNormalizer
import com.anpfuel.domain.valueobject.DomainId
import com.anpfuel.domain.vehicleeconomy.DatedReference
import com.anpfuel.domain.vehicleeconomy.ReferenceSource
import dagger.hilt.android.lifecycle.HiltViewModel
import java.math.BigDecimal
import java.text.NumberFormat
import java.time.Instant
import java.time.LocalDate
import java.time.YearMonth
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.time.format.FormatStyle
import java.util.Currency
import java.util.Locale
import javax.inject.Inject
import kotlinx.coroutines.Job
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

data class HomeChargingUiState(
    val loading: Boolean = true,
    val vehicleName: String = "",
    val batteryWh: Long? = null,
    val kwhPer100KmTenths: Int? = null,
    val reference: DatedReference<HomeEnergyReference>? = null,
    val choice: HomeEnergyChoice = HomeEnergyChoice(null, null),
    val billInput: String = "",
) {
    val billInvalid: Boolean get() = billInput.isNotBlank() && HomeChargingRule.parseBill(billInput) == null
    val price: HomeEnergyPrice? get() = HomeChargingRule.price(choice, reference?.value)
    val distributor: EnergyDistributor? get() = reference?.value?.distributors?.firstOrNull { it.id == choice.distributorId }
}

/** B-BR-ROAD-10: cost of charging this vehicle at home. The choice and the bill value stay on the device. */
@HiltViewModel
class HomeChargingViewModel @Inject constructor(
    private val vehicles: ListVehiclesUseCase,
    private val energy: ReferenceSource<HomeEnergyReference>,
    private val choices: HomeEnergyChoiceStore,
) : ViewModel() {
    private val _state = MutableStateFlow(HomeChargingUiState())
    val state: StateFlow<HomeChargingUiState> = _state.asStateFlow()
    private var job: Job? = null

    fun load(vehicleId: DomainId, locale: Locale) {
        job?.cancel()
        job = viewModelScope.launch {
            val choice = choices.load()
            val vehicle = vehicles().firstOrNull { it.id == vehicleId }
            _state.value = HomeChargingUiState(
                vehicleName = vehicle?.displayName.orEmpty(),
                batteryWh = vehicle?.batteryCapacity?.wattHours,
                kwhPer100KmTenths = vehicle?.consumption?.kwhPer100KmTenths,
                choice = choice,
                billInput = choice.billE4?.let { formatBill(it, locale) }.orEmpty(),
            )
            val local = energy.local()
            if (local != null) _state.update { it.copy(loading = false, reference = local) }
            val fresh = energy.refresh()
            _state.update { it.copy(loading = false, reference = fresh ?: local) }
        }
    }

    fun onDistributorPicked(id: String) = choose(_state.value.choice.copy(distributorId = id))

    /** An unfinished number never erases the last good value. */
    fun onBillChanged(input: String) {
        _state.update { it.copy(billInput = input) }
        val typed = HomeChargingRule.parseBill(input)
        if (typed != null || input.isBlank()) choose(_state.value.choice.copy(billE4 = typed))
    }

    private fun choose(choice: HomeEnergyChoice) {
        choices.save(choice)
        _state.update { it.copy(choice = choice) }
    }

    private fun formatBill(e4: Int, locale: Locale): String = NumberFormat.getNumberInstance(locale).apply {
        minimumFractionDigits = 2
        maximumFractionDigits = 4
        isGroupingUsed = false
    }.format(BigDecimal.valueOf(e4.toLong(), 4))
}

/** Button and sheet; place it wherever the app talks about charging one vehicle. */
@Composable
internal fun HomeChargingAction(vehicleId: DomainId, modifier: Modifier = Modifier) {
    var open by rememberSaveable { mutableStateOf(false) }
    OutlinedButton(onClick = { open = true }, modifier = modifier.testTag("home_charging")) {
        Text(stringResource(R.string.home_charging_action), textAlign = TextAlign.Center)
    }
    if (open) HomeChargingHost(vehicleId) { open = false }
}

@Composable
private fun HomeChargingHost(vehicleId: DomainId, viewModel: HomeChargingViewModel = hiltViewModel(), onClose: () -> Unit) {
    val state by viewModel.state.collectAsStateWithLifecycle()
    val locale = LocalConfiguration.current.locales[0]
    LaunchedEffect(vehicleId) { viewModel.load(vehicleId, locale) }
    HomeChargingSheet(state, locale, viewModel::onDistributorPicked, viewModel::onBillChanged, onClose)
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun HomeChargingSheet(
    state: HomeChargingUiState,
    locale: Locale,
    onDistributorPicked: (String) -> Unit,
    onBillChanged: (String) -> Unit,
    onClose: () -> Unit,
) {
    ModalBottomSheet(
        onDismissRequest = onClose,
        sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true),
        containerColor = MaterialTheme.colorScheme.surface,
    ) {
        var picking by rememberSaveable { mutableStateOf(false) }
        val distributors = state.reference?.value?.distributors.orEmpty()
        if (picking && distributors.isNotEmpty()) {
            DistributorPicker(distributors, onBack = { picking = false }) {
                onDistributorPicked(it)
                picking = false
            }
        } else {
            HomeChargingContent(state, locale, onPick = { picking = true }, onBillChanged = onBillChanged, onClose = onClose)
        }
    }
}

@Composable
internal fun HomeChargingContent(
    state: HomeChargingUiState,
    locale: Locale,
    onPick: () -> Unit,
    onBillChanged: (String) -> Unit,
    onClose: () -> Unit,
) {
    val muted = MaterialTheme.colorScheme.onSurfaceVariant
    Column(
        Modifier.fillMaxWidth().imePadding().verticalScroll(rememberScrollState()).padding(horizontal = 20.dp).padding(bottom = 16.dp),
        verticalArrangement = Arrangement.spacedBy(14.dp),
    ) {
        Text(
            stringResource(R.string.home_charging_title),
            style = MaterialTheme.typography.titleLarge,
            fontWeight = FontWeight.Bold,
            modifier = Modifier.headingSemantics(),
        )
        Text(
            listOf(state.vehicleName, stringResource(R.string.home_charging_intro)).filter { it.isNotBlank() }.joinToString(". "),
            style = MaterialTheme.typography.bodyMedium,
            color = muted,
        )
        state.price?.let { HomeChargingCosts(state, it, locale) }
        when {
            state.reference != null -> OutlinedButton(onClick = onPick, modifier = Modifier.fillMaxWidth()) {
                Text(
                    state.distributor?.let { stringResource(R.string.home_charging_distributor, it.name) }
                        ?: stringResource(R.string.home_charging_pick),
                    textAlign = TextAlign.Center,
                )
            }
            state.loading -> SkeletonLine()
            else -> Text(stringResource(R.string.home_charging_unavailable), style = MaterialTheme.typography.bodyMedium)
        }
        OutlinedTextField(
            value = state.billInput,
            onValueChange = onBillChanged,
            modifier = Modifier.fillMaxWidth(),
            label = { Text(stringResource(R.string.home_charging_bill)) },
            singleLine = true,
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Decimal),
            isError = state.billInvalid,
            supportingText = {
                Text(stringResource(if (state.billInvalid) R.string.home_charging_bill_invalid else R.string.home_charging_bill_hint))
            },
        )
        state.reference?.checkedAtMillis?.let {
            Text(
                stringResource(R.string.home_charging_source, formatDay(it, locale)),
                style = MaterialTheme.typography.bodySmall,
                color = muted,
            )
        }
        OutlinedButton(onClick = onClose, modifier = Modifier.fillMaxWidth()) { Text(stringResource(R.string.feed_close)) }
    }
}

@Composable
private fun HomeChargingCosts(state: HomeChargingUiState, price: HomeEnergyPrice, locale: Locale) {
    val container = MaterialTheme.colorScheme.surfaceContainerLow
    val muted = MaterialTheme.colorScheme.onSurfaceVariant
    Surface(
        modifier = Modifier.fillMaxWidth(),
        shape = AnpContainerDefaults.containerShape(),
        color = container,
        border = AnpContainerDefaults.borderStroke(container),
    ) {
        Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Text(
                stringResource(R.string.home_charging_price, money(price.e4.toLong(), 4, locale, 4)),
                style = MaterialTheme.typography.titleMedium,
                fontWeight = FontWeight.Bold,
            )
            when (price) {
                is HomeEnergyPrice.Bill -> Text(stringResource(R.string.home_charging_from_bill), style = MaterialTheme.typography.bodyMedium)
                is HomeEnergyPrice.Reference -> ReferenceDetail(price, locale)
            }
            HorizontalDivider()
            state.batteryWh?.let {
                CostRow(
                    stringResource(R.string.home_charging_full, formatBatteryKwh(it, locale)),
                    money(HomeChargingRule.costCentavos(it, price.e4), 2, locale, 2),
                )
            }
            val consumption = state.kwhPer100KmTenths
            if (consumption != null) {
                CostRow(
                    stringResource(R.string.home_charging_100km, formatTenths(consumption, locale)),
                    money(HomeChargingRule.costPer100KmCentavos(consumption, price.e4), 2, locale, 2),
                )
            } else {
                Text(
                    stringResource(R.string.home_charging_no_consumption, stringResource(R.string.vehicle_screen_title)),
                    style = MaterialTheme.typography.bodySmall,
                    color = muted,
                )
            }
            Text(stringResource(R.string.home_charging_losses), style = MaterialTheme.typography.bodySmall, color = muted)
        }
    }
}

@Composable
private fun ReferenceDetail(price: HomeEnergyPrice.Reference, locale: Locale) {
    val muted = MaterialTheme.colorScheme.onSurfaceVariant
    Text(stringResource(R.string.home_charging_reference), style = MaterialTheme.typography.bodyMedium, fontWeight = FontWeight.SemiBold)
    Text(
        stringResource(
            R.string.home_charging_tariff,
            price.flag.name,
            YearMonth.parse(price.flag.month).format(DateTimeFormatter.ofPattern("MM/yyyy", locale)),
            money(price.flag.surchargeE4.toLong(), 4, locale, 4),
        ),
        style = MaterialTheme.typography.bodySmall,
        color = muted,
    )
    val late = remember(price.flag) { HomeChargingRule.isLate(price.flag, LocalDate.now()) }
    if (late) Text(stringResource(R.string.home_charging_old_flag), style = MaterialTheme.typography.bodyMedium)
    val from = price.distributor.validFrom?.let { formatIsoDay(it, locale) }
    val to = price.distributor.validTo?.let { formatIsoDay(it, locale) }
    val validity = if (from != null && to != null) stringResource(R.string.home_charging_validity, from, to) else null
    listOfNotNull(price.distributor.act, validity).takeIf { it.isNotEmpty() }?.let {
        Text(it.joinToString(" · "), style = MaterialTheme.typography.bodySmall, color = muted)
    }
    val ended = remember(price.distributor) { price.distributor.validTo?.let { LocalDate.parse(it).isBefore(LocalDate.now()) } == true }
    if (ended) Text(stringResource(R.string.home_charging_expired), style = MaterialTheme.typography.bodyMedium)
}

@Composable
private fun CostRow(label: String, value: String) {
    Row(
        Modifier.fillMaxWidth().semantics(mergeDescendants = true) {},
        horizontalArrangement = Arrangement.spacedBy(12.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(label, style = MaterialTheme.typography.bodyMedium, modifier = Modifier.weight(1f))
        Text(value, style = MaterialTheme.typography.titleMedium, fontWeight = FontWeight.Bold)
    }
}

@Composable
private fun DistributorPicker(distributors: List<EnergyDistributor>, onBack: () -> Unit, onPicked: (String) -> Unit) {
    var query by rememberSaveable { mutableStateOf("") }
    val shown = remember(distributors, query) {
        val typed = MunicipalitySearchTextNormalizer.normalize(query)
        distributors.filter { typed in MunicipalitySearchTextNormalizer.normalize(it.name) }
    }
    val container = MaterialTheme.colorScheme.surfaceContainerLow
    Column(
        Modifier.fillMaxWidth().imePadding().padding(horizontal = 20.dp).padding(bottom = 16.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Text(
            stringResource(R.string.home_charging_pick),
            style = MaterialTheme.typography.titleLarge,
            fontWeight = FontWeight.Bold,
            modifier = Modifier.headingSemantics(),
        )
        OutlinedTextField(
            value = query,
            onValueChange = { query = it },
            modifier = Modifier.fillMaxWidth(),
            label = { Text(stringResource(R.string.home_charging_search)) },
            singleLine = true,
        )
        LazyColumn(Modifier.weight(1f, fill = false), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            items(shown, key = { it.id }) { item ->
                Surface(
                    onClick = { onPicked(item.id) },
                    modifier = Modifier.fillMaxWidth().heightIn(min = 48.dp),
                    shape = AnpContainerDefaults.containerShape(),
                    color = container,
                    border = AnpContainerDefaults.borderStroke(container),
                ) {
                    Text(item.name, Modifier.padding(14.dp), style = MaterialTheme.typography.bodyLarge)
                }
            }
        }
        Button(onClick = onBack, modifier = Modifier.fillMaxWidth()) { Text(stringResource(R.string.action_back)) }
    }
}

/** [value] in units of 10^-[scale] reais. */
private fun money(value: Long, scale: Int, locale: Locale, maxDigits: Int): String = NumberFormat.getCurrencyInstance(locale).apply {
    currency = Currency.getInstance("BRL")
    minimumFractionDigits = 2
    maximumFractionDigits = maxDigits
}.format(BigDecimal.valueOf(value, scale))

private fun formatIsoDay(iso: String, locale: Locale): String =
    LocalDate.parse(iso).format(DateTimeFormatter.ofLocalizedDate(FormatStyle.SHORT).withLocale(locale))

internal fun formatDay(millis: Long, locale: Locale): String =
    Instant.ofEpochMilli(millis).atZone(ZoneId.systemDefault()).toLocalDate()
        .format(DateTimeFormatter.ofLocalizedDate(FormatStyle.SHORT).withLocale(locale))
