package com.anpfuel.app.ui.community

import android.graphics.Bitmap
import android.os.Build
import android.view.WindowManager
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.PickVisualMediaRequest
import androidx.activity.result.contract.ActivityResultContracts.PickVisualMedia
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.detectTransformGestures
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.filled.ChevronRight
import androidx.compose.material.icons.filled.Close
import androidx.compose.material.icons.filled.Flag
import androidx.compose.material.icons.filled.Person
import androidx.compose.material.icons.filled.Rotate90DegreesCw
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.graphics.ClipOp
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.FilterQuality
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.drawscope.clipPath
import androidx.compose.ui.graphics.luminance
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import androidx.compose.ui.window.DialogWindowProvider
import androidx.core.view.WindowCompat
import androidx.hilt.navigation.compose.hiltViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.anpfuel.app.R
import com.anpfuel.app.navigation.Routes
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.OutlinedButton
import com.anpfuel.app.ui.designsystem.fitsDialogWindow
import com.anpfuel.app.ui.theme.AnpContainerDefaults
import com.anpfuel.domain.community.DriverArea
import com.anpfuel.domain.community.DriverPhoto
import com.anpfuel.domain.community.DriverPhotoCrop
import com.anpfuel.domain.community.DriverPhotoReason
import com.anpfuel.domain.community.DriverPhotoReport
import com.anpfuel.domain.community.DriverProfile
import com.anpfuel.domain.community.FeedCity
import java.text.NumberFormat
import kotlin.math.roundToInt
import kotlinx.coroutines.CancellationException

/**
 * The contributor ranking, or with [mine] only My public profile (B-BR-DRIVER-PHOTO-05), as opened
 * from Profile and Manage account, or with [driver] only the public profile of that driver.
 */
