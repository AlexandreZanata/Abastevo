package com.anpfuel.app.ui.enterprise

import android.content.res.Configuration
import android.graphics.Bitmap
import android.graphics.Canvas
import android.graphics.Color
import android.graphics.Paint
import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.test.*
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import com.anpfuel.app.ui.enterprise.attachment.ReceiptCaptureUi
import com.anpfuel.app.ui.enterprise.attachment.ReceiptPickerReturn
import com.anpfuel.app.ui.enterprise.attachment.ReceiptPickers
import com.anpfuel.app.ui.enterprise.fueling.FuelingPanel
import com.anpfuel.application.enterprise.EnterpriseContextSummary
import com.anpfuel.application.enterprise.trip.TripCostOption
import com.anpfuel.application.enterprise.attachment.ReceiptCaptureState
import com.anpfuel.application.enterprise.attachment.ReceiptDraft
import com.anpfuel.application.enterprise.fleet.MyAssetsViewState
import com.anpfuel.application.enterprise.fueling.FuelingForm
import com.anpfuel.application.enterprise.fueling.FuelingViewState
import com.anpfuel.application.enterprise.fueling.FuelingWarnings
import com.anpfuel.data.local.ocr.MlKitImagePriceOcr
import com.anpfuel.domain.enterprise.EnterpriseDeviceClock
import com.anpfuel.domain.enterprise.EnterprisePartition
import com.anpfuel.domain.enterprise.EnterpriseTime
import com.anpfuel.domain.enterprise.TimeDeclaration
import com.anpfuel.domain.enterprise.attachment.*
import com.anpfuel.domain.enterprise.document.DocumentTargetKind
import com.anpfuel.domain.enterprise.fleet.*
import com.anpfuel.domain.enterprise.fueling.*
import com.anpfuel.domain.enterprise.sync.EnterpriseOperation
import com.anpfuel.domain.enterprise.sync.EnterpriseQueueEntry
import com.anpfuel.domain.enterprise.sync.OperationAcknowledgement
import com.anpfuel.domain.enterprise.sync.SyncBinding
import java.io.ByteArrayOutputStream
import java.time.Instant
import java.util.Locale
import kotlinx.coroutines.runBlocking
import org.junit.Assert.*
import org.junit.Assume.assumeTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/** SCR-FUEL-01/02 presentation (EMP-FUEL-011) over real fueling views built from real operations and receipts. */
@RunWith(AndroidJUnit4::class)
class EnterpriseFuelingPresentationDeviceTest {
    @get:Rule val compose = createComposeRule()
    private fun id(n: Int) = "7b0e2a54-0000-4000-8000-" + n.toString().padStart(12, '0')
    private val partition = EnterprisePartition.of(id(1), "https://example.invalid", id(2))
    private val context = EnterpriseContextSummary(partition, id(3), "Synthetic company A", id(5))
    private val operation: EnterpriseOperation = FuelingOperations.submit(FuelingEnvelope(SyncBinding.of(id(1), "https://example.invalid", id(2)), id(3), id(4),
        id(100), TimeDeclaration(EnterpriseTime.parseInstant("2026-11-15T12:00:00Z"), "UTC", 0)), id(110),
        FuelingSubmitInput(id(20), id(5), "DIESEL_S10", "L", "150000", "97000", null, "6490", null, "FULL", "COMPANY", "FUEL_CARD",
            FuelingReadingInput(id(60), id(61), id(62), "ODOMETER", "184600000")))
    private fun ack() = OperationAcknowledgement.parse(("""{"schema_version":1,"operation_id":"${operation.operationId}","payload_digest":"${operation.payloadDigest}",""" +
        """"result":"ACCEPTED","code":null,"entity_revision":1,"received_at":"2026-11-15T16:00:00Z","review_item_id":null,"warnings":[]}""").toByteArray(), operation)
    private fun view(accepted: Boolean) = FuelingPresentation.view(EnterpriseQueueEntry(operation, acknowledgement = if (accepted) ack() else null))
    private fun receipt(state: AttachmentState, accepted: Boolean) = AttachmentPresentation.view(EnterpriseAttachment(id(700), id(701), id(702), operation.operationId,
        AttachmentTarget(DocumentTargetKind.FUELING, id(110)), "ab".repeat(32), 2048, Instant.parse("2026-11-15T12:01:00Z"), state, null,
        if (state == AttachmentState.WAITING_FOR_RECORD) null else 1), if (accepted) ack() else null)
    private fun state(accepted: Boolean = false, receipt: AttachmentView? = null, open: Boolean = true, saveFailed: Boolean = false) =
        FuelingViewState(generation = 3, epoch = 0, context = context, loaded = true, fuelings = listOf(view(accepted)), openFuelingId = if (open) id(110) else null,
            attachments = receipt?.let { mapOf(operation.operationId to listOf(it)) } ?: emptyMap(), saveFailed = saveFailed)
    private val assets = run {
        val request = ReferenceFeedRequest.create(ReferenceFeedRequestSnapshot(id(70), id(71), "synthetic-reference-access", id(3), id(4), null))
        val asset = """{"id":"${id(20)}","revision":1,"kind":"VEHICLE","usage_basis":"DISTANCE","state":"ACTIVE","name":"Caminhão sintético","fleet_number":"FROTA-12","plate":"ABC1D23","catalog":"fuel-products-v1","products":["DIESEL_S10"],"meters":[{"id":"${id(60)}","kind":"ODOMETER","modulus":null,"segment_id":"${id(61)}","installed_at":"2026-11-01T00:00:00Z"}],"assignment":{"kind":"PRIMARY","valid_to":null}}"""
        val raw = """{"schema_version":1,"request_id":"${id(70)}","membership_id":"${id(3)}","enrollment_id":"${id(4)}","mode":"RESET","reason":"NEW_CURSOR","from_revision":null,"revision":1,"confirmed_at":"2026-11-15T12:00:00Z","cursor":"c-1","entity_types":["asset"],"changes":[{"revision":1,"entity_type":"asset","entity_id":"${id(20)}","op":"UPSERT","asset":$asset}]}"""
        val cache = ReferenceCache.apply(null, request, ReferenceFeedResponse.parse(raw.toByteArray(), request, null), EnterpriseDeviceClock("boot-1", 1_000, System.currentTimeMillis()))
        MyAssetsViewState(generation = 9, epoch = 0, context = context, loaded = true, snapshot = MyAssets.present(cache, EnterpriseDeviceClock("boot-1", 2_000, System.currentTimeMillis())))
    }
    private class Calls {
        val saved = mutableListOf<Pair<FuelingForm, ReceiptDraft?>>()
        val reviews = mutableListOf<String>()
        var sends = 0
    }

