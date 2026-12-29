package com.anpfuel.app.capture

import android.graphics.Bitmap
import android.net.Uri
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.asPaddingValues
import androidx.compose.foundation.layout.calculateEndPadding
import androidx.compose.foundation.layout.calculateStartPadding
import androidx.compose.foundation.layout.displayCutout
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.systemBars
import androidx.compose.foundation.layout.union
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Add
import androidx.compose.material.icons.filled.Close
import androidx.compose.material.icons.filled.Edit
import androidx.compose.material3.Checkbox
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.graphics.luminance
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.platform.LocalLayoutDirection
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.CustomAccessibilityAction
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.customActions
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.TextRange
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.TextFieldValue
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import com.anpfuel.app.R
import com.anpfuel.app.mapper.FuelProductI18n
import com.anpfuel.app.ui.accessibility.liveRegionSemantics
import com.anpfuel.app.ui.components.FuelProductIcon
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.OutlinedButton
import com.anpfuel.app.ui.designsystem.TextButton
import com.anpfuel.app.ui.theme.AnpContainerDefaults
import com.anpfuel.app.ui.theme.LocalAbastevoChromeColors
import com.anpfuel.application.port.ImagePriceOcr
import com.anpfuel.domain.valueobject.FuelProduct
import kotlin.math.roundToInt
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

/** Nothing on the review can change while it is being read, saved or already sent. */
internal fun reviewEditable(
    submit: CaptureOcrViewModel.SubmitState?,
    processing: Boolean,
    cameraBusy: Boolean = false,
): Boolean = !cameraBusy && !processing && submit !is CaptureOcrViewModel.SubmitState.Queued &&
    submit !is CaptureOcrViewModel.SubmitState.Submitting && submit !is CaptureOcrViewModel.SubmitState.Sent &&
    submit !is CaptureOcrViewModel.SubmitState.Partial

/**
 * Step 3: the prices read in the photo, one row per fuel, each editable in place. A price read
 * without a name asks for it with one-tap candidates. Blank rows are not sent. The photo opens
 * large for zooming and cropping. [ReviewSubmitBar] holds the send button.
 */
