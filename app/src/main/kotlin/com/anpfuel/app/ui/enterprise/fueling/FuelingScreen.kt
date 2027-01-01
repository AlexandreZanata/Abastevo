package com.anpfuel.app.ui.enterprise.fueling

import androidx.compose.material.icons.filled.LocalGasStation
import androidx.compose.material.icons.Icons
import com.anpfuel.app.ui.enterprise.EnterpriseShortcut
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.text.KeyboardOptions
import com.anpfuel.app.ui.designsystem.Button
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.MaterialTheme
import com.anpfuel.app.ui.designsystem.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.RadioButton
import androidx.compose.material3.Text
import com.anpfuel.app.ui.designsystem.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import com.anpfuel.app.R
import com.anpfuel.app.ui.enterprise.EnterpriseDataNotice
import com.anpfuel.app.ui.enterprise.CostTripPicker
import com.anpfuel.app.ui.enterprise.rememberStepListState
import com.anpfuel.application.enterprise.trip.TripCostOption
import com.anpfuel.app.ui.enterprise.attachment.AttachmentRows
import com.anpfuel.app.ui.enterprise.attachment.canSendRecord
import com.anpfuel.app.ui.enterprise.attachment.ReceiptCaptureCard
import com.anpfuel.app.ui.enterprise.attachment.ReceiptEditor
import com.anpfuel.app.ui.enterprise.attachment.ReceiptCaptureUi
import com.anpfuel.app.ui.enterprise.attachment.localFailureText
import com.anpfuel.app.ui.enterprise.fleet.EnterpriseAssetPicker
import com.anpfuel.app.ui.enterprise.NextStep
import com.anpfuel.app.ui.enterprise.nextStep
import com.anpfuel.app.ui.enterprise.reasonText
import com.anpfuel.app.ui.enterprise.statusText
import com.anpfuel.app.ui.theme.AnpContainerDefaults
import com.anpfuel.application.enterprise.attachment.ReceiptDraft
import com.anpfuel.application.enterprise.fleet.MyAssetsViewState
import com.anpfuel.application.enterprise.fueling.FuelingAuthorForm
import com.anpfuel.application.enterprise.fueling.FuelingForm
import com.anpfuel.application.enterprise.fueling.FuelingCity
import com.anpfuel.application.enterprise.fueling.FuelingSearch
import com.anpfuel.application.enterprise.fueling.FuelingMatches
import com.anpfuel.application.enterprise.fueling.FuelingStation
import com.anpfuel.domain.enterprise.fueling.FuelingStationLink
import com.anpfuel.domain.enterprise.fueling.FuelingPriceCondition
import androidx.compose.foundation.selection.selectableGroup
import kotlinx.coroutines.ensureActive
import com.anpfuel.application.enterprise.fueling.FuelingViewState
import com.anpfuel.application.enterprise.fueling.FuelingWarnings
import com.anpfuel.application.enterprise.trip.TripCapture
import com.anpfuel.application.enterprise.trip.TripMeterChoice
import com.anpfuel.domain.enterprise.fleet.AssetKind
import com.anpfuel.domain.enterprise.fleet.EnterpriseAssetChoice
import com.anpfuel.domain.enterprise.fueling.FillLevel
import com.anpfuel.domain.enterprise.fueling.FuelProduct
import com.anpfuel.domain.enterprise.fueling.FuelProducts
import com.anpfuel.domain.enterprise.fueling.FuelUnit
import com.anpfuel.domain.enterprise.fueling.FuelingAuthorChange
import com.anpfuel.domain.enterprise.fueling.FuelingAuthorReview
import com.anpfuel.domain.enterprise.fueling.FuelingChangeView
import com.anpfuel.domain.enterprise.fueling.FuelingEvidence
import com.anpfuel.domain.enterprise.fueling.FuelingReviewLine
import com.anpfuel.domain.enterprise.fueling.FuelingReviewState
import com.anpfuel.domain.enterprise.fueling.FuelingRevisionValues
import com.anpfuel.domain.enterprise.fueling.FuelingView
import com.anpfuel.domain.enterprise.fueling.Payer
import com.anpfuel.domain.enterprise.fueling.PaymentMethod
import com.anpfuel.domain.enterprise.meter.MeterEntryForm
import com.anpfuel.domain.enterprise.meter.MeterKind
import com.anpfuel.domain.enterprise.meter.ReadingFlag
import com.anpfuel.domain.enterprise.sync.EnterpriseSyncStatus
import java.math.BigDecimal
import java.time.Instant
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.time.format.FormatStyle

/*
 * SCR-FUEL-01/02 (EMP-FUEL-011, B-BR-EMP-455..460): a fueling is saved on the device first; its sync state comes only
 * from its own receipt and its receipt photo shows its own progress. No identifier, code or protocol word is shown.
 */

/** A chosen asset with the products and meters the protected FLEET-013 cache offers for it. */
internal class FuelingTarget(val choice: EnterpriseAssetChoice, val label: String, val products: List<FuelProduct>, val meters: List<TripMeterChoice>)

private sealed interface FuelingMode {
    data object Home : FuelingMode
    data object Picker : FuelingMode
    class Form(val target: FuelingTarget) : FuelingMode, ReceiptEditor {
        override val area = ReceiptEditor.Area.FUELING
        val product = mutableStateOf(target.products.first())
        val quantity = mutableStateOf("")
        var tankNumber by mutableStateOf<Int?>(null)
        var tankReason by mutableStateOf("")
        val paid = mutableStateOf("")
        val discount = mutableStateOf("")
        val price = mutableStateOf("")
        val fill = mutableStateOf(FillLevel.FULL)
        val payer = mutableStateOf(Payer.COMPANY)
        val payment = mutableStateOf(PaymentMethod.FUEL_CARD)
        val meter = mutableIntStateOf(if (target.meters.isEmpty()) -1 else 0)
        val reading = mutableStateOf("")
        val reason = mutableStateOf("")
        val place = mutableStateOf("")
        var choosingStation by mutableStateOf(false)
        var station by mutableStateOf<FuelingStation?>(null)
        var condition by mutableStateOf<FuelingPriceCondition?>(null)
        var linkedTripId by mutableStateOf<String?>(null)
    }
    class Receipt(val fuelingId: String) : FuelingMode, ReceiptEditor {
        override val area = ReceiptEditor.Area.FUELING
    }
    /** UC-FUEL-03: starts from the company's current values, never from an older local copy. */
    class Correction(val decision: FuelingAuthorReview, values: FuelingRevisionValues) : FuelingMode {
        val unit = values.product.unit
        var quantity by mutableStateOf(decimal(values.quantity, 3))
        var paid by mutableStateOf(decimal(values.paid, 2))
        var fill by mutableStateOf(values.fill)
    }
    class Cancellation : FuelingMode { var reason by mutableStateOf("") }
}

