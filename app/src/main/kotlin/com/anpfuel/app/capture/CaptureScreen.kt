package com.anpfuel.app.capture

import android.content.Context
import android.graphics.Bitmap
import android.net.Uri
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.animation.core.animate
import androidx.compose.animation.core.tween
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.gestures.detectTransformGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.KeyboardArrowRight
import androidx.compose.material.icons.filled.Add
import androidx.compose.material.icons.filled.Close
import androidx.compose.material3.Checkbox
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.dp
import androidx.hilt.navigation.compose.hiltViewModel
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.repeatOnLifecycle
import com.anpfuel.app.R
import com.anpfuel.app.location.openAppSettings
import com.anpfuel.app.location.rememberLocationPermissionRequest
import com.anpfuel.app.mapper.FuelProductI18n
import com.anpfuel.app.ui.components.AnpScaffold
import com.anpfuel.app.ui.components.AnpTopAppBar
import com.anpfuel.app.ui.components.FuelProductIcon
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.OutlinedButton
import com.anpfuel.app.ui.theme.AnpContainerDefaults
import com.anpfuel.application.port.ImagePriceOcr
import com.anpfuel.data.local.media.BoundedPhotoBitmap
import com.anpfuel.domain.valueobject.FuelProduct
import java.io.ByteArrayOutputStream
import kotlin.math.roundToInt
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

