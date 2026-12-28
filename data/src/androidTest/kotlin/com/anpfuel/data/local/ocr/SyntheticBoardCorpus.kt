package com.anpfuel.data.local.ocr

import android.graphics.Bitmap
import android.graphics.Canvas
import android.graphics.Color
import android.graphics.LinearGradient
import android.graphics.Matrix
import android.graphics.Paint
import android.graphics.Shader
import android.graphics.Typeface
import com.anpfuel.domain.portable.FuelBoardOcr.Row
import com.anpfuel.domain.valueobject.FuelProduct

/**
 * Test-only catalog v1. Every block of twenty IDs crosses five font families with
 * four layouts. Each profile exercises every permutation of its five captions.
 * The last 240 images contain plausible amounts without a fuel offer.
 * Labels, prices and warnings are fixed before drawing or running the reader.
 */
object SyntheticBoardCorpus {
    const val size = 2640
    private const val POSITIVE = 2400
    private val faces = listOf("sans-serif", "sans-serif-condensed", "serif", "monospace", "sans-serif-medium")
    private val layouts = listOf("paper", "night", "bands", "stacked")
    private val conditions = listOf("PIX", "DINHEIRO", "CARTÃO", "À VISTA", "CRÉDITO", "DÉBITO")
    private val controls = listOf(
        listOf("LAVAGEM", "POLIMENTO", "FILTRO", "PNEU", "CERA"),
        listOf("CAFÉ", "LEITE", "PASTEL", "SUCO", "ÁGUA"),
        listOf("TOTAL", "VOLUME", "LITROS", "PONTOS", "SALDO"),
        listOf("LÂMPADA", "FUSÍVEL", "CABO", "PALHETA", "VELA"),
        listOf("PÃO", "QUEIJO", "BOLO", "CHÁ", "BISCOITO"),
        List(5) { "" },
    )
    private val ink = 0xff142433.toInt()
    private val paper = 0xfffaf7ea.toInt()
    private val bands = intArrayOf(0xff00553a.toInt(), 0xff783214.toInt(), 0xff14356a.toInt(),
        0xff75203b.toInt(), 0xff30434f.toInt())

    fun case(id: Int): Sample {
        require(id in 0 until size)
        return Sample(id)
    }

    private data class Line(val fuel: FuelProduct?, val label: String, val amount: Long)

    // Rotate each fuel mix through all five faces instead of confining a grade to a single font.
    private fun mix(profile: Int) = (profile % faces.size + profile / faces.size) % layouts.size

    private fun captions(profile: Int): List<Pair<FuelProduct, String>> = listOf(
        FuelProduct.ETHANOL to (if (profile % 4 == 2) "ÁLCOOL" else "ETANOL"),
        FuelProduct.GASOLINE_REGULAR to (if (profile % 2 == 0) "GASOLINA" else "GASOLINA COMUM"),
        if (mix(profile) == 2) FuelProduct.GASOLINE_PREMIUM_GRADE to "GASOLINA PREMIUM"
        else FuelProduct.GASOLINE_PREMIUM to "GASOLINA ADITIVADA",
        FuelProduct.DIESEL_S10 to (if (profile % 3 == 2) "DIESEL S-10" else "DIESEL S10"),
        when (mix(profile)) {
            1 -> FuelProduct.CNG to "GNV"
            3 -> FuelProduct.DIESEL_S500 to "DIESEL COMUM"
            else -> FuelProduct.DIESEL_S500 to "DIESEL S500"
        },
    )

    class Sample internal constructor(val id: Int) {
        private val profile = id % 20
        private val rank = id / 20
        private val face = faces[profile % faces.size]
        private val layout = layouts[profile / faces.size]
        private val negative = id >= POSITIVE
        val level: String = when {
            negative -> "negative"
            (rank + 3 * profile) % 10 < 5 -> "standard"
            (rank + 3 * profile) % 10 < 8 -> "angled"
            else -> "stress"
        }
        val family = "$face-$layout"
        private val stress = level == "stress"
        private val width = (if (stress) 480 else 576) + 64 * ((rank / 3 + profile) % 3)
        private val height = width * 3 / 4
        val quality = (if (stress) 60 else 82) + (rank * 7 + profile) % 16
        val conditional = !negative && (rank + profile) % 6 == 1
        private val hint = if (conditional) conditions[(rank / 6 + profile) % conditions.size] else "-"
        private val thousandths = (rank + 3 * profile) % 4 == 0
        private val lines = buildLines()
        val expected: List<Row> = lines.mapNotNull { row -> row.fuel?.let { Row(it, row.amount) } }

        private fun buildLines(): List<Line> {
            val options = if (negative) controls[(id - POSITIVE) / 40].map { null to it } else captions(profile)
            val remaining = options.toMutableList()
            var order = (rank + 17 * profile) % 120
            // Distinct arithmetic progressions modulo a prime. Neither the
            // cheapest price nor the position of a row identifies a product.
            val first = (id * 131 + 29) % 503
            val step = 59 + 23 * (id / 503) + id % 13
            return List(5) { index ->
                val pos = order % remaining.size
                order /= remaining.size
                val (fuel, label) = remaining.removeAt(pos)
                val cents = 320 + (first + index * step) % 503
                val last = if (thousandths) 1 + (id + 5 * index) % 9 else 0
                Line(fuel, label, 10L * cents + last)
            }
        }

