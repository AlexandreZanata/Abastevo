package com.anpfuel.app.ui.home

import android.content.ClipData
import android.content.Context
import android.content.Intent
import android.graphics.Bitmap
import android.graphics.Canvas
import android.graphics.Color
import android.graphics.Paint
import android.graphics.Typeface
import android.text.StaticLayout
import android.text.TextPaint
import androidx.core.content.FileProvider
import java.io.File

/** A public survey graphic. No screenshot, coordinates, driver, vehicle or personal estimate. */
internal object SurveyShare {
    private const val SIZE = 1080
    private val ink = Color.rgb(12, 47, 49)
    private val lime = Color.rgb(201, 246, 87)

    fun create(
        context: Context,
        message: String,
        city: String,
        volume: String,
        amount: String,
        detail: String,
        source: String,
    ): Intent {
        val send = Intent(Intent.ACTION_SEND).setType("text/plain").putExtra(Intent.EXTRA_TEXT, message)
        if (city.isBlank()) return send
        val bitmap = Bitmap.createBitmap(SIZE, SIZE, Bitmap.Config.ARGB_8888)
        try {
            val canvas = Canvas(bitmap)
            canvas.drawColor(ink)
            val paint = TextPaint(Paint.ANTI_ALIAS_FLAG)
            fun line(text: String, y: Float, size: Float, height: Int, color: Int, bold: Boolean = false) {
                paint.color = color
                paint.typeface = if (bold) Typeface.DEFAULT_BOLD else Typeface.DEFAULT
                paint.textSize = size
                while (paint.textSize >= 22f) {
                    val layout = StaticLayout.Builder.obtain(text, 0, text.length, paint, SIZE - 144)
                        .setIncludePad(false).build()
                    if (layout.height <= height) {
                        canvas.save()
                        canvas.translate(72f, y)
                        layout.draw(canvas)
                        canvas.restore()
                        return
                    }
                    paint.textSize -= 2f
                }
                throw IllegalArgumentException("Label does not fit")
            }
            line("abastevo", 60f, 52f, 76, lime, true)
            line(city, 170f, 66f, 150, Color.WHITE, true)
            line(volume, 342f, 46f, 75, Color.WHITE)
            paint.color = lime
            canvas.drawRoundRect(42f, 446f, 1038f, 632f, 36f, 36f, paint)
            line(amount, 483f, 92f, 118, ink, true)
            line(detail, 677f, 41f, 145, Color.WHITE)
            line(source, 845f, 33f, 112, Color.WHITE)
            line("abastevo.com.br", 973f, 35f, 60, lime, true)

            val folder = File(context.cacheDir, "survey-share").apply { mkdirs() }
            val cutoff = System.currentTimeMillis() - 86_400_000L
            folder.listFiles()?.filter { it.lastModified() < cutoff }?.forEach { it.delete() }
            val file = File.createTempFile("anp-", ".png", folder)
            file.outputStream().use { check(bitmap.compress(Bitmap.CompressFormat.PNG, 100, it)) }
            val uri = FileProvider.getUriForFile(context, context.packageName + ".fileprovider", file)
            send.type = "image/png"
            send.clipData = ClipData.newRawUri("ANP", uri)
            send.putExtra(Intent.EXTRA_STREAM, uri)
            send.addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
        } catch (_: Exception) {
            // The original city text and link work even when image creation fails.
        } finally {
            bitmap.recycle()
        }
        return send
    }
}