/**
 * Photo-contribution screen: explicit nominal station selection,
 * then the contributor reviews a large zoomable photo, crops to the
 * price board, and fills one row per fuel (blanks are not sent, crossed
 * rows are hidden). Payment conditions are intentionally not collected:
 * every row ships STANDARD. Nothing uploads from here (P10-T05 owns the
 * outbox); existing ANP routes stay untouched.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun CaptureScreen(
    onNavigateBack: () -> Unit,
    viewModel: CaptureOcrViewModel = hiltViewModel(),
    stationId: String? = null,
    fuelProductWire: String? = null,
    onReturnCommunity: () -> Unit = onNavigateBack,
    onChooseCity: () -> Unit = onNavigateBack,
) {
    val state by viewModel.state.collectAsStateWithLifecycle()
    val target by viewModel.target.collectAsStateWithLifecycle()
    val targetInvalid by viewModel.targetInvalid.collectAsStateWithLifecycle()
    val selectedStation by viewModel.selectedNominalStation.collectAsStateWithLifecycle()
    val photoId by viewModel.photoId.collectAsStateWithLifecycle()
    val photoRefused by viewModel.photoRefused.collectAsStateWithLifecycle()
    val fuelAmounts by viewModel.fuelAmounts.collectAsStateWithLifecycle()
    val removedFuels by viewModel.removedFuels.collectAsStateWithLifecycle()
    val fuelErrors by viewModel.fuelErrors.collectAsStateWithLifecycle()
    val unassignedAmounts by viewModel.unassignedAmounts.collectAsStateWithLifecycle()
    val submit by viewModel.submit.collectAsStateWithLifecycle()
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val files = remember(context) { PrivateCaptureFiles(context) }
    val reviewUri by viewModel.reviewUri.collectAsStateWithLifecycle()
    val gateBusy by viewModel.gateBusy.collectAsStateWithLifecycle()
    val gateFailure by viewModel.gateFailure.collectAsStateWithLifecycle()
    val processing by viewModel.processing.collectAsStateWithLifecycle()
    val conditional by viewModel.conditional.collectAsStateWithLifecycle()
    val defaultConfirmed by viewModel.defaultPriceConfirmed.collectAsStateWithLifecycle()
    val boardFrame by viewModel.boardFrame.collectAsStateWithLifecycle()
    val reviewPhotoUri = reviewUri?.let(Uri::parse)
    var confirmChange by rememberSaveable(reviewUri) { mutableStateOf(false) }
    // A rotation may cancel a composable between authorization, file creation and delivery.
    // Persist the transition, never the bytes, and resume it in the new composition.
    val phase by viewModel.cameraPhase.collectAsStateWithLifecycle()
    val liveCamera = phase == CameraPhase.LIVE
    val finishCamera: (Boolean) -> Unit = { success ->
        val uri = viewModel.pendingUri()?.let(Uri::parse)
        if (success && uri != null) {
            viewModel.photoWritten()
        } else {
            viewModel.cameraCancelled()
            if (uri != null) scope.launch(Dispatchers.IO) { files.delete(uri) }
        }
    }
    val takePicture = rememberLauncherForActivityResult(ActivityResultContracts.TakePicture(), finishCamera)
    val cameraPermission = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { granted ->
        if (granted) viewModel.startCameraSession() else viewModel.onEntryPermissions(false, true)
    }
    val requestCamera: () -> Unit = {
        if (androidx.core.content.ContextCompat.checkSelfPermission(context, android.Manifest.permission.CAMERA) ==
            android.content.pm.PackageManager.PERMISSION_GRANTED) {
            viewModel.startCameraSession()
        } else {
            viewModel.enterManualMode()
            cameraPermission.launch(android.Manifest.permission.CAMERA)
        }
    }
    // B-BR-LOC-01: the context-free picker asks for location once per visit.
    val locationAssist by viewModel.locationAssist.collectAsStateWithLifecycle()
    val requestLocationPermission = rememberLocationPermissionRequest { granted, canAskAgain ->
        viewModel.onStationLocationPermission(granted, canAskAgain)
    }
    val useMyLocation: () -> Unit = {
        val assist = locationAssist
        when {
            viewModel.hasLocationPermission() -> viewModel.resumeLocationAssist()
            assist is StationLocationAssist.PermissionDenied && !assist.canAskAgain -> context.openAppSettings()
            else -> requestLocationPermission()
        }
    }
    LaunchedEffect(stationId) {
        viewModel.bindEntryTarget(stationId, fuelProductWire)
        withContext(Dispatchers.IO) { files.sweep() }
        if (reviewPhotoUri != null && !withContext(Dispatchers.IO) { files.exists(reviewPhotoUri, viewModel.originalCapturedAtMillis) }) {
            viewModel.rememberReviewUri(null)
        }
        if (reviewPhotoUri == null && viewModel.pendingUri() == null) {
            viewModel.loadStationSearch()
            if (viewModel.beginLocationAssist() == LocationAssistStart.REQUEST_PERMISSION) requestLocationPermission()
        }
    }
    val lifecycleOwner = LocalLifecycleOwner.current
    LaunchedEffect(phase, lifecycleOwner) {
        try {
            when (phase) {
                CameraPhase.OPENING -> {
                    val uri = withContext(Dispatchers.IO) { files.create(viewModel.pendingCaptureStartedAtMillis) }
                    viewModel.cameraOpened(uri.toString())
                }
                CameraPhase.FALLBACK -> lifecycleOwner.lifecycle.repeatOnLifecycle(Lifecycle.State.RESUMED) {
                    val uri = viewModel.pendingUri()?.let(Uri::parse)
                    if (uri != null && viewModel.prepareSystemCamera()) {
                        viewModel.externalLaunched()
                        takePicture.launch(uri)
                    } else finishCamera(false)
                }
                CameraPhase.READING -> {
                    val uri = viewModel.pendingUri()?.let(Uri::parse)
                    if (uri == null) {
                        finishCamera(false)
                        return@LaunchedEffect
                    }
                    val written = withContext(Dispatchers.IO) { files.writtenAt(uri) }
                    val bytes = written?.let { withContext(Dispatchers.IO) { files.read(uri, it) } }
                    val old = viewModel.reviewUri.value?.let(Uri::parse)
                    if (bytes != null && viewModel.acceptCameraPhoto(bytes, "image/jpeg", uri.toString(), written)) {
                        if (old != null && old != uri) scope.launch(Dispatchers.IO) { files.delete(old) }
                    } else finishCamera(false)
                }
                else -> Unit
            }
        } catch (cancelled: kotlinx.coroutines.CancellationException) {
            throw cancelled
        } catch (_: Exception) {
            finishCamera(false)
        }
    }
    LaunchedEffect(lifecycleOwner, phase, reviewUri) {
        if (phase == CameraPhase.IDLE && reviewUri == null) {
            lifecycleOwner.lifecycle.repeatOnLifecycle(Lifecycle.State.RESUMED) {
                viewModel.watchStationPicker()
            }
        }
    }
    Box(Modifier.fillMaxSize()) {
        AnpScaffold(
            modifier = Modifier.fillMaxSize(),
            topBar = {
                AnpTopAppBar(
                    title = { Text(stringResource(R.string.capture_screen_title)) },
                    onNavigateUp = onNavigateBack,
                )
            },
        ) { padding ->
            Column(
                modifier = Modifier.fillMaxSize().padding(padding)
                    .verticalScroll(rememberScrollState()).padding(16.dp),
                verticalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                target?.takeIf { selectedStation == null }?.let {
                    Text(
                        text = stringResource(
                            R.string.capture_target_label,
                            it.stationId.take(8),
                            it.fuelProductWire,
                        ),
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
                if (targetInvalid) {
                    Text(
                        text = stringResource(R.string.capture_target_invalid),
                        style = MaterialTheme.typography.bodyLarge,
                        color = MaterialTheme.colorScheme.error,
                    )
                    return@Column
                }
                if (gateFailure != null) Text(stringResource(if(gateFailure=="photo.policy-unavailable") R.string.capture_policy_unavailable else R.string.capture_authorization_required), color = MaterialTheme.colorScheme.error)
                when (state) {
                    CaptureOcrUiState.Disabled -> {
                        Text(
                            stringResource(R.string.capture_disabled),
                            style = MaterialTheme.typography.bodyLarge,
                        )
                    }
                    CaptureOcrUiState.PermissionDenied -> {
                        Text(
                            stringResource(R.string.capture_permission_required),
                            style = MaterialTheme.typography.bodyLarge,
                        )
                        NominalStationPicker(viewModel, requestCamera, onChooseCity, useMyLocation)
                    }
                    CaptureOcrUiState.Cancelled -> {
                        Text(
                            stringResource(R.string.capture_cancelled),
                            style = MaterialTheme.typography.bodyLarge,
                        )
                        NominalStationPicker(viewModel, requestCamera, onChooseCity, useMyLocation)
                    }
                    else -> {
                        val photoUri = reviewPhotoUri
                        if (photoUri == null) {
                            NominalStationPicker(viewModel, requestCamera, onChooseCity, useMyLocation)

                        } else {
                            val allowChange = !processing && !gateBusy &&
                                submit !is CaptureOcrViewModel.SubmitState.Submitting &&
                                submit !is CaptureOcrViewModel.SubmitState.Queued &&
                                submit !is CaptureOcrViewModel.SubmitState.Sent &&
                                submit !is CaptureOcrViewModel.SubmitState.Partial
                            selectedStation?.let { station ->
                                Surface(
                                    shape = AnpContainerDefaults.containerShape(),
                                    color = MaterialTheme.colorScheme.surfaceContainerLow,
                                    border = AnpContainerDefaults.borderStroke(MaterialTheme.colorScheme.surfaceContainerLow),
                                ) {
                                    Column(Modifier.fillMaxWidth().padding(16.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                                        Text(station.displayName, style = MaterialTheme.typography.titleMedium, fontWeight = FontWeight.Bold)
                                        Text(station.shortAddress(), style = MaterialTheme.typography.bodyMedium,
                                            color = MaterialTheme.colorScheme.onSurfaceVariant)
                                    }
                                }
                            }
                            if (allowChange) {
                                OutlinedButton(onClick = { confirmChange = true }) {
                                    Text(stringResource(R.string.capture_change_station))
                                }
                                if (confirmChange) {
                                    DiscardSheet(onClose = { confirmChange = false }) {
                                        confirmChange = false
                                        if (viewModel.discardReviewForStationChange()) {
                                            scope.launch { withContext(Dispatchers.IO) { files.delete(photoUri) } }
                                        }
                                    }
                                }
                            }
                            PhotoReviewContent(
                                photoUri = photoUri,
                                fuelAmounts = fuelAmounts,
                                removedFuels = removedFuels,
                                fuelErrors = fuelErrors,
                                unassigned = unassignedAmounts,
                                photoAttached = photoId != null,
                                photoRefused = photoRefused,
                                submit = submit,
                                onAmount = viewModel::setFuelAmount,
                                onRemoveFuel = viewModel::removeFuel,
                                onAddFuel = viewModel::addFuel,
                                onAssignUnassigned = viewModel::assignUnassigned,
                                onDismissUnassigned = viewModel::dismissUnassigned,
                                processing = processing,
                                cameraBusy = gateBusy || phase != CameraPhase.IDLE,
                                conditional = conditional,
                                defaultPriceConfirmed = defaultConfirmed,
                                onConfirmDefault = viewModel::confirmDefaultPrice,
                                onReanalyze = {
                                    scope.launch {
                                        val bytes = withContext(Dispatchers.IO) { files.read(photoUri, viewModel.originalCapturedAtMillis) }
                                        if (bytes != null) viewModel.reanalyzeOriginal(bytes, "image/jpeg")
                                    }
                                },
                                onCrop = { bytes -> viewModel.replacePhoto(bytes, "image/jpeg") },
                                onRetake = requestCamera,
                                onNavigateBack = onReturnCommunity,
                                onSubmit = viewModel::submitContributions,
                                boardFrame = boardFrame,
                            )
                        }
                    }
                }
            }
        }
        if (liveCamera) {
            val pending = viewModel.pendingUri()?.let(Uri::parse)
            if (pending == null) {
                LaunchedEffect(Unit) { finishCamera(false) }
            } else {
                LiveBoardCamera(
                    photo = pending,
                    beforeShot = viewModel::prepareShutter,
                    shotError = gateFailure?.let { stringResource(R.string.capture_retry_shot) },
                    onDone = finishCamera,
                    onUnavailable = viewModel::fallbackRequested,
                )
            }
        }
    }
}

/**
 * Photo review: the shot large with a fixed crop frame (pre-processing
 * before the outbox), then one row per fuel with the icon, a price
 * input and a remove cross. Blank rows are not sent.
 */
