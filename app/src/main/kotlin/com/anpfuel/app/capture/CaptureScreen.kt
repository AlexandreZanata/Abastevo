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
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.KeyboardArrowRight
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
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
import androidx.compose.ui.layout.layout
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.Dp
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
import com.anpfuel.app.settings.TrainingPhotoOptInRow
import com.anpfuel.app.ui.coins.PriceSending
import com.anpfuel.app.ui.coins.PriceSentScreen
import com.anpfuel.app.ui.coins.PriceSentViewModel
import com.anpfuel.app.ui.components.AnpScaffold
import com.anpfuel.app.ui.components.FuelProductIcon
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.OutlinedButton
import com.anpfuel.app.ui.map.stationDisplayText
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
 * Photo contribution in three steps named by the bar under the title:
 * the station, the photo and the review of one row per fuel (blanks are
 * not sent, removed rows are hidden). [onReviewing] tells the host when the
 * review is open, so its send button takes the place of the app's tabs. Payment conditions are intentionally not collected:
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
    onReviewing: (Boolean) -> Unit = {},
    priceSent: PriceSentViewModel? = null,
    onNextMission: (sentStationId: String) -> Unit = {},
    onJoinCoins: () -> Unit = {},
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
    val restoringReview by viewModel.restoringReview.collectAsStateWithLifecycle()
    val confirmedReview = submit is CaptureOcrViewModel.SubmitState.Queued ||
        submit is CaptureOcrViewModel.SubmitState.Sent || submit is CaptureOcrViewModel.SubmitState.Partial
    val pickedStation by viewModel.pickedStationId.collectAsStateWithLifecycle()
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
    val liveCamera = phase == CameraPhase.LIVE && !restoringReview && !confirmedReview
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
    LaunchedEffect(phase, lifecycleOwner, restoringReview, confirmedReview) {
        if (restoringReview) return@LaunchedEffect
        if (confirmedReview && phase != CameraPhase.IDLE) {
            finishCamera(false)
            return@LaunchedEffect
        }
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
    val stationCity by viewModel.stationCity.collectAsStateWithLifecycle()
    val stationName = selectedStation?.let { stationDisplayText(it.displayName) }
    // A photo under review stays on screen whatever the camera answered afterwards.
    val reviewing = reviewPhotoUri != null && !targetInvalid && state != CaptureOcrUiState.Disabled
    val reportReviewing by rememberUpdatedState(onReviewing)
    DisposableEffect(reviewing) {
        reportReviewing(reviewing)
        onDispose { reportReviewing(false) }
    }
    val celebration = priceSent?.state?.collectAsStateWithLifecycle()?.value
    if (priceSent != null) {
        LaunchedEffect(priceSent) { priceSent.onCaptureOpened() }
        val cameraOpen = phase == CameraPhase.OPENING || liveCamera
        LaunchedEffect(priceSent, cameraOpen, lifecycleOwner) {
            if (cameraOpen) lifecycleOwner.lifecycle.repeatOnLifecycle(Lifecycle.State.RESUMED) { priceSent.whileCameraOpen() }
        }
        val reviewedStation = (target?.stationId ?: pickedStation).takeIf { reviewing }
        val sendStarted = submit is CaptureOcrViewModel.SubmitState.Submitting || submit is CaptureOcrViewModel.SubmitState.Queued ||
            submit is CaptureOcrViewModel.SubmitState.Sent
        // The goal belongs to the city of the station, which may not be the chosen one.
        val goalCity = stationCity?.takeIf { it.code == selectedStation?.municipalityCode }
        LaunchedEffect(reviewedStation, goalCity, selectedStation?.municipalityCode) {
            if (reviewedStation != null) priceSent.prepare(reviewedStation, goalCity, sendStarted, selectedStation?.municipalityCode)
        }
        LaunchedEffect(submit, reviewedStation) {
            val arrived = reviewedStation?.let {
                PriceSending.Sent(it, selectedStation?.displayName, viewModel.photoCarriesLocation, viewModel.photoFromSystemCamera)
            }
            priceSent.onSending(
                when (val now = submit) {
                    is CaptureOcrViewModel.SubmitState.Queued -> PriceSending.Queued(now.retrying, viewModel.submittedIds, arrived)
                    is CaptureOcrViewModel.SubmitState.Sent -> arrived?.copy(stillValidating = now.pendingValidation, commandIds = viewModel.submittedIds)
                        ?: PriceSending.Other
                    else -> PriceSending.Other
                },
            )
        }
        celebration?.sent?.let { sent ->
            PriceSentScreen(sent, onNextMission = { onNextMission(sent.stationId) }, onDone = onReturnCommunity, onJoin = onJoinCoins)
            return
        }
    }
    val shownSubmit = if (celebration?.waiting == true) CaptureOcrViewModel.SubmitState.Submitting else submit
    val editable = reviewEditable(submit, processing, cameraBusy = restoringReview || gateBusy || phase != CameraPhase.IDLE)
    val photoEvaluation by viewModel.photoEvaluation.collectAsStateWithLifecycle()
    LaunchedEffect(lifecycleOwner, reviewing, editable, photoId, reviewUri) {
        if (reviewing && editable && photoId != null) {
            lifecycleOwner.lifecycle.repeatOnLifecycle(Lifecycle.State.RESUMED) {
                viewModel.loadPhotoEvaluation()
            }
        }
    }
    Box(Modifier.fillMaxSize()) {
        AnpScaffold(
            modifier = Modifier.fillMaxSize(),
            topBar = {
                // A station chosen elsewhere has its own city: offering another one here would mislead.
                val choosesCity = !reviewing && !targetInvalid && target == null && state != CaptureOcrUiState.Disabled
                ContributionTopBar(
                    title = stringResource(if (reviewing) R.string.capture_review_prices else R.string.capture_screen_title),
                    step = if (reviewing) ContributionStep.REVIEW else ContributionStep.STATION,
                    onNavigateBack = onNavigateBack,
                    city = stationCity?.let { "${stationDisplayText(it.name)}, ${it.state.abbreviation}" },
                    onChooseCity = if (choosesCity) {
                        { viewModel.changeNominalStation(); onChooseCity() }
                    } else null,
                )
            },
        ) { padding ->
            Column(Modifier.fillMaxSize().padding(padding)) {
                val scroll = key(reviewing) { rememberScrollState() }
                Column(
                    modifier = Modifier.fillMaxWidth().weight(1f).verticalScroll(scroll).padding(16.dp),
                    verticalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    if (targetInvalid) {
                        Text(
                            text = stringResource(R.string.capture_target_invalid),
                            style = MaterialTheme.typography.bodyLarge,
                            color = MaterialTheme.colorScheme.error,
                        )
                        return@Column
                    }
                    gateFailure?.let { failure ->
                        Text(
                            stringResource(
                                if (failure == "photo.policy-unavailable") R.string.capture_policy_unavailable
                                else R.string.capture_authorization_required,
                            ),
                            color = MaterialTheme.colorScheme.error,
                        )
                    }
                    when (state) {
                        CaptureOcrUiState.Disabled -> {
                            Text(stringResource(R.string.capture_disabled), style = MaterialTheme.typography.bodyLarge)
                            return@Column
                        }
                        CaptureOcrUiState.PermissionDenied ->
                            Text(stringResource(R.string.capture_permission_required), style = MaterialTheme.typography.bodyMedium)
                        CaptureOcrUiState.Cancelled ->
                            Text(stringResource(R.string.capture_cancelled), style = MaterialTheme.typography.bodyMedium,
                                color = MaterialTheme.colorScheme.onSurfaceVariant)
                        else -> Unit
                    }
                    if (reviewPhotoUri == null) {
                        NominalStationPicker(viewModel, requestCamera, useMyLocation, scroll)
                    } else {
                        PhotoSubmissionFeedback(shownSubmit, onReturnCommunity)
                        if (confirmChange && editable) {
                            DiscardSheet(onClose = { confirmChange = false }) {
                                confirmChange = false
                                if (viewModel.discardReviewForStationChange()) {
                                    scope.launch { withContext(Dispatchers.IO) { files.delete(reviewPhotoUri) } }
                                }
                            }
                        }
                        PhotoReviewContent(
                            photoUri = reviewPhotoUri,
                            stationName = stationName,
                            fuelAmounts = fuelAmounts,
                            removedFuels = removedFuels,
                            fuelErrors = fuelErrors,
                            unassigned = unassignedAmounts,
                            photoRefused = photoRefused,
                            editable = editable,
                            processing = processing,
                            conditional = conditional,
                            onAmount = viewModel::setFuelAmount,
                            onRemoveFuel = viewModel::removeFuel,
                            onAddFuel = viewModel::addFuel,
                            onAssignUnassigned = viewModel::assignUnassigned,
                            onDismissUnassigned = viewModel::dismissUnassigned,
                            onReanalyze = {
                                viewModel.rereadOriginal(reviewPhotoUri.toString()) { capturedAt ->
                                    files.read(reviewPhotoUri, capturedAt)
                                }
                            },
                            onCrop = { bytes -> viewModel.replacePhoto(bytes, "image/jpeg") },
                            onRetake = requestCamera,
                            boardFrame = boardFrame,
                            onChangeStation = if (editable) {
                                { confirmChange = true }
                            } else null,
                        )
                        val choice = photoEvaluation
                        if (editable && choice != null && choice.photoId == photoId) {
                            TrainingPhotoOptInRow(
                                allowed = choice.selected,
                                onChange = viewModel::setPhotoEvaluation,
                            )
                        }
                    }
                }
                if (reviewing) {
                    ReviewSubmitBar(
                        filled = reviewFuels(fuelAmounts, removedFuels).count { fuelAmounts[it].orEmpty().isNotBlank() },
                        unnamed = unassignedAmounts.size,
                        photoAttached = photoId != null,
                        editable = editable,
                        conditional = conditional,
                        defaultPriceConfirmed = defaultConfirmed,
                        onConfirmDefault = viewModel::confirmDefaultPrice,
                        submit = shownSubmit,
                        onSubmit = viewModel::submitContributions,
                        retryReviewRecovery = restoringReview && submit is CaptureOcrViewModel.SubmitState.Failed,
                    )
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
                    stationName = stationName,
                    onChangeStation = if (reviewPhotoUri == null) {
                        {
                            finishCamera(false)
                            viewModel.changeNominalStation()
                            viewModel.loadStationSearch()
                        }
                    } else null,
                )
            }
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
    /** On a short screen the photo gives up height so the buttons below it stay in view. */
    maxPhotoHeight: Dp = Dp.Infinity,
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
    // An upright photo on an upright screen gets an upright frame, so it is shown as large as it can be.
    val window = LocalConfiguration.current
    val upright = window.screenHeightDp > window.screenWidthDp && bitmap?.let { it.height > it.width } == true
    val aspect = if (upright) 3f / 4f else 4f / 3f
    Column(modifier = modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Box(
            modifier = Modifier.fillMaxWidth()
                .layout { photo, space ->
                    val height = minOf(space.maxWidth / aspect, maxPhotoHeight.toPx()).roundToInt()
                    val placed = photo.measure(Constraints.fixed(space.maxWidth, height))
                    layout(placed.width, placed.height) { placed.place(0, 0) }
                }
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
            // Fixed crop frame: 85% of the container on both sides, centered (matches cropToFrame).
            Box(
                modifier = Modifier.fillMaxSize(),
                contentAlignment = Alignment.Center,
            ) {
                Box(
                    modifier = Modifier.fillMaxSize(0.85f)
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
 * Zoom and pan that put the found board inside the fixed crop frame (85% of the container),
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
    val cropH = containerH * 0.85f
    val scale = (minOf(cropW / boardW, cropH / boardH) * 0.96f).coerceIn(1f, 5f)
    val centerX = ((frame.left + frame.right) / 2f - 0.5f) * bitmapW * fit
    val centerY = ((frame.top + frame.bottom) / 2f - 0.5f) * bitmapH * fit
    val maxX = (containerW * scale - containerW) / 2f
    val maxY = (containerH * scale - containerH) / 2f
    return scale to Offset((-centerX * scale).coerceIn(-maxX, maxX), (-centerY * scale).coerceIn(-maxY, maxY))
}

internal fun decodeSampled(context: Context, uri: Uri, maxSide: Int): Bitmap? = try {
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
    // Frame matches the overlay: 85% of the container on both sides, centered.
    val frameW = containerW * 0.85f
    val frameH = containerH * 0.85f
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
                Text("R$ $amount", style = MaterialTheme.typography.headlineMedium, fontWeight = FontWeight.Bold)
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