/** The payment methods offered offline (EDR-296): an agreement voucher is online-only and internal stock belongs to F6. */
internal val OFFLINE_PAYMENTS = listOf(PaymentMethod.FUEL_CARD, PaymentMethod.CREDIT_CARD, PaymentMethod.DEBIT_CARD, PaymentMethod.PIX,
    PaymentMethod.CASH, PaymentMethod.SUPPLIER_ACCOUNT, PaymentMethod.OTHER)

/** The products of the asset's cached tanks; every catalog product when the cache lists none (BR-FUEL-016 warns on the server). */
internal fun offeredProducts(codes: List<String>): List<FuelProduct> =
    codes.mapNotNull { code -> FuelProduct.entries.firstOrNull { it.name == code } }.ifEmpty { FuelProducts.all() }

@Composable
internal fun FuelingPanel(
    state: FuelingViewState,
    connected: Boolean,
    assets: MyAssetsViewState,
    onBack: () -> Unit,
    onRetry: () -> Unit,
    onOpen: (String?) -> Unit,
    onPick: () -> Unit,
    onChoose: (assetId: String, warningAccepted: Boolean) -> EnterpriseAssetChoice?,
    onSave: (EnterpriseAssetChoice, FuelingForm, ReceiptDraft?) -> Unit,
    warnings: (FuelingForm) -> FuelingWarnings,
    onSend: () -> Unit,
    modifier: Modifier = Modifier,
    capture: ReceiptCaptureUi? = null,
    onAttach: (String, ReceiptDraft) -> Unit = { _, _ -> },
    onReview: ((String) -> Unit)? = null,
    onChange: ((String, FuelingAuthorForm) -> Unit)? = null,
    catalog: (suspend (FuelingSearch) -> FuelingMatches?)? = null,
) {
    var mode by remember { mutableStateOf<FuelingMode>(FuelingMode.Home) }
    // A durable save closes the form and drops the unsaved photo; a refusal or failure keeps both.
    LaunchedEffect(state.lastSaved) { if (state.lastSaved != null && mode is FuelingMode.Form) { capture?.reset?.invoke(); mode = FuelingMode.Home } }
    LaunchedEffect(state.lastAttached) { if (state.lastAttached != null && mode is FuelingMode.Receipt) { capture?.reset?.invoke(); mode = FuelingMode.Home } }
    LaunchedEffect(state.lastChange) { if (state.lastChange != null && (mode is FuelingMode.Correction || mode is FuelingMode.Cancellation)) mode = FuelingMode.Home }
    LaunchedEffect(state.context?.partition, state.epoch) {
        val restored = capture?.returning as? FuelingMode
        if (restored == null) capture?.reset?.invoke()
        mode = restored ?: FuelingMode.Home
    }
    when (val current = mode) {
        FuelingMode.Picker -> EnterpriseAssetPicker(
            state = assets, connected = connected,
            onChoose = { id, warning ->
                val choice = onChoose(id, warning)
                val asset = assets.snapshot?.assets?.firstOrNull { it.asset.id == id }?.asset
                if (choice != null && asset != null) {
                    capture?.reset?.invoke()
                    mode = FuelingMode.Form(FuelingTarget(choice, listOf(asset.name, asset.fleetNumber, asset.plate).filter { it.isNotBlank() }.joinToString(" · "),
                        offeredProducts(asset.products), choice.meters.map { TripMeterChoice(it.id, it.segmentId, MeterKind.parse(it.kind.name), it.modulus) }))
                }
            },
            onCancel = { mode = FuelingMode.Home },
            modifier = modifier.testTag("enterprise-fueling-picker"),
            accepts = { it.kind != AssetKind.IMPLEMENT },
        )
        else -> LazyColumn(modifier.testTag("enterprise-fueling-panel").padding(16.dp),
            state = rememberStepListState(current::class, state.openFueling?.fact?.fuelingId, state.lastSaved, state.lastChange, state.lastAttached),
            verticalArrangement = Arrangement.spacedBy(12.dp)) {
            val open = state.openFueling
            item {
                Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
                    Text(stringResource(R.string.enterprise_fuelings_title), style = MaterialTheme.typography.headlineSmall,
                        modifier = Modifier.semantics { heading() })
                    TextButton(onClick = {
                        when {
                            current !is FuelingMode.Home -> { capture?.reset?.invoke(); mode = FuelingMode.Home }
                            open != null -> onOpen(null)
                            else -> onBack()
                        }
                    }, modifier = Modifier.fillMaxWidth().testTag("enterprise-fueling-back")) {
                        Text(stringResource(if (open == null && current is FuelingMode.Home) R.string.enterprise_fuelings_back_home else R.string.enterprise_fuelings_back_list))
                    }
                    state.context?.let { EnterpriseDataNotice(it.dataMode, R.string.enterprise_fuelings_synthetic_notice) }
                    if (current is FuelingMode.Home || current is FuelingMode.Receipt) Feedback(state, connected)
                }
            }
            if (state.error != null || state.unlockRequired || state.unrecoverable) item {
                FuelingCard(Modifier.testTag("enterprise-fueling-error")) {
                    Notice(stringResource(R.string.enterprise_fuelings_unavailable))
                    Button(onClick = onRetry, enabled = !state.busy, modifier = Modifier.fillMaxWidth().testTag("enterprise-fueling-retry")) {
                        Text(stringResource(R.string.enterprise_fuelings_retry))
                    }
                }
            } else if (!state.loaded) item {
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    CircularProgressIndicator(Modifier.testTag("enterprise-fueling-loading"))
                    Notice(stringResource(R.string.enterprise_fuelings_loading))
                }
            } else when (current) {
                is FuelingMode.Form -> item {
                    FuelingFormCard(current, state.tripOptions, state.busy, capture, catalog, connected, feedback = { Feedback(state, connected) }, warnings = warnings,
                        onChange = { onPick(); mode = FuelingMode.Picker },
                        onCancel = { capture?.reset?.invoke(); mode = FuelingMode.Home }) { form, draft -> onSave(current.target.choice, form, draft) }
                }
                is FuelingMode.Receipt -> if (capture != null) item {
                    ReceiptCaptureCard(stringResource(R.string.enterprise_fuelings_receipt_title), capture, state.busy,
                        onSave = { onAttach(current.fuelingId, it) }, onCancel = { capture.reset(); mode = FuelingMode.Home }, editor = current)
                }
                is FuelingMode.Correction -> if (open != null) item {
                    CorrectionCard(current, !state.busy && onChange != null && open.canCorrect(state.authorReview), { Feedback(state, connected) },
                        onBack = { mode = FuelingMode.Home }) { onChange?.invoke(open.fact.fuelingId, it) }
                }
                is FuelingMode.Cancellation -> if (open != null) item {
                    CancellationCard(current, !state.busy && onChange != null && open.canCancel(state.authorReview), { Feedback(state, connected) },
                        onBack = { mode = FuelingMode.Home }) { onChange?.invoke(open.fact.fuelingId, it) }
                }
                else -> if (open != null) item {
                    Detail(open, state.attachments[open.fact.operationId].orEmpty(), connected, state, capture != null, onReview,
                        onCorrect = if (onChange == null) null else { decision, values -> mode = FuelingMode.Correction(decision, values) },
                        onCancel = if (onChange == null) null else { { mode = FuelingMode.Cancellation() } },
                        onReceipt = { capture?.reset?.invoke(); mode = FuelingMode.Receipt(open.fact.fuelingId) }, onSend = onSend)
                } else {
                    if (state.context?.offersNewWork == true) item {
                        Button(onClick = { onPick(); mode = FuelingMode.Picker }, enabled = !state.busy,
                            modifier = Modifier.fillMaxWidth().heightIn(min = 56.dp).testTag("enterprise-fueling-new")) {
                            Text(stringResource(R.string.enterprise_fuelings_new))
                        }
                    }
                    if (state.fuelings.isEmpty()) item {
                        FuelingCard(Modifier.testTag("enterprise-fueling-empty")) { Text(stringResource(R.string.enterprise_fuelings_empty)) }
                    } else items(state.fuelings, key = { it.fact.fuelingId }) { view ->
                        Row(view, state.attachments[view.fact.operationId].orEmpty(), !state.busy) { onOpen(view.fact.fuelingId) }
                    }
                }
            }
        }
    }
}

