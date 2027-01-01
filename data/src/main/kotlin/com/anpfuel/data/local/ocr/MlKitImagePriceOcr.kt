package com.anpfuel.data.local.ocr

import android.content.Context
import android.graphics.Bitmap
import android.graphics.Canvas
import android.graphics.Color
import android.graphics.ColorMatrix
import android.graphics.ColorMatrixColorFilter
import android.graphics.Matrix
import android.graphics.Paint
import com.anpfuel.application.port.ImagePriceOcr
import com.anpfuel.data.local.media.BoundedPhotoBitmap
import com.anpfuel.domain.enterprise.attachment.ReceiptMoneyReading
import com.anpfuel.domain.enterprise.attachment.ReceiptOriginal
import com.anpfuel.domain.enterprise.attachment.ReceiptTextLine
import com.anpfuel.domain.portable.FuelBoardAmber
import com.anpfuel.domain.portable.FuelBoardDetail
import com.anpfuel.domain.portable.FuelBoardDetail.Retry
import com.anpfuel.domain.portable.FuelBoardDotMatrix
import com.anpfuel.domain.portable.FuelBoardGlare
import com.anpfuel.domain.portable.FuelBoardFraming
import com.anpfuel.domain.portable.FuelBoardOcr
import com.anpfuel.domain.portable.FuelBoardPanel
import com.anpfuel.domain.portable.FuelBoardRaisedDigits
import com.anpfuel.domain.portable.PortablePriceOcr
import com.google.android.gms.common.moduleinstall.InstallStatusListener
import com.google.android.gms.common.moduleinstall.ModuleInstall
import com.google.android.gms.common.moduleinstall.ModuleInstallRequest
import com.google.android.gms.common.moduleinstall.ModuleInstallStatusUpdate
import com.google.android.gms.tasks.Task
import com.google.mlkit.vision.common.InputImage
import com.google.mlkit.vision.text.Text
import com.google.mlkit.vision.text.TextRecognizer
import dagger.hilt.android.qualifiers.ApplicationContext
import javax.inject.Inject
import javax.inject.Singleton
import kotlin.coroutines.resume
import kotlin.coroutines.resumeWithException
import kotlin.math.ceil
import kotlin.math.roundToInt
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeout

/**
 * Bounded on-device Latin recognition. Photos/output never leave the device through this adapter.
 *
 * Up to four readings of one photo, stopping on agreement unless a price repeatedly lacks a label:
 * 1. the whole photo, which also locates the board ([FuelBoardFraming]);
 *    a verified stack of illuminated displays can finish here with digits read from the lamps;
 * 2. the board alone, straightened and enlarged to a readable digit height,
 *    from the camera's own pixels when the bounded photo was downsampled;
 * 3. the whole photo in contrast-stretched grayscale (dark, hazy or glaring scenes);
 * 4. the board alone at a smaller digit height for oversized digits and icons,
 *    or a closer crop for repeatedly missed names when there is room to zoom.
 * On conflict, the crop can use grayscale early, leaving room for a wider view of narrow captions.
 * A clipped column gets a smaller full view. An unreadable tilted crop can get stronger contrast.
 * These retries share the same four-reading budget. Reconcile rows, never individual digits.
 */
@Singleton
class MlKitImagePriceOcr @Inject constructor(@ApplicationContext private val context: Context) : ImagePriceOcr {
    override suspend fun recognize(bytes: ByteArray): FuelBoardOcr.Result =
        FuelBoardOcr.reconcile(analyze(bytes).views)

    override suspend fun recognizeFramed(bytes: ByteArray): ImagePriceOcr.Recognition {
        val analysis = analyze(bytes)
        val frame = analysis.frame?.let {
            ImagePriceOcr.BoardFrame(
                left = it.left.toFloat() / analysis.width,
                top = it.top.toFloat() / analysis.height,
                right = it.right.toFloat() / analysis.width,
                bottom = it.bottom.toFloat() / analysis.height,
            )
        }
        return ImagePriceOcr.Recognition(FuelBoardOcr.reconcile(analysis.views), frame)
    }

    /** Per-reading provenance for private device evaluation; never logged or uploaded. */
    internal class Analysis(
        val views: List<FuelBoardOcr.Result>,
        val tokens: List<List<FuelBoardOcr.Token>>,
        val frame: FuelBoardFraming.Frame?,
        val width: Int,
        val height: Int,
    )