@Composable
internal fun PhotoReviewContent(
    photoUri: Uri,
    fuelAmounts: Map<FuelProduct, String>,
    removedFuels: Set<FuelProduct>,
    fuelErrors: Set<FuelProduct>,
    unassigned: List<String>,
    photoAttached: Boolean,
    photoRefused: String?,
    submit: CaptureOcrViewModel.SubmitState?,
    onAmount: (FuelProduct, String) -> Unit,
    onRemoveFuel: (FuelProduct) -> Unit,
    onAddFuel: (FuelProduct) -> Unit,
    onAssignUnassigned: (Int, FuelProduct) -> Unit,
    onDismissUnassigned: (Int) -> Unit,
    processing: Boolean,
    conditional: Boolean,
    defaultPriceConfirmed: Boolean,
    onConfirmDefault: (Boolean) -> Unit,
    onReanalyze: () -> Unit,
    onRetake: () -> Unit,
    onNavigateBack: () -> Unit,
    onCrop: (ByteArray) -> Unit,
    onSubmit: () -> Unit,
    modifier: Modifier = Modifier,
    boardFrame: ImagePriceOcr.BoardFrame? = null,
    cameraBusy: Boolean = false,
) {
    val fuels = FuelProduct.entries.filter { it in fuelAmounts && it !in removedFuels }
    var addingFuel by rememberSaveable(photoUri) { mutableStateOf(false) }
    var assigningIndex by rememberSaveable(photoUri, unassigned) { mutableStateOf<Int?>(null) }
    val options = FuelProduct.entries.filter { it !in fuels }
    val filled = fuels.count { fuelAmounts[it].orEmpty().isNotBlank() }
    val editable = !cameraBusy && !processing && submit !is CaptureOcrViewModel.SubmitState.Queued &&
        submit !is CaptureOcrViewModel.SubmitState.Submitting && submit !is CaptureOcrViewModel.SubmitState.Sent &&
        submit !is CaptureOcrViewModel.SubmitState.Partial
    PhotoSubmissionFeedback(submit, onNavigateBack)
    Column(modifier = modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        StaticCropPhoto(photoUri = photoUri, onCrop = onCrop, enabled = editable, boardFrame = boardFrame)
        if (boardFrame != null && !processing) {
            Text(
                text = stringResource(R.string.capture_board_found),
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
        if (processing) {
            LinearProgressIndicator(Modifier.fillMaxWidth())
            Text(stringResource(R.string.capture_recognizing))
        }
        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            OutlinedButton(onReanalyze, Modifier.weight(1f), enabled = editable, contentPadding = PaddingValues(8.dp)) {
                Text(stringResource(R.string.capture_read_again), textAlign = TextAlign.Center)
            }
            OutlinedButton(onRetake, Modifier.weight(1f), enabled = editable, contentPadding = PaddingValues(8.dp)) {
                Text(stringResource(R.string.capture_retake), textAlign = TextAlign.Center)
            }
        }
        Text(stringResource(R.string.capture_review_prices), style = MaterialTheme.typography.titleLarge,
            modifier = Modifier.semantics { heading() })
        photoRefused?.let {
            Text(
                text = stringResource(R.string.capture_recognition_unavailable),
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.error,
            )
        }
        Text(
            text = stringResource(R.string.capture_review_hint),
            style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
        fuels.forEach { product ->
            val raw = fuelAmounts[product].orEmpty()
            val error = product in fuelErrors
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                OutlinedTextField(
                    value = raw,
                    onValueChange = { onAmount(product, it) },
                    label = { Text(stringResource(FuelProductI18n.toStringRes(product))) },
                    placeholder = { Text("0,000") },
                    prefix = { Text("R$ ") },
                    suffix = { Text(when (product) {
                        FuelProduct.CNG -> "/ m³"
                        FuelProduct.LPG_P13 -> "/ 13 kg"
                        else -> "/ L"
                    }) },
                    keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Decimal),
                    singleLine = true,
                    enabled = editable,
                    isError = error,
                    supportingText = if (error) {
                        { Text(stringResource(R.string.capture_fuel_invalid)) }
                    } else {
                        null
                    },
                    modifier = Modifier.weight(1f),
                )
                IconButton(onClick = { onRemoveFuel(product) }, enabled = editable) {
                    Icon(Icons.Default.Close, contentDescription = stringResource(R.string.capture_remove_fuel))
                }
            }
        }
        unassigned.forEachIndexed { index, amount ->
            Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                OutlinedButton(
                    onClick = { assigningIndex = index },
                    enabled = editable && options.isNotEmpty(),
                    modifier = Modifier.weight(1f),
                ) {
                    Column(Modifier.padding(vertical = 4.dp)) {
                        Text("R$ $amount", style = MaterialTheme.typography.titleMedium, fontWeight = FontWeight.Bold)
                        Text(stringResource(R.string.capture_choose_fuel))
                    }
                }
                IconButton(onClick = { onDismissUnassigned(index) }, enabled = editable) {
                    Icon(Icons.Default.Close, contentDescription = stringResource(R.string.capture_remove_fuel) + " " + amount)
                }
            }
        }
        if (options.isNotEmpty()) {
            OutlinedButton(onClick = { addingFuel = true }, enabled = editable, modifier = Modifier.fillMaxWidth()) {
                Icon(Icons.Default.Add, null, Modifier.padding(end = 8.dp))
                Text(stringResource(R.string.capture_add_fuel))
            }
            val index = assigningIndex
            if (editable && (addingFuel || index != null)) {
                val close = { addingFuel = false; assigningIndex = null }
                FuelSelectionSheet(options, index?.let(unassigned::getOrNull), close) { product ->
                    close()
                    if (index == null) onAddFuel(product) else onAssignUnassigned(index, product)
                }
            }
        }
        if (fuels.isEmpty() && !processing) Text(stringResource(R.string.capture_no_recognition))
        if (conditional) {
            Text(stringResource(R.string.capture_conditional_warning), color = MaterialTheme.colorScheme.error)
            Row(verticalAlignment = Alignment.CenterVertically) {
                Checkbox(checked = defaultPriceConfirmed, onCheckedChange = onConfirmDefault, enabled = editable)
                Text(stringResource(R.string.capture_default_confirmation), modifier = Modifier.weight(1f))
            }
        }
        Button(onClick = onSubmit, enabled = photoAttached && filled > 0 && editable && (!conditional || defaultPriceConfirmed), modifier = Modifier.fillMaxWidth()) {
            Text(if (filled == 1) stringResource(R.string.capture_single_price) else stringResource(R.string.capture_send_prices, filled))
        }
        when (submit) {
            CaptureOcrViewModel.SubmitState.Submitting -> Text(stringResource(R.string.capture_saving))
            is CaptureOcrViewModel.SubmitState.Queued ->
                Text(
                    text = stringResource(R.string.capture_sent_count, submit.count),
                    style = MaterialTheme.typography.bodyMedium,
                )
            is CaptureOcrViewModel.SubmitState.Sent -> {
                Text(
                    text = stringResource(R.string.capture_sent, submit.count),
                    style = MaterialTheme.typography.bodyMedium,
                    color = MaterialTheme.colorScheme.primary,
                )
                Button(onClick = onNavigateBack, modifier = Modifier.fillMaxWidth()) {
                    Text(stringResource(R.string.capture_back_community))
                }
            }
            is CaptureOcrViewModel.SubmitState.Partial ->
                Text(
                    text = stringResource(R.string.capture_partial, submit.sent, submit.reason),
                    style = MaterialTheme.typography.bodyMedium,
                    color = MaterialTheme.colorScheme.error,
                )
            is CaptureOcrViewModel.SubmitState.Failed ->
                Text(
                    text = stringResource(R.string.capture_submit_failed, stringResource(R.string.capture_retry_guidance)),
                    style = MaterialTheme.typography.bodyMedium,
                    color = MaterialTheme.colorScheme.error,
                )
            is CaptureOcrViewModel.SubmitState.NoTarget ->
                Text(
                    text = stringResource(R.string.capture_pick_station),
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            is CaptureOcrViewModel.SubmitState.FuelMismatch ->
                Text(
                    text = stringResource(R.string.capture_target_invalid),
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.error,
                )
            is CaptureOcrViewModel.SubmitState.Disabled -> Text(stringResource(R.string.capture_disabled))
            null -> Unit
        }
    }
}