@Composable
internal fun CommunityDriversDialog(
    city: FeedCity?,
    onClose: () -> Unit,
    onNavigate: (String) -> Unit,
    mine: Boolean = false,
    driver: DriverProfile? = null,
    onTab: (String) -> Unit = onNavigate,
    /** The ranking of the month, while the coins program runs. */
    month: Boolean = false,
    viewModel: CommunityDriversViewModel = hiltViewModel(),
) {
    val state by viewModel.state.collectAsStateWithLifecycle()
    LaunchedEffect(city, mine, driver?.alias, month) {
        when {
            mine -> viewModel.openMine()
            driver != null -> viewModel.openDriver(driver)
            else -> viewModel.open(city, month)
        }
    }
    val picker = rememberLauncherForActivityResult(PickVisualMedia()) { viewModel.picked(it) }
    val pick = {
        viewModel.beginPick()
        try {
            picker.launch(PickVisualMediaRequest(PickVisualMedia.ImageOnly))
        } catch (_: Exception) {
            viewModel.picked(null, failed = true)
        }
    }
    val back = { if (!viewModel.back()) onClose() }
    fun navigate(route: String) {
        viewModel.close()
        onNavigate(route)
    }

    Dialog(onDismissRequest = back, properties = DialogProperties(usePlatformDefaultWidth = false, decorFitsSystemWindows = !month)) {
        val list = state.page == DriverPage.RANKING
        val title = when (state.page) {
            DriverPage.RANKING -> R.string.drivers_ranking
            DriverPage.PROFILE -> R.string.drivers_public
            DriverPage.MINE -> R.string.drivers_mine
            DriverPage.CROP -> R.string.drivers_crop
            DriverPage.PREVIEW -> R.string.drivers_preview
            DriverPage.REMOVE -> R.string.drivers_remove
            DriverPage.REPORT -> R.string.drivers_report
        }
        val shownMonth = state.month?.takeIf { list }
        // The black bars of the app are only on the ranking.
        if (month) WholeScreenWindow(darkIcons = shownMonth == null && MaterialTheme.colorScheme.surface.luminance() > 0.5f)
        if (shownMonth != null) {
            Surface(modifier = Modifier.fillMaxSize(), color = MaterialTheme.colorScheme.background) {
                MonthlyRankingContent(
                    state, shownMonth, city,
                    MonthlyRankingActions(
                        onBack = back,
                        onArea = viewModel::ranking,
                        onChooseCity = { navigate(Routes.LOCATION) },
                        onDriver = viewModel::profile,
                        onMine = { viewModel.profile(null) },
                        onRetry = viewModel::retry,
                        onTab = { route ->
                            viewModel.close()
                            if (route == Routes.COMMUNITY) onClose() else onTab(route)
                        },
                    ),
                ) { driver, size, initials -> DriverAvatar(driver, true, viewModel, size, initials) }
            }
            return@Dialog
        }
        // The month's pages take the whole screen; the others stay between the system bars.
        val room = if (month) Modifier else Modifier.fitsDialogWindow()
        Surface(modifier = room.fillMaxSize(), color = MaterialTheme.colorScheme.surface) {
            Column(Modifier.fillMaxSize().safeDrawingPadding()) {
                Row(
                    Modifier.fillMaxWidth().padding(8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    IconButton(onClick = back, enabled = !state.sending) {
                        Icon(
                            if (list) Icons.Default.Close else Icons.AutoMirrored.Filled.ArrowBack,
                            stringResource(if (list) R.string.feed_close else R.string.action_back),
                        )
                    }
                    Text(
                        stringResource(title),
                        style = MaterialTheme.typography.titleLarge,
                        modifier = Modifier.weight(1f).semantics { heading() },
                    )
                }
                HorizontalDivider()
                if (state.page == DriverPage.CROP) {
                    CropPhoto(state, viewModel)
                } else key(state.page) {
                    LazyColumn(
                        Modifier.fillMaxSize(),
                        contentPadding = PaddingValues(16.dp),
                        verticalArrangement = Arrangement.spacedBy(12.dp),
                        horizontalAlignment = Alignment.CenterHorizontally,
                    ) {
                        if (list) {
                            item {
                                AreaSelector(city, state.area, viewModel::ranking) { navigate(Routes.LOCATION) }
                            }
                            item {
                                Button(onClick = { viewModel.profile(null) }, modifier = Modifier.fillMaxWidth()) {
                                    Icon(Icons.Default.Person, null, Modifier.size(20.dp))
                                    Spacer(Modifier.width(8.dp))
                                    Text(stringResource(R.string.drivers_mine))
                                }
                            }
                        }
                        when {
                            state.busy -> item { CircularProgressIndicator() }
                            state.issue == DriverIssue.SIGN_IN -> item {
                                Button(onClick = { navigate(Routes.PROFILE) }, modifier = Modifier.fillMaxWidth()) {
                                    Text(stringResource(R.string.profile_action_sign_in))
                                }
                            }
                            state.issue == DriverIssue.NETWORK -> item {
                                Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
                                    Text(stringResource(R.string.drivers_error))
                                    OutlinedButton(onClick = viewModel::retry, modifier = Modifier.fillMaxWidth()) {
                                        Text(stringResource(R.string.feed_retry))
                                    }
                                }
                            }
                            list && state.rows.isEmpty() -> item { Text(stringResource(R.string.drivers_empty)) }
                            list -> itemsIndexed(state.rows, key = { _, driver -> driver.alias }) { index, driver ->
                                RankedDriver(index + 1, driver, viewModel)
                            }
                            state.confirming -> item { ConfirmPhoto(state.preview, viewModel) }
                            state.page == DriverPage.REPORT -> item { ReportPhoto(state, viewModel) }
                            else -> state.profile?.let { driver ->
                                item { PublicDriver(driver, viewModel) }
                                if (state.owner != null) {
                                    if (state.issue == DriverIssue.IMAGE) item { PhotoFailure() }
                                    if (state.issue == DriverIssue.REMOVED) item {
                                        PhotoFailure(R.string.drivers_photo_removed)
                                    }
                                    item {
                                        Button(onClick = pick, modifier = Modifier.fillMaxWidth()) {
                                            Text(stringResource(R.string.drivers_pick))
                                        }
                                    }
                                    if (driver.hasPhoto) item {
                                        OutlinedButton(onClick = viewModel::askRemoval, modifier = Modifier.fillMaxWidth()) {
                                            Text(stringResource(R.string.drivers_remove))
                                        }
                                    }
                                } else if (driver.hasPhoto) item {
                                    OutlinedButton(onClick = viewModel::askReport, modifier = Modifier.fillMaxWidth()) {
                                        Icon(Icons.Default.Flag, null, Modifier.size(20.dp))
                                        Spacer(Modifier.width(8.dp))
                                        Text(stringResource(R.string.drivers_report))
                                    }
                                }
                            }
                        }
                    }
                }
            }
        }
    }
}

/**
 * The ranking of the month has the black bars of the app at both ends. Since
 * Android 15 a dialog measures its content as high as the screen, while its
 * window leaves the system bars out and cuts the end. So the window takes the
 * whole screen, and the content gets the insets of the bars. Before Android 15
 * both are as high as the space between the bars.
 */