    /** Private instrumentation provenance; no views are logged or uploaded. */
    internal suspend fun recognizeViews(bytes: ByteArray): List<FuelBoardOcr.Result> = analyze(bytes).views

    internal suspend fun analyze(bytes: ByteArray, cameraDetail: Boolean = true): Analysis = withContext(Dispatchers.Default) {
        require(bytes.isNotEmpty() && bytes.size <= 32 * 1024 * 1024) { "ocr.input-size" }
        val recognizer = openRecognizer()
        try {
            val upright = BoundedPhotoBitmap.decode(bytes)
            try {
                val width = upright.width
                val height = upright.height
                val detail = if (cameraDetail) bytes else null
                val whole = FuelBoardFraming.Frame(0, 0, width, height, 1, 0.0, false)
                val first = read(recognizer, upright)
                val firstView = FuelBoardOcr.associate(first)
                if (firstView.nonOfferDocument) {
                    val frame = FuelBoardFraming.locate(first, width, height)
                    return@withContext Analysis(listOf(firstView), listOf(first), frame, width, height)
                }
                // Only aligned fuel headings trigger the inexpensive region reads. The panel decoder
                // supplies the digits once, so repeated generic OCR of the same lamps cannot outvote it.
                val panel = FuelBoardPanel.read(width, height, first) { x, y, w, h ->
                    IntArray(w * h).also { upright.getPixels(it, 0, w, x, y, w, h) }
                }
                if (panel != null && !panel.needsConfirmation) {
                    val frame = FuelBoardFraming.locate(panel.tokens, width, height)
                    return@withContext Analysis(listOf(panel.result), listOf(panel.tokens), frame, width, height)
                }
                val tokens = mutableListOf(first)
                val views = mutableListOf(firstView)
                var frame = FuelBoardFraming.locate(tokens[0], width, height)
                if (frame == null && panel == null && firstView.rows.isEmpty() && !firstView.withdrawnOffers &&
                    firstView.conflictingProducts.isEmpty() && firstView.orphans.isEmpty()
                ) {
                    val stacked = FuelBoardRaisedDigits.findCompact(width, height, first) { x, y, w, h ->
                        IntArray(w * h).also { upright.getPixels(it, 0, w, x, y, w, h) }
                    }
                    if (stacked.isNotEmpty()) {
                        // Only the strip observed the separators. A later overview could truncate them again.
                        val verified = readRaisedPrices(recognizer, stacked, first)?.result ?: firstView
                        return@withContext Analysis(listOf(verified), tokens, null, width, height)
                    }
                }
                suspend fun add(view: Bitmap) {
                    val read = readOwned(recognizer, view)
                    tokens += read
                    views += FuelBoardOcr.associate(read)
                }
                if (frame != null) {
                    if (views[0].rows.isEmpty() && views[0].conflictingProducts.isNotEmpty()) {
                        add(boardView(upright, frame, enhance = true, scale = detailScale(frame)))
                    } else {
                        add(boardBitmap(detail, upright, frame, enhance = false, digitHeight = FuelBoardFraming.TARGET_PRICE_HEIGHT))
                    }
                }
                val confirmedPanel = panel?.takeIf {
                    views.size == 2 && views.first().conflictingProducts.isEmpty() && it.confirmedBy(views.last())
                }
                val retryGrades = FuelBoardDetail.retryGrades(views)
                val channels = FuelBoardDetail.channelRetries(views, tokens)
                // A crop can lose a raised digit while retaining its price prefix. Reserve a
                // strip ahead of the second channel retry only when the original ink confirms it.
                val raised = if (panel == null && frame != null && views.first().rows.isNotEmpty() &&
                    !FuelBoardDetail.retryColoredText(views) && !retryGrades
                ) {
                    FuelBoardRaisedDigits.find(width, height, first) { x, y, w, h ->
                        IntArray(w * h).also { upright.getPixels(it, 0, w, x, y, w, h) }
                    }
                } else emptyList()
                // A single strip can confirm all digits before another expensive generic crop.
                // Reuse it on the normal path if any row, label or payment condition is uncertain.
                val verified = if (raised.isNotEmpty()) readRaisedPrices(recognizer, raised, first) else null
                if (verified != null && raised.all { it.inColumn } && raised.size == verified.observed.size &&
                    FuelBoardOcr.confirmedFractions(views, verified.result, verified.observed) &&
                    !FuelBoardDetail.retryUnclear(views, tokens) && !FuelBoardDetail.missingCommon(views, tokens)
                ) return@withContext Analysis(listOf(verified.result), tokens, frame, width, height)
                val limit = if (raised.isEmpty()) FuelBoardOcr.MAX_VIEWS else FuelBoardOcr.MAX_VIEWS - 1
                if (frame != null && confirmedPanel != null) {
                    // The validated lamps replace the raw digits. Keep any other disputes and warnings.
                    views[0] = confirmedPanel.corroborated(views.first(), views.last())
                    tokens[0] = confirmedPanel.tokens
                    add(contrastBoard(upright, frame, Retry.INVERTED_PANEL))
                    add(wideBoard(upright, frame, Retry.WIDE_GRAY))
                } else if (frame != null && channels.isNotEmpty()) {
                    for (mode in channels.take(limit - views.size)) add(contrastBoard(upright, frame, mode))
                } else if (frame != null && FuelBoardDetail.retryColoredText(views)) {
                    add(contrastBoard(upright, frame, Retry.MIN_CHANNEL))
                    val mode = if (FuelBoardDetail.retryColoredText(views.takeLast(2))) Retry.RED else Retry.WIDE_MIN_CHANNEL
                    add(contrastBoard(upright, frame, mode))
                } else if (frame != null && (retryGrades || FuelBoardDetail.retryUnclear(views, tokens))) {
                    add(wideBoard(upright, frame, if (retryGrades) Retry.WIDE_COLOR else Retry.WIDE_GRAY))
                    val mode = if (retryGrades) Retry.INVERTED_GRAY else Retry.MIDTONES
                    if (views.size < limit) add(contrastBoard(upright, frame, mode))
                } else if (frame != null && FuelBoardDetail.retryCaptions(frame, views)) {
                    add(boardView(upright, frame, enhance = true, scale = detailScale(frame, close = true)))
                    if (views.size < limit) add(boardView(upright, frame, enhance = false, scale = FuelBoardDetail.wideScale(frame),
                        stretchX = FuelBoardDetail.LETTER_WIDTH))
                } else if (frame == null || FuelBoardOcr.needsAnotherView(views) ||
                    FuelBoardDetail.missingCommon(views, tokens)
                ) {
                    add(boardView(upright, whole, enhance = true, scale = 1f))
                    // A scene too dark for the first reading may show its board only now.
                    if (frame == null) {
                        frame = FuelBoardFraming.locate(tokens.last(), width, height)
                        if (frame != null) add(boardBitmap(detail, upright, frame, enhance = true, digitHeight = FuelBoardFraming.TARGET_PRICE_HEIGHT))
                    }
                }
                if (frame == null && detail != null) {
                    // Still nothing: a far board can be too small in the bounded photo. Search the camera's own pixels.
                    frame = locateInCameraDetail(recognizer, detail, width, height)
                    if (frame != null) add(boardBitmap(detail, upright, frame, enhance = false, digitHeight = FuelBoardFraming.TARGET_PRICE_HEIGHT))
                }
                if (frame == null && views.size <= 2 && views.all { it.rows.isEmpty() && !it.nonOfferDocument }) {
                    val dots = FuelBoardDotMatrix.find(width, height, first) { x, y, w, h ->
                        IntArray(w * h).also { upright.getPixels(it, 0, w, x, y, w, h) }
                    }
                    if (dots.size >= 2) {
                        val prices = readStrip(recognizer, dots.map { Triple(it.width, it.height, it.pixels) }) { i, lines, _, _ ->
                            lines.singleOrNull()?.let { dots[i].read(it.text) }
                        }
                        val reading = FuelBoardPanel.readDots(first, prices)
                        if (reading != null) {
                            views += reading.result
                            tokens += reading.tokens
                        } else if (FuelBoardDetail.retryOverview(views, tokens)) {
                            add(contrastBoard(upright, whole, Retry.MIN_CHANNEL))
                        }
                    } else if (FuelBoardDetail.retryOverview(views, tokens)) {
                        add(contrastBoard(upright, whole, Retry.MIN_CHANNEL))
                        add(contrastBoard(upright, whole, Retry.NEGATIVE_MIN))
                    }
                } else if (frame == null && FuelBoardDetail.retryOverview(views, tokens)) {
                    add(contrastBoard(upright, whole, Retry.MIN_CHANNEL))
                    if (views.size < limit) add(contrastBoard(upright, whole, Retry.NEGATIVE_MIN))
                }
                if (frame != null && views.size < limit && FuelBoardOcr.needsAnotherView(views)) {
                    val closer = FuelBoardOcr.needsLabelDetail(views) &&
                        FuelBoardFraming.zoomFor(frame, MAX_VIEW_SIDE, FuelBoardFraming.LABEL_PRICE_HEIGHT) >
                        FuelBoardFraming.zoomFor(frame, MAX_VIEW_SIDE)
                    val target = if (closer) FuelBoardFraming.LABEL_PRICE_HEIGHT else FuelBoardFraming.COMPACT_PRICE_HEIGHT
                    if (FuelBoardFraming.clipsFuelColumn(first, frame)) {
                        // Keep all rows in view and shrink oversized glyphs on this last attempt.
                        add(compactOverview(upright, whole))
                    } else if (kotlin.math.abs(frame.angleDegrees) >= FuelBoardFraming.MIN_SKEW_DEGREES &&
                        views.drop(1).all { it.rows.isEmpty() || it.onlyPartialColumns }
                    ) {
                        // The straightened copy did not resolve any line. Stretch the middle tones.
                        add(contrastBoard(upright, FuelBoardDetail.contrastFrame(frame)))
                    } else {
                        add(boardBitmap(detail, upright, frame, enhance = false, digitHeight = target))
                    }
                }
                val finalViews = if (raised.isNotEmpty() && views.size < FuelBoardOcr.MAX_VIEWS) {
                    val prefixes = raised.mapNotNull { tile ->
                        PortablePriceOcr.parseCandidates(tile.source.text.trim().take(4)).singleOrNull()?.priceMilli
                    }.toSet()
                    FuelBoardOcr.completeFractions(
                        views, verified?.result ?: views.first(), prefixes, verified?.repeatedSixes.orEmpty()
                    )
                } else views
                val checked = if (panel == null && raised.isEmpty()) {
                    val readingContext = kotlin.coroutines.coroutineContext
                    FuelBoardAmber.verify(width, height, first, finalViews) { x, y, w, h ->
                        readingContext.ensureActive()
                        IntArray(w * h).also { upright.getPixels(it, 0, w, x, y, w, h) }
                    }
                } else finalViews
                Analysis(checked, tokens, frame, width, height)
            } finally { upright.recycle() }
        } finally { recognizer.close() }
    }