@Composable
private fun Feedback(state: FuelingViewState, connected: Boolean) {
    if (!connected) Notice(stringResource(R.string.enterprise_fuelings_send_offline), Modifier.testTag("enterprise-fueling-offline"))
    if (state.busy) CircularProgressIndicator()
    val refusal = state.attachmentRefusal
    val message = when {
        state.changeUnavailable -> R.string.enterprise_fuelings_change_unavailable
        state.saveFailed || state.tripUnavailable -> R.string.enterprise_fuelings_save_failed
        state.captureInvalid -> R.string.enterprise_fuelings_capture_invalid
        state.responsibleUnknown -> R.string.enterprise_fuelings_responsible_unknown
        state.sendFailed -> R.string.enterprise_fuelings_send_failed
        state.lastSaved != null && state.receiptNotSaved -> R.string.enterprise_fuelings_saved_receipt_not_saved
        refusal != null -> localFailureText(refusal)
        state.lastSaved != null && state.lastAttached != null -> R.string.enterprise_fuelings_saved_with_receipt
        state.lastSaved != null -> R.string.enterprise_fuelings_saved
        state.lastChange != null -> R.string.enterprise_fuelings_change_saved
        state.lastAttached != null -> R.string.enterprise_receipts_saved
        else -> null
    }
    message?.let { Notice(stringResource(it), Modifier.testTag(if (state.lastSaved != null && !state.saveFailed) "enterprise-fueling-saved" else "enterprise-fueling-feedback")) }
    if (state.lastSaved != null && state.receiptNotSaved && refusal != null) Notice(stringResource(localFailureText(refusal)))
    if (state.attachmentsUnavailable) Notice(stringResource(R.string.enterprise_receipts_unavailable), Modifier.testTag("enterprise-fueling-receipts-unavailable"))
}

internal fun productText(product: FuelProduct): Int = when (product) {
    FuelProduct.ETHANOL -> R.string.enterprise_fuelings_product_ethanol
    FuelProduct.GASOLINE_REGULAR -> R.string.enterprise_fuelings_product_gasoline_regular
    FuelProduct.GASOLINE_ADDITIVED -> R.string.enterprise_fuelings_product_gasoline_additived
    FuelProduct.GASOLINE_PREMIUM_GRADE -> R.string.enterprise_fuelings_product_gasoline_premium
    FuelProduct.DIESEL_S10 -> R.string.enterprise_fuelings_product_diesel_s10
    FuelProduct.DIESEL_S500 -> R.string.enterprise_fuelings_product_diesel_s500
    FuelProduct.CNG -> R.string.enterprise_fuelings_product_cng
    FuelProduct.ELECTRICITY -> R.string.enterprise_fuelings_product_electricity
    FuelProduct.ARLA_32 -> R.string.enterprise_fuelings_product_arla
}

internal fun unitText(unit: FuelUnit): Int = when (unit) {
    FuelUnit.L -> R.string.enterprise_fuelings_unit_l
    FuelUnit.M3 -> R.string.enterprise_fuelings_unit_m3
    FuelUnit.KWH -> R.string.enterprise_fuelings_unit_kwh
}

private fun fillText(fill: FillLevel): Int = when (fill) {
    FillLevel.FULL -> R.string.enterprise_fuelings_fill_full
    FillLevel.PARTIAL -> R.string.enterprise_fuelings_fill_partial
    FillLevel.UNKNOWN -> R.string.enterprise_fuelings_fill_unknown
}

private fun payerText(payer: Payer): Int = when (payer) {
    Payer.COMPANY -> R.string.enterprise_fuelings_payer_company
    Payer.EMPLOYEE -> R.string.enterprise_fuelings_payer_employee
}

private fun paymentText(method: PaymentMethod): Int = when (method) {
    PaymentMethod.CASH -> R.string.enterprise_fuelings_payment_cash
    PaymentMethod.PIX -> R.string.enterprise_fuelings_payment_pix
    PaymentMethod.DEBIT_CARD -> R.string.enterprise_fuelings_payment_debit
    PaymentMethod.CREDIT_CARD -> R.string.enterprise_fuelings_payment_credit
    PaymentMethod.FUEL_CARD -> R.string.enterprise_fuelings_payment_fuel_card
    PaymentMethod.SUPPLIER_ACCOUNT -> R.string.enterprise_fuelings_payment_supplier
    PaymentMethod.AGREEMENT_VOUCHER, PaymentMethod.INTERNAL_STOCK, PaymentMethod.OTHER -> R.string.enterprise_fuelings_payment_other
}

private fun reviewText(line: FuelingReviewLine): Int = when (line) {
    FuelingReviewLine.NOT_SENT -> R.string.enterprise_fuelings_review_not_sent
    FuelingReviewLine.AWAITING_APPROVAL -> R.string.enterprise_fuelings_review_awaiting
    FuelingReviewLine.NEEDS_REVIEW -> R.string.enterprise_fuelings_review_needs
    FuelingReviewLine.REFUSED -> R.string.enterprise_fuelings_review_refused
    FuelingReviewLine.CANCELLED -> R.string.enterprise_fuelings_review_cancelled
}

internal fun decimal(units: Long, scale: Int): String = BigDecimal.valueOf(units, scale).stripTrailingZeros().toPlainString().replace('.', ',')

