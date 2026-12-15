package com.anpfuel.app.capture

import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.graphics.Color
import androidx.compose.material3.Surface
import androidx.compose.material.icons.automirrored.filled.KeyboardArrowRight
import androidx.compose.material.icons.filled.Search
import androidx.compose.material.icons.filled.PhotoCamera
import androidx.compose.material.icons.filled.LocalGasStation
import androidx.compose.material.icons.filled.LocationOn
import androidx.compose.material.icons.filled.MyLocation
import androidx.compose.material.icons.filled.CheckCircle
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.BorderStroke
import android.content.Context
import android.graphics.Bitmap
import android.net.Uri
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.gestures.detectTransformGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Close
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.RadioButton
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.remember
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
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.dp
import androidx.hilt.navigation.compose.hiltViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.compose.animation.core.animate
import androidx.compose.animation.core.tween
import com.anpfuel.app.R
import com.anpfuel.application.port.ImagePriceOcr
import com.anpfuel.app.mapper.FuelProductI18n
import com.anpfuel.app.ui.components.AnpScaffold
import com.anpfuel.app.ui.components.AnpTopAppBar
import com.anpfuel.app.ui.components.FuelProductIcon
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.OutlinedButton
import com.anpfuel.app.ui.theme.AnpContainerDefaults
import com.anpfuel.data.local.media.BoundedPhotoBitmap
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import androidx.compose.material3.Checkbox
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.ui.text.style.TextAlign
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.repeatOnLifecycle
import com.anpfuel.app.location.openAppSettings
import com.anpfuel.app.location.rememberLocationPermissionRequest
import com.anpfuel.app.ui.accessibility.liveRegionSemantics
import com.anpfuel.domain.discovery.NearbyServerStation
import com.anpfuel.domain.valueobject.FuelProduct
import java.io.ByteArrayOutputStream
import kotlin.math.roundToInt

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
    val stationCity by viewModel.stationCity.collectAsStateWithLifecycle()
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
    // Same receipt check, private file and review for the in-app and the system camera.
    val finishCamera: (Boolean) -> Unit = { success ->
        val uri = viewModel.pendingUri()?.let(Uri::parse)
        if (success && uri != null) {
            scope.launch {
                val writtenAt = withContext(Dispatchers.IO) { files.writtenAt(uri) }
                val bytes = withContext(Dispatchers.IO) { files.read(uri, viewModel.pendingCaptureStartedAtMillis) }
                if (bytes != null) {
                    val old = viewModel.reviewUri.value?.let(Uri::parse)
                    if (viewModel.acceptCameraPhoto(bytes, "image/jpeg", uri.toString(), writtenAt)) {
                        viewModel.rememberPendingUri(null)
                        if (old != null && old != uri) withContext(Dispatchers.IO) { files.delete(old) }
                    } else {
                        withContext(Dispatchers.IO) { files.delete(uri) }
                        viewModel.cameraCancelled()
                    }
                } else {
                    withContext(Dispatchers.IO) { files.delete(uri) }
                    viewModel.cameraCancelled()
                }
            }
        } else {
            scope.launch { if (uri != null) withContext(Dispatchers.IO) { files.delete(uri) } }
            viewModel.cameraCancelled()
        }
    }
    val takePicture = rememberLauncherForActivityResult(ActivityResultContracts.TakePicture(), finishCamera)
    var liveCamera by rememberSaveable { mutableStateOf(false) }
    val systemCamera: (Uri) -> Unit = { uri ->
        scope.launch {
            if (!viewModel.prepareSystemCamera()) {
                finishCamera(false)
            } else {
                try { takePicture.launch(uri) }
                catch (_: Exception) { finishCamera(false) }
            }
        }
    }
    val launchCamera: () -> Unit = {
        if (viewModel.beginCamera()) scope.launch {
            val uri = withContext(Dispatchers.IO) { files.create(viewModel.pendingCaptureStartedAtMillis) }
            viewModel.rememberPendingUri(uri.toString())
            liveCamera = true
        }
    }
    val cameraPermission = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { granted ->
        if (granted) viewModel.authorizeCamera(launchCamera) else viewModel.onEntryPermissions(false, true)
    }
    val requestCamera: () -> Unit = {
        if (androidx.core.content.ContextCompat.checkSelfPermission(context, android.Manifest.permission.CAMERA) ==
            android.content.pm.PackageManager.PERMISSION_GRANTED) {
            viewModel.authorizeCamera(launchCamera)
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
    LaunchedEffect(lifecycleOwner, liveCamera, reviewUri) {
        if (!liveCamera && reviewUri == null) {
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
                            selectedStation?.let { station ->
                                Text(station.displayName, style = MaterialTheme.typography.titleMedium)
                                stationCity?.takeIf { it.code == station.municipalityCode &&
                                    it.state.abbreviation.equals(station.state, ignoreCase = true)
                                }?.let { Text("${it.name} · ${it.state.abbreviation}") }
                                Text(station.choiceAddress(), style = MaterialTheme.typography.bodyMedium)
                            }
                            if (submit !is CaptureOcrViewModel.SubmitState.Queued &&
                                submit !is CaptureOcrViewModel.SubmitState.Sent &&
                                submit !is CaptureOcrViewModel.SubmitState.Partial
                            ) {
                                OutlinedButton(
                                    enabled = !processing && !gateBusy && submit !is CaptureOcrViewModel.SubmitState.Submitting,
                                    onClick = {
                                        if (viewModel.discardReviewForStationChange()) {
                                            scope.launch { withContext(Dispatchers.IO) { files.delete(photoUri) } }
                                        }
                                    },
                                    modifier = Modifier.fillMaxWidth(),
                                ) { Text(stringResource(R.string.capture_discard_change_station)) }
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
                LaunchedEffect(Unit) { liveCamera = false }
            } else {
                LiveBoardCamera(
                    photo = pending,
                    beforeShot = viewModel::prepareShutter,
                    shotError = gateFailure?.let { stringResource(R.string.capture_retry_shot) },
                    onDone = { written -> liveCamera = false; finishCamera(written) },
                    onUnavailable = { liveCamera = false; systemCamera(pending) },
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
) {
    val fuels = FuelProduct.entries.filter { it in fuelAmounts && it !in removedFuels }
    var addingFuel by remember { mutableStateOf(false) }
    var assigningIndex by remember { mutableStateOf<Int?>(null) }
    val filled = fuels.count { fuelAmounts[it].orEmpty().isNotBlank() }
    val editable = !processing && submit !is CaptureOcrViewModel.SubmitState.Queued && submit !is CaptureOcrViewModel.SubmitState.Submitting && submit !is CaptureOcrViewModel.SubmitState.Sent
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
        OutlinedButton(onClick = onReanalyze, enabled = editable, modifier = Modifier.fillMaxWidth()) {
            Text(stringResource(R.string.capture_reanalyze))
        }
        OutlinedButton(
            onClick = onRetake,
            enabled = !processing && submit !is CaptureOcrViewModel.SubmitState.Submitting,
            modifier = Modifier.fillMaxWidth(),
        ) { Text(stringResource(R.string.capture_retake)) }
        if (photoAttached) {
            Text(
                text = stringResource(R.string.capture_photo_attached),
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
        photoRefused?.let { code ->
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
                FuelProductIcon(product, size = 24.dp, contentDescription = null)
                OutlinedTextField(
                    value = raw,
                    onValueChange = { onAmount(product, it) },
                    label = { Text(stringResource(FuelProductI18n.toStringRes(product))) },
                    placeholder = { Text("0,00") },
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
        Box {
            OutlinedButton(onClick = { addingFuel = true }, enabled = editable, modifier = Modifier.fillMaxWidth()) {
                Text(stringResource(R.string.capture_add_fuel))
            }
            DropdownMenu(expanded = addingFuel, onDismissRequest = { addingFuel = false }) {
                FuelProduct.entries.filter { it !in fuels }.forEach { product ->
                    DropdownMenuItem(text = { Text(stringResource(FuelProductI18n.toStringRes(product))) },
                        onClick = { addingFuel = false; onAddFuel(product) })
                }
            }
        }
        unassigned.forEachIndexed { index, amount ->
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Text(
                    text = amount,
                    style = MaterialTheme.typography.bodyLarge,
                    modifier = Modifier.weight(1f),
                )
                Box {
                    OutlinedButton(
                        onClick = { assigningIndex = index },
                        enabled = editable && FuelProduct.entries.any { it !in fuels },
                    ) {
                        Text(stringResource(R.string.capture_choose_fuel))
                    }
                    DropdownMenu(expanded = assigningIndex == index, onDismissRequest = { assigningIndex = null }) {
                        FuelProduct.entries.filter { it !in fuels }.forEach { product ->
                            DropdownMenuItem(
                                text = { Text(stringResource(FuelProductI18n.toStringRes(product))) },
                                onClick = { assigningIndex = null; onAssignUnassigned(index, product) },
                            )
                        }
                    }
                }
                IconButton(onClick = { onDismissUnassigned(index) }, enabled = editable) {
                    Icon(Icons.Default.Close, contentDescription = stringResource(R.string.capture_remove_fuel))
                }
            }
        }
        if (fuels.isEmpty() && !processing) Text(stringResource(R.string.capture_no_recognition))
        if (conditional) {
            Text(stringResource(R.string.capture_conditional_warning), color = MaterialTheme.colorScheme.error)
            Row(verticalAlignment = Alignment.CenterVertically) {
                Checkbox(checked = defaultPriceConfirmed, onCheckedChange = onConfirmDefault)
                Text(stringResource(R.string.capture_default_confirmation), modifier = Modifier.weight(1f))
            }
        }
        Button(onClick = onSubmit, enabled = filled > 0 && editable && (!conditional || defaultPriceConfirmed), modifier = Modifier.fillMaxWidth()) {
            Text(stringResource(R.string.capture_send_prices, filled))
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

/**
 * Canonical nominal selection; station geometry is optional enrichment. With a
 * device fix the station the contributor stands at arrives pre-selected
 * (B-BR-LOC-01) and one action returns to the manual list.
 */
@Composable
private fun NominalStationPicker(
    viewModel: CaptureOcrViewModel,
    onCamera: () -> Unit,
    onChooseCity: () -> Unit,
    onUseMyLocation: () -> Unit,
) {
    val city by viewModel.stationCity.collectAsStateWithLifecycle()
    val query by viewModel.stationQuery.collectAsStateWithLifecycle()
    val stations by viewModel.stationResults.collectAsStateWithLifecycle()
    val selected by viewModel.selectedNominalStation.collectAsStateWithLifecycle()
    val loading by viewModel.stationSearchBusy.collectAsStateWithLifecycle()
    val failed by viewModel.stationSearchFailed.collectAsStateWithLifecycle()
    val busy by viewModel.gateBusy.collectAsStateWithLifecycle()
    val assist by viewModel.locationAssist.collectAsStateWithLifecycle()
    Column(verticalArrangement = Arrangement.spacedBy(14.dp)) {
        Text(stringResource(R.string.capture_pick_station), style = MaterialTheme.typography.titleLarge)
        // City context: where the search runs, with an explicit change action.
        val cityContainer = MaterialTheme.colorScheme.surfaceContainerLow
        Surface(
            shape = AnpContainerDefaults.containerShape(),
            color = cityContainer,
            border = AnpContainerDefaults.borderStroke(cityContainer),
            modifier = Modifier.fillMaxWidth(),
        ) {
            Row(
                Modifier.padding(start = 16.dp, end = 8.dp, top = 6.dp, bottom = 6.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                Icon(Icons.Default.LocationOn, null, tint = MaterialTheme.colorScheme.secondary)
                Text(
                    city?.let { "${it.name} · ${it.state.abbreviation}" }.orEmpty(),
                    style = MaterialTheme.typography.titleSmall,
                    fontWeight = FontWeight.Bold,
                    modifier = Modifier.weight(1f),
                )
                OutlinedButton(
                    onClick = { viewModel.changeNominalStation(); onChooseCity() },
                    enabled = !busy,
                    contentPadding = PaddingValues(horizontal = 16.dp),
                ) {
                    Text(stringResource(R.string.capture_choose_city))
                }
            }
        }
        val current = selected
        if (current != null) {
            val suggestion = (assist as? StationLocationAssist.Suggested)?.takeIf { it.stationId == current.stationId }
            if (suggestion != null) NearYouLabel(suggestion.distanceMeters)
            StationOptionCard(
                name = current.displayName,
                address = current.choiceAddress(),
                selected = true,
                enabled = !busy,
                onClick = viewModel::changeNominalStation,
                trailingLabel = if (suggestion == null) stringResource(R.string.capture_change_station) else null,
            )
            if (suggestion != null) {
                OutlinedButton(
                    onClick = viewModel::rejectSuggestedStation,
                    enabled = !busy,
                    modifier = Modifier.fillMaxWidth(),
                ) {
                    Text(stringResource(R.string.capture_not_this_station), textAlign = TextAlign.Center)
                }
            }
            Button(onClick = onCamera, enabled = !busy, modifier = Modifier.fillMaxWidth().heightIn(min = 52.dp)) {
                Icon(Icons.Default.PhotoCamera, null, Modifier.padding(end = 8.dp))
                Text(stringResource(R.string.capture_take_photo))
            }
        } else {
            LocationAssistNotice(assist = assist, enabled = !busy, onUseMyLocation = onUseMyLocation)
            OutlinedTextField(
                value = query,
                onValueChange = viewModel::searchStations,
                placeholder = { Text(stringResource(R.string.capture_station_name)) },
                leadingIcon = { Icon(Icons.Default.Search, null) },
                singleLine = true,
                shape = RoundedCornerShape(24.dp),
                enabled = city != null && !busy,
                modifier = Modifier.fillMaxWidth(),
            )
            if (loading) LinearProgressIndicator(Modifier.fillMaxWidth())
            if (failed) Text(stringResource(R.string.capture_search_failed), color = MaterialTheme.colorScheme.error)
            if (city != null && !loading && !failed && stations.isEmpty() && query.trim().length != 1) {
                Text(stringResource(R.string.capture_search_empty), color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
            stations.forEach { station ->
                (assist as? StationLocationAssist.Choices)?.nearby
                    ?.firstOrNull { it.station.stationId == station.stationId }
                    ?.let { NearYouLabel(it.distanceMeters) }
                StationOptionCard(
                    name = station.displayName,
                    address = station.choiceAddress(),
                    selected = false,
                    enabled = !busy,
                    onClick = { viewModel.selectStation(station.stationId) },
                )
            }
        }
        if (busy) LinearProgressIndicator(Modifier.fillMaxWidth())
    }
}

private fun com.anpfuel.domain.discovery.ServerStation.choiceAddress(): String =
    listOfNotNull(addressLine.ifBlank { null }, secondaryLegalName, cnpjNormalized).joinToString(" · ")

/** "Near you · 40 m" above a station pre-selected from the device fix. */
@Composable
private fun NearYouLabel(distanceMeters: Double) {
    Row(
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        Icon(
            imageVector = Icons.Default.MyLocation,
            contentDescription = null,
            tint = MaterialTheme.colorScheme.secondary,
            modifier = Modifier.size(18.dp),
        )
        Text(
            text = stringResource(R.string.capture_near_you_distance, distanceMeters.roundToInt().coerceAtLeast(0)),
            style = MaterialTheme.typography.labelLarge,
            color = MaterialTheme.colorScheme.onSurface,
        )
    }
}

/** Location help while no station is selected: progress, permission offer or an honest miss. */
@Composable
private fun LocationAssistNotice(assist: StationLocationAssist, enabled: Boolean, onUseMyLocation: () -> Unit) {
    when (assist) {
        StationLocationAssist.Locating -> Row(
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(12.dp),
            modifier = Modifier.fillMaxWidth().liveRegionSemantics(),
        ) {
            CircularProgressIndicator(modifier = Modifier.size(20.dp), strokeWidth = 2.dp)
            Text(
                text = stringResource(R.string.capture_locating_station),
                style = MaterialTheme.typography.bodyMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
        is StationLocationAssist.PermissionDenied -> LocationAssistCard(
            message = stringResource(R.string.capture_location_rationale),
            action = stringResource(
                if (assist.canAskAgain) R.string.capture_use_my_location else R.string.capture_open_location_settings,
            ),
            enabled = enabled,
            onAction = onUseMyLocation,
        )
        StationLocationAssist.Unavailable -> LocationAssistCard(
            message = stringResource(R.string.capture_location_unavailable),
            action = stringResource(R.string.action_retry),
            enabled = enabled,
            onAction = onUseMyLocation,
        )
        is StationLocationAssist.Choices -> Text(
            text = stringResource(R.string.capture_verify_station_city),
            style = MaterialTheme.typography.bodyMedium,
            modifier = Modifier.liveRegionSemantics(),
        )
        StationLocationAssist.NoneNearby -> Text(
            text = stringResource(R.string.capture_no_station_nearby),
            style = MaterialTheme.typography.bodyMedium,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
        StationLocationAssist.Idle,
        StationLocationAssist.Dismissed,
        is StationLocationAssist.Suggested,
        -> Unit
    }
}

/**
 * Location help as a compact card: a black location badge, one short bold
 * line and a full-width filled action (the card's only action, so it is the
 * filled button of the design system, never bare text).
 */
@Composable
private fun LocationAssistCard(message: String, action: String, enabled: Boolean, onAction: () -> Unit) {
    val scheme = MaterialTheme.colorScheme
    val containerColor = scheme.surfaceContainerLow
    Surface(
        shape = AnpContainerDefaults.containerShape(),
        color = containerColor,
        border = AnpContainerDefaults.borderStroke(containerColor),
        modifier = Modifier.fillMaxWidth(),
    ) {
        Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                Surface(shape = CircleShape, color = scheme.primary, contentColor = scheme.onPrimary, modifier = Modifier.size(40.dp)) {
                    Box(contentAlignment = Alignment.Center) { Icon(Icons.Default.MyLocation, null, Modifier.size(20.dp)) }
                }
                Text(
                    text = message,
                    style = MaterialTheme.typography.titleSmall,
                    fontWeight = FontWeight.Bold,
                    color = scheme.onSurface,
                    modifier = Modifier.weight(1f),
                )
            }
            Button(onClick = onAction, enabled = enabled, modifier = Modifier.fillMaxWidth()) {
                Text(action)
            }
        }
    }
}

/**
 * One station choice in the Explorar card language: a white container, a pump
 * badge (black once selected, outlined otherwise), the name in bold and the
 * readable address. Selection is a 2dp ink outline, never a tinted fill.
 */
@Composable
private fun StationOptionCard(
    name: String,
    address: String,
    selected: Boolean,
    enabled: Boolean,
    onClick: () -> Unit,
    trailingLabel: String? = null,
) {
    val scheme = MaterialTheme.colorScheme
    val containerColor = scheme.surfaceContainerLow
    Surface(
        onClick = onClick,
        enabled = enabled,
        shape = AnpContainerDefaults.containerShape(),
        color = containerColor,
        border = if (selected) BorderStroke(2.dp, scheme.primary) else AnpContainerDefaults.borderStroke(containerColor),
        modifier = Modifier.fillMaxWidth(),
    ) {
        Row(
            Modifier.padding(16.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Surface(
                shape = CircleShape,
                color = if (selected) scheme.primary else Color.Transparent,
                contentColor = if (selected) scheme.onPrimary else scheme.onSurface,
                border = if (selected) null else BorderStroke(1.dp, scheme.outlineVariant),
                modifier = Modifier.size(40.dp),
            ) {
                Box(contentAlignment = Alignment.Center) {
                    Icon(Icons.Default.LocalGasStation, null, modifier = Modifier.size(20.dp))
                }
            }
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                Text(
                    name,
                    style = MaterialTheme.typography.titleSmall,
                    fontWeight = FontWeight.Bold,
                    color = scheme.onSurface,
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis,
                )
                if (address.isNotBlank()) {
                    Text(
                        address,
                        style = MaterialTheme.typography.bodySmall,
                        color = scheme.onSurfaceVariant,
                    )
                }
            }
            when {
                trailingLabel != null -> Surface(
                    shape = CircleShape,
                    color = Color.Transparent,
                    contentColor = scheme.onSurface,
                    border = BorderStroke(1.dp, scheme.onSurface),
                ) {
                    Text(
                        trailingLabel,
                        style = MaterialTheme.typography.labelLarge,
                        maxLines = 1,
                        modifier = Modifier.padding(horizontal = 12.dp, vertical = 6.dp),
                    )
                }
                selected -> Icon(Icons.Default.CheckCircle, null, tint = scheme.primary)
                else -> Icon(Icons.AutoMirrored.Filled.KeyboardArrowRight, null, tint = scheme.onSurfaceVariant)
            }
        }
    }
}