    /**
     * Looks for the board in overlapping tiles of the full-resolution photo, centre first, and
     * returns its frame in bounded-photo coordinates. Only used when the bounded photo was
     * downsampled and showed no board; it stops at the first tile that shows one.
     */
    private suspend fun locateInCameraDetail(recognizer: TextRecognizer, bytes: ByteArray, width: Int, height: Int): FuelBoardFraming.Frame? {
        val finer = BoundedPhotoBitmap.fullLongSide(bytes).toFloat() / maxOf(width, height)
        if (finer < 1.5f) return null
        for (tile in detailTiles(width * finer, height * finer)) {
            val region = try {
                BoundedPhotoBitmap.decodeRegion(bytes, tile[0], tile[1], tile[2], tile[3], MAX_VIEW_SIDE)
            } catch (_: Exception) { return null }
            val gain = region.width / ((tile[2] - tile[0]) * width)
            val offsetX = tile[0] * width
            val offsetY = tile[1] * height
            val tokens = readOwned(recognizer, region).map { token ->
                token.copy(
                    left = (token.left / gain + offsetX).roundToInt(), top = (token.top / gain + offsetY).roundToInt(),
                    right = (token.right / gain + offsetX).roundToInt().coerceAtMost(width),
                    bottom = (token.bottom / gain + offsetY).roundToInt().coerceAtMost(height))
            }
            FuelBoardFraming.locate(tokens, width, height)?.let { return it }
        }
        return null
    }