        /** TSV without a trailing newline. The five final cells use product:caption:milli-BRL. */
        fun catalogLine(): String = (listOf(id, level, family, width, height, quality, hint) +
            lines.map { "${it.fuel?.name ?: "-"}:${it.label}:${it.amount}" }).joinToString("\t")

        private fun display(amount: Long): String {
            val digits = amount.toString()
            val separator = if ((rank + profile) % 5 == 2) "." else ","
            return digits.take(1) + separator + digits.substring(1, if (thousandths) 4 else 3)
        }

        /** The caller owns the returned bitmap and encodes it as JPEG at [quality]. */
        fun render(): Bitmap {
            val bitmap = Bitmap.createBitmap(width, height, Bitmap.Config.ARGB_8888)
            try {
                val canvas = Canvas(bitmap)
                canvas.drawColor(if (layout == "paper") paper else ink)
                canvas.scale(width / 640f, height / 480f)
                if (level == "angled" || stress) canvas.concat(perspective())
                draw(canvas)
                return bitmap
            } catch (error: Throwable) {
                bitmap.recycle()
                throw error
            }
        }

        private fun perspective(): Matrix {
            val rise = (if (stress) 30f else 12f) + (rank / 2 + profile) % 11
            val tilt = if ((rank / 10 + profile) % 2 == 0) rise else -rise
            val inset = (if (stress) 26f else 8f) + (rank + profile) % 9
            val top = rise + 2f
            val bottom = 480f - top
            val from = floatArrayOf(0f, 0f, 640f, 0f, 640f, 480f, 0f, 480f)
            val to = floatArrayOf(inset, top + tilt, 640f - inset, top - tilt,
                640f, bottom - tilt, 0f, bottom + tilt)
            return Matrix().apply { check(setPolyToPoly(from, 0, to, 0, 4)) }
        }

        private fun draw(canvas: Canvas) {
            val fill = Paint()
            val text = Paint(Paint.ANTI_ALIAS_FLAG)
            val style = when ((rank / 2 + profile) % 4) {
                0 -> Typeface.NORMAL
                1 -> Typeface.BOLD_ITALIC
                else -> Typeface.BOLD
            }
            val labelFont = Typeface.create(face, style)
            val priceFont = Typeface.create(if (rank % 3 == 0) "sans-serif-condensed" else "sans-serif", Typeface.BOLD)
            val light = layout == "paper"
            if (conditional) {
                text.typeface = Typeface.DEFAULT_BOLD
                text.color = if (light) ink else Color.WHITE
                fit(canvas, text, hint, 30f, 29f, 32f, 544f)
            }
            for ((index, line) in lines.withIndex()) {
                val y = 94f + 81f * index
                val striped = layout == "bands" || layout == "stacked"
                fill.color = when {
                    striped -> bands[(rank + index) % bands.size]
                    light -> Color.WHITE
                    else -> 0xff0c1621.toInt()
                }
                canvas.drawRect(14f, y - 38f, 626f, y + 38f, fill)
                if (layout == "bands") {
                    fill.color = paper
                    canvas.drawRect(411f, y - 38f, 626f, y + 38f, fill)
                }
                text.typeface = labelFont
                text.color = if (light) ink else Color.WHITE
                text.letterSpacing = when ((rank + profile) % 3) {
                    1 -> 0.06f
                    2 -> if (stress) 0.17f else 0.10f
                    else -> 0f
                }
                if (layout == "stacked" && ' ' in line.label) {
                    fit(canvas, text, line.label.substringBefore(' '), 30f, y - 16f, 32f, 360f)
                    fit(canvas, text, line.label.substringAfter(' '), 30f, y + 16f, 31f, 360f)
                } else if (line.label.isNotEmpty()) {
                    fit(canvas, text, line.label, 30f, y, 38f, 360f)
                }
                text.typeface = priceFont
                text.letterSpacing = 0f
                text.color = when (layout) {
                    "paper", "bands" -> ink
                    "night" -> 0xffffda42.toInt()
                    else -> Color.WHITE
                }
                fit(canvas, text, display(line.amount), 430f, y, 61f, 179f)
            }
            if (stress || rank % 3 == 1) {
                val x = 55f + (id * 113) % 500
                val highlight = Color.argb(if (stress) 112 else 52, 255, 255, 255)
                fill.shader = LinearGradient(x, 40f, x + 140f, 75f,
                    intArrayOf(Color.TRANSPARENT, highlight, Color.TRANSPARENT), null, Shader.TileMode.CLAMP)
                canvas.drawRect(0f, 0f, 640f, 480f, fill)
            }
        }

        private fun fit(canvas: Canvas, text: Paint, word: String, x: Float, y: Float, size: Float, width: Float) {
            text.textSize = size
            text.textScaleX = 1f
            text.textScaleX = minOf(1f, width / text.measureText(word))
            canvas.drawText(word, x, y - (text.ascent() + text.descent()) / 2f, text)
        }
    }
}