    private fun render(initial: FuelingViewState, connected: Boolean = true, pickerReturn: ReceiptPickerReturn? = null,
        readMoney: (suspend (ReceiptDraft) -> ReceiptMoneyReading?)? = null): Pair<Calls, (FuelingViewState) -> Unit> {
        val calls = Calls()
        var current by mutableStateOf(initial)
        var draft by mutableStateOf<ReceiptDraft?>(null)
        val pickers = object : ReceiptPickers {
            override fun camera() = library()
            override fun library() {
                val bitmap = Bitmap.createBitmap(48, 48, Bitmap.Config.ARGB_8888)
                val bytes = ByteArrayOutputStream().use { output ->
                    try { check(bitmap.compress(Bitmap.CompressFormat.JPEG, 90, output)); output.toByteArray() }
                    finally { bitmap.recycle() }
                }
                val original = (ReceiptIntake.inspect(bytes, ReceiptSource.IMPORT) as ReceiptInspection.Accepted).original
                if (pickerReturn != null) {
                    assertTrue(pickerReturn.stop(pickerPending = true))
                    current = FuelingViewState()
                }
                draft = ReceiptDraft(original, LegibilityHint.NOT_CHECKED)
            }
        }
        val app = InstrumentationRegistry.getInstrumentation().targetContext
        val configuration = Configuration(app.resources.configuration).apply { setLocale(Locale.forLanguageTag("pt-BR")) }
        val localized = app.createConfigurationContext(configuration)
        compose.setContent {
            CompositionLocalProvider(LocalContext provides localized, LocalConfiguration provides configuration) {
                MaterialTheme {
                    if (current.context == null) return@MaterialTheme
                    val capture = if (readMoney == null && pickerReturn == null) null else
                        ReceiptCaptureUi(ReceiptCaptureState(draft), pickers, { draft = null }, readMoney).apply {
                            returning = pickerReturn?.restored(current.context, requireNotNull(current.epoch))
                            beforePick = { editor -> pickerReturn?.begin(editor, context, requireNotNull(current.epoch), 0) }
                        }
                    FuelingPanel(current, connected, assets, {}, {}, {}, {}, { id, warning -> MyAssets.choose(partition.organizationId, assets.snapshot!!, id, warning) },
                        { _, form, draft -> calls.saved += form to draft },
                        { form -> FuelingWarnings(form.paidTotal == "970,00", emptyList()) }, { calls.sends++ },
                        capture = capture, onReview = { calls.reviews += it })
                }
            }
        }
        return calls to { next -> current = next }
    }