    /**
     * Overlapping tiles (fractions of the photo) that each decode at full sampling, or at half
     * sampling for very large photos so the grid stays at most 3 x 3. Centre-most first.
     */
    internal fun detailTiles(fullWidth: Float, fullHeight: Float): List<FloatArray> {
        val side = MAX_VIEW_SIDE * (if (maxOf(fullWidth, fullHeight) > MAX_VIEW_SIDE * 2.5f) 2f else 1f)
        fun starts(full: Float): List<Float> {
            val span = (side / full).coerceAtMost(1f)
            if (span >= 1f) return listOf(0f)
            val count = (Math.ceil(((1f - span) / (span * 0.8f)).toDouble()).toInt() + 1).coerceIn(2, 3)
            return List(count) { index -> (1f - span) * index / (count - 1) }
        }
        val spanX = (side / fullWidth).coerceAtMost(1f)
        val spanY = (side / fullHeight).coerceAtMost(1f)
        return starts(fullHeight).flatMap { top -> starts(fullWidth).map { left -> floatArrayOf(left, top, left + spanX, top + spanY) } }
            .sortedBy { tile -> Math.hypot((tile[0] + tile[2]) / 2.0 - 0.5, (tile[1] + tile[3]) / 2.0 - 0.5) }
    }

    /**
     * The board view, drawn from the camera's own pixels when the bounded photo was
     * downsampled and the board needs enlarging; otherwise from the bounded photo.
     */
    private fun boardBitmap(bytes: ByteArray?, upright: Bitmap, frame: FuelBoardFraming.Frame, enhance: Boolean, digitHeight: Int): Bitmap {
        val zoom = FuelBoardFraming.zoomFor(frame, MAX_VIEW_SIDE, digitHeight).toFloat()
        val finer = bytes?.let { BoundedPhotoBitmap.fullLongSide(it).toFloat() / maxOf(upright.width, upright.height) } ?: 1f
        if (bytes == null || finer < 1.5f || zoom <= 1f) return boardView(upright, frame, enhance, zoom)
        // Room for the corners that a tilted board swings into when it is straightened.
        val pad = if (frame.angleDegrees == 0.0) 0 else maxOf(frame.width, frame.height) / 6
        val left = (frame.left - pad).coerceAtLeast(0)
        val top = (frame.top - pad).coerceAtLeast(0)
        val right = (frame.right + pad).coerceAtMost(upright.width)
        val bottom = (frame.bottom + pad).coerceAtMost(upright.height)
        val region = try {
            BoundedPhotoBitmap.decodeRegion(bytes, left.toFloat() / upright.width, top.toFloat() / upright.height,
                right.toFloat() / upright.width, bottom.toFloat() / upright.height, MAX_VIEW_SIDE)
        } catch (_: Exception) {
            return boardView(upright, frame, enhance, zoom)
        }
        try {
            val gain = region.width.toFloat() / (right - left)
            val local = FuelBoardFraming.Frame(
                ((frame.left - left) * gain).roundToInt(), ((frame.top - top) * gain).roundToInt(),
                ((frame.right - left) * gain).roundToInt(), ((frame.bottom - top) * gain).roundToInt(),
                (frame.priceHeight * gain).roundToInt().coerceAtLeast(1), frame.angleDegrees, frame.labeled)
            return boardView(region, local, enhance, zoom / gain)
        } finally { region.recycle() }
    }