@Composable
private fun Row(view: FuelingView, receipts: List<com.anpfuel.domain.enterprise.attachment.AttachmentView>, enabled: Boolean, onOpen: () -> Unit) {
    val fact = view.fact
    FuelingCard(Modifier.testTag("enterprise-fueling-row-${fact.fuelingId}")) {
        Text(stringResource(productText(fact.quantity.product)), style = MaterialTheme.typography.titleMedium)
        Text(formatted(fact.declared.occurredAt))
        Text(stringResource(R.string.enterprise_fuelings_quantity_paid, decimal(view.corrected?.quantity ?: fact.quantity.amount, 3), stringResource(unitText(fact.quantity.unit)),
            decimal(view.corrected?.paid ?: fact.amounts.paid, 2)))
        StatusChip(view.sync, view.code, "enterprise-fueling-row-sync-${fact.fuelingId}")
        if (view.review == FuelingReviewLine.CANCELLED) Text(stringResource(R.string.enterprise_fuelings_review_cancelled))
        else view.changes.firstOrNull()?.takeIf { !it.accepted }?.let { own ->
            Text(stringResource(changeTitle(own)), style = MaterialTheme.typography.titleSmall)
            StatusChip(own.sync, own.code, "enterprise-fueling-row-change-${fact.fuelingId}")
        }
        AttachmentRows(receipts, "enterprise-fueling-row-receipt-${fact.fuelingId}", null)
        OutlinedButton(onClick = onOpen, enabled = enabled, modifier = Modifier.fillMaxWidth().heightIn(min = 48.dp)
            .testTag("enterprise-fueling-open-${fact.fuelingId}")) { Text(stringResource(R.string.enterprise_fuelings_open)) }
    }
}

@Composable
private fun StatusChip(sync: EnterpriseSyncStatus, code: String?, tag: String) {
    val status = stringResource(statusText(sync))
    val reason = code?.takeIf { sync == EnterpriseSyncStatus.NEEDS_REVIEW || sync == EnterpriseSyncStatus.REJECTED }
        ?.let { stringResource(reasonText(it)) }
    Column(Modifier.testTag(tag).semantics(mergeDescendants = true) { stateDescription = listOfNotNull(status, reason).joinToString(". ") }) {
        Text(stringResource(R.string.enterprise_fuelings_record_status, status), style = MaterialTheme.typography.labelLarge)
        reason?.let { Text(stringResource(R.string.enterprise_fuelings_reason, it)) }
    }
}

private fun changeTitle(own: FuelingChangeView): Int =
    if (own.change is FuelingAuthorChange.Cancellation) R.string.enterprise_fuelings_change_cancellation_label else R.string.enterprise_fuelings_change_correction_label

private fun changeState(own: FuelingChangeView): Int {
    val cancellation = own.change is FuelingAuthorChange.Cancellation
    return when {
        own.waiting -> if (cancellation) R.string.enterprise_fuelings_change_cancellation_waiting else R.string.enterprise_fuelings_change_correction_waiting
        own.accepted -> if (cancellation) R.string.enterprise_fuelings_change_cancellation_accepted else R.string.enterprise_fuelings_change_correction_accepted
        own.sync == EnterpriseSyncStatus.NEEDS_REVIEW -> R.string.enterprise_fuelings_change_held
        else -> R.string.enterprise_fuelings_change_refused
    }
}

/** The author's latest change, with its own delivery state. A delivery is never shown as a company decision. */
@Composable
private fun OwnChange(own: FuelingChangeView, unit: FuelUnit) {
    Column(Modifier.testTag("enterprise-fueling-change"), verticalArrangement = Arrangement.spacedBy(4.dp)) {
        Text(stringResource(changeTitle(own)), style = MaterialTheme.typography.titleSmall, modifier = Modifier.semantics { heading() })
        when (val change = own.change) {
            is FuelingAuthorChange.Correction -> Text(stringResource(R.string.enterprise_fuelings_quantity_paid, decimal(change.quantity, 3),
                stringResource(unitText(unit)), decimal(change.paid, 2)) + " · " + stringResource(fillText(change.fill)))
            is FuelingAuthorChange.Cancellation -> if (change.reason.isNotEmpty()) Text(stringResource(R.string.enterprise_fuelings_reason, change.reason))
        }
        StatusChip(own.sync, own.code, "enterprise-fueling-change-sync")
        Notice(stringResource(changeState(own)), Modifier.testTag("enterprise-fueling-change-state"))
    }
}

@Composable
private fun CorrectionCard(editor: FuelingMode.Correction, enabled: Boolean, feedback: @Composable () -> Unit, onBack: () -> Unit, onSign: (FuelingAuthorForm) -> Unit) {
    FuelingCard(Modifier.testTag("enterprise-fueling-correction")) {
        Text(stringResource(R.string.enterprise_fuelings_change_correction_title), style = MaterialTheme.typography.titleMedium, modifier = Modifier.semantics { heading() })
        Text(stringResource(R.string.enterprise_fuelings_reason, editor.decision.reason), modifier = Modifier.testTag("enterprise-fueling-correction-reason"))
        Text(stringResource(R.string.enterprise_fuelings_change_correction_copy))
        OutlinedTextField(value = editor.quantity, onValueChange = { editor.quantity = it },
            label = { Text(stringResource(R.string.enterprise_fuelings_quantity, stringResource(unitText(editor.unit)))) },
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Decimal), singleLine = true, modifier = Modifier.fillMaxWidth().testTag("enterprise-fueling-correction-quantity"))
        OutlinedTextField(value = editor.paid, onValueChange = { editor.paid = it }, label = { Text(stringResource(R.string.enterprise_fuelings_paid)) },
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Decimal), singleLine = true, modifier = Modifier.fillMaxWidth().testTag("enterprise-fueling-correction-paid"))
        Text(stringResource(R.string.enterprise_fuelings_fill), style = MaterialTheme.typography.titleSmall)
        FillLevel.entries.forEach { f -> Choice(stringResource(fillText(f)), editor.fill == f, "enterprise-fueling-correction-fill-${f.name}") { editor.fill = f } }
        feedback()
        Button(onClick = { onSign(FuelingAuthorForm.Correction(editor.quantity, editor.paid, editor.fill)) },
            enabled = enabled && editor.quantity.isNotBlank() && editor.paid.isNotBlank(),
            modifier = Modifier.fillMaxWidth().heightIn(min = 56.dp).testTag("enterprise-fueling-correction-sign")) { Text(stringResource(R.string.enterprise_fuelings_change_sign_correction)) }
        TextButton(onClick = onBack, modifier = Modifier.fillMaxWidth().heightIn(min = 48.dp).testTag("enterprise-fueling-change-back")) {
            Text(stringResource(R.string.enterprise_fuelings_change_back))
        }
    }
}