/**
 * Photo with a fixed crop frame and pinch-to-zoom positioning. The user
 * zooms (1-5x) and drags to frame the price board, double-tap resets,
 * and "Crop to frame" maps the frame onto the original bitmap for
 * recognition/upload — then the view returns to the static full photo
 * on its own, so zoom can never get stuck.
 */
@Composable
internal fun StaticCropPhoto(
    photoUri: Uri,
    onCrop: (ByteArray) -> Unit,
    enabled: Boolean = true,
    modifier: Modifier = Modifier,
    boardFrame: ImagePriceOcr.BoardFrame? = null,
) {
    val context = LocalContext.current
    var bitmap by remember(photoUri) { mutableStateOf<Bitmap?>(null) }
    LaunchedEffect(photoUri) {
        bitmap = withContext(Dispatchers.IO) { decodeSampled(context, photoUri, 1600) }
    }
    val cropScope = rememberCoroutineScope()
    var cropping by remember { mutableStateOf(false) }
    var scale by remember(photoUri) { mutableStateOf(1f) }
    var offset by remember(photoUri) { mutableStateOf(Offset.Zero) }
    var containerSize by remember { mutableStateOf(IntSize.Zero) }
    // Recognition found the board: glide the photo so the board fills the crop frame. The
    // contributor can still pinch, drag or double-tap; a new reading re-centres.
    LaunchedEffect(boardFrame, bitmap, containerSize) {
        val frame = boardFrame ?: return@LaunchedEffect
        val bmp = bitmap ?: return@LaunchedEffect
        val target = boardFraming(frame, bmp.width, bmp.height, containerSize.width.toFloat(), containerSize.height.toFloat())
            ?: return@LaunchedEffect
        val startScale = scale
        val startOffset = offset
        animate(0f, 1f, animationSpec = tween(450)) { progress, _ ->
            scale = startScale + (target.first - startScale) * progress
            offset = startOffset + (target.second - startOffset) * progress
        }
    }
    Column(modifier = modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Box(
            modifier = Modifier.fillMaxWidth().aspectRatio(4f / 3f)
                .clip(RoundedCornerShape(12.dp))
                .background(MaterialTheme.colorScheme.surfaceVariant)
                .onSizeChanged { containerSize = it }
                .pointerInput(photoUri) {
                    detectTransformGestures { _, pan, zoom, _ ->
                        val next = (scale * zoom).coerceIn(1f, 5f)
                        scale = next
                        offset = if (next <= 1f) {
                            Offset.Zero
                        } else {
                            val maxX = (size.width * next - size.width) / 2f
                            val maxY = (size.height * next - size.height) / 2f
                            Offset(
                                (offset.x + pan.x).coerceIn(-maxX, maxX),
                                (offset.y + pan.y).coerceIn(-maxY, maxY),
                            )
                        }
                    }
                }
                .pointerInput(photoUri) {
                    detectTapGestures(onDoubleTap = {
                        scale = 1f
                        offset = Offset.Zero
                    })
                },
            contentAlignment = Alignment.Center,
        ) {
            bitmap?.let {
                Image(
                    bitmap = it.asImageBitmap(),
                    contentDescription = stringResource(R.string.capture_photo_content),
                    contentScale = ContentScale.Fit,
                    modifier = Modifier.fillMaxSize()
                        .graphicsLayer(scaleX = scale, scaleY = scale, translationX = offset.x, translationY = offset.y),
                )
            }
            // Fixed crop frame: 85% width, 4:3, centered (matches cropToFrame).
            Box(
                modifier = Modifier.fillMaxSize(),
                contentAlignment = Alignment.Center,
            ) {
                Box(
                    modifier = Modifier.fillMaxWidth(0.85f).aspectRatio(4f / 3f)
                        .border(2.dp, MaterialTheme.colorScheme.primary, RoundedCornerShape(8.dp)),
                )
            }
        }
        OutlinedButton(
            onClick = {
                val bmp = bitmap ?: return@OutlinedButton
                val cw = containerSize.width.toFloat()
                val ch = containerSize.height.toFloat()
                if (cw <= 0f || ch <= 0f) return@OutlinedButton
                cropping = true
                val frozenScale = scale
                val frozenOffset = offset
                cropScope.launch {
                    try {
                        val bytes = withContext(Dispatchers.Default) { cropToFrame(bmp, cw, ch, frozenScale, frozenOffset) }
                        if (bytes != null) {
                            onCrop(bytes)
                            scale = 1f
                            offset = Offset.Zero
                        }
                    } finally { cropping = false }
                }
            },
            enabled = enabled && !cropping && bitmap != null,
            modifier = Modifier.fillMaxWidth(),
        ) {
            Text(stringResource(R.string.capture_crop))
        }
    }
}