    /** Selected digit heights keep the smaller lettering legible across two distinct scales. */
    private fun detailScale(frame: FuelBoardFraming.Frame, close: Boolean = false): Float {
        val wanted = if (close) (150f / frame.priceHeight).coerceIn(2.3f, 6f)
            else (86f / frame.priceHeight).coerceIn(1.2f, 4.5f)
        return minOf(wanted, (MAX_VIEW_SIDE / maxOf(frame.uprightWidth, frame.uprightHeight)).toFloat())
    }

    private suspend fun compactOverview(source: Bitmap, whole: FuelBoardFraming.Frame): Bitmap {
        val width = source.width
        val height = source.height
        fun compact(bitmap: Bitmap) = boardView(bitmap, whole, enhance = false, scale = 0.66f)
        if (width * height > FuelBoardGlare.MAX_PIXELS) return compact(source)
        val pixels = IntArray(width * height)
        source.getPixels(pixels, 0, width, 0, 0, width, height)
        val adjusted = FuelBoardGlare.restore(width, height, pixels)
        kotlin.coroutines.coroutineContext.ensureActive()
        if (!adjusted) return compact(source)
        val copy = Bitmap.createBitmap(pixels, width, height, Bitmap.Config.ARGB_8888)
        return try { compact(copy) } finally { copy.recycle() }
    }

    private fun wideBoard(source: Bitmap, frame: FuelBoardFraming.Frame, mode: Retry): Bitmap =
        boardView(source, frame, enhance = mode == Retry.WIDE_GRAY, scale = mode.scale(frame, MAX_VIEW_SIDE),
            stretchX = mode.stretchX)