@Composable
private fun WholeScreenWindow(darkIcons: Boolean) {
    val window = (LocalView.current.parent as? DialogWindowProvider)?.window ?: return
    LaunchedEffect(window, darkIcons) {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.VANILLA_ICE_CREAM) {
            window.attributes = window.attributes.apply {
                fitInsetsTypes = 0
                layoutInDisplayCutoutMode = WindowManager.LayoutParams.LAYOUT_IN_DISPLAY_CUTOUT_MODE_ALWAYS
            }
            WindowCompat.getInsetsController(window, window.decorView).apply {
                isAppearanceLightStatusBars = darkIcons
                isAppearanceLightNavigationBars = darkIcons
            }
        }
    }
}

/** City, state and Brazil; without a chosen city the first two ask for one. */
@OptIn(ExperimentalLayoutApi::class)
@Composable
internal fun DriverAreaChips(
    city: FeedCity?,
    selected: DriverArea,
    onSelect: (DriverArea) -> Unit,
    onCity: () -> Unit,
    colors: SelectableChipColors = FilterChipDefaults.filterChipColors(),
) {
    Column(Modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            for (area in DriverArea.entries) {
                val label = when (area) {
                    DriverArea.CITY -> R.string.drivers_city
                    DriverArea.STATE -> R.string.drivers_state
                    DriverArea.BRAZIL -> R.string.drivers_brazil
                }
                FilterChip(
                    selected = selected == area,
                    onClick = { if (area != DriverArea.BRAZIL && city == null) onCity() else onSelect(area) },
                    label = { Text(stringResource(label)) },
                    colors = colors,
                )
            }
        }
        if (city == null) {
            OutlinedButton(onClick = onCity, modifier = Modifier.fillMaxWidth()) {
                Text(stringResource(R.string.feed_choose_city))
            }
        }
    }
}