@Composable
internal fun PhotoReviewContent(
    photoUri: Uri,
    fuelAmounts: Map<FuelProduct, String>,
    removedFuels: Set<FuelProduct>,
    fuelErrors: Set<FuelProduct>,
    unassigned: List<String>,
    photoRefused: String?,
    editable: Boolean,
    processing: Boolean,
    conditional: Boolean,
    onAmount: (FuelProduct, String) -> Unit,
    onRemoveFuel: (FuelProduct) -> Unit,
    onAddFuel: (FuelProduct) -> Unit,
    onAssignUnassigned: (Int, FuelProduct) -> Unit,
    onDismissUnassigned: (Int) -> Unit,
    onReanalyze: () -> Unit,
    onRetake: () -> Unit,
    onCrop: (ByteArray) -> Unit,
    modifier: Modifier = Modifier,
    stationName: String? = null,
    boardFrame: ImagePriceOcr.BoardFrame? = null,
    onChangeStation: (() -> Unit)? = null,
) {
    val fuels = reviewFuels(fuelAmounts, removedFuels)
    val options = REVIEW_ORDER.filter { it !in fuels }
    val filled = fuels.count { fuelAmounts[it].orEmpty().isNotBlank() }
    var addingFuel by rememberSaveable(photoUri) { mutableStateOf(false) }
    var assigningIndex by rememberSaveable(photoUri, unassigned) { mutableStateOf<Int?>(null) }
    var enlarged by rememberSaveable(photoUri) { mutableStateOf(false) }
    var justAdded by remember(photoUri) { mutableStateOf<FuelProduct?>(null) }
    val colors = MaterialTheme.colorScheme
    Column(modifier = modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        PhotoSummary(
            photoUri = photoUri,
            boardFrame = boardFrame,
            stationName = stationName,
            prices = filled + unassigned.size,
            processing = processing,
            editable = editable,
            onEnlarge = { enlarged = true },
            onRetake = onRetake,
        )
        photoRefused?.let {
            Text(stringResource(R.string.capture_recognition_unavailable), style = MaterialTheme.typography.bodyMedium, color = colors.error)
        }
        if (conditional) {
            Text(stringResource(R.string.capture_conditional_warning), style = MaterialTheme.typography.bodyMedium, color = colors.error)
        }
        if (fuels.isEmpty() && unassigned.isEmpty() && !processing && photoRefused == null) {
            Text(stringResource(R.string.capture_no_recognition), style = MaterialTheme.typography.bodyMedium)
        }
        if (fuels.isNotEmpty()) {
            Surface(
                shape = AnpContainerDefaults.containerShape(),
                color = colors.surfaceContainerLow,
                border = AnpContainerDefaults.borderStroke(colors.surfaceContainerLow),
                modifier = Modifier.fillMaxWidth(),
            ) {
                Column {
                    fuels.forEachIndexed { index, product ->
                        if (index > 0) HorizontalDivider(color = colors.outlineVariant)
                        androidx.compose.runtime.key(product) {
                            PriceRow(
                                product = product,
                                raw = fuelAmounts[product].orEmpty(),
                                error = product in fuelErrors,
                                enabled = editable,
                                focusNow = justAdded == product,
                                onAmount = { onAmount(product, it) },
                                onRemove = { onRemoveFuel(product) },
                            )
                        }
                    }
                }
            }
        }
        unassigned.forEachIndexed { index, amount ->
            UnnamedPrice(
                amount = amount,
                suggestions = likelyFuels(amount, fuelAmounts - removedFuels, options),
                options = options,
                enabled = editable,
                onPick = { onAssignUnassigned(index, it) },
                onOther = { assigningIndex = index },
                onIgnore = { onDismissUnassigned(index) },
            )
        }
        if (options.isNotEmpty()) {
            TextButton(onClick = { addingFuel = true }, enabled = editable, modifier = Modifier.fillMaxWidth()) {
                Icon(Icons.Default.Add, null, Modifier.padding(end = 8.dp))
                Text(stringResource(R.string.capture_add_fuel))
            }
            val index = assigningIndex
            if (editable && (addingFuel || index != null)) {
                val close = { addingFuel = false; assigningIndex = null }
                FuelSelectionSheet(options, index?.let(unassigned::getOrNull)?.let(::shownPrice), close) { product ->
                    close()
                    if (index == null) {
                        justAdded = product
                        onAddFuel(product)
                    } else {
                        onAssignUnassigned(index, product)
                    }
                }
            }
        }
        if (onChangeStation != null) {
            TextButton(onClick = onChangeStation, modifier = Modifier.fillMaxWidth().testTag("change-station")) {
                Text(stringResource(R.string.capture_change_station))
            }
        }
    }
    if (enlarged) {
        EnlargedPhoto(photoUri, boardFrame, editable, onClose = { enlarged = false },
            onCrop = { enlarged = false; onCrop(it) }, onReanalyze = { enlarged = false; onReanalyze() })
    }
}