    @Test fun aFullScreenPickerRestoresTheSameOfflineFormOnlyAfterItsProtectedReload() {
        val pending = ReceiptPickerReturn()
        val (calls, update) = render(state(open = false), connected = false, pickerReturn = pending)
        compose.onNodeWithTag("enterprise-fueling-new").performClick()
        compose.onNodeWithTag("enterprise-asset-picker-row-${id(20)}").performClick()
        compose.onNodeWithTag("enterprise-fueling-quantity").performScrollTo().performTextInput("50")
        compose.onNodeWithTag("enterprise-fueling-paid").performScrollTo().performTextInput("324,50")
        compose.onNodeWithTag("enterprise-fueling-reading-value").performScrollTo().performTextInput("184532")
        compose.onNodeWithTag("enterprise-receipt-import").performScrollTo().performClick()
        compose.onNodeWithTag("enterprise-fueling-panel").assertDoesNotExist()
        compose.runOnIdle {
            assertNotNull(pending.resume(context, 1, 1))
            update(state(open = false).copy(epoch = 1, loaded = false, busy = true))
        }
        compose.onNodeWithTag("enterprise-fueling-save").assertDoesNotExist()
        update(state(open = false).copy(epoch = 1))
        compose.onNodeWithTag("enterprise-fueling-paid").performScrollTo().assertTextContains("324,50")
        compose.onNodeWithTag("enterprise-fueling-save").performScrollTo().assertIsEnabled().performClick()
        val (form, draft) = calls.saved.single()
        assertEquals("50", form.quantity)
        assertEquals("324,50", form.paidTotal)
        assertNotNull(draft)
    }

    @Test fun anOfflineFuelingIsSavedNotAcceptedAndSendingNeedsAConnection() {
        val (calls, _) = render(state(), connected = false)
        compose.onNodeWithTag("enterprise-fueling-offline").assertTextContains("Sem internet", substring = true)
        compose.onNodeWithTag("enterprise-fueling-sync", useUnmergedTree = true).onChildren().assertAny(hasText("Salvo neste aparelho", substring = true))
        compose.onNodeWithTag("enterprise-fueling-review").assertTextEquals("Revisão: ainda não enviado")
        compose.onAllNodesWithText("Aceito pela empresa", substring = true).assertCountEquals(0)
        compose.onNodeWithTag("enterprise-fueling-detail-paid").assertTextEquals("Total pago: R$ 970")
        compose.onNodeWithTag("enterprise-fueling-send").assertIsNotEnabled()
        assertEquals(0, calls.sends)
    }

    @Test fun theCompanyDecisionHasItsOwnReasonAndKeepsTheAcceptedReceipt() {
        val accepted = state(accepted = true)
        val (calls, update) = render(accepted)
        compose.onNodeWithTag("enterprise-fueling-send").assertDoesNotExist()
        compose.onNodeWithTag("enterprise-fueling-review-refresh").performScrollTo().performClick()
        assertEquals(listOf(id(110)), calls.reviews)
        val returned = FuelingAuthorReview(id(110), FuelingReviewState.RETURNED, 1, 3,
            "Conferir os litros", Instant.parse("2026-11-15T17:00:00Z"))
        update(accepted.copy(authorReview = returned))
        compose.onNodeWithTag("enterprise-fueling-review").performScrollTo().assertTextEquals("Devolvido para correção")
        compose.onNodeWithTag("enterprise-fueling-review-reason").assertTextContains(returned.reason, substring = true)
        compose.onNodeWithTag("enterprise-fueling-review-version").assertTextContains("Revisão 1", substring = true)
        compose.onNodeWithTag("enterprise-fueling-sync", useUnmergedTree = true).onChildren().assertAny(hasText("Aceito pela empresa", substring = true))
        update(accepted.copy(authorReview = returned.copy(state = FuelingReviewState.APPROVED, reason = "", revision = 2, sequence = 6)))
        compose.onNodeWithTag("enterprise-fueling-review").assertTextEquals("Abastecimento aprovado")
        compose.onNodeWithTag("enterprise-fueling-review-reason").assertDoesNotExist()
        update(state())
        compose.onNodeWithTag("enterprise-fueling-review-refresh").assertDoesNotExist()
        assertTrue(calls.saved.isEmpty() && calls.sends == 0)
    }