@Composable
private fun AreaSelector(city: FeedCity?, selected: DriverArea, onSelect: (DriverArea) -> Unit, onCity: () -> Unit) {
    Column(Modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        DriverAreaChips(city, selected, onSelect, onCity)
        if (city != null) {
            val name = when (selected) {
                DriverArea.CITY -> "${city.name}, ${city.state.abbreviation}"
                DriverArea.STATE -> city.state.displayName
                DriverArea.BRAZIL -> stringResource(R.string.drivers_brazil)
            }
            Text(name, style = MaterialTheme.typography.titleMedium)
        }
        Text(
            stringResource(R.string.drivers_rules),
            style = MaterialTheme.typography.bodyMedium,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
    }
}

@Composable
private fun RankedDriver(position: Int, driver: DriverProfile, viewModel: CommunityDriversViewModel) {
    val color = MaterialTheme.colorScheme.surfaceContainerLow
    Card(
        onClick = { viewModel.profile(driver) },
        modifier = Modifier.fillMaxWidth(),
        shape = AnpContainerDefaults.containerShape(),
        colors = CardDefaults.cardColors(containerColor = color),
        border = AnpContainerDefaults.borderStroke(color),
    ) {
        Row(
            Modifier.fillMaxWidth().padding(12.dp),
            horizontalArrangement = Arrangement.spacedBy(10.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text(position.toString(), style = MaterialTheme.typography.titleMedium)
            DriverAvatar(driver, true, viewModel)
            Column(Modifier.weight(1f)) {
                Text(driver.shownName, style = MaterialTheme.typography.titleSmall)
                Text(
                    stringResource(R.string.drivers_count, NumberFormat.getIntegerInstance().format(driver.contributions)),
                    style = MaterialTheme.typography.bodyMedium,
                )
            }
            Icon(Icons.Default.ChevronRight, null)
        }
    }
}

@Composable
private fun PublicDriver(driver: DriverProfile, viewModel: CommunityDriversViewModel) {
    val color = MaterialTheme.colorScheme.surfaceContainerLow
    Surface(
        modifier = Modifier.fillMaxWidth(),
        color = color,
        shape = AnpContainerDefaults.containerShape(),
        border = AnpContainerDefaults.borderStroke(color),
    ) {
        Column(
            Modifier.padding(20.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
        ) {
            DriverAvatar(driver, false, viewModel)
            Text(driver.shownName, style = MaterialTheme.typography.titleMedium)
            Text(NumberFormat.getIntegerInstance().format(driver.contributions), style = MaterialTheme.typography.displaySmall)
            Text(stringResource(R.string.drivers_total), textAlign = TextAlign.Center)
        }
    }
}

private const val INITIALS_SHARE = 0.29f
private const val PERSON_SHARE = 0.5f

@Composable
internal fun DriverAvatar(
    driver: DriverProfile,
    thumbnail: Boolean,
    viewModel: CommunityDriversViewModel,
    size: Dp = if (thumbnail) 44.dp else 132.dp,
    initials: Boolean = false,
) {
    var bitmap by remember(driver.alias, driver.hasPhoto, thumbnail) { mutableStateOf<Bitmap?>(null) }
    LaunchedEffect(driver.alias, driver.hasPhoto, thumbnail) {
        if (driver.hasPhoto) bitmap = try {
            viewModel.image(driver, thumbnail)
        } catch (cancelled: CancellationException) {
            throw cancelled
        } catch (_: Exception) {
            null
        }
    }
    val modifier = Modifier.size(size).clip(CircleShape)
    val letters = if (initials) initialsOf(driver) else null
    bitmap?.let {
        Image(it.asImageBitmap(), null, modifier, contentScale = ContentScale.Crop)
    } ?: Box(modifier.background(MaterialTheme.colorScheme.secondaryContainer), contentAlignment = Alignment.Center) {
        val color = MaterialTheme.colorScheme.onSecondaryContainer
        if (letters != null) {
            // Letters of a drawing: they follow the circle, not the text size.
            val letter = with(LocalDensity.current) { (size * INITIALS_SHARE).toSp() }
            Text(letters, style = MaterialTheme.typography.titleMedium.copy(fontSize = letter, fontWeight = FontWeight.Bold), color = color)
        } else {
            Icon(Icons.Default.Person, null, Modifier.size(size * PERSON_SHARE), tint = color)
        }
    }
}

/** B-BR-DRIVER-PHOTO-05: frame a square before the preview. Only that square is encoded. */
@Composable
private fun CropPhoto(state: DriversState, viewModel: CommunityDriversViewModel) {
    val source = state.source ?: return
    val image = remember(source) { source.bitmap.asImageBitmap() }
    val frame by rememberUpdatedState(state.crop)
    val area = stringResource(R.string.drivers_crop_area)
    val maxZoom = DriverPhotoCrop.maxZoom(source.width, source.height)
    Column(
        Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(16.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        Text(stringResource(R.string.drivers_crop_hint))
        Canvas(
            Modifier
                .widthIn(max = 420.dp)
                .fillMaxWidth()
                .aspectRatio(1f)
                .clipToBounds()
                .semantics { contentDescription = area }
                .pointerInput(source) {
                    detectTransformGestures { _, pan, zoom, _ ->
                        viewModel.crop(
                            frame.zoomed(zoom, source.width, source.height)
                                .dragged(pan.x, pan.y, source.width, source.height, size.width.toFloat()),
                        )
                    }
                },
        ) {
            // The same square the encoder reads, so the screen shows exactly what is published.
            val square = frame.pixels(source.width, source.height)
            drawImage(
                image,
                srcOffset = IntOffset(square.left, square.top),
                srcSize = IntSize(square.side, square.side),
                dstSize = IntSize(size.width.roundToInt(), size.height.roundToInt()),
                filterQuality = FilterQuality.Medium,
            )
            val avatar = Path().apply { addOval(Rect(Offset.Zero, size)) }
            clipPath(avatar, ClipOp.Difference) { drawRect(Color.Black.copy(alpha = 0.45f)) }
            drawCircle(Color.White, radius = size.minDimension / 2f - 1.dp.toPx(), style = Stroke(width = 2.dp.toPx()))
        }
        if (maxZoom > 1f) {
            Column(Modifier.fillMaxWidth()) {
                Text(stringResource(R.string.drivers_crop_zoom), style = MaterialTheme.typography.labelLarge)
                Slider(
                    value = frame.zoom.coerceAtMost(maxZoom),
                    onValueChange = { viewModel.crop(frame.zoomTo(it, source.width, source.height)) },
                    valueRange = 1f..maxZoom,
                    enabled = !state.busy,
                )
            }
        }
        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(12.dp)) {
            OutlinedButton(onClick = viewModel::rotate, enabled = !state.busy, modifier = Modifier.weight(1f)) {
                Icon(Icons.Default.Rotate90DegreesCw, null, Modifier.size(20.dp))
                Spacer(Modifier.width(8.dp))
                Text(stringResource(R.string.drivers_crop_rotate))
            }
            OutlinedButton(onClick = viewModel::resetCrop, enabled = !state.busy, modifier = Modifier.weight(1f)) {
                Text(stringResource(R.string.drivers_crop_reset))
            }
        }
        if (state.issue == DriverIssue.IMAGE) PhotoFailure()
        if (state.busy) CircularProgressIndicator()
        Button(onClick = viewModel::useCrop, enabled = !state.busy, modifier = Modifier.fillMaxWidth()) {
            Text(stringResource(R.string.drivers_crop_use))
        }
        OutlinedButton(onClick = { viewModel.back() }, modifier = Modifier.fillMaxWidth()) {
            Text(stringResource(R.string.action_cancel))
        }
    }
}

@Composable
private fun ConfirmPhoto(photo: DriverPhoto?, viewModel: CommunityDriversViewModel) {
    var image by remember(photo) { mutableStateOf<Bitmap?>(null) }
    var failed by remember(photo) { mutableStateOf(false) }
    LaunchedEffect(photo) {
        if (photo != null) try {
            image = viewModel.preview(photo)
        } catch (cancelled: CancellationException) {
            throw cancelled
        } catch (_: Exception) {
            failed = true
        }
    }
    Column(
        Modifier.fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(12.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        if (photo != null) {
            when {
                failed -> PhotoFailure()
                image == null -> CircularProgressIndicator()
                else -> Image(
                    requireNotNull(image).asImageBitmap(),
                    stringResource(R.string.drivers_preview),
                    Modifier.fillMaxWidth().height(232.dp),
                    contentScale = ContentScale.Fit,
                )
            }
            Text(stringResource(R.string.drivers_notice))
        } else {
            Text(stringResource(R.string.drivers_remove_confirm))
        }
        Button(onClick = viewModel::confirm, enabled = photo == null || image != null, modifier = Modifier.fillMaxWidth()) {
            Text(stringResource(if (photo == null) R.string.drivers_remove else R.string.drivers_publish))
        }
        OutlinedButton(onClick = { viewModel.back() }, modifier = Modifier.fillMaxWidth()) {
            Text(stringResource(R.string.action_cancel))
        }
    }
}

/** B-BR-DRIVER-PHOTO-02: one reason and no text. The result stays on this page. */
@Composable
private fun ReportPhoto(state: DriversState, viewModel: CommunityDriversViewModel) {
    Column(Modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        state.report?.let { result ->
            Text(
                stringResource(
                    when (result) {
                        DriverPhotoReport.RECEIVED -> R.string.drivers_report_received
                        DriverPhotoReport.REPEATED -> R.string.drivers_report_repeated
                        DriverPhotoReport.OWN -> R.string.drivers_report_own
                        DriverPhotoReport.GONE -> R.string.drivers_report_gone
                        DriverPhotoReport.LIMIT -> R.string.drivers_report_limit
                    },
                ),
                modifier = Modifier.semantics { liveRegion = LiveRegionMode.Polite },
            )
            Button(onClick = { viewModel.back() }, modifier = Modifier.fillMaxWidth()) {
                Text(stringResource(R.string.action_back))
            }
            return@Column
        }
        Text(stringResource(R.string.drivers_report_prompt))
        Column(Modifier.selectableGroup()) {
            for (reason in DriverPhotoReason.entries) {
                Row(
                    Modifier.fillMaxWidth().heightIn(min = 48.dp).selectable(
                        selected = state.reason == reason,
                        role = Role.RadioButton,
                        onClick = { viewModel.reason(reason) },
                    ),
                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    RadioButton(selected = state.reason == reason, onClick = null)
                    Text(stringResource(reasonLabel(reason)))
                }
            }
        }
        Button(onClick = viewModel::report, enabled = state.reason != null, modifier = Modifier.fillMaxWidth()) {
            Text(stringResource(R.string.safety_report_send))
        }
        OutlinedButton(onClick = { viewModel.back() }, modifier = Modifier.fillMaxWidth()) {
            Text(stringResource(R.string.action_cancel))
        }
    }
}

private fun reasonLabel(reason: DriverPhotoReason): Int = when (reason) {
    DriverPhotoReason.SEXUAL -> R.string.drivers_reason_sexual
    DriverPhotoReason.VIOLENCE -> R.string.drivers_reason_violence
    DriverPhotoReason.HATE -> R.string.safety_reason_hate
    DriverPhotoReason.HARASSMENT -> R.string.safety_reason_harassment
    DriverPhotoReason.IMPERSONATION -> R.string.safety_reason_impersonation
    DriverPhotoReason.ILLEGAL -> R.string.safety_reason_illegal
    DriverPhotoReason.SPAM -> R.string.safety_reason_spam
    DriverPhotoReason.OTHER -> R.string.safety_reason_other
}

@Composable
private fun PhotoFailure(message: Int = R.string.drivers_photo_error) {
    Text(stringResource(message), color = MaterialTheme.colorScheme.error)
}