/** The board photo in small, whose prices these are and the two things to do with the photo. */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun PhotoSummary(
    photoUri: Uri,
    boardFrame: ImagePriceOcr.BoardFrame?,
    stationName: String?,
    prices: Int,
    processing: Boolean,
    editable: Boolean,
    onEnlarge: () -> Unit,
    onRetake: () -> Unit,
) {
    val colors = MaterialTheme.colorScheme
    val context = LocalContext.current
    val thumbnail by produceState<ImageBitmap?>(null, photoUri, boardFrame) {
        value = withContext(Dispatchers.IO) {
            decodeSampled(context, photoUri, 1600)?.let { boardThumbnail(it, boardFrame) }?.asImageBitmap()
        }
    }
    Surface(
        shape = AnpContainerDefaults.containerShape(),
        color = colors.surfaceContainerLow,
        border = AnpContainerDefaults.borderStroke(colors.surfaceContainerLow),
        modifier = Modifier.fillMaxWidth(),
    ) {
        Column {
            Row(Modifier.padding(12.dp), horizontalArrangement = Arrangement.spacedBy(12.dp), verticalAlignment = Alignment.CenterVertically) {
                Box(
                    Modifier.size(84.dp).clip(MaterialTheme.shapes.small).background(colors.surfaceVariant)
                        // The labelled button beside it does the same for a screen reader.
                        .clickable(onClickLabel = stringResource(R.string.capture_enlarge), role = Role.Image, onClick = onEnlarge),
                ) {
                    thumbnail?.let { Image(it, null, Modifier.fillMaxSize(), contentScale = ContentScale.Crop) }
                }
                Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                    if (stationName != null) {
                        Text(stationName, style = MaterialTheme.typography.titleMedium, fontWeight = FontWeight.Bold)
                    }
                    val status = when {
                        processing -> stringResource(R.string.capture_recognizing)
                        prices > 0 -> pluralStringResource(R.plurals.capture_prices_in_photo, prices, prices)
                        else -> null
                    }
                    if (status != null) {
                        Text(status, Modifier.liveRegionSemantics(), style = MaterialTheme.typography.bodyMedium, color = colors.onSurfaceVariant)
                    }
                    FlowRow(Modifier.padding(top = 4.dp), Arrangement.spacedBy(8.dp), Arrangement.spacedBy(8.dp)) {
                        val padding = PaddingValues(horizontal = 12.dp)
                        TextButton(onEnlarge, contentPadding = padding) { Text(stringResource(R.string.capture_enlarge)) }
                        TextButton(onRetake, enabled = editable, contentPadding = padding) { Text(stringResource(R.string.capture_new_photo)) }
                    }
                }
            }
            if (processing) LinearProgressIndicator(Modifier.fillMaxWidth())
        }
    }
}

/** The found board, or the whole photo, reduced to what a small square needs. */
private fun boardThumbnail(photo: Bitmap, frame: ImagePriceOcr.BoardFrame?): Bitmap {
    val left = ((frame?.left ?: 0f) * photo.width).roundToInt().coerceIn(0, photo.width - 1)
    val top = ((frame?.top ?: 0f) * photo.height).roundToInt().coerceIn(0, photo.height - 1)
    val width = ((frame?.right ?: 1f) * photo.width).roundToInt().coerceIn(left + 1, photo.width) - left
    val height = ((frame?.bottom ?: 1f) * photo.height).roundToInt().coerceIn(top + 1, photo.height) - top
    val board = Bitmap.createBitmap(photo, left, top, width, height)
    val scale = (320f / minOf(width, height)).coerceAtMost(1f)
    val small = Bitmap.createScaledBitmap(
        board, (width * scale).roundToInt().coerceAtLeast(1), (height * scale).roundToInt().coerceAtLeast(1), true,
    )
    if (board !== photo && board !== small) board.recycle()
    if (photo !== small) photo.recycle()
    return small
}

/**
 * One fuel and its price. The whole row is the text field, so a tap anywhere edits the price and a
 * screen reader hears the fuel with the amount. The pencil turns into a remove button while editing.
 */
