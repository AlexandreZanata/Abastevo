package com.anpfuel.app.ui.stations

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheetProperties
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LifecycleEventEffect
import com.anpfuel.app.R
import com.anpfuel.app.mapper.FuelProductI18n
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.FilterChip
import com.anpfuel.app.ui.designsystem.ModalBottomSheet
import com.anpfuel.app.ui.designsystem.OutlinedButton
import com.anpfuel.app.ui.model.StationPriceUiModel
import com.anpfuel.data.local.preferences.PersonalDiscountStore
import com.anpfuel.domain.rule.DiscountComparison
import com.anpfuel.domain.rule.DiscountPayment
import com.anpfuel.domain.rule.PersonalDiscount
import com.anpfuel.domain.rule.DetourSavings
import com.anpfuel.domain.valueobject.FuelProduct
import java.text.NumberFormat
import java.time.Duration
import java.time.LocalDate
import java.time.ZonedDateTime
import java.time.format.DateTimeParseException
import java.util.Locale
import kotlin.math.absoluteValue
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

private fun DiscountPayment.label() = when (this) {
    DiscountPayment.CASH -> R.string.enterprise_fuelings_payment_cash
    DiscountPayment.PIX -> R.string.enterprise_fuelings_payment_pix
    DiscountPayment.CREDIT -> R.string.enterprise_fuelings_payment_credit
    DiscountPayment.DEBIT -> R.string.enterprise_fuelings_payment_debit
    DiscountPayment.FUEL_CARD -> R.string.enterprise_fuelings_payment_fuel_card
    DiscountPayment.APP -> R.string.map_sheet_condition_app
    DiscountPayment.AGREEMENT -> R.string.discount_agreement
}

internal fun netSuffix(net: Long): Int = when {
    net > 0 -> R.string.detour_net_saving_suffix
    net < 0 -> R.string.detour_net_loss_suffix
    else -> R.string.detour_net_tie_suffix
}

private fun discountRows(stations: List<StationPriceUiModel>, fuel: FuelProduct): Map<String, StationPriceUiModel> =
    if (!DiscountComparison.eligible(fuel)) emptyMap()
    else stations.filter { it.product == fuel && it.pump != null }.associateBy { it.cnpjDigits }

@Composable
internal fun PersonalDiscountsButton(stations: List<StationPriceUiModel>, fuel: FuelProduct, draft: DiscountDraft) {
    val rows = remember(stations, fuel) { discountRows(stations, fuel) }
    if (rows.isEmpty()) return
    val form = draft.of(fuel)
    OutlinedButton(onClick = { form.open = true }, modifier = Modifier.fillMaxWidth()) {
        Text(stringResource(R.string.discount_open))
    }
}

