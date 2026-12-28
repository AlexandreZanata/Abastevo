package com.anpfuel.data.local.ocr

import android.graphics.Bitmap
import android.os.SystemClock
import androidx.test.platform.app.InstrumentationRegistry
import com.anpfuel.domain.portable.FuelBoardOcr
import java.io.ByteArrayOutputStream
import java.io.File
import java.security.MessageDigest
import kotlinx.coroutines.runBlocking
import org.json.JSONArray
import org.json.JSONObject
import org.junit.Test

/** Public, generated cases only. No camera, external files, raw OCR text or network calls by the test. */
class SyntheticBoardCorpusDeviceTest {
    @Test fun verifyAndMeasure() = runBlocking {
        val args = InstrumentationRegistry.getArguments()
        val context = InstrumentationRegistry.getInstrumentation().targetContext
        val corpus = SyntheticBoardCorpus
        val digest = MessageDigest.getInstance("SHA-256")
        val catalog = File(context.filesDir, "synthetic-board-catalog.tsv")
        catalog.bufferedWriter().use { out ->
            repeat(corpus.size) { id ->
                val sample = corpus.case(id)
                check(sample.id == id)
                check(sample.expected.size == if (sample.level == "negative") 0 else 5)
                check(sample.expected.distinctBy { it.product }.size == sample.expected.size)
                val line = sample.catalogLine() + "\n"
                digest.update(line.toByteArray())
                out.write(line)
            }
        }
        check(digest.digest().hex() == CATALOG_SHA256)
        // The ordinary device suite verifies the catalog. The opt-in pixel run can be sharded.
        if (args.getString("measureBoards") != "true") return@runBlocking
        val start = args.getString("firstBoard", "0").toInt()
        val end = args.getString("endBoard", corpus.size.toString()).toInt()
        require(start in 0 until end && end <= corpus.size)
        val engine = MlKitImagePriceOcr(context)
        check(engine.prepareModel()) { "Latin text recognition unavailable" }
        val file = File(context.filesDir, "synthetic-board-results.jsonl")
        file.bufferedWriter().use { out ->
            for (id in start until end) {
                val sample = corpus.case(id)
                val bitmap = sample.render()
                val bytes = try {
                    ByteArrayOutputStream().also {
                        check(bitmap.compress(Bitmap.CompressFormat.JPEG, sample.quality, it))
                    }.toByteArray()
                } finally {
                    bitmap.recycle()
                }
                val before = SystemClock.elapsedRealtime()
                val analysis = engine.analyze(bytes)
                val result = FuelBoardOcr.reconcile(analysis.views)
                val elapsed = SystemClock.elapsedRealtime() - before
                check(analysis.views.size in 1..FuelBoardOcr.MAX_VIEWS)
                val rows = JSONArray(result.rows.map { JSONArray(listOf(it.product.name, it.amountMilli)) })
                val record = JSONObject()
                    .put("id", id)
                    .put("sha256", digest.digest(bytes).hex())
                    .put("elapsed_ms", elapsed)
                    .put("views", analysis.views.size)
                    .put("rows", rows)
                    .put("conditional", result.conditional)
                    .put("unresolved", result.unresolved)
                out.appendLine(record.toString())
                out.flush()
            }
        }
        Unit
    }

    private fun ByteArray.hex() = joinToString("") { (it.toInt() and 255).toString(16).padStart(2, '0') }

    private companion object {
        const val CATALOG_SHA256 = "caabb87938900931a21ee522be4170182b24b3599e31316feacf969c066a2542"
    }
}