@Composable
private fun CancellationCard(editor: FuelingMode.Cancellation, enabled: Boolean, feedback: @Composable () -> Unit, onBack: () -> Unit, onSign: (FuelingAuthorForm) -> Unit) {
    FuelingCard(Modifier.testTag("enterprise-fueling-cancellation")) {
        Text(stringResource(R.string.enterprise_fuelings_change_cancellation_title), style = MaterialTheme.typography.titleMedium, modifier = Modifier.semantics { heading() })
        Text(stringResource(R.string.enterprise_fuelings_change_cancellation_copy))
        OutlinedTextField(value = editor.reason, onValueChange = { editor.reason = it }, label = { Text(stringResource(R.string.enterprise_fuelings_change_cancellation_reason)) },
            singleLine = true, modifier = Modifier.fillMaxWidth().testTag("enterprise-fueling-cancellation-reason"))
        feedback()
        Button(onClick = { onSign(FuelingAuthorForm.Cancellation(editor.reason)) }, enabled = enabled,
            modifier = Modifier.fillMaxWidth().heightIn(min = 56.dp).testTag("enterprise-fueling-cancellation-sign")) { Text(stringResource(R.string.enterprise_fuelings_change_sign_cancellation)) }
        TextButton(onClick = onBack, modifier = Modifier.fillMaxWidth().heightIn(min = 48.dp).testTag("enterprise-fueling-change-back")) {
            Text(stringResource(R.string.enterprise_fuelings_change_back))
        }
    }
}

@Composable
private fun Detail(view: FuelingView, receipts: List<com.anpfuel.domain.enterprise.attachment.AttachmentView>, connected: Boolean, state: FuelingViewState,
    captureEnabled: Boolean, onReview: ((String) -> Unit)?, onCorrect: ((FuelingAuthorReview, FuelingRevisionValues) -> Unit)?, onCancel: (() -> Unit)?,
    onReceipt: () -> Unit, onSend: () -> Unit) {
    val fact = view.fact
    val busy = state.busy
    FuelingCard(Modifier.testTag("enterprise-fueling-detail")) {
        Text(stringResource(productText(fact.quantity.product)), style = MaterialTheme.typography.titleMedium, modifier = Modifier.semantics { heading() })
        Text(formatted(fact.declared.occurredAt))
        if (fact.linkedTripId != null && view.code != "ORPHAN_REFERENCE") Text(stringResource(R.string.enterprise_cost_trip_requested))
        Text(stringResource(R.string.enterprise_fuelings_quantity_value, decimal(fact.quantity.amount, 3), stringResource(unitText(fact.quantity.unit))))
        Text(stringResource(R.string.enterprise_fuelings_paid_value, decimal(fact.amounts.paid, 2)), modifier = Modifier.testTag("enterprise-fueling-detail-paid"))
        fact.amounts.discount?.let { Text(stringResource(R.string.enterprise_fuelings_discount_value, decimal(it, 2))) }
        fact.amounts.unitPrice?.let { Text(stringResource(R.string.enterprise_fuelings_price_value, decimal(it, 3), stringResource(unitText(fact.quantity.unit)))) }
        Text(stringResource(fillText(fact.fill)))
        Text(stringResource(payerText(fact.payer)) + " · " + stringResource(paymentText(fact.payment)))
        when (val evidence = fact.evidence) {
            is FuelingEvidence.Absent -> Text(stringResource(R.string.enterprise_fuelings_reading_absent_reason, evidence.reason))
            is FuelingEvidence.Reading -> Text(if (evidence.value.kind == MeterKind.ODOMETER)
                stringResource(R.string.enterprise_fuelings_reading_km, decimal(evidence.value.units, 3))
                else stringResource(R.string.enterprise_fuelings_reading_hours, BigDecimal.valueOf(evidence.value.units).divide(BigDecimal.valueOf(3600), 2,
                    java.math.RoundingMode.DOWN).stripTrailingZeros().toPlainString().replace('.', ',')))
        }
        fact.placeName?.let { Text(stringResource(R.string.enterprise_fuelings_place_value, it)) }
        fact.stationLink?.let { link ->
            Text(stringResource(R.string.enterprise_fuelings_catalog_linked, stringResource(conditionText(link.condition))))
        }
        StatusChip(view.sync, view.code, "enterprise-fueling-sync")
        val accepted = view.review == FuelingReviewLine.AWAITING_APPROVAL
        val decision = view.current(state.authorReview)
        val status = when (decision?.state) {
            null -> reviewText(view.review)
            FuelingReviewState.SUBMITTED -> R.string.enterprise_fuelings_review_awaiting
            FuelingReviewState.IN_REVIEW -> R.string.enterprise_trips_review_checking
            FuelingReviewState.APPROVED -> R.string.enterprise_fuelings_review_approved
            FuelingReviewState.RETURNED -> R.string.enterprise_fuelings_review_returned
            FuelingReviewState.REJECTED -> R.string.enterprise_fuelings_review_rejected
            FuelingReviewState.CANCELLED -> R.string.enterprise_fuelings_review_cancelled
            FuelingReviewState.DRAFT -> error("Unsupported fueling review")
        }
        Notice(stringResource(status), Modifier.testTag("enterprise-fueling-review"))
        if (decision != null) {
            Text(stringResource(R.string.enterprise_trips_review_recorded, decision.revision, formatted(decision.recordedAt)),
                modifier = Modifier.testTag("enterprise-fueling-review-version"))
            if (decision.reason.isNotEmpty()) Notice(stringResource(R.string.enterprise_fuelings_reason, decision.reason),
                Modifier.testTag("enterprise-fueling-review-reason"))
            // A change on its way already says who acts next, in its own card below.
            if (view.changes.none { it.waiting }) NextStep(nextStep(decision.state, onCorrect != null && view.canCorrect(decision)), "enterprise-fueling-review-next")
            decision.values?.takeIf { decision.revision > 1 }?.let { values ->
                Text(stringResource(R.string.enterprise_fuelings_change_company_values, decision.revision,
                    stringResource(R.string.enterprise_fuelings_quantity_paid, decimal(values.quantity, 3), stringResource(unitText(values.product.unit)), decimal(values.paid, 2)) +
                        " · " + stringResource(fillText(values.fill))), modifier = Modifier.testTag("enterprise-fueling-review-values"))
            }
        }
        view.changes.firstOrNull()?.let { OwnChange(it, fact.quantity.unit) }
        if (decision != null) {
            val values = decision.values
            if (onCorrect != null && values != null && view.canCorrect(decision)) Button(onClick = { onCorrect(decision, values) }, enabled = !busy,
                modifier = Modifier.fillMaxWidth().heightIn(min = 56.dp).testTag("enterprise-fueling-correct")) { Text(stringResource(R.string.enterprise_fuelings_change_correct)) }
            if (onCancel != null && view.canCancel(decision)) OutlinedButton(onClick = onCancel, enabled = !busy,
                modifier = Modifier.fillMaxWidth().heightIn(min = 48.dp).testTag("enterprise-fueling-author-cancel")) { Text(stringResource(R.string.enterprise_fuelings_change_cancel)) }
        }
        if (accepted && onReview != null) {
            if (state.reviewFailed != null) Notice(stringResource(R.string.enterprise_trips_review_unavailable))
            val refresh = { onReview(fact.fuelingId) }
            val modifier = Modifier.fillMaxWidth().heightIn(min = 48.dp).testTag("enterprise-fueling-review-refresh")
            // The correction is the main action while one is open.
            if (decision?.state == FuelingReviewState.RETURNED) OutlinedButton(onClick = refresh, enabled = connected && !busy, modifier = modifier) { Text(stringResource(R.string.enterprise_trips_review_refresh)) }
            else Button(onClick = refresh, enabled = connected && !busy, modifier = modifier) { Text(stringResource(R.string.enterprise_trips_review_refresh)) }
        }
        AttachmentRows(receipts, "enterprise-fueling-receipt", if (captureEnabled) onReceipt else null)
        if (captureEnabled) OutlinedButton(onClick = onReceipt, enabled = !busy,
            modifier = Modifier.fillMaxWidth().heightIn(min = 48.dp).testTag("enterprise-fueling-add-receipt")) {
            Text(stringResource(R.string.enterprise_fuelings_add_receipt))
        }
        if (view.code != "ORPHAN_REFERENCE" && (canSendRecord(view.sync, receipts) || view.changes.any { it.waiting })) OutlinedButton(onClick = onSend, enabled = connected && !busy, modifier = Modifier.fillMaxWidth().heightIn(min = 48.dp).testTag("enterprise-fueling-send")) {
            Text(stringResource(R.string.enterprise_fuelings_send_now))
        }
    }
}