@Composable
private fun PriceRow(
    product: FuelProduct,
    raw: String,
    error: Boolean,
    enabled: Boolean,
    focusNow: Boolean,
    onAmount: (String) -> Unit,
    onRemove: () -> Unit,
) {
    val colors = MaterialTheme.colorScheme
    val stacked = contributionStacked()
    val requester = remember { FocusRequester() }
    val focus = LocalFocusManager.current
    var focused by remember { mutableStateOf(false) }
    var field by remember { mutableStateOf(TextFieldValue(shownPrice(raw))) }
    // The typed text stays as typed; a new reading of the photo replaces it.
    val value = if (field.text == raw || field.text == shownPrice(raw)) field
        else TextFieldValue(shownPrice(raw), TextRange(shownPrice(raw).length))
    val remove = stringResource(R.string.capture_remove_fuel)
    val ink = if (error) colors.error else colors.onSurface
    LaunchedEffect(focusNow) { if (focusNow) requester.requestFocus() }
    // A tap on the fuel name lands before the first digit; the wrong digits are erased from the end.
    LaunchedEffect(focused) {
        if (focused && value.selection == TextRange.Zero) field = value.copy(selection = TextRange(value.text.length))
    }
    Column {
        BasicTextField(
            value = value,
            onValueChange = { next ->
                field = next
                if (next.text != value.text) onAmount(next.text)
            },
            enabled = enabled,
            singleLine = true,
            textStyle = MaterialTheme.typography.headlineSmall.copy(color = ink, fontWeight = FontWeight.Bold),
            cursorBrush = SolidColor(colors.onSurface),
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Decimal, imeAction = ImeAction.Done),
            keyboardActions = KeyboardActions(onDone = { focus.clearFocus() }),
            modifier = Modifier.fillMaxWidth().focusRequester(requester).onFocusChanged { focused = it.isFocused }
                .testTag("price-${product.name}")
                .semantics { if (enabled) customActions = listOf(CustomAccessibilityAction(remove) { onRemove(); true }) },
            decorationBox = { inner ->
                val name: @Composable () -> Unit = {
                    Text(stringResource(FuelProductI18n.toStringRes(product)), style = MaterialTheme.typography.titleSmall, fontWeight = FontWeight.Bold)
                    Text(
                        stringResource(when (product) {
                            FuelProduct.CNG -> R.string.capture_unit_cubic
                            FuelProduct.LPG_P13 -> R.string.capture_unit_cylinder
                            else -> R.string.capture_unit_liter
                        }),
                        style = MaterialTheme.typography.bodyMedium, color = colors.onSurfaceVariant,
                    )
                }
                val price: @Composable () -> Unit = {
                        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                            Text("R$", style = MaterialTheme.typography.labelLarge, color = ink)
                            // As wide as the digits, so the fuel name keeps the rest of the row.
                            Box(Modifier.width(IntrinsicSize.Min).widthIn(max = 160.dp)) {
                                if (value.text.isEmpty()) {
                                    Text("0,00", style = MaterialTheme.typography.headlineSmall, fontWeight = FontWeight.Bold,
                                        color = colors.onSurfaceVariant.copy(alpha = 0.6f))
                                }
                                inner()
                            }
                        }
                }
                Row(
                    Modifier.heightIn(min = 60.dp).padding(start = 12.dp, end = 4.dp, top = 6.dp, bottom = 6.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    FuelProductIcon(product, size = 36.dp, contentDescription = null)
                    Column(Modifier.weight(1f)) {
                        name()
                        if (stacked) price()
                    }
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        if (!stacked) price()
                        if (focused && enabled) {
                            IconButton(onClick = onRemove) { Icon(Icons.Default.Close, remove, tint = colors.onSurface) }
                        } else {
                            Box(Modifier.size(width = 48.dp, height = 36.dp), contentAlignment = Alignment.Center) {
                                Icon(Icons.Default.Edit, null, Modifier.size(20.dp), tint = colors.onSurfaceVariant)
                            }
                        }
                    }
                }
            },
        )
        if (focused) HorizontalDivider(thickness = 2.dp, color = colors.primary)
        if (error) {
            Text(stringResource(R.string.capture_fuel_invalid), Modifier.padding(start = 60.dp, end = 12.dp, bottom = 10.dp).liveRegionSemantics(),
                style = MaterialTheme.typography.bodySmall, color = colors.error)
        }
    }
}