    private suspend fun contrastBoard(
        source: Bitmap,
        frame: FuelBoardFraming.Frame,
        mode: Retry? = null,
    ): Bitmap {
        val image = boardView(source, frame, enhance = mode?.invert == true,
            scale = mode?.scale(frame, MAX_VIEW_SIDE) ?: detailScale(frame), stretchX = mode?.stretchX ?: 1f)
        try {
            val row = IntArray(image.width)
            for (y in 0 until image.height) {
                kotlin.coroutines.coroutineContext.ensureActive()
                image.getPixels(row, 0, row.size, 0, y, row.size, 1)
                when (mode) {
                    Retry.RED, Retry.BLUE, Retry.LUMA, Retry.NEGATIVE_MIN -> FuelBoardDetail.channel(row, mode)
                    Retry.MIN_CHANNEL, Retry.WIDE_MIN_CHANNEL -> FuelBoardDetail.minimumChannel(row)
                    else -> FuelBoardDetail.stretch(row, invert = mode?.invert == true)
                }
                image.setPixels(row, 0, row.size, 0, y, row.size, 1)
            }
            return image
        } catch (error: Exception) {
            image.recycle()
            throw error
        }
    }

    /** The board alone: straightened by the text tilt and enlarged to the target digit height. */
    private fun boardView(
        source: Bitmap,
        frame: FuelBoardFraming.Frame,
        enhance: Boolean,
        scale: Float,
        stretchX: Float = 1f,
    ): Bitmap {
        val output = Bitmap.createBitmap(
            ceil(frame.uprightWidth * (scale * stretchX)).toInt().coerceIn(1, MAX_VIEW_SIDE),
            ceil(frame.uprightHeight * scale).toInt().coerceIn(1, MAX_VIEW_SIDE), Bitmap.Config.ARGB_8888)
        try {
            val paint = Paint(Paint.FILTER_BITMAP_FLAG or if (stretchX == 1f) Paint.ANTI_ALIAS_FLAG else 0)
            if (enhance) paint.colorFilter = ColorMatrixColorFilter(stretchedGray(source, frame))
            val matrix = Matrix().apply {
                postTranslate(-(frame.left + frame.width / 2f), -(frame.top + frame.height / 2f))
                postRotate(-frame.angleDegrees.toFloat())
                postScale(scale * stretchX, scale)
                postTranslate(output.width / 2f, output.height / 2f)
            }
            Canvas(output).apply { drawColor(Color.GRAY); drawBitmap(source, matrix, paint) }
            return output
        } catch (error: Exception) { output.recycle(); throw error }
    }

    /** Grayscale with the board's own 2nd..98th luminance percentiles stretched to full range (dark or hazy photos). */
    private fun stretchedGray(source: Bitmap, frame: FuelBoardFraming.Frame): ColorMatrix {
        val gray = ColorMatrix().apply { setSaturation(0f) }
        val step = maxOf(1, maxOf(frame.width, frame.height) / 96)
        val histogram = IntArray(256)
        var count = 0
        var y = frame.top
        while (y < frame.bottom) {
            var x = frame.left
            while (x < frame.right) {
                val pixel = source.getPixel(x.coerceIn(0, source.width - 1), y.coerceIn(0, source.height - 1))
                histogram[(Color.red(pixel) * 299 + Color.green(pixel) * 587 + Color.blue(pixel) * 114) / 1000]++
                count++
                x += step
            }
            y += step
        }
        if (count == 0) return gray
        fun percentile(fraction: Double): Int {
            var seen = 0
            for (level in 0..255) { seen += histogram[level]; if (seen >= count * fraction) return level }
            return 255
        }
        val low = percentile(0.02)
        val high = percentile(0.98)
        if (high - low < 16) return gray
        val gain = 255f / (high - low)
        val offset = -low * gain
        gray.postConcat(ColorMatrix(floatArrayOf(
            gain, 0f, 0f, 0f, offset,
            0f, gain, 0f, 0f, offset,
            0f, 0f, gain, 0f, offset,
            0f, 0f, 0f, 1f, 0f)))
        return gray
    }

    // Transient geometry only; used by private device evaluation, never logs or uploads.
    suspend fun recognizeTokens(bytes: ByteArray): List<FuelBoardOcr.Token> = withContext(Dispatchers.Default) {
        require(bytes.isNotEmpty() && bytes.size <= 32 * 1024 * 1024) { "ocr.input-size" }
        val recognizer = openRecognizer()
        try { readOwned(recognizer, BoundedPhotoBitmap.decode(bytes)) } finally { recognizer.close() }
    }