/**
 * Zoom and pan that put the found board inside the fixed crop frame (85% width, 4:3),
 * within the same 1..5x and edge limits as the gestures. Null when nothing is laid out.
 */
internal fun boardFraming(
    frame: ImagePriceOcr.BoardFrame,
    bitmapW: Int,
    bitmapH: Int,
    containerW: Float,
    containerH: Float,
): Pair<Float, Offset>? {
    if (bitmapW <= 0 || bitmapH <= 0 || containerW <= 0f || containerH <= 0f) return null
    val fit = minOf(containerW / bitmapW, containerH / bitmapH)
    val boardW = (frame.right - frame.left) * bitmapW * fit
    val boardH = (frame.bottom - frame.top) * bitmapH * fit
    if (boardW <= 0f || boardH <= 0f) return null
    val cropW = containerW * 0.85f
    val cropH = cropW * 3f / 4f
    val scale = (minOf(cropW / boardW, cropH / boardH) * 0.96f).coerceIn(1f, 5f)
    val centerX = ((frame.left + frame.right) / 2f - 0.5f) * bitmapW * fit
    val centerY = ((frame.top + frame.bottom) / 2f - 0.5f) * bitmapH * fit
    val maxX = (containerW * scale - containerW) / 2f
    val maxY = (containerH * scale - containerH) / 2f
    return scale to Offset((-centerX * scale).coerceIn(-maxX, maxX), (-centerY * scale).coerceIn(-maxY, maxY))
}