/** A price the photo gave without a fuel: the likely names are one tap away. */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun UnnamedPrice(
    amount: String,
    suggestions: List<FuelProduct>,
    options: List<FuelProduct>,
    enabled: Boolean,
    onPick: (FuelProduct) -> Unit,
    onOther: () -> Unit,
    onIgnore: () -> Unit,
) {
    val colors = MaterialTheme.colorScheme
    val shown = "R$ " + shownPrice(amount)
    Surface(
        shape = AnpContainerDefaults.containerShape(),
        color = colors.surfaceContainerLow,
        border = BorderStroke(2.dp, colors.primary),
        modifier = Modifier.fillMaxWidth().testTag("unnamed-price"),
    ) {
        Column(Modifier.padding(start = 16.dp, end = 4.dp, top = 8.dp, bottom = 12.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Column(Modifier.weight(1f)) {
                    Text(stringResource(R.string.capture_which_fuel), Modifier.semantics { heading() },
                        style = MaterialTheme.typography.titleSmall, fontWeight = FontWeight.Bold)
                    if (contributionStacked()) UnnamedAmount(shown)
                    Text(stringResource(R.string.capture_missing_name), style = MaterialTheme.typography.bodyMedium, color = colors.onSurfaceVariant)
                }
                if (!contributionStacked()) UnnamedAmount(shown)
                IconButton(onClick = onIgnore, enabled = enabled) {
                    Icon(Icons.Default.Close, stringResource(R.string.capture_ignore_price, shown), Modifier.size(20.dp), tint = colors.onSurfaceVariant)
                }
            }
            FlowRow(Modifier.padding(top = 4.dp, end = 12.dp), Arrangement.spacedBy(8.dp), Arrangement.spacedBy(8.dp)) {
                suggestions.forEach { fuel ->
                    OutlinedButton(
                        onClick = { onPick(fuel) }, enabled = enabled, shape = androidx.compose.foundation.shape.CircleShape,
                        contentPadding = PaddingValues(horizontal = 12.dp), modifier = Modifier.testTag("suggest-${fuel.name}"),
                    ) { Text(stringResource(FuelProductI18n.toStringRes(fuel))) }
                }
                if (options.size > suggestions.size) {
                    OutlinedButton(
                        onClick = onOther, enabled = enabled, shape = androidx.compose.foundation.shape.CircleShape,
                        contentPadding = PaddingValues(horizontal = 12.dp), modifier = Modifier.testTag("suggest-other"),
                    ) { Text(stringResource(R.string.capture_other_fuel)) }
                }
            }
        }
    }
}

@Composable
private fun UnnamedAmount(text: String) {
    val currency = MaterialTheme.typography.labelLarge.toSpanStyle()
    Text(
        buildAnnotatedString {
            append(text)
            addStyle(currency, 0, text.indexOf(' ').coerceAtLeast(0))
        },
        style = MaterialTheme.typography.headlineSmall, fontWeight = FontWeight.Bold,
    )
}

/** Title, two buttons and the spaces around them in [EnlargedPhoto]. */
private val ENLARGED_CONTROLS = 212.dp