    @Test fun acceptanceFollowsTheReceiptAndTheReceiptPhotoKeepsItsOwnProgress() {
        render(state(accepted = true, receipt = receipt(AttachmentState.DECLARED, accepted = true)))
        compose.onNodeWithTag("enterprise-fueling-sync", useUnmergedTree = true).onChildren().assertAny(hasText("Aceito pela empresa", substring = true))
        compose.onNodeWithTag("enterprise-fueling-review").assertTextEquals("Revisão: aguardando aprovação")
        compose.onNodeWithTag("enterprise-fueling-receipt-0", useUnmergedTree = true).onChildren().assertAny(hasText("Foto 1: Enviando"))
        compose.onNodeWithTag("enterprise-fueling-send").performScrollTo().assertIsEnabled()
        compose.onAllNodesWithText("Arquivo guardado pela empresa", substring = true).assertCountEquals(0)
    }

    @Test fun aPlanChangeReceiptKeepsTheFuelingAndShowsReview() {
        val raw = """{"schema_version":1,"operation_id":"${operation.operationId}","payload_digest":"${operation.payloadDigest}","result":"ACCEPTED_FOR_REVIEW","code":"PLAN_CHANGED","entity_revision":null,"received_at":"2026-11-15T16:00:00Z","review_item_id":"${id(108)}","warnings":[]}"""
        val receipt = OperationAcknowledgement.parse(raw.toByteArray(), operation)
        val held = FuelingPresentation.view(EnterpriseQueueEntry(operation, acknowledgement = receipt))
        render(state().copy(fuelings = listOf(held)))

        compose.onNodeWithTag("enterprise-fueling-sync", useUnmergedTree = true).onChildren()
            .assertAny(hasText("O plano da empresa mudou antes do recebimento", substring = true))
        compose.onNodeWithTag("enterprise-fueling-review").assertTextEquals("Revisão: precisa de revisão")
        compose.onNodeWithTag("enterprise-fueling-detail-paid").assertTextEquals("Total pago: R$ 970")
        compose.onAllNodesWithText("Aceito pela empresa", substring = true).assertCountEquals(0)
    }

    @Test fun theFormSavesExactEntriesWithItsWarningAndAFailedSaveSaysSo() {
        val initial = state(open = false).copy(tripOptions = listOf(
            TripCostOption(id(401), id(20), Instant.parse("2026-11-15T12:00:00Z")),
            TripCostOption(id(402), id(21), Instant.parse("2026-11-15T13:00:00Z"))))
        val (calls, update) = render(initial, connected = false)
        compose.onNodeWithTag("enterprise-fueling-new").performClick()
        compose.onNodeWithTag("enterprise-asset-picker-row-${id(20)}").performClick()
        compose.onNodeWithTag("enterprise-fueling-chosen").assertTextContains("Caminhão sintético", substring = true)
        compose.onNodeWithTag("enterprise-cost-trip").performScrollTo().assertIsOff().performClick().assertIsOn()
        compose.onNodeWithTag("enterprise-fueling-save").performScrollTo().assertIsNotEnabled()
        compose.onNodeWithTag("enterprise-fueling-quantity").performScrollTo().performTextInput("150")
        compose.onNodeWithTag("enterprise-fueling-paid").performScrollTo().performTextInput("970,00")
        compose.onNodeWithTag("enterprise-fueling-price").performScrollTo().performTextInput("6,490")
        compose.onNodeWithTag("enterprise-fueling-reading-value").performScrollTo().performTextInput("184600")
        compose.onNodeWithTag("enterprise-fueling-warning-arithmetic").performScrollTo().assertExists()
        compose.onNodeWithTag("enterprise-fueling-save").performScrollTo().assertIsEnabled().performClick()
        val (form, draft) = calls.saved.single()
        assertEquals(id(401), form.linkedTripId)
        assertEquals(listOf("150", "970,00", "6,490"), listOf(form.quantity, form.paidTotal, form.unitPrice))
        assertEquals(FuelProduct.DIESEL_S10, form.product)
        assertNull(draft)
        update(state(open = false, saveFailed = true))
        compose.onNodeWithTag("enterprise-fueling-feedback").assertTextEquals("Nada foi salvo. Tente de novo.")
    }