private fun decodeSampled(context: Context, uri: Uri, maxSide: Int): Bitmap? = try {
    // Only the app's private provider can be read; external content is not accepted here.
    if (uri.authority != context.packageName + ".fileprovider") null else {
        val bytes = PrivateCaptureFiles(context).readReview(uri)
        bytes?.let { BoundedPhotoBitmap.decode(it, maxSide) }
    }
} catch (_: Exception) { null }

private fun cropToFrame(
    bitmap: Bitmap,
    containerW: Float,
    containerH: Float,
    scale: Float,
    offset: Offset,
): ByteArray? {
    val bw = bitmap.width.toFloat()
    val bh = bitmap.height.toFloat()
    if (bw <= 0f || bh <= 0f) return null
    val fit = minOf(containerW / bw, containerH / bh)
    if (fit <= 0f) return null
    fun toBitmapX(px: Float): Float = (px - containerW / 2f - offset.x) / (fit * scale) + bw / 2f
    fun toBitmapY(py: Float): Float = (py - containerH / 2f - offset.y) / (fit * scale) + bh / 2f
    // Frame matches the overlay: 85% width, centered, 4:3 aspect.
    val frameW = containerW * 0.85f
    val frameH = frameW * 3f / 4f
    val left = ((toBitmapX(containerW / 2f - frameW / 2f)).coerceIn(0f, bw - 1f)).roundToInt()
    val top = ((toBitmapY(containerH / 2f - frameH / 2f)).coerceIn(0f, bh - 1f)).roundToInt()
    val right = ((toBitmapX(containerW / 2f + frameW / 2f)).coerceIn(0f, bw)).roundToInt()
    val bottom = ((toBitmapY(containerH / 2f + frameH / 2f)).coerceIn(0f, bh)).roundToInt()
    val width = (right - left).coerceAtLeast(0)
    val height = (bottom - top).coerceAtLeast(0)
    if (width < 120 || height < 120) return null
    return try {
        val cropped = Bitmap.createBitmap(bitmap, left, top, width, height)
        val out = ByteArrayOutputStream()
        cropped.compress(Bitmap.CompressFormat.JPEG, 92, out)
        if (cropped !== bitmap) cropped.recycle()
        out.toByteArray()
    } catch (_: Exception) {
        null
    }
}