@Composable
private fun Choice(text: String, selected: Boolean, tag: String, onSelect: () -> Unit) {
    androidx.compose.foundation.layout.Row(Modifier.fillMaxWidth().heightIn(min = 48.dp).selectable(selected, onClick = onSelect, role = Role.RadioButton).testTag(tag),
        verticalAlignment = Alignment.CenterVertically) {
        RadioButton(selected = selected, onClick = null)
        Text(text, modifier = Modifier.padding(start = 8.dp))
    }
}

@Composable
private fun FuelingFormCard(editor: FuelingMode.Form, tripOptions: List<TripCostOption>, busy: Boolean, capture: ReceiptCaptureUi?,
    catalog: (suspend (FuelingSearch) -> FuelingMatches?)?, connected: Boolean,
    feedback: @Composable () -> Unit, warnings: (FuelingForm) -> FuelingWarnings, onChange: () -> Unit,
    onCancel: () -> Unit, onSave: (FuelingForm, ReceiptDraft?) -> Unit) {
    val target = editor.target
    val trips = tripOptions.filter { it.assetId == target.choice.assetId }
    val selection = editor.linkedTripId
    val available = selection == null || trips.any { it.tripId == selection }
    var product by editor.product
    var quantity by editor.quantity
    var paid by editor.paid
    var discount by editor.discount
    var price by editor.price
    var fill by editor.fill
    var payer by editor.payer
    var payment by editor.payment
    var meter by editor.meter
    var reading by editor.reading
    var reason by editor.reason
    val link = editor.station?.let { station ->
        editor.condition?.takeIf { it.accepts(payment) }?.let { FuelingStationLink(station.ref, it) }
    }
    val capture1 = if (meter < 0) reason.takeIf { it.isNotBlank() }?.let { TripCapture.Absent(it) }
        else reading.trim().takeIf { it.isNotEmpty() }?.let { raw ->
            val m = target.meters[meter]
            TripCapture.Reading(m, if (m.kind == MeterKind.ODOMETER) MeterEntryForm.KM else MeterEntryForm.HOURS, raw.replace(',', '.'))
        }
    val tanks = target.choice.tanks.filter { product.name in it.products && product.unit == it.unit }
    val tank = tanks.singleOrNull() ?: tanks.singleOrNull { it.position + 1 == editor.tankNumber }
    val over = tank?.aboveCapacity(com.anpfuel.domain.enterprise.fueling.FuelingEntry.quantity(quantity)?.toLongOrNull() ?: 0L, product.unit) == true
    val form = capture1?.takeIf { available && !editor.choosingStation && (editor.station == null || link != null) &&
        quantity.isNotBlank() && paid.isNotBlank() &&
        (tanks.isEmpty() || tank != null) && (!over || editor.tankReason.isNotBlank()) }?.let {
        FuelingForm(product, quantity, paid, discount.takeIf { d -> d.isNotBlank() }, price.takeIf { p -> p.isNotBlank() }, fill, payer, payment, it,
            editor.place.value.takeIf { p -> p.isNotBlank() }, linkedTripId = selection, stationLink = link, tank = tank?.let { selected ->
                com.anpfuel.domain.enterprise.fueling.TankDeclaration(selected.position + 1, if (over) editor.tankReason.trim() else "")
            })
    }
    FuelingCard(Modifier.testTag("enterprise-fueling-form")) {
        Text(stringResource(R.string.enterprise_fuelings_form_title), style = MaterialTheme.typography.titleMedium, modifier = Modifier.semantics { heading() })
        Text(stringResource(R.string.enterprise_fuelings_asset_chosen, target.label), modifier = Modifier.testTag("enterprise-fueling-chosen"))
        TextButton(onClick = onChange, enabled = !busy, modifier = Modifier.fillMaxWidth()) { Text(stringResource(R.string.enterprise_fuelings_change_asset)) }
        CostTripPicker(trips, selection, !busy, { formatted(it) }) { editor.linkedTripId = it }
        Text(stringResource(R.string.enterprise_fuelings_product), style = MaterialTheme.typography.titleSmall)
        target.products.forEach { p -> Choice(stringResource(productText(p)), product == p, "enterprise-fueling-product-${p.name}") {
            if (p != product) { editor.tankNumber = null; editor.tankReason = "" }
            product = p
        } }
        val unit = stringResource(unitText(product.unit))
        for (candidate in tanks) {
            val capacity = candidate.capacity?.let { decimal(it, 3) + " " + unit } ?: stringResource(R.string.enterprise_work_unknown_capacity)
            Choice(stringResource(R.string.enterprise_work_tank, candidate.position + 1, capacity),
                tank == candidate, "enterprise-tank-${candidate.position}") {
                if (tank != candidate) editor.tankReason = ""
                editor.tankNumber = candidate.position + 1
            }
        }
        if (tanks.isEmpty()) Text(stringResource(R.string.enterprise_work_unknown_capacity), style = MaterialTheme.typography.bodySmall)
        OutlinedTextField(value = quantity, onValueChange = { quantity = it }, label = { Text(stringResource(R.string.enterprise_fuelings_quantity, unit)) },
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Decimal), singleLine = true, modifier = Modifier.fillMaxWidth().testTag("enterprise-fueling-quantity"))
        if (over) {
            Text(stringResource(R.string.enterprise_work_exceeds), style = MaterialTheme.typography.bodyMedium)
            OutlinedTextField(value = editor.tankReason, onValueChange = {
                if (it.codePointCount(0, it.length) <= 280 && it.none { c -> c.isISOControl() }) editor.tankReason = it
            }, label = { Text(stringResource(R.string.enterprise_work_why)) },
                modifier = Modifier.fillMaxWidth().testTag("enterprise-fueling-tank-reason"))
        }
        OutlinedTextField(value = paid, onValueChange = { paid = it }, label = { Text(stringResource(R.string.enterprise_fuelings_paid)) },
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Decimal), singleLine = true, modifier = Modifier.fillMaxWidth().testTag("enterprise-fueling-paid"))
        OutlinedTextField(value = price, onValueChange = { price = it }, label = { Text(stringResource(R.string.enterprise_fuelings_unit_price, unit)) },
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Decimal), singleLine = true, modifier = Modifier.fillMaxWidth().testTag("enterprise-fueling-price"))
        OutlinedTextField(value = discount, onValueChange = { discount = it }, label = { Text(stringResource(R.string.enterprise_fuelings_discount)) },
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Decimal), singleLine = true, modifier = Modifier.fillMaxWidth().testTag("enterprise-fueling-discount"))
        Text(stringResource(R.string.enterprise_fuelings_fill), style = MaterialTheme.typography.titleSmall)
        FillLevel.entries.forEach { f -> Choice(stringResource(fillText(f)), fill == f, "enterprise-fueling-fill-${f.name}") { fill = f } }
        Text(stringResource(R.string.enterprise_fuelings_payer), style = MaterialTheme.typography.titleSmall)
        Payer.entries.forEach { p -> Choice(stringResource(payerText(p)), payer == p, "enterprise-fueling-payer-${p.name}") { payer = p } }
        Text(stringResource(R.string.enterprise_fuelings_payment), style = MaterialTheme.typography.titleSmall)
        OFFLINE_PAYMENTS.forEach { m -> Choice(stringResource(paymentText(m)), payment == m, "enterprise-fueling-payment-${m.name}") {
            payment = m
            if (editor.condition?.accepts(m) == false) editor.condition = null
        } }
        Text(stringResource(R.string.enterprise_fuelings_reading), style = MaterialTheme.typography.titleSmall)
        if (target.meters.isEmpty()) Text(stringResource(R.string.enterprise_fuelings_no_meter))
        target.meters.forEachIndexed { index, m ->
            Choice(stringResource(if (m.kind == MeterKind.ODOMETER) R.string.enterprise_fuelings_meter_odometer else R.string.enterprise_fuelings_meter_hours),
                meter == index, "enterprise-fueling-meter-$index") { meter = index }
        }
        Choice(stringResource(R.string.enterprise_fuelings_reading_absent), meter < 0, "enterprise-fueling-meter-absent") { meter = -1 }
        if (meter >= 0) OutlinedTextField(value = reading, onValueChange = { reading = it }, label = { Text(stringResource(R.string.enterprise_fuelings_reading)) },
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Decimal), singleLine = true, modifier = Modifier.fillMaxWidth().testTag("enterprise-fueling-reading-value"))
        else OutlinedTextField(value = reason, onValueChange = { reason = it }, label = { Text(stringResource(R.string.enterprise_fuelings_absence_reason)) },
            modifier = Modifier.fillMaxWidth().testTag("enterprise-fueling-reading-reason"))
        FuelingPlace(editor, catalog, connected, busy)
        // Warnings inform, people decide (BR-FUEL-017): never a block.
        val flags = form?.let(warnings)
        if (flags?.arithmeticMismatch == true) Notice(stringResource(R.string.enterprise_fuelings_warning_arithmetic), Modifier.testTag("enterprise-fueling-warning-arithmetic"))
        if (flags != null && ReadingFlag.READING_BELOW_PREVIOUS in flags.reading) Notice(stringResource(R.string.enterprise_fuelings_warning_below), Modifier.testTag("enterprise-fueling-warning-reading"))
        else if (flags != null && ReadingFlag.IMPLAUSIBLE_RATE in flags.reading) Notice(stringResource(R.string.enterprise_fuelings_warning_rate), Modifier.testTag("enterprise-fueling-warning-reading"))
        if (capture != null) ReceiptCaptureCard(stringResource(R.string.enterprise_fuelings_receipt_optional), capture, busy,
            onSave = null, onCancel = null, editor = editor, onUsePaid = { paid = it }, onUseDiscount = { discount = it })
        // Keep rejection and save progress next to the action, even when the list header is off screen.
        feedback()
        Button(onClick = { form?.let { onSave(it, capture?.state?.draft) } }, enabled = !busy && form != null,
            modifier = Modifier.fillMaxWidth().heightIn(min = 56.dp).testTag("enterprise-fueling-save")) { Text(stringResource(R.string.enterprise_fuelings_save)) }
        TextButton(onClick = onCancel, modifier = Modifier.fillMaxWidth().heightIn(min = 48.dp).testTag("enterprise-fueling-cancel")) {
            Text(stringResource(R.string.enterprise_fuelings_cancel))
        }
    }
}