/** The photo at full size: zoom, crop to the frame or read the original again. */
@Composable
private fun EnlargedPhoto(
    photoUri: Uri,
    boardFrame: ImagePriceOcr.BoardFrame?,
    editable: Boolean,
    onClose: () -> Unit,
    onCrop: (ByteArray) -> Unit,
    onReanalyze: () -> Unit,
) {
    // Edge to edge like the camera: a window placed below the status bar keeps the full height and loses its end.
    val bars = WindowInsets.systemBars.union(WindowInsets.displayCutout).asPaddingValues()
    val background = MaterialTheme.colorScheme.background
    Dialog(
        onDismissRequest = onClose,
        properties = DialogProperties(usePlatformDefaultWidth = false, decorFitsSystemWindows = false),
    ) {
        FullScreenDialogBars(lightBottom = background.luminance() > 0.5f)
        Surface(Modifier.fillMaxSize().testTag("enlarged-photo"), color = background) {
            BoxWithConstraints {
                // What is left after the bars, the title and the two buttons.
                val photoHeight = maxHeight - bars.calculateTopPadding() - bars.calculateBottomPadding() - ENLARGED_CONTROLS
                Column(
                    Modifier.background(LocalAbastevoChromeColors.current.container).padding(top = bars.calculateTopPadding())
                        .background(background).padding(
                            start = bars.calculateStartPadding(LocalLayoutDirection.current),
                            end = bars.calculateEndPadding(LocalLayoutDirection.current),
                            bottom = bars.calculateBottomPadding(),
                        )
                        .fillMaxSize().verticalScroll(rememberScrollState()).padding(16.dp),
                    verticalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Text(stringResource(R.string.capture_photo_content), Modifier.weight(1f).semantics { heading() },
                            style = MaterialTheme.typography.titleLarge, fontWeight = FontWeight.Bold)
                        IconButton(onClick = onClose) { Icon(Icons.Default.Close, stringResource(R.string.feed_close)) }
                    }
                    StaticCropPhoto(
                        photoUri = photoUri, onCrop = onCrop, enabled = editable, boardFrame = boardFrame,
                        maxPhotoHeight = photoHeight.coerceAtLeast(240.dp),
                    )
                    OutlinedButton(onReanalyze, Modifier.fillMaxWidth(), enabled = editable) {
                        Text(stringResource(R.string.capture_read_again), textAlign = TextAlign.Center)
                    }
                    Text(
                        stringResource(if (boardFrame != null) R.string.capture_board_found else R.string.capture_review_hint),
                        style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
            }
        }
    }
}

/** Fixed below the list: what still blocks or follows the sending, right above the button. */
@Composable
internal fun ReviewSubmitBar(
    filled: Int,
    unnamed: Int,
    photoAttached: Boolean,
    editable: Boolean,
    conditional: Boolean,
    defaultPriceConfirmed: Boolean,
    onConfirmDefault: (Boolean) -> Unit,
    submit: CaptureOcrViewModel.SubmitState?,
    onSubmit: () -> Unit,
    modifier: Modifier = Modifier,
    retryReviewRecovery: Boolean = false,
) {
    val colors = MaterialTheme.colorScheme
    Surface(modifier.fillMaxWidth(), color = colors.background) {
        Column {
            HorizontalDivider(color = colors.outlineVariant)
            Column(Modifier.padding(horizontal = 16.dp, vertical = 12.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                SubmitStatus(submit)
                if (unnamed > 0 && editable) {
                    Text(pluralStringResource(R.plurals.capture_unnamed_left, unnamed, unnamed),
                        style = MaterialTheme.typography.bodySmall, color = colors.onSurfaceVariant)
                }
                if (conditional) {
                    Row(
                        Modifier.fillMaxWidth().heightIn(min = 48.dp)
                            .toggleable(defaultPriceConfirmed, enabled = editable, role = Role.Checkbox, onValueChange = onConfirmDefault),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(12.dp),
                    ) {
                        Checkbox(checked = defaultPriceConfirmed, onCheckedChange = null, enabled = editable)
                        Text(stringResource(R.string.capture_default_confirmation), Modifier.weight(1f), style = MaterialTheme.typography.bodyMedium)
                    }
                }
                Button(
                    onClick = onSubmit,
                    enabled = retryReviewRecovery ||
                        (photoAttached && filled > 0 && editable && (!conditional || defaultPriceConfirmed)),
                    modifier = Modifier.fillMaxWidth().heightIn(min = 52.dp).testTag("send-prices"),
                ) {
                    Text(when {
                        retryReviewRecovery -> stringResource(R.string.action_retry)
                        filled == 1 -> stringResource(R.string.capture_single_price)
                        else -> stringResource(R.string.capture_send_prices, filled)
                    })
                }
            }
        }
    }
}

/** Queued, sent and partly refused contributions are reported by [PhotoSubmissionFeedback]. */
@Composable
private fun SubmitStatus(submit: CaptureOcrViewModel.SubmitState?) {
    val colors = MaterialTheme.colorScheme
    val message = when (submit) {
        CaptureOcrViewModel.SubmitState.Submitting -> stringResource(R.string.capture_saving)
        is CaptureOcrViewModel.SubmitState.Failed ->
            stringResource(R.string.capture_submit_failed, stringResource(R.string.capture_retry_guidance))
        is CaptureOcrViewModel.SubmitState.NoTarget -> stringResource(R.string.capture_pick_station)
        is CaptureOcrViewModel.SubmitState.InvalidAmount -> stringResource(R.string.capture_fix_marked_price)
        is CaptureOcrViewModel.SubmitState.FuelMismatch -> stringResource(R.string.capture_target_invalid)
        is CaptureOcrViewModel.SubmitState.Disabled -> stringResource(R.string.capture_disabled)
        else -> null
    } ?: return
    Text(message, Modifier.liveRegionSemantics(), style = MaterialTheme.typography.bodyMedium,
        color = if (submit == CaptureOcrViewModel.SubmitState.Submitting) colors.onSurfaceVariant else colors.error)
}