@Composable
internal fun DiscardSheet(onClose: () -> Unit, onConfirm: () -> Unit) {
    ContributionSheet(stringResource(R.string.capture_discard_title), onClose) {
        Column(Modifier.verticalScroll(rememberScrollState()).padding(bottom = 20.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp)) {
            Text(stringResource(R.string.capture_discard_body), color = MaterialTheme.colorScheme.onSurfaceVariant)
            Button(onClick = onClose, modifier = Modifier.fillMaxWidth()) { Text(stringResource(R.string.action_cancel)) }
            OutlinedButton(onClick = onConfirm, modifier = Modifier.fillMaxWidth().testTag("discard-draft")) {
                Text(stringResource(R.string.capture_discard_change_station), textAlign = TextAlign.Center,
                    color = MaterialTheme.colorScheme.error)
            }
        }
    }
}

@Composable
internal fun FuelSelectionSheet(
    options: List<FuelProduct>,
    amount: String?,
    onClose: () -> Unit,
    onPick: (FuelProduct) -> Unit,
) {
    ContributionSheet(stringResource(R.string.capture_choose_fuel), onClose) {
        LazyColumn(Modifier.fillMaxWidth(), contentPadding = PaddingValues(bottom = 20.dp)) {
            if (amount != null) item {
                Text("R$ $amount", style = MaterialTheme.typography.headlineMedium,
                    color = MaterialTheme.colorScheme.secondary, fontWeight = FontWeight.Bold)
            }
            items(options, key = { it.name }) { fuel ->
                Surface(
                    onClick = { onPick(fuel) }, modifier = Modifier.fillMaxWidth().testTag("choose-${fuel.name}"),
                    shape = AnpContainerDefaults.containerShape(), color = MaterialTheme.colorScheme.surface,
                ) {
                    Row(Modifier.padding(vertical = 14.dp), verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                        FuelProductIcon(fuel, size = 32.dp, contentDescription = null)
                        Text(stringResource(FuelProductI18n.toStringRes(fuel)), modifier = Modifier.weight(1f),
                            style = MaterialTheme.typography.titleMedium)
                        Icon(Icons.AutoMirrored.Filled.KeyboardArrowRight, null, tint = MaterialTheme.colorScheme.onSurfaceVariant)
                    }
                }
            }
        }
    }
}