    @Test fun unreadableReceiptKeepsManualValuesAndSuggestionsNeedSeparateConfirmation() {
        var reads = 0
        val (calls, _) = render(state(open = false), readMoney = {
            reads += 1
            if (reads == 1) ReceiptMoneyReading.read(sequenceOf(ReceiptTextLine("unreadable", 0.15f)))
            else ReceiptMoneyReading.read(sequenceOf(ReceiptTextLine("Total a pagar: R$ 97,00", 0.60f), ReceiptTextLine("Desconto: 5,00", null)))
        })
        compose.onNodeWithTag("enterprise-fueling-new").performClick()
        compose.onNodeWithTag("enterprise-asset-picker-row-${id(20)}").performClick()
        compose.onNodeWithTag("enterprise-fueling-quantity").performScrollTo().performTextInput("15")
        compose.onNodeWithTag("enterprise-fueling-paid").performScrollTo().performTextInput("90,00")
        compose.onNodeWithTag("enterprise-fueling-discount").performScrollTo().performTextInput("1,00")
        compose.onNodeWithTag("enterprise-fueling-reading-value").performScrollTo().performTextInput("184600")
        compose.onNodeWithTag("enterprise-receipt-import").performScrollTo().performClick()
        compose.runOnIdle { assertEquals(0, reads) }
        val scan = compose.onNodeWithTag("enterprise-receipt-read-money")
        scan.performScrollTo().performClick()
        compose.onNodeWithTag("enterprise-receipt-money-manual").assertExists()
        compose.onNodeWithTag("enterprise-fueling-paid").performScrollTo().assertTextContains("90,00")

        scan.performScrollTo().performClick()
        compose.onNodeWithText("Confiança da leitura: 60%").assertExists()
        compose.onNodeWithText("Confiança da leitura indisponível").assertExists()
        compose.onNodeWithTag("enterprise-fueling-paid").performScrollTo().assertTextContains("90,00")
        compose.onNodeWithTag("enterprise-receipt-use-paid").performScrollTo().performClick()
        compose.onNodeWithTag("enterprise-fueling-paid").performScrollTo().assertTextContains("97,00")
        compose.onNodeWithTag("enterprise-fueling-discount").performScrollTo().assertTextContains("1,00")
        compose.onNodeWithTag("enterprise-receipt-use-discount").performScrollTo().performClick()
        compose.onNodeWithTag("enterprise-fueling-save").performScrollTo().performClick()
        val (form, draft) = compose.runOnIdle { calls.saved.single() }
        assertEquals("97,00", form.paidTotal)
        assertEquals("5,00", form.discount)
        assertNotNull(draft)
    }

    @Test fun theLocalModelReadsMoneyFromSyntheticPixels(): Unit = runBlocking {
        assumeTrue(InstrumentationRegistry.getArguments().getString("enterpriseLocalReceiptModel") == "true")
        val app = InstrumentationRegistry.getInstrumentation().targetContext
        val recognizer = MlKitImagePriceOcr(app)
        assertTrue("The Android device must have the local Latin model for this check", recognizer.prepareModel())
        val bitmap = Bitmap.createBitmap(1200, 400, Bitmap.Config.ARGB_8888)
        val canvas = Canvas(bitmap)
        val ink = Paint(Paint.ANTI_ALIAS_FLAG).apply { color = Color.BLACK; textSize = 64f }
        canvas.drawColor(Color.WHITE)
        canvas.drawText("TOTAL A PAGAR: R$ 97,00", 45f, 150f, ink)
        canvas.drawText("DESCONTO: R$ 5,00", 45f, 260f, ink)
        val bytes = ByteArrayOutputStream().use { output ->
            try { check(bitmap.compress(Bitmap.CompressFormat.JPEG, 95, output)); output.toByteArray() }
            finally { bitmap.recycle() }
        }
        val original = (ReceiptIntake.inspect(bytes, ReceiptSource.IMPORT) as ReceiptInspection.Accepted).original
        val result = recognizer.recognizeReceipt(original)
        assertEquals("97,00", result.paid?.decimal)
        assertEquals("5,00", result.discount?.decimal)
    }
}
