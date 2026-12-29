package com.anpfuel.app.capture

import android.content.Context
import android.graphics.Bitmap
import android.graphics.Canvas
import android.graphics.Color
import android.graphics.Paint
import androidx.activity.ComponentActivity
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsEnabled
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performImeAction
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.test.performTextReplacement
import androidx.core.content.FileProvider
import androidx.lifecycle.SavedStateHandle
import androidx.lifecycle.viewModelScope
import androidx.test.ext.junit.runners.AndroidJUnit4
import com.anpfuel.app.R
import com.anpfuel.app.location.LocationPermissionHandler
import com.anpfuel.app.ui.theme.AnpFuelTheme
import com.anpfuel.application.port.CaptureOcrFlagProvider
import com.anpfuel.application.port.ImagePriceOcr
import com.anpfuel.application.portable.PhotoCache
import com.anpfuel.application.portable.PhotoFlow
import com.anpfuel.application.portable.PhotoPorts
import com.anpfuel.application.usecase.capture.ConfirmPriceCaptureUseCase
import com.anpfuel.application.usecase.community.GetCityCommunityFeedUseCase
import com.anpfuel.application.usecase.contribution.EnqueueContributionUseCase
import com.anpfuel.application.usecase.contribution.GetOwnedContributionsUseCase
import com.anpfuel.application.usecase.directory.GetNearbyServerStationsUseCase
import com.anpfuel.application.usecase.location.SelectLocationUseCase
import com.anpfuel.data.local.media.AndroidPhotoCodec
import com.anpfuel.domain.portable.FuelBoardOcr
import com.anpfuel.domain.valueobject.FuelProduct
import java.io.ByteArrayOutputStream
import java.io.File
import java.lang.reflect.Proxy
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.atomic.AtomicInteger
import kotlinx.coroutines.cancel
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/** B-BR-PC02. Real Android codec, photo flow, review model and UI. No Play Services or submission. */
@RunWith(AndroidJUnit4::class)
class OfflineManualOcrDeviceTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()

    /** Any accidental station, location, account, policy or delivery call fails this test. */
    private inline fun <reified T : Any> unused(): T =
        Proxy.newProxyInstance(T::class.java.classLoader, arrayOf(T::class.java)) { _, method, _ ->
            throw AssertionError("Unexpected call to ${T::class.java.simpleName}.${method.name}")
        } as T

    private fun syntheticBoard(): ByteArray {
        val image = Bitmap.createBitmap(800, 480, Bitmap.Config.ARGB_8888)
        try {
            image.eraseColor(Color.WHITE)
            Canvas(image).drawText("ETANOL 4,39", 40f, 245f, Paint().apply { color = Color.BLACK; textSize = 90f })
            return ByteArrayOutputStream().use {
                check(image.compress(Bitmap.CompressFormat.JPEG, 90, it))
                it.toByteArray()
            }
        } finally {
            image.recycle()
        }
    }

    private fun review(context: Context, state: SavedStateHandle, ocr: ImagePriceOcr): CaptureOcrViewModel {
        val flags = object : CaptureOcrFlagProvider { override fun isEnabled() = true }
        val codec = AndroidPhotoCodec()
        val ids = AtomicInteger()
        val cache = object : PhotoCache {
            private val photos = ConcurrentHashMap<String, ByteArray>()
            override fun put(id: String, bytes: ByteArray, capturedAtMillis: Long) {
                check(bytes.isNotEmpty())
                photos[id] = bytes.copyOf()
            }
            override fun get(id: String) = photos[id]
            override fun delete(id: String) { photos.remove(id) }
            override fun sweepExpired(nowMillis: Long) = 0
        }
        val photos = PhotoFlow(PhotoPorts(codec, codec, cache, { System.currentTimeMillis() }, { "synthetic-${ids.incrementAndGet()}" }))
        val city = GetCityCommunityFeedUseCase(unused(), SelectLocationUseCase(unused(), unused(), unused(), unused()), unused())
        return CaptureOcrViewModel(
            ConfirmPriceCaptureUseCase(flags, unused()), CameraPermissionHandler(context), flags,
            EnqueueContributionUseCase(unused(), unused()), LocationPermissionHandler(context),
            GetNearbyServerStationsUseCase(unused(), unused()), photos, unused(), unused(), ocr,
            state, city, unused(), GetOwnedContributionsUseCase(unused()),
        )
    }

    @Test fun missingModelAllowsManualEntryAndRetryKeepsTheConfirmedText() {
        val context = compose.activity.applicationContext
        val jpeg = syntheticBoard()
        val calls = AtomicInteger()
        val noModel = object : ImagePriceOcr {
            override suspend fun recognize(bytes: ByteArray): FuelBoardOcr.Result {
                assertTrue(bytes.contentEquals(jpeg))
                calls.incrementAndGet()
                error("ocr.model-pending")
            }
        }
        val dir = File(context.cacheDir, "capture").apply { mkdirs() }
        val file = File.createTempFile("price_offline_", ".jpg", dir)
        var cleanup: CaptureOcrViewModel? = null
        try {
            file.writeBytes(jpeg)
            val photo = FileProvider.getUriForFile(context, context.packageName + ".fileprovider", file)
            val saved = SavedStateHandle(mapOf("capturedAt" to System.currentTimeMillis(), "reviewUri" to photo.toString()))
            val vm = compose.runOnIdle { review(context, saved, noModel) }
            cleanup = vm
            val files = PrivateCaptureFiles(context)
            fun readOriginal() {
                vm.rereadOriginal(photo.toString()) { capturedAt -> files.read(photo, capturedAt) }
            }
            var submitClicks = 0
            compose.setContent {
                AnpFuelTheme(dynamicColor = false) {
                    val amounts by vm.fuelAmounts.collectAsState()
                    val removed by vm.removedFuels.collectAsState()
                    val unassigned by vm.unassignedAmounts.collectAsState()
                    val refused by vm.photoRefused.collectAsState()
                    val processing by vm.processing.collectAsState()
                    val photoId by vm.photoId.collectAsState()
                    val submit by vm.submit.collectAsState()
                    val editable = reviewEditable(submit, processing)
                    Column(Modifier.fillMaxSize()) {
                        Column(Modifier.weight(1f).verticalScroll(rememberScrollState())) {
                            PhotoReviewContent(
                                photoUri = photo, fuelAmounts = amounts, removedFuels = removed,
                                fuelErrors = vm.fuelErrors.collectAsState().value, unassigned = unassigned,
                                photoRefused = refused, editable = editable, processing = processing,
                                conditional = false, onAmount = vm::setFuelAmount, onRemoveFuel = vm::removeFuel,
                                onAddFuel = vm::addFuel, onAssignUnassigned = vm::assignUnassigned,
                                onDismissUnassigned = vm::dismissUnassigned,
                                onReanalyze = ::readOriginal,
                                onRetake = {}, onCrop = {},
                            )
                        }
                        ReviewSubmitBar(
                            filled = reviewFuels(amounts, removed).count { !amounts[it].isNullOrBlank() },
                            unnamed = unassigned.size, photoAttached = photoId != null, editable = editable,
                            conditional = false, defaultPriceConfirmed = false, onConfirmDefault = {},
                            submit = submit, onSubmit = { submitClicks++ },
                        )
                    }
                }
            }

            fun retry(attempt: Int) {
                compose.runOnIdle {
                    if (attempt == 1) vm.reanalyzeOriginal(jpeg, "image/jpeg") else readOriginal()
                }
                compose.waitUntil(20_000) { calls.get() == attempt && !vm.processing.value }
                compose.runOnIdle {
                    assertEquals("synthetic-$attempt", vm.photoId.value)
                    assertEquals("ocr.unavailable", vm.photoRefused.value)
                    assertTrue(vm.unassignedAmounts.value.isEmpty())
                    assertNull(vm.submit.value)
                    assertEquals(0, submitClicks)
                }
            }
            retry(1)
            assertTrue(vm.fuelAmounts.value.isEmpty())
            compose.onNodeWithText(compose.activity.getString(R.string.capture_recognition_unavailable))
                .performScrollTo().assertIsDisplayed()
            compose.onNodeWithTag("send-prices").assertIsNotEnabled()
            compose.onNodeWithText(compose.activity.getString(R.string.capture_add_fuel)).performScrollTo().performClick()
            compose.onNodeWithTag("choose-ETHANOL").performClick()
            compose.onNodeWithTag("send-prices").assertIsNotEnabled()
            compose.onNodeWithTag("price-ETHANOL").performScrollTo().performClick().performTextReplacement("4,39")
            compose.onNodeWithTag("price-ETHANOL").performImeAction()
            compose.onNodeWithTag("send-prices").assertIsEnabled()
            retry(2)
            compose.runOnIdle {
                assertEquals(mapOf(FuelProduct.ETHANOL to "4,39"), vm.fuelAmounts.value)
                assertEquals("4,39", saved.get<String>("amount.ETHANOL"))
            }
            compose.onNodeWithTag("send-prices").assertIsEnabled().performClick()
            compose.runOnIdle {
                assertEquals(1, submitClicks)
                assertNull(vm.submit.value)
            }
            // A missing private file invalidates the attachment but keeps the contributor's edit.
            assertTrue(file.delete())
            compose.runOnIdle { readOriginal() }
            compose.waitUntil(20_000) { !vm.processing.value }
            compose.onNodeWithTag("send-prices").assertIsNotEnabled()
            compose.runOnIdle {
                assertEquals(2, calls.get())
                assertNull(vm.photoId.value)
                assertEquals("ocr.unavailable", vm.photoRefused.value)
                assertEquals("4,39", vm.fuelAmounts.value[FuelProduct.ETHANOL])
                assertEquals(1, submitClicks)
            }
        } finally {
            cleanup?.viewModelScope?.cancel()
            file.delete()
        }
    }
}