    /** Read one synthetic receipt using the bounded decoder and local Latin recognizer. */
    suspend fun recognizeReceipt(original: ReceiptOriginal): ReceiptMoneyReading = withContext(Dispatchers.Default) {
        val recognizer = openRecognizer()
        try {
            val bytes = original.bytes()
            val bitmap = try { BoundedPhotoBitmap.decode(bytes) } finally { bytes.fill(0) }
            try {
                val text = readText(recognizer, bitmap)
                ReceiptMoneyReading.read(text.textBlocks.asSequence().flatMap { it.lines.asSequence() }
                    .map { ReceiptTextLine(it.text, it.confidence) })
            } finally { bitmap.recycle() }
        } finally { recognizer.close() }
    }

    /** One recognizer per photo; the model check never sends image bytes. */
    private suspend fun openRecognizer(): TextRecognizer {
        val recognizer = localTextClients.open(context)
        try {
            val modules = ModuleInstall.getClient(context)
            if (!withTimeout(5000) { modules.areModulesAvailable(recognizer).await().areModulesAvailable() }) {
                // Request the model only; image bytes are never part of this request.
                modules.installModules(ModuleInstallRequest.newBuilder().addApi(recognizer).build())
                error("ocr.model-pending")
            }
            return recognizer
        } catch (error: Exception) {
            recognizer.close()
            throw IllegalStateException(if (error.message == "ocr.model-pending") "ocr.model-pending" else "ocr.unavailable")
        }
    }

    /** Read all isolated, raised last digits together, in one bounded on-device pass. */
    private suspend fun readRaisedPrices(
        recognizer: TextRecognizer,
        tiles: List<FuelBoardRaisedDigits.Tile>,
        first: List<FuelBoardOcr.Token>,
    ): RaisedReading? {
        val corrections = readStrip(recognizer, tiles.map { Triple(it.width, it.height, it.pixels) }) { index, lines, x, y ->
            val tile = tiles[index]
            val direct = lines.singleOrNull()?.let { tile.replacement(it.text) }
            val value = direct ?: if (lines.size in 1..2) {
                val parts = lines.flatMap { it.elements }
                if (parts.size != 2) return@readStrip null
                tile.splitReplacement(parts.map {
                    val box = it.boundingBox ?: return@readStrip null
                    FuelBoardOcr.Token(it.text, box.left - x, box.top - y, box.right - x, box.bottom - y)
                })
            } else null
            value?.let { tile.source to it }
        }.toMap()
        if (corrections.isEmpty()) return null
        val incomplete = tiles.map { it.source }.filter { it.text.length == 3 && it !in corrections }
        val repeatedSixes = tiles.filter { it.repeatsSix }.mapNotNull { tile ->
            val corrected = corrections[tile.source] ?: return@mapNotNull null
            PortablePriceOcr.parseCandidates(corrected.text).singleOrNull()?.priceMilli
        }.toSet()
        val tokens = FuelBoardRaisedDigits.corrected(first - incomplete.toSet(), corrections)
        val observed = corrections.values.mapNotNull { corrected ->
            PortablePriceOcr.parseCandidates(corrected.text).singleOrNull()?.priceMilli
        }.toSet()
        return RaisedReading(FuelBoardOcr.associate(tokens), repeatedSixes, observed)
    }

    private data class RaisedReading(
        val result: FuelBoardOcr.Result,
        val repeatedSixes: Set<Long>,
        val observed: Set<Long>,
    )

    /** One optional recognition, with distinct vertical bands so no row can lend a digit to its neighbour. */
    private suspend fun <T : Any> readStrip(
        recognizer: TextRecognizer,
        tiles: List<Triple<Int, Int, IntArray>>,
        accept: (Int, List<Text.Line>, Int, Int) -> T?,
    ): List<T> {
        if (tiles.size !in 1..6 || tiles.any { (w, h, data) ->
                w !in 1..512 || h !in 1..224 || data.size != w * h
            }) return emptyList()
        val gap = 24
        val height = tiles.maxOf { it.second } + 2 * gap
        val width = tiles.maxOf { it.first } + 2 * gap
        val strip = Bitmap.createBitmap(width, height * tiles.size, Bitmap.Config.ARGB_8888)
        return try {
            strip.eraseColor(Color.WHITE)
            for ((index, tile) in tiles.withIndex()) {
                val (w, h, data) = tile
                strip.setPixels(data, 0, w, gap, height * index + gap, w, h)
            }
            val lines = try {
                readText(recognizer, strip).textBlocks.flatMap { it.lines }.take(16)
            } catch (failure: IllegalStateException) {
                kotlin.coroutines.coroutineContext.ensureActive()
                if (failure.message != "ocr.unavailable") throw failure
                return emptyList()
            }
            tiles.indices.mapNotNull { index ->
                val start = height * index
                val cell = lines.filter { line ->
                    val box = line.boundingBox
                    box != null && box.top >= start && box.bottom <= start + height
                }
                accept(index, cell, gap, start + gap)
            }
        } finally {
            strip.recycle()
        }
    }