/** Home entry card; it opens the protected fuelings, never a server read by itself. */
@Composable
internal fun FuelingsHomeCard(onOpen: () -> Unit, modifier: Modifier = Modifier) {
    EnterpriseShortcut(
        label = R.string.enterprise_fuelings_open_list, icon = Icons.Default.LocalGasStation,
        actionTag = "enterprise-fuelings-open", onOpen = onOpen,
        modifier = modifier.testTag("enterprise-fuelings-home"),
    )
}

@Composable
private fun FuelingCard(modifier: Modifier = Modifier, content: @Composable () -> Unit) {
    val fill = MaterialTheme.colorScheme.surfaceContainerLow
    Card(modifier.fillMaxWidth(), shape = AnpContainerDefaults.containerShape(),
        colors = CardDefaults.cardColors(containerColor = fill), border = AnpContainerDefaults.borderStroke(fill)) {
        Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) { content() }
    }
}

@Composable
private fun Notice(message: String, modifier: Modifier = Modifier) {
    Text(message, modifier = modifier.semantics { liveRegion = LiveRegionMode.Polite })
}

@Composable
private fun formatted(instant: Instant): String {
    val locale = LocalConfiguration.current.locales[0]
    val zone = remember { ZoneId.systemDefault() }
    val formatter = remember(locale, zone) { DateTimeFormatter.ofLocalizedDateTime(FormatStyle.MEDIUM).withLocale(locale).withZone(zone) }
    return formatter.format(instant)
}

