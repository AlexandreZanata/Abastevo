package com.anpfuel.data.ocr

import android.graphics.Bitmap
import android.graphics.Canvas
import android.graphics.Color
import android.graphics.Paint
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import com.anpfuel.data.local.ocr.MlKitImagePriceOcr
import com.anpfuel.domain.portable.FuelBoardOcr
import com.anpfuel.domain.valueobject.FuelProduct
import java.io.ByteArrayOutputStream
import java.io.File
import java.security.MessageDigest
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import org.json.JSONArray
import org.json.JSONObject
import org.junit.Assert.*
import org.junit.Test
import org.junit.runner.RunWith

/** Runtime-only private inputs via ADB; no photos, raw text or GPS in APK assets/logs. */
@RunWith(AndroidJUnit4::class)
class RealImageOcrDeviceTest {
    @Test fun privateCorpusPixels() = runBlocking {
        val context = InstrumentationRegistry.getInstrumentation().targetContext
        val publicRun = InstrumentationRegistry.getArguments().getString("publicOcrRun")
        require(publicRun == null || publicRun.matches(Regex("boards-[a-f0-9]{24}")))
        val directory = File(context.filesDir, publicRun ?: "ocr-evaluation")
        val files = directory.listFiles()?.filter { it.extension.lowercase() in setOf("jpg","jpeg","png") }?.sortedBy { it.name }.orEmpty()
        assertTrue("Push the private evaluation corpus via run-as before executing", files.isNotEmpty())
        val engine=MlKitImagePriceOcr(context)
        assertTrue("Latin model is unavailable",engine.prepareModel())
        val output = JSONArray()
        for (file in files.take(1250)) {
            val start = android.os.SystemClock.elapsedRealtime()
            val record = JSONObject().put("file", file.name)
            try {
                val bytes = file.readBytes()
                record.put("input_sha256", MessageDigest.getInstance("SHA-256").digest(bytes).joinToString("") { "%02x".format(it) })
                val recognitionStart = android.os.SystemClock.elapsedRealtime()
                val production = withTimeout(15000) { engine.analyze(bytes) }
                record.put("recognition_ms",android.os.SystemClock.elapsedRealtime()-recognitionStart)
                val views = production.views
                val result = FuelBoardOcr.reconcile(views)
                record.put("views",JSONArray(views.map { view -> JSONObject()
                    .put("rows",JSONArray(view.rows.map { JSONObject().put("fuel",it.product.name).put("milli_brl",it.amountMilli) }))
                    .put("orphans",JSONArray(view.orphans)).put("conflicts",JSONArray(view.conflictingProducts.map { it.name })) }))
                record.put("status", "recognized").put("conditional",result.conditional).put("unresolved",result.unresolved)
                    .put("orphans",JSONArray(result.orphans)).put("rows",JSONArray(result.rows.map { JSONObject().put("fuel",it.product.name).put("milli_brl",it.amountMilli) }))
                // Diagnostics remain in the private, ignored evaluation artifact only: the board
                // frame and every reading's tokens.
                record.put("width",production.width).put("height",production.height)
                production.frame?.let { frame -> record.put("frame",JSONObject().put("box",JSONArray(listOf(frame.left,frame.top,frame.right,frame.bottom)))
                    .put("price_height",frame.priceHeight).put("angle",frame.angleDegrees).put("labeled",frame.labeled)) }
                record.put("view_tokens",JSONArray(production.tokens.map { tokens -> JSONArray(tokens.map {
                    JSONObject().put("text",it.text).put("box",JSONArray(listOf(it.left,it.top,it.right,it.bottom))).put("angle",it.angle.toDouble()) }) }))
                record.put("tokens",JSONArray(production.tokens.first().map { JSONObject().put("text",it.text).put("box",JSONArray(listOf(it.left,it.top,it.right,it.bottom))) }))
            } catch (error: Exception) {
                record.put("status","failed").put("error",error.javaClass.simpleName)
            }
            record.put("elapsed_ms",android.os.SystemClock.elapsedRealtime()-start)
            output.put(record)
            File(directory,"results.json").writeText(output.toString(2))
        }
        assertEquals(files.take(1250).size,output.length())
        assertTrue((0 until output.length()).any { output.getJSONObject(it).optString("status")=="recognized" })
    }

    @Test fun boundedInvalidInputAndSyntheticPixels() = runBlocking {
        val engine=MlKitImagePriceOcr(InstrumentationRegistry.getInstrumentation().targetContext)
        assertTrue("Latin model is unavailable",engine.prepareModel())
        assertTrue(runCatching { engine.recognize(byteArrayOf(1,2,3)) }.isFailure)
        val bitmap=Bitmap.createBitmap(1000,400,Bitmap.Config.ARGB_8888)
        val canvas=Canvas(bitmap);canvas.drawColor(Color.WHITE)
        val paint=Paint().apply{color=Color.BLACK;textSize=70f;isAntiAlias=true}
        canvas.drawText("ETANOL",40f,110f,paint);canvas.drawText("4,32",650f,110f,paint)
        canvas.drawText("GASOLINA",40f,260f,paint);canvas.drawText("6,59",650f,260f,paint)
        val bytes=ByteArrayOutputStream().also{bitmap.compress(Bitmap.CompressFormat.PNG,100,it)}.toByteArray();bitmap.recycle()
        val result=withTimeout(45000){engine.recognize(bytes)}
        assertEquals(mapOf(FuelProduct.ETHANOL to 4320L,FuelProduct.GASOLINE_REGULAR to 6590L),result.rows.associate{it.product to it.amountMilli})
    }

    @Test fun historicalPriceDocumentStopsAfterItsFirstFullFrameRead() = runBlocking {
        val engine = MlKitImagePriceOcr(InstrumentationRegistry.getInstrumentation().targetContext)
        assertTrue("Latin model is unavailable", engine.prepareModel())
        val bitmap = Bitmap.createBitmap(1200, 500, Bitmap.Config.ARGB_8888)
        val canvas = Canvas(bitmap)
        canvas.drawColor(Color.WHITE)
        val title = Paint().apply { color = Color.BLACK; textSize = 52f; isAntiAlias = true }
        canvas.drawText("HISTÓRICO DE PREÇOS", 40f, 88f, title)
        canvas.drawText("ETANOL", 40f, 230f, title)
        canvas.drawText("4,32", 760f, 230f, title)
        canvas.drawText("GASOLINA", 40f, 360f, title)
        canvas.drawText("6,59", 760f, 360f, title)
        title.textSize = 36f
        canvas.drawText("PIX", 40f, 455f, title)
        val bytes = ByteArrayOutputStream().also {
            assertTrue(bitmap.compress(Bitmap.CompressFormat.PNG, 100, it))
        }.toByteArray()
        bitmap.recycle()

        val analysis = withTimeout(45000) { engine.analyze(bytes, cameraDetail = false) }
        assertEquals("the title is already decisive in the full-frame read", 1, analysis.tokens.size)
        assertEquals(1, analysis.views.size)
        assertNotNull("keep the detected board frame", analysis.frame)
        val first = analysis.views.single()
        assertTrue(first.nonOfferDocument)
        assertTrue("preserve the payment warning", first.conditional)
        assertTrue(first.rows.isEmpty())
        val result = FuelBoardOcr.reconcile(analysis.views)
        assertTrue(result.nonOfferDocument)
        assertTrue(result.conditional)
        assertTrue(result.rows.isEmpty())
    }
}