/** Belongs outside the station list: its row can leave the screen when the device rotates, and the sheet must not. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun PersonalDiscountsSheet(stations: List<StationPriceUiModel>, fuel: FuelProduct, draft: DiscountDraft) {
    val rows = remember(stations, fuel) { discountRows(stations, fuel) }
    val form = draft.of(fuel)
    if (rows.isEmpty() || !form.open) return
    val sheet = rememberModalBottomSheetState(skipPartiallyExpanded = true)
    val coroutine = rememberCoroutineScope()
    ModalBottomSheet(
        onDismissRequest = form::close,
        sheetState = sheet,
        // The sheet itself would also close from the offer editor, so Back is decided in here.
        properties = ModalBottomSheetProperties(shouldDismissOnBackPress = false),
    ) {
        BackHandler { coroutine.launch { sheet.hide(); form.close() } }
        DiscountList(rows, fuel, form)
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun DiscountList(rows: Map<String, StationPriceUiModel>, fuel: FuelProduct, form: DiscountForm) {
    val context = LocalContext.current.applicationContext
    val store = remember(context) { PersonalDiscountStore(context) }
    var saved by remember { mutableStateOf<Set<PersonalDiscount>?>(null) }
    LaunchedEffect(store) { saved = store.load() }
    var today by remember { mutableStateOf(LocalDate.now()) }
    LifecycleEventEffect(Lifecycle.Event.ON_RESUME) { today = LocalDate.now() }
    LaunchedEffect(today) {
        val now = ZonedDateTime.now()
        val midnight = today.plusDays(1).atStartOfDay(now.zone)
        delay(Duration.between(now, midnight).toMillis().coerceAtLeast(0) + 1)
        today = LocalDate.now()
    }
    val offers = saved
    if (offers == null) {
        CircularProgressIndicator(modifier = Modifier.padding(16.dp))
        return
    }
    val payment = form.payment
    val distances = form.distances
    val state = rememberLazyListState()
    val coroutine = rememberCoroutineScope()
    val selected = form.editing?.let(rows::get)
    if (selected != null) {
        EditDiscount(
            selected, fuel, payment, today, offers, form.offer(selected.cnpjDigits),
            save = { next ->
                val success = store.save(offers, next)
                saved = if (success) next else store.load()
                success
            },
            setDistance = { extra ->
                form.distances = distances + (selected.cnpjDigits to extra)
                form.editing = null
                coroutine.launch { state.scrollToItem(0) }
            },
            back = { form.editing = null },
        )
        return
    }
    val ranked = remember(rows, offers, payment, today, form.near, form.litres, form.efficiency, distances) {
        DiscountComparison.rank(
            rows.values.mapNotNull { it.pump }, offers, fuel, payment, today, form.near, form.litres, form.efficiency, distances,
        )
    }
    val money = remember { NumberFormat.getCurrencyInstance(Locale.forLanguageTag("pt-BR")) }
    fun format(cents: Long) = money.format(cents.toBigDecimal().movePointLeft(2))
    LazyColumn(
        modifier = Modifier.fillMaxWidth().imePadding().padding(horizontal = 16.dp),
        state = state, verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        item {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Text(stringResource(R.string.discount_open), style = MaterialTheme.typography.titleLarge)
                Text(stringResource(FuelProductI18n.toStringRes(fuel)))
                Text(stringResource(R.string.discount_help))
                Text(stringResource(R.string.detour_hint))
                Text(stringResource(R.string.discount_payment), style = MaterialTheme.typography.labelLarge)
                FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    DiscountPayment.entries.forEach { option ->
                        FilterChip(
                            selected = payment == option,
                            onClick = { form.choose(option) },
                            label = { Text(stringResource(option.label())) },
                        )
                    }
                }
                DiscountField(R.string.detour_near, form.near) { form.near = it }
                DiscountField(R.string.detour_volume, form.litres) { form.litres = it }
                DiscountField(R.string.detour_consumption, form.efficiency) { form.efficiency = it }
                OutlinedButton(onClick = form::close, modifier = Modifier.fillMaxWidth()) { Text(stringResource(R.string.action_back)) }
            }
        }
        items(ranked, key = { it.quote.id }) { offer ->
            val row = rows.getValue(offer.quote.id)
            Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                HorizontalDivider()
                PriceHeader(row)
                offer.personal?.let {
                    Text(stringResource(R.string.discount_price, format(it)), color = MaterialTheme.colorScheme.primary)
                }
                distances[offer.quote.id]?.takeIf { it.isNotEmpty() }?.let { km ->
                    Text(stringResource(R.string.discount_distance, km))
                    val net = offer.net
                    if (net != null) {
                        // The words carry the sign: a loss must not read as a saving with a minus in front.
                        val result = format(net.absoluteValue) + " " + stringResource(netSuffix(net))
                        Text(stringResource(R.string.discount_net, result), style = MaterialTheme.typography.titleMedium)
                    } else if (row.collectedAtLabel != null) {
                        Text(stringResource(R.string.detour_status_incomplete))
                    }
                }
                OutlinedButton(onClick = { form.editing = row.cnpjDigits }, modifier = Modifier.fillMaxWidth()) {
                    Text(stringResource(R.string.discount_edit))
                }
            }
        }
    }
}

@Composable
private fun PriceHeader(row: StationPriceUiModel) {
    Text(row.displayName, style = MaterialTheme.typography.titleMedium)
    Text(row.address)
    Text(stringResource(R.string.detour_basis_short, row.collectedAtLabel ?: stringResource(R.string.source_badge_unknown)))
    Text(row.priceFormatted)
}

@Composable
private fun DiscountField(label: Int, value: String, keyboard: KeyboardType = KeyboardType.Decimal, edit: (String) -> Unit) {
    OutlinedTextField(
        value, onValueChange = { if (it.length <= 20) edit(it) },
        label = { Text(stringResource(label)) }, keyboardOptions = KeyboardOptions(keyboardType = keyboard),
        singleLine = true, modifier = Modifier.fillMaxWidth(),
    )
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun EditDiscount(
    row: StationPriceUiModel,
    fuel: FuelProduct,
    payment: DiscountPayment,
    today: LocalDate,
    offers: Set<PersonalDiscount>,
    form: OfferForm,
    save: suspend (Set<PersonalDiscount>) -> Boolean,
    setDistance: (String) -> Unit,
    back: () -> Unit,
) {
    val quote = requireNotNull(row.pump)
    val brand = quote.discountBrand
    val byBrand = form.byBrand && brand != null
    val percent = form.percent
    val amount = form.amount
    val expiry = form.expiry
    val extra = form.extra
    var saving by remember { mutableStateOf(false) }
    var failed by remember { mutableStateOf(false) }
    val scope = rememberCoroutineScope()
    fun persist(next: Set<PersonalDiscount>) {
        if (saving) return
        saving = true
        scope.launch {
            failed = !save(next)
            if (!failed) form.amount = ""
            saving = false
        }
    }
    BackHandler { if (!saving) back() }
    Column(
        modifier = Modifier.fillMaxWidth().imePadding().verticalScroll(rememberScrollState()).padding(16.dp),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        PriceHeader(row)
        Text(stringResource(FuelProductI18n.toStringRes(fuel)))
        Text(stringResource(payment.label()))
        OutlinedButton(onClick = back, enabled = !saving, modifier = Modifier.fillMaxWidth()) {
            Text(stringResource(R.string.action_back))
        }
        DiscountField(R.string.detour_distance, extra) { form.extra = it }
        val distanceValid = extra.isEmpty() || DetourSavings.validDistance(extra)
        if (!distanceValid) Text(stringResource(R.string.discount_bad_distance), color = MaterialTheme.colorScheme.error)
        Button(onClick = { setDistance(extra) }, enabled = distanceValid && !saving, modifier = Modifier.fillMaxWidth()) {
            Text(stringResource(R.string.discount_apply))
        }
        HorizontalDivider()
        FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            FilterChip(!byBrand, onClick = { form.byBrand = false }, label = { Text(stringResource(R.string.discount_here)) })
            if (brand != null) {
                FilterChip(byBrand, onClick = { form.byBrand = true }, label = { Text(stringResource(R.string.discount_brand, brand)) })
            }
        }
        FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            FilterChip(!percent, onClick = { form.choosePercent(false) }, label = { Text(stringResource(R.string.discount_flat)) })
            FilterChip(percent, onClick = { form.choosePercent(true) }, label = { Text(stringResource(R.string.discount_percent)) })
        }
        DiscountField(if (percent) R.string.discount_percent else R.string.discount_flat, amount) { form.amount = it }
        DiscountField(R.string.discount_expiry, expiry, KeyboardType.Text) { form.expiry = it }
        val date = try {
            LocalDate.parse(expiry)
        } catch (_: DateTimeParseException) {
            null
        }
        val value = PersonalDiscount.parseAmount(amount, percent)
        val newOffer = if (date != null && date >= today && value != null) {
            PersonalDiscount(if (byBrand) brand.orEmpty() else quote.id, byBrand, fuel, payment, date, value, percent)
                .takeIf { it.applyTo(quote) != null }
        } else null
        if (amount.isNotEmpty() && expiry.isNotEmpty() && newOffer == null) {
            Text(stringResource(R.string.discount_invalid), color = MaterialTheme.colorScheme.error)
        }
        Button(
            onClick = { newOffer?.let { persist(offers + it) } },
            enabled = newOffer != null && newOffer !in offers && !saving, modifier = Modifier.fillMaxWidth(),
        ) {
            Text(stringResource(R.string.discount_add))
        }
        if (failed) Text(stringResource(R.string.state_error_title), color = MaterialTheme.colorScheme.error)
        offers.filter { it.fuel == fuel && it.payment == payment && it.matches(quote) }.forEach { offer ->
            val target = if (offer.byBrand) stringResource(R.string.discount_brand, offer.target) else stringResource(R.string.discount_here)
            val units = if (offer.percent) {
                NumberFormat.getPercentInstance().apply { maximumFractionDigits = 2 }.format(offer.amount.toBigDecimal().movePointLeft(4))
            } else {
                NumberFormat.getCurrencyInstance(Locale.forLanguageTag("pt-BR")).format(offer.amount.toBigDecimal().movePointLeft(2))
            }
            OutlinedButton(onClick = { persist(offers - offer) }, enabled = !saving, modifier = Modifier.fillMaxWidth()) {
                Text(stringResource(R.string.discount_remove, target, units, offer.expiry.toString()))
            }
        }
    }
}