    private suspend fun readOwned(recognizer: TextRecognizer, bitmap: Bitmap): List<FuelBoardOcr.Token> =
        try { read(recognizer, bitmap) } finally { bitmap.recycle() }

    /**
     * The recognizer keeps using the bitmap until its task completes, so a
     * cancellation waits for that one reading (a fraction of a second) and is
     * honoured right after; the caller can then recycle the bitmap safely.
     */
    private suspend fun read(recognizer: TextRecognizer, bitmap: Bitmap): List<FuelBoardOcr.Token> =
        boardTokens(readText(recognizer, bitmap))

    private suspend fun readText(recognizer: TextRecognizer, bitmap: Bitmap): Text {
        val text = withContext(NonCancellable) {
            suspendCancellableCoroutine { continuation ->
                try {
                    recognizer.process(InputImage.fromBitmap(bitmap, 0)).addOnCompleteListener { task ->
                        if (!task.isSuccessful) {
                            continuation.resumeWithException(IllegalStateException("ocr.unavailable"))
                        } else {
                            continuation.resume(task.result)
                        }
                    }
                } catch (_: Exception) {
                    continuation.resumeWithException(IllegalStateException("ocr.unavailable"))
                }
            }
        }
        kotlin.coroutines.coroutineContext.ensureActive()
        return text
    }

    /** Device harness readiness: production capture offers retry/manual while the model downloads. */
    suspend fun prepareModel(): Boolean = withContext(Dispatchers.Default) { prepareModelOnWorker() }

    private suspend fun prepareModelOnWorker(): Boolean {
        val recognizer = localTextClients.open(context)
        val modules = ModuleInstall.getClient(context)
        var listener: InstallStatusListener? = null
        try {
            if (withTimeout(5000) { modules.areModulesAvailable(recognizer).await().areModulesAvailable() }) return true
            return withTimeout(45000) {
                suspendCancellableCoroutine { continuation ->
                    val progress = InstallStatusListener { update ->
                        if (continuation.isActive) when (update.installState) {
                            ModuleInstallStatusUpdate.InstallState.STATE_COMPLETED -> continuation.resume(true)
                            ModuleInstallStatusUpdate.InstallState.STATE_FAILED,
                            ModuleInstallStatusUpdate.InstallState.STATE_CANCELED -> continuation.resume(false)
                        }
                    }
                    listener = progress
                    modules.installModules(ModuleInstallRequest.newBuilder().addApi(recognizer).setListener(progress).build())
                        .addOnCompleteListener { task ->
                            if (continuation.isActive) {
                                if (!task.isSuccessful) continuation.resume(false)
                                else if (task.result.areModulesAlreadyInstalled()) continuation.resume(true)
                            }
                        }
                }
            }
        } finally { listener?.let { modules.unregisterListener(it) }; recognizer.close() }
    }

    private suspend fun <T> Task<T>.await(): T = suspendCancellableCoroutine { continuation ->
        addOnCompleteListener { task ->
            if (continuation.isActive) {
                if (task.isSuccessful) continuation.resume(task.result)
                else continuation.resumeWithException(IllegalStateException("ocr.unavailable"))
            }
        }
    }

    private companion object {
        const val MAX_VIEW_SIDE = 2048
    }
}

/** Lines and their words as spatial tokens, bounded like every other reading. */
internal fun boardTokens(text: Text): List<FuelBoardOcr.Token> =
    text.textBlocks.flatMap { it.lines }.take(256).flatMap { line ->
        val entries = listOf(Triple(line.text, line.boundingBox, line.angle)) +
            line.elements.map { Triple(it.text, it.boundingBox, it.angle) }
        entries.mapNotNull { (text, rect, angle) ->
            rect?.let { FuelBoardOcr.Token(text.take(256), it.left, it.top, it.right, it.bottom, angle) }
        }
    }.distinct().take(512)