private fun conditionText(condition: FuelingPriceCondition) = when (condition) {
    FuelingPriceCondition.STANDARD -> R.string.enterprise_fuelings_standard
    FuelingPriceCondition.CASH -> R.string.enterprise_fuelings_payment_cash
    FuelingPriceCondition.DEBIT -> R.string.enterprise_fuelings_payment_debit
    FuelingPriceCondition.CREDIT -> R.string.enterprise_fuelings_payment_credit
    FuelingPriceCondition.APP -> R.string.enterprise_fuelings_app
    FuelingPriceCondition.LOYALTY -> R.string.enterprise_fuelings_loyalty
    FuelingPriceCondition.OTHER -> R.string.enterprise_fuelings_payment_other
}

@Composable
private fun FuelingPlace(editor: FuelingMode.Form, catalog: (suspend (FuelingSearch) -> FuelingMatches?)?, connected: Boolean, busy: Boolean) {
    val station = editor.station
    val action = Modifier.fillMaxWidth().heightIn(min = 48.dp)
    if (editor.choosingStation && catalog != null) {
        if (connected) FuelingStationPicker(catalog, busy) { choice ->
            editor.station = choice
            editor.condition = null
            editor.place.value = ""
            editor.choosingStation = false
        } else Notice(stringResource(R.string.enterprise_fuelings_catalog_offline))
        OutlinedButton(onClick = { editor.choosingStation = false }, enabled = !busy, modifier = action.testTag("enterprise-fueling-stop-search")) {
            Text(stringResource(R.string.enterprise_fuelings_cancel))
        }
    } else if (station != null) {
        Text(station.label, style = MaterialTheme.typography.titleSmall)
        Text(stringResource(R.string.enterprise_fuelings_condition), modifier = Modifier.semantics { heading() })
        Column(Modifier.selectableGroup()) {
            for (condition in FuelingPriceCondition.entries.filter { it.accepts(editor.payment.value) }) {
                Choice(stringResource(conditionText(condition)), editor.condition == condition, "enterprise-fueling-condition-${condition.name}") {
                    if (!busy) editor.condition = condition
                }
            }
        }
        if (editor.condition == null) Notice(stringResource(R.string.enterprise_fuelings_condition_required))
        OutlinedButton(onClick = { editor.station = null; editor.condition = null }, enabled = !busy,
            modifier = action.testTag("enterprise-fueling-unlink")) { Text(stringResource(R.string.enterprise_fuelings_unlink)) }
    } else {
        OutlinedTextField(value = editor.place.value, onValueChange = { editor.place.value = it },
            label = { Text(stringResource(R.string.enterprise_fuelings_place)) }, enabled = !busy,
            singleLine = true, modifier = Modifier.fillMaxWidth().testTag("enterprise-fueling-place"))
        if (catalog != null) {
            if (connected) {
                OutlinedButton(onClick = { editor.choosingStation = true }, enabled = !busy, modifier = action.testTag("enterprise-fueling-directory")) {
                    Text(stringResource(R.string.enterprise_fuelings_directory))
                }
            } else Notice(stringResource(R.string.enterprise_fuelings_catalog_offline))
        }
    }
}

/** Separate public input, never prefilled from the private fueling or the device's location. */
@Composable
private fun FuelingStationPicker(search: suspend (FuelingSearch) -> FuelingMatches?, busy: Boolean, choose: (FuelingStation) -> Unit) {
    var city by remember { mutableStateOf<FuelingCity?>(null) }
    var typed by remember { mutableStateOf("") }
    var request by remember { mutableStateOf<FuelingSearch?>(null) }
    var result by remember { mutableStateOf<FuelingMatches?>(null) }
    var failed by remember { mutableStateOf(false) }
    val selected = city
    val waiting = request != null
    val action = Modifier.fillMaxWidth().heightIn(min = 48.dp)
    fun reset(value: String) {
        typed = value.take(100)
        result = null
        request = null
        failed = false
    }
    LaunchedEffect(request) {
        val current = request ?: return@LaunchedEffect
        val matches = search(current)
        coroutineContext.ensureActive()
        if (current === request) {
            result = matches
            failed = matches == null
            request = null
        }
    }
    Text(stringResource(R.string.enterprise_fuelings_directory), style = MaterialTheme.typography.titleSmall, modifier = Modifier.semantics { heading() })
    if (selected != null) {
        Text(selected.label)
        OutlinedButton(onClick = { city = null; reset("") }, enabled = !busy, modifier = action.testTag("enterprise-fueling-city-reset")) {
            Text(stringResource(R.string.enterprise_fuelings_change_city))
        }
    }
    val query = typed.trim()
    OutlinedTextField(value = typed, onValueChange = { reset(it) }, singleLine = true, enabled = !busy,
        label = { Text(stringResource(if (selected == null) R.string.enterprise_fuelings_city else R.string.enterprise_fuelings_station_query)) },
        modifier = Modifier.fillMaxWidth().testTag("enterprise-fueling-query"))
    if (selected != null) Text(stringResource(R.string.enterprise_fuelings_catalog_privacy), style = MaterialTheme.typography.bodySmall)
    Button(onClick = {
        result = null
        failed = false
        request = if (selected == null) FuelingSearch.Cities(query) else FuelingSearch.Stations(selected, query)
    }, enabled = !busy && !waiting && (query.length >= 2 || selected != null && query.isEmpty()), modifier = action.testTag("enterprise-fueling-search")) {
        Text(stringResource(if (failed) R.string.enterprise_fuelings_retry else R.string.enterprise_fuelings_search))
    }
    if (waiting) Notice(stringResource(R.string.enterprise_fuelings_catalog_loading))
    if (failed) Notice(stringResource(R.string.enterprise_fuelings_catalog_failed))
    result?.let { page ->
        if (page.cities.isEmpty() && page.stations.isEmpty()) Notice(stringResource(R.string.enterprise_fuelings_catalog_empty))
        page.cities.forEachIndexed { index, option ->
            OutlinedButton(onClick = { city = option; reset("") }, enabled = !busy, modifier = action.testTag("enterprise-fueling-city-$index")) {
                Text(option.label)
            }
        }
        page.stations.forEachIndexed { index, option ->
            OutlinedButton(onClick = { choose(option) }, enabled = !busy, modifier = action.testTag("enterprise-fueling-station-$index")) {
                Text(option.label)
            }
        }
        if (selected != null && page.nextCursor != null) {
            OutlinedButton(onClick = { result = null; request = FuelingSearch.Stations(selected, query, page.nextCursor) },
                enabled = !busy, modifier = action.testTag("enterprise-fueling-next")) { Text(stringResource(R.string.enterprise_fuelings_catalog_next)) }
        }
    }
}
