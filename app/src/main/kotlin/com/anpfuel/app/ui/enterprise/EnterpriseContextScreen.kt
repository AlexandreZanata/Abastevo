package com.anpfuel.app.ui.enterprise

import android.app.Activity
import android.app.KeyguardManager
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.ModalBottomSheet
import com.anpfuel.app.ui.designsystem.OutlinedButton
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import com.anpfuel.app.ui.designsystem.TextButton
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import androidx.hilt.navigation.compose.hiltViewModel
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LifecycleEventEffect
import androidx.lifecycle.compose.LocalLifecycleOwner
import com.anpfuel.app.BuildConfig
import com.anpfuel.app.R
import com.anpfuel.app.ui.auth.SecureAccountWindow
import com.anpfuel.app.ui.components.AnpScaffold
import com.anpfuel.app.ui.components.AnpTopAppBar
import com.anpfuel.app.ui.enterprise.attachment.ReceiptCaptureUi
import com.anpfuel.app.ui.enterprise.attachment.ReceiptEditor
import com.anpfuel.app.ui.enterprise.attachment.ReceiptPickerReturn
import com.anpfuel.app.ui.enterprise.attachment.ReceiptCaptureViewModel
import com.anpfuel.app.ui.enterprise.attachment.rememberSystemReceiptPickers
import com.anpfuel.app.ui.enterprise.checklist.ChecklistActions
import com.anpfuel.app.ui.enterprise.checklist.ChecklistHomePanel
import com.anpfuel.app.ui.enterprise.checklist.ChecklistRunPanel
import com.anpfuel.app.ui.enterprise.checklist.ChecklistViewModel
import com.anpfuel.app.ui.enterprise.checklist.ChecklistsHomeCard
import com.anpfuel.app.ui.enterprise.checklist.departureRun
import com.anpfuel.app.ui.enterprise.fleet.MeterReadingCard
import com.anpfuel.app.ui.enterprise.fleet.MeterReadingViewModel
import com.anpfuel.app.ui.enterprise.fleet.MyAssetsHomeCard
import com.anpfuel.app.ui.enterprise.expense.ExpensePanel
import com.anpfuel.app.ui.enterprise.expense.ExpenseViewModel
import com.anpfuel.app.ui.enterprise.expense.ExpensesHomeCard
import com.anpfuel.app.ui.enterprise.expense.OwnReimbursementPanel
import com.anpfuel.app.ui.enterprise.expense.OwnReimbursementViewModel
import com.anpfuel.app.ui.enterprise.expense.ReimbursementsHomeCard
import com.anpfuel.app.ui.enterprise.fueling.FuelingPanel
import com.anpfuel.app.ui.enterprise.fueling.FuelingViewModel
import com.anpfuel.app.ui.enterprise.fueling.FuelingsHomeCard
import com.anpfuel.app.ui.enterprise.fleet.MyAssetsPanel
import com.anpfuel.app.ui.enterprise.fleet.MyAssetsViewModel
import com.anpfuel.app.ui.enterprise.notice.CompanyNoticePanel
import com.anpfuel.app.ui.enterprise.notice.CompanyNoticeViewModel
import com.anpfuel.app.ui.enterprise.notice.CompanyNoticesHomeCard
import com.anpfuel.app.ui.enterprise.tracking.EnterpriseTrackingIndicator
import com.anpfuel.app.ui.enterprise.tracking.MyTrackingHomeCard
import com.anpfuel.app.ui.enterprise.tracking.MyTrackingPanel
import com.anpfuel.app.ui.enterprise.tracking.MyTrackingViewModel
import com.anpfuel.app.ui.enterprise.trip.TripPanel
import com.anpfuel.app.ui.enterprise.trip.TripFieldCards
import com.anpfuel.app.ui.map.MapRouteTarget
import com.anpfuel.app.ui.enterprise.trip.TripViewModel
import com.anpfuel.app.ui.enterprise.trip.TripsHomeCard
import com.anpfuel.app.ui.theme.AnpContainerDefaults
import com.anpfuel.application.enterprise.EnterpriseAccessError
import com.anpfuel.application.enterprise.EnterpriseContextState
import com.anpfuel.application.enterprise.EnterpriseContextSummary
import com.anpfuel.application.enterprise.expense.OwnReimbursementViewState
import com.anpfuel.application.enterprise.notice.CompanyNoticeViewState
import com.anpfuel.application.enterprise.checklist.ChecklistViewState
import com.anpfuel.application.enterprise.fleet.MeterReadingViewState
import com.anpfuel.domain.enterprise.fleet.AssetKind
import com.anpfuel.domain.enterprise.EnterpriseOrganizationState
import com.anpfuel.domain.enterprise.EnterpriseOrganizationStatus
import com.anpfuel.domain.enterprise.EnterpriseSuspensionReason
import com.anpfuel.domain.enterprise.maintenance.checklist.ChecklistContext
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.time.format.FormatStyle

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun EnterpriseContextScreen(
    onPersonal: () -> Unit,
    onSignIn: () -> Unit,
    onInvitation: () -> Unit,
    viewModel: EnterpriseContextViewModel = hiltViewModel(),
    syncViewModel: EnterpriseSyncViewModel = hiltViewModel(),
    assetsViewModel: MyAssetsViewModel = hiltViewModel(),
    tripViewModel: TripViewModel = hiltViewModel(),
    receiptViewModel: ReceiptCaptureViewModel = hiltViewModel(),
    fuelingViewModel: FuelingViewModel = hiltViewModel(),
    checklistViewModel: ChecklistViewModel = hiltViewModel(),
    expenseViewModel: ExpenseViewModel = hiltViewModel(),
    /** EMP-ROUTE-004: opens the app's own route preview with an approved destination query; last, so positional callers stay valid. */
    onNavigate: (String) -> Unit = {},
    onNavigateTripStop: (MapRouteTarget) -> Unit = {},
    /** EMP-GPS-015: the tracking indicator and "Meu rastreamento"; last, so positional callers stay valid. */
    trackingViewModel: MyTrackingViewModel = hiltViewModel(),
    /** B-BR-EMP-643: readings taken apart from a trip, inside "Meus ativos". */
    readingViewModel: MeterReadingViewModel = hiltViewModel(),
    /** B-BR-EMP-780: what the company still owes the member. */
    reimbursementViewModel: OwnReimbursementViewModel = hiltViewModel(),
    /** B-BR-EMP-844: the own notices of the company. */
    noticeViewModel: CompanyNoticeViewModel = hiltViewModel(),
    driverWork: DriverWorkViewModel = hiltViewModel(),
    // Receive only a local interaction hint. A company screen cannot read the route, owner or destination.
    guiding: Boolean = false,
    guidanceSpeedCmPerSecond: Int? = null,
    mayReviewNow: () -> Boolean = { com.anpfuel.domain.enterprise.route.DrivingModePolicy.canReview(guiding, guidanceSpeedCmPerSecond) },
) {
    // These are cheap local invalidation flows; keep private presentation current
    // while stopped rather than briefly resuming an earlier confirmed context.
    val state by viewModel.state.collectAsState()
    val connected by viewModel.connected.collectAsState()
    val syncState by syncViewModel.state.collectAsState()
    val assetsState by assetsViewModel.state.collectAsState()
    val readingState by readingViewModel.state.collectAsState()
    var workAssetId by remember { mutableStateOf<String?>(null) }
    var showAssets by remember { mutableStateOf(false) }
    var assetsFor by remember { mutableStateOf<EnterpriseContextSummary?>(null) }
    val tripState by tripViewModel.state.collectAsState()
    val fieldView by tripViewModel.tripField.collectAsState()
    val fieldStatus by tripViewModel.fieldStatus.collectAsState()
    val renderedTripGeneration = tripState.generation
    val gpsCheck by tripViewModel.trackingCheck.collectAsState()
    val speed = guidanceSpeedCmPerSecond.takeIf { guiding }
    val canReview = com.anpfuel.domain.enterprise.route.DrivingModePolicy.canReview(guiding, speed)
    // EMP-DOC-004: one capture sheet owner; its unsaved photo stays in memory only (B-BR-EMP-453).
    val receiptState by receiptViewModel.state.collectAsState()
    val receiptPickers = rememberSystemReceiptPickers(receiptViewModel)
    val receiptReturn = remember { ReceiptPickerReturn() }
    fun discardReceipt() {
        receiptReturn.clear()
        receiptViewModel.reset()
    }
    var showTrips by remember { mutableStateOf(false) }
    var tripsFor by remember { mutableStateOf<EnterpriseContextSummary?>(null) }
    val fuelingState by fuelingViewModel.state.collectAsState()
    var showFuelings by remember { mutableStateOf(false) }
    var fuelingsFor by remember { mutableStateOf<EnterpriseContextSummary?>(null) }
    val expenseState by expenseViewModel.state.collectAsState()
    var showExpenses by remember { mutableStateOf(false) }
    var expensesFor by remember { mutableStateOf<EnterpriseContextSummary?>(null) }
    val reimbursementState by reimbursementViewModel.state.collectAsState()
    var showReimbursements by remember { mutableStateOf(false) }
    var reimbursementsFor by remember { mutableStateOf<EnterpriseContextSummary?>(null) }
    val noticeState by noticeViewModel.state.collectAsState()
    var showNotices by remember { mutableStateOf(false) }
    var noticesFor by remember { mutableStateOf<EnterpriseContextSummary?>(null) }
    val checklistState by checklistViewModel.state.collectAsState()
    // EMP-GPS-015 (B-BR-EMP-548): the running organization collector of this process, for the indicator of every screen.
    val trackingActivity by trackingViewModel.activity.collectAsState()
    val myTrackingState by trackingViewModel.state.collectAsState()
    var showMyTracking by remember { mutableStateOf(false) }
    var myTrackingFor by remember { mutableStateOf<EnterpriseContextSummary?>(null) }
    var showChecklists by remember { mutableStateOf(false) }
    var checklistsFor by remember { mutableStateOf<EnterpriseContextSummary?>(null) }
    val renderedGeneration = syncState.generation
    val renderedSelected = state.selected
    var showSync by remember { mutableStateOf(false) }
    var openedFor by remember { mutableStateOf<EnterpriseContextSummary?>(null) }
    var resumed by remember { mutableStateOf(false) }
    // Old UI callbacks retain their rendered primitive, never the newer delegate.
    val renderedEpoch = viewModel.epochs.collectAsState().value
    fun fieldControls(context: EnterpriseContextSummary?) = EnterpriseFieldControls.forContext(
        context?.dataMode, BuildConfig.PLAY_STORE_BUILD || !BuildConfig.DEBUG, BuildConfig.ENTERPRISE_TRACKING_UI_ENABLED, receiptViewModel.enabled,
        authorized = context?.fieldGpsUntil != null,
    )
    val controls = fieldControls(renderedSelected)
    val receiptCapture = if (controls.capture && renderedSelected != null && renderedSelected.offersNewWork) {
        ReceiptCaptureUi(receiptState, receiptPickers, ::discardReceipt, receiptViewModel.readMoney).apply {
            returning = receiptReturn.restored(renderedSelected, renderedEpoch)
            beforePick = { editor -> receiptReturn.begin(editor, renderedSelected, renderedEpoch, viewModel.backgroundEpoch) }
        }
    } else null
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    var choosing by remember { mutableStateOf(false) }
    var recovery by remember { mutableStateOf<Pair<EnterpriseContextSummary, Long>?>(null) }
    var protectionNotice by remember { mutableStateOf<Int?>(null) }
    val androidContext = LocalContext.current
    val unlock = rememberLauncherForActivityResult(ActivityResultContracts.StartActivityForResult()) { result ->
        // Unlock never resumes an old request or grants authority. Selecting
        // again starts a fresh owner/proof ceremony after lifecycle invalidation.
        viewModel.unconfirm()
        if (result.resultCode == Activity.RESULT_OK) protectionNotice = R.string.enterprise_protection_unlock_done
    }
    fun currentGesture(): Boolean = syncViewModel.isCurrent(renderedEpoch, renderedGeneration, allowBusy = true) &&
        viewModel.state.value.selected == renderedSelected
    val driverState by driverWork.state.collectAsState()
    DisposableEffect(renderedEpoch, renderedSelected, resumed, showTrips, showAssets, showReimbursements, canReview) {
        onDispose { driverWork.withdraw() }
    }
    val actions = if (renderedSelected?.employeeId != null && resumed && canReview) {
        val current = driverState.takeIf { it.company == renderedSelected && it.epoch == renderedEpoch }
            ?: com.anpfuel.application.enterprise.DriverViewState()
        DriverActions(current, connected, connected && !current.busy && !state.busy && renderedSelected.offersNewWork) { task ->
            if (currentGesture() && resumed && !viewModel.state.value.busy && connected && canReview)
                driverWork.execute(renderedSelected, renderedEpoch, task)
        }
    } else null
    fun closeAssets() {
        assetsViewModel.withdraw()
        readingViewModel.withdraw()
        showAssets = false
        assetsFor = null
    }
    // SCR-TRIP-01 (EMP-TRIP-005): withdrawn with the same gestures and lifecycle as "Meus ativos".
    fun closeTrips(keepEditor: Boolean = false) {
        if (showTrips) workAssetId = null
        tripViewModel.withdraw()
        // An unsaved photo never survives its context (B-BR-EMP-453).
        if (!keepEditor) discardReceipt()
        // The trip start's departure line borrows the checklist owner (EMP-CHECK-002); it leaves with the trips.
        if (!showChecklists) checklistViewModel.withdraw()
        showTrips = false
        tripsFor = null
    }
    // SCR-FUEL-01/02 (EMP-FUEL-011): withdrawn with the same gestures and lifecycle as the trips.
    fun closeFuelings(keepEditor: Boolean = false) {
        fuelingViewModel.withdraw()
        if (!keepEditor) discardReceipt()
        showFuelings = false
        fuelingsFor = null
    }
    // SCR-EXP-01 (EMP-EXP-004): withdrawn with the same gestures and lifecycle as the fuelings.
    fun closeExpenses(keepEditor: Boolean = false) {
        expenseViewModel.withdraw()
        if (!keepEditor) discardReceipt()
        showExpenses = false
        expensesFor = null
    }
    fun closeReimbursements() {
        reimbursementViewModel.withdraw()
        showReimbursements = false
        reimbursementsFor = null
    }
    fun closeNotices() {
        noticeViewModel.withdraw()
        showNotices = false
        noticesFor = null
    }
    // Checklists (EMP-CHECK-002): withdrawn with the same gestures and lifecycle as the trips.
    fun closeChecklists(keepEditor: Boolean = false) {
        if (showChecklists) {
            if (!keepEditor) discardReceipt()
            workAssetId = null
        }
        checklistViewModel.withdraw()
        showChecklists = false
        checklistsFor = null
    }
    // "Meu rastreamento" (EMP-GPS-015): withdrawn with the same gestures and lifecycle as the other panels.
    fun closeMyTracking() {
        trackingViewModel.withdraw()
        showMyTracking = false
        myTrackingFor = null
    }
    fun withdrawForGesture(): Boolean {
        if (!currentGesture()) return false
        syncViewModel.withdraw()
        showSync = false
        openedFor = null
        closeAssets()
        closeTrips()
        closeFuelings()
        closeExpenses()
        closeReimbursements()
        closeNotices()
        closeChecklists()
        closeMyTracking()
        return true
    }
    fun requestUnlock() {
        if (!withdrawForGesture()) return
        viewModel.unconfirm()
        recovery = null
        val manager = androidContext.getSystemService(KeyguardManager::class.java)
        if (manager?.isDeviceSecure != true) { protectionNotice = R.string.enterprise_protection_device_lock_required; return }
        @Suppress("DEPRECATION")
        val intent = manager.createConfirmDeviceCredentialIntent(androidContext.getString(R.string.enterprise_protection_unlock_title),
            androidContext.getString(R.string.enterprise_protection_unlock_copy))
        if (intent == null) { protectionNotice = R.string.enterprise_context_unavailable; return }
        try { unlock.launch(intent) }
        catch (_: Exception) { protectionNotice = R.string.enterprise_context_unavailable }
    }
    val personal = { if (withdrawForGesture()) { viewModel.selectPersonal(); onPersonal() } }
    val signIn = { if (withdrawForGesture()) { viewModel.unconfirm(); onSignIn() } }
    val invitation = { if (withdrawForGesture()) { viewModel.unconfirm(); onInvitation() } }
    val syncMatches = resumed && renderedSelected != null && syncState.epoch == renderedEpoch &&
        syncState.context?.partition == renderedSelected.partition && syncState.context?.membershipId == renderedSelected.membershipId
    fun syncBack() {
        if (!currentGesture()) return
        if (syncMatches && syncState.detail != null) syncViewModel.backToList(renderedEpoch, renderedGeneration)
        else if (withdrawForGesture()) {
            renderedSelected?.let { syncViewModel.open(it, renderedEpoch, syncViewModel.state.value.generation) }
        }
    }
    // "Meus ativos" (EMP-FLEET-013) is shown only for the exact selected partition, member and epoch.
    val assetsMatches = resumed && renderedSelected != null && assetsState.epoch == renderedEpoch &&
        assetsState.context?.partition == renderedSelected.partition && assetsState.context?.membershipId == renderedSelected.membershipId
    // Trips are shown only for the exact selected partition, member and epoch; their writes keep their creation partition.
    val tripsMatch = resumed && renderedSelected != null && tripState.epoch == renderedEpoch &&
        tripState.context?.partition == renderedSelected.partition && tripState.context?.membershipId == renderedSelected.membershipId
    // Fuelings likewise: the exact selected partition, member and epoch only.
    val fuelingsMatch = resumed && renderedSelected != null && fuelingState.epoch == renderedEpoch &&
        fuelingState.context?.partition == renderedSelected.partition && fuelingState.context?.membershipId == renderedSelected.membershipId
    // Expenses likewise: the exact selected partition, member and epoch only.
    val expensesMatch = resumed && renderedSelected != null && expenseState.epoch == renderedEpoch &&
        expenseState.context?.partition == renderedSelected.partition && expenseState.context?.membershipId == renderedSelected.membershipId
    val reimbursementsMatch = resumed && renderedSelected != null && reimbursementState.epoch == renderedEpoch &&
        reimbursementState.context?.partition == renderedSelected.partition && reimbursementState.context?.membershipId == renderedSelected.membershipId
    val noticesMatch = resumed && renderedSelected != null && noticeState.epoch == renderedEpoch &&
        noticeState.context?.partition == renderedSelected.partition && noticeState.context?.membershipId == renderedSelected.membershipId
    // Checklists are shown only for the exact selected partition, member and epoch; their writes keep their creation partition.
    val checklistMatch = resumed && renderedSelected != null && checklistState.epoch == renderedEpoch &&
        checklistState.context?.partition == renderedSelected.partition && checklistState.context?.membershipId == renderedSelected.membershipId
    // A source loss clears the owner; keep only its safe message and withhold every checklist fact.
    val renderedChecklist = if (checklistMatch) checklistState else ChecklistViewState(error = checklistState.error)
    fun checklistActions(selected: EnterpriseContextSummary) = ChecklistActions(
        onRefresh = { if (checklistMatch) checklistViewModel.refresh(renderedEpoch, checklistState.generation) },
        onRetry = {
            val asset = checklistState.assetId
            val moment = checklistState.checklistContext
            if (asset != null && moment != null) checklistViewModel.open(selected, asset, moment, renderedEpoch)
        },
        capture = receiptCapture,
        onAttach = { run, position, draft ->
            if (checklistMatch && currentGesture() && controls.capture && checklistState.open?.run?.runId == run)
                checklistViewModel.attach(run, position, draft, renderedEpoch, checklistState.generation)
        },
        onStart = { if (checklistMatch) checklistViewModel.start(renderedEpoch, checklistState.generation) },
        onAnswer = { run, position, answer, note -> if (checklistMatch) checklistViewModel.answer(run, position, answer, note, renderedEpoch, checklistState.generation) },
        onKnownIssue = { run, position, knownRunId -> if (checklistMatch) checklistViewModel.markKnownIssue(run, position, knownRunId, renderedEpoch, checklistState.generation) },
        onComplete = { run, acknowledged -> if (checklistMatch) checklistViewModel.complete(run, acknowledged, renderedEpoch, checklistState.generation) },
        onSend = { if (checklistMatch) checklistViewModel.sendNow(renderedEpoch, checklistState.generation) },
    )
    SecureAccountWindow()
    DisposableEffect(viewModel, syncViewModel, assetsViewModel, tripViewModel, fuelingViewModel, checklistViewModel, expenseViewModel, receiptViewModel, readingViewModel, reimbursementViewModel, noticeViewModel) {
        onDispose { syncViewModel.withdraw(); assetsViewModel.withdraw(); readingViewModel.withdraw(); tripViewModel.withdraw(); fuelingViewModel.withdraw()
            checklistViewModel.withdraw(); expenseViewModel.withdraw(); reimbursementViewModel.withdraw(); noticeViewModel.withdraw(); discardReceipt(); trackingViewModel.withdraw(); viewModel.unconfirm() }
    }
    LifecycleEventEffect(Lifecycle.Event.ON_RESUME) {
        resumed = true; syncViewModel.invalidateIfStale(); assetsViewModel.invalidateIfStale(); readingViewModel.invalidateIfStale(); tripViewModel.invalidateIfStale()
        fuelingViewModel.invalidateIfStale(); checklistViewModel.invalidateIfStale(); expenseViewModel.invalidateIfStale(); reimbursementViewModel.invalidateIfStale()
        noticeViewModel.invalidateIfStale(); viewModel.invalidateIfStale()
        if (receiptReturn.waiting) {
            val selected = viewModel.state.value.selected
            val epoch = viewModel.epochs.value
            val editor = receiptReturn.resume(selected, epoch, viewModel.backgroundEpoch)
            if (selected == null || editor == null || !fieldControls(selected).capture || !selected.offersNewWork) discardReceipt()
            else when (editor.area) {
                ReceiptEditor.Area.CHECKLIST -> {
                    val inspection = editor as com.anpfuel.app.ui.enterprise.checklist.InspectionEditor
                    assetsViewModel.open(selected, epoch)
                    checklistViewModel.open(selected, inspection.assetId, inspection.moment, epoch)
                    checklistsFor = selected
                    showChecklists = true
                }
                ReceiptEditor.Area.FUELING -> {
                    fuelingViewModel.open(selected, epoch)
                    fuelingsFor = selected
                    showFuelings = true
                }
                ReceiptEditor.Area.EXPENSE -> {
                    expenseViewModel.open(selected, epoch)
                    expensesFor = selected
                    showExpenses = true
                }
                ReceiptEditor.Area.TRIP -> {
                    tripViewModel.open(selected, epoch)
                    tripsFor = selected
                    showTrips = true
                }
            }
        }
    }
    LifecycleEventEffect(Lifecycle.Event.ON_STOP) {
        // An external camera or image picker also backgrounds this activity. Withdraw all leases as usual.
        val keepEditor = receiptReturn.stop(receiptPickers.pending && (showTrips || showExpenses || showFuelings || showChecklists))
        resumed = false; showSync = false; openedFor = null; recovery = null; syncViewModel.withdraw(); closeAssets()
        closeTrips(keepEditor); closeFuelings(keepEditor); closeExpenses(keepEditor)
        closeReimbursements(); closeNotices(); closeChecklists(keepEditor); closeMyTracking(); viewModel.unconfirm()
    }
    LaunchedEffect(renderedSelected, renderedEpoch, resumed, choosing, state.busy, state.selectionConfirmed) {
        val selected = renderedSelected
        if (viewModel.state.value.selected != selected || viewModel.epochs.value != renderedEpoch) return@LaunchedEffect
        if (openedFor != null && (openedFor?.partition != selected?.partition || openedFor?.membershipId != selected?.membershipId)) {
            showSync = false
            openedFor = null
        }
        if (assetsFor != null && (assetsFor?.partition != selected?.partition || assetsFor?.membershipId != selected?.membershipId)) closeAssets()
        if (tripsFor != null && (tripsFor?.partition != selected?.partition || tripsFor?.membershipId != selected?.membershipId)) closeTrips()
        if (fuelingsFor != null && (fuelingsFor?.partition != selected?.partition || fuelingsFor?.membershipId != selected?.membershipId)) closeFuelings()
        if (expensesFor != null && (expensesFor?.partition != selected?.partition || expensesFor?.membershipId != selected?.membershipId)) closeExpenses()
        if (reimbursementsFor != null && (reimbursementsFor?.partition != selected?.partition || reimbursementsFor?.membershipId != selected?.membershipId)) closeReimbursements()
        if (noticesFor != null && (noticesFor?.partition != selected?.partition || noticesFor?.membershipId != selected?.membershipId)) closeNotices()
        if (checklistsFor != null && (checklistsFor?.partition != selected?.partition || checklistsFor?.membershipId != selected?.membershipId)) closeChecklists()
        if (myTrackingFor != null && (myTrackingFor?.partition != selected?.partition || myTrackingFor?.membershipId != selected?.membershipId)) closeMyTracking()
        if (!resumed || selected == null) { syncViewModel.withdraw(); showSync = false; openedFor = null }
        else if (!choosing && !state.busy && resumed && lifecycle.currentState.isAtLeast(Lifecycle.State.RESUMED) &&
            !viewModel.state.value.busy && viewModel.state.value.selected == selected && viewModel.epochs.value == renderedEpoch) {
            // An old effect may not borrow a newer status generation for its old selector.
            val current = syncViewModel.state.value
            if (current.epoch != renderedEpoch || current.context?.partition != selected.partition || current.context?.membershipId != selected.membershipId) {
                syncViewModel.open(selected, renderedEpoch, current.generation)
            }
        }
    }
    LaunchedEffect(renderedEpoch, state.confirmationTarget) {
        recovery?.let { if (it.second != renderedEpoch || it.first != state.confirmationTarget) recovery = null }
    }
    LaunchedEffect(state.selected, state.selectionConfirmed) {
        if (state.selectionConfirmed && state.selected != null) choosing = false
    }
    LaunchedEffect(state.unlockRequired, state.erasedWorkAcknowledgementRequired) {
        if (state.unlockRequired || state.erasedWorkAcknowledgementRequired) choosing = false
    }
    BackHandler {
        when {
            showMyTracking && resumed -> closeMyTracking()
            showChecklists && resumed -> closeChecklists()
            showReimbursements && resumed -> closeReimbursements()
            showNotices && resumed -> closeNotices()
            showTrips && resumed -> if (tripsMatch && tripState.openTripId != null) tripViewModel.openTrip(null, renderedEpoch, tripState.generation)
                else closeTrips()
            showFuelings && resumed -> if (fuelingsMatch && fuelingState.openFuelingId != null) fuelingViewModel.openFueling(null, renderedEpoch, fuelingState.generation)
                else closeFuelings()
            showExpenses && resumed -> if (expensesMatch && expenseState.openExpenseId != null) expenseViewModel.openExpense(null, renderedEpoch, expenseState.generation)
                else closeExpenses()
            showAssets && resumed -> if (assetsMatches && assetsState.detail != null) assetsViewModel.backToList(renderedEpoch, assetsState.generation)
                else closeAssets()
            showSync && resumed && openedFor?.partition == renderedSelected?.partition &&
                openedFor?.membershipId == renderedSelected?.membershipId -> syncBack()
            choosing -> choosing = false
            state.selected != null -> if (withdrawForGesture()) choosing = true
            else -> personal()
        }
    }
    AnpScaffold(
        modifier = Modifier.fillMaxSize().testTag("enterprise-context-screen"),
        topBar = {
            Column {
                AnpTopAppBar(title = { Text(stringResource(R.string.enterprise_context_home)) })
                state.selected?.let { selected -> EnterpriseOrganizationHeader(selected) }
                // EMP-GPS-015 (B-BR-EMP-548): drawn once in the header that every enterprise screen shares, only while this phone collects.
                if (BuildConfig.ENTERPRISE_TRACKING_UI_ENABLED) EnterpriseTrackingIndicator(trackingActivity, state.selected?.organizationName, onOpen = {
                    val selected = state.selected
                    if (selected != null && resumed && !choosing && withdrawForGesture()) {
                        trackingViewModel.open(selected, renderedEpoch)
                        myTrackingFor = selected
                        showMyTracking = true
                    }
                })
            }
        },
    ) { padding ->
        // "Meu rastreamento" is shown only for the exact selected partition, member and epoch.
        val myTrackingMatches = resumed && renderedSelected != null && myTrackingState.epoch == renderedEpoch &&
            myTrackingState.context?.partition == renderedSelected.partition && myTrackingState.context?.membershipId == renderedSelected.membershipId
        if (showMyTracking && resumed && renderedSelected != null && !choosing &&
            myTrackingFor?.partition == renderedSelected.partition && myTrackingFor?.membershipId == renderedSelected.membershipId) MyTrackingPanel(
            // A source loss clears the owner; keep only its safe message and withhold every session.
            state = if (myTrackingMatches) myTrackingState else myTrackingState.copy(history = null, error = myTrackingState.error ?: EnterpriseAccessError.STALE),
            activity = trackingActivity,
            onBack = { closeMyTracking() },
            onRetry = { trackingViewModel.open(renderedSelected, renderedEpoch) },
            modifier = Modifier.fillMaxSize().padding(padding),
        ) else if (showChecklists && resumed && renderedSelected != null && !choosing &&
            checklistsFor?.partition == renderedSelected.partition && checklistsFor?.membershipId == renderedSelected.membershipId) ChecklistHomePanel(
            assets = if (assetsMatches) assetsState else assetsState.copy(snapshot = null, detailAssetId = null,
                error = assetsState.error ?: EnterpriseAccessError.STALE),
            state = renderedChecklist,
            connected = connected,
            actions = checklistActions(renderedSelected),
            initialAssetId = workAssetId,
            onOpenRun = { asset, moment -> checklistViewModel.open(renderedSelected, asset, moment, renderedEpoch) },
            onBack = { closeChecklists() },
            modifier = Modifier.fillMaxSize().padding(padding),
        ) else if (showReimbursements && resumed && renderedSelected != null && !choosing &&
            reimbursementsFor?.partition == renderedSelected.partition && reimbursementsFor?.membershipId == renderedSelected.membershipId) OwnReimbursementPanel(
            advances = if (reimbursementsMatch && actions != null && reimbursementState.error == null) ({ AdvancesCard(actions) }) else null,
            // A source loss clears the owner; keep only its safe message and withhold every balance.
            state = if (reimbursementsMatch) reimbursementState else OwnReimbursementViewState(error = reimbursementState.error ?: EnterpriseAccessError.STALE),
            connected = connected,
            onBack = { closeReimbursements() },
            onRefresh = { history ->
                if (reimbursementsMatch && currentGesture()) reimbursementViewModel.refresh(history, renderedEpoch, reimbursementState.generation)
            },
            onMore = { if (reimbursementsMatch && currentGesture()) reimbursementViewModel.more(renderedEpoch, reimbursementState.generation) },
            onRetry = { if (currentGesture()) reimbursementViewModel.open(renderedSelected, renderedEpoch) },
            modifier = Modifier.fillMaxSize().padding(padding),
        ) else if (showNotices && resumed && renderedSelected != null && !choosing &&
            noticesFor?.partition == renderedSelected.partition && noticesFor?.membershipId == renderedSelected.membershipId) CompanyNoticePanel(
            // A source loss clears the owner; keep only its safe message and withhold every notice.
            state = if (noticesMatch) noticeState else CompanyNoticeViewState(error = noticeState.error ?: EnterpriseAccessError.STALE),
            connected = connected,
            onBack = { closeNotices() },
            onRefresh = { unreadOnly -> if (noticesMatch && currentGesture()) noticeViewModel.refresh(unreadOnly, renderedEpoch, noticeState.generation) },
            onMore = { if (noticesMatch && currentGesture()) noticeViewModel.more(renderedEpoch, noticeState.generation) },
            onRead = { notice -> if (noticesMatch && currentGesture()) noticeViewModel.markRead(notice, renderedEpoch, noticeState.generation) },
            onRetry = { if (currentGesture()) noticeViewModel.open(renderedSelected, renderedEpoch) },
            returnsEnabled = noticeViewModel.returnsEnabled,
            onReturns = { kind, notice, more ->
                if (noticesMatch && currentGesture()) noticeViewModel.returns(kind, notice, more, renderedEpoch, noticeState.generation)
            },
            onReview = { id -> if (noticesMatch && currentGesture()) noticeViewModel.review(id, renderedEpoch, noticeState.generation) },
            modifier = Modifier.fillMaxSize().padding(padding),
        ) else if (showExpenses && resumed && renderedSelected != null && !choosing &&
            expensesFor?.partition == renderedSelected.partition && expensesFor?.membershipId == renderedSelected.membershipId) ExpensePanel(
            // A source loss clears the owner; keep only its safe message and withhold every expense fact.
            state = if (expensesMatch) expenseState else expenseState.copy(expenses = emptyList(), tripOptions = emptyList(), openExpenseId = null, authorReview = null, reviewFailed = null,
                error = expenseState.error ?: EnterpriseAccessError.STALE),
            connected = connected,
            assets = if (assetsMatches) assetsState else assetsState.copy(snapshot = null, detailAssetId = null),
            onBack = { closeExpenses() },
            onRetry = { expenseViewModel.open(renderedSelected, renderedEpoch) },
            onOpen = { id -> if (expensesMatch) expenseViewModel.openExpense(id, renderedEpoch, expenseState.generation) },
            onPick = { if (currentGesture()) assetsViewModel.open(renderedSelected, renderedEpoch) },
            onChoose = { id, warning -> if (assetsMatches) assetsViewModel.choose(id, warning, renderedEpoch, assetsState.generation) else null },
            onSave = { choice, form, draft -> if (expensesMatch) expenseViewModel.record(choice, form, draft, renderedEpoch, expenseState.generation) },
            onSend = { if (expensesMatch) expenseViewModel.sendNow(renderedEpoch, expenseState.generation) },
            modifier = Modifier.fillMaxSize().padding(padding),
            capture = receiptCapture,
            onAttach = { expense, draft -> if (expensesMatch) expenseViewModel.attach(expense, draft, renderedEpoch, expenseState.generation) },
            onReview = { expense, form ->
                if (expensesMatch && currentGesture()) expenseViewModel.review(expense, form, renderedEpoch, expenseState.generation)
            },
        ) else if (showFuelings && resumed && renderedSelected != null && !choosing &&
            fuelingsFor?.partition == renderedSelected.partition && fuelingsFor?.membershipId == renderedSelected.membershipId) FuelingPanel(
            // A source loss clears the owner; keep only its safe message and withhold every fueling fact.
            state = if (fuelingsMatch) fuelingState else fuelingState.copy(fuelings = emptyList(), tripOptions = emptyList(), openFuelingId = null, authorReview = null, reviewFailed = null,
                error = fuelingState.error ?: EnterpriseAccessError.STALE),
            connected = connected,
            assets = if (assetsMatches) assetsState else assetsState.copy(snapshot = null, detailAssetId = null),
            onBack = { closeFuelings() },
            onRetry = { fuelingViewModel.open(renderedSelected, renderedEpoch) },
            onOpen = { id -> if (fuelingsMatch) fuelingViewModel.openFueling(id, renderedEpoch, fuelingState.generation) },
            onPick = { if (currentGesture()) assetsViewModel.open(renderedSelected, renderedEpoch) },
            onChoose = { id, warning -> if (assetsMatches) assetsViewModel.choose(id, warning, renderedEpoch, assetsState.generation) else null },
            onSave = { choice, form, draft -> if (fuelingsMatch) fuelingViewModel.record(choice, form, draft, renderedEpoch, fuelingState.generation) },
            warnings = { form -> fuelingViewModel.warnings(form) },
            catalog = { request -> if (fuelingsMatch) fuelingViewModel.search(request, renderedEpoch, fuelingState.generation) else null },
            onSend = { if (fuelingsMatch) fuelingViewModel.sendNow(renderedEpoch, fuelingState.generation) },
            modifier = Modifier.fillMaxSize().padding(padding),
            capture = receiptCapture,
            onAttach = { fueling, draft -> if (fuelingsMatch) fuelingViewModel.attach(fueling, draft, renderedEpoch, fuelingState.generation) },
            onReview = { fueling ->
                if (fuelingsMatch && currentGesture()) fuelingViewModel.review(fueling, renderedEpoch, fuelingState.generation)
            },
            onChange = { fueling, form ->
                if (fuelingsMatch && currentGesture()) fuelingViewModel.change(fueling, form, renderedEpoch, fuelingState.generation)
            },
        ) else if (showTrips && resumed && renderedSelected != null && !choosing &&
            tripsFor?.partition == renderedSelected.partition && tripsFor?.membershipId == renderedSelected.membershipId) TripPanel(
            workshop = if (tripsMatch && actions != null) ({ report -> WorkshopCard(actions, report) }) else null,
            // A source loss clears the owner; keep only its safe message and withhold every trip fact.
            state = if (tripsMatch) tripState else tripState.copy(trips = emptyList(), openTripId = null, missions = null, authorReview = null, incidents = null,
                error = tripState.error ?: EnterpriseAccessError.STALE),
            connected = connected,
            assets = if (assetsMatches) assetsState else assetsState.copy(snapshot = null, detailAssetId = null),
            onBack = { closeTrips() },
            onRetry = { tripViewModel.open(renderedSelected, renderedEpoch) },
            onOpenTrip = { id -> if (tripsMatch) tripViewModel.openTrip(id, renderedEpoch, tripState.generation) },
            initialAssetId = workAssetId,
            driving = !canReview,
            onPick = { if (currentGesture()) assetsViewModel.open(renderedSelected, renderedEpoch) },
            onChoose = { id, warning -> if (assetsMatches) assetsViewModel.choose(id, warning, renderedEpoch, assetsState.generation) else null },
            // EMP-TRIP-019: the start names the chosen vehicle's latest valid, non-blocking departure run shown on the form.
            onStart = { choice, label, departure ->
                if (tripsMatch) tripViewModel.start(choice, label, departure, renderedEpoch, tripState.generation,
                    if (BuildConfig.ENTERPRISE_CHECKLIST_UI_ENABLED) departureRun(renderedChecklist, choice.assetId) else null)
            },
            onIncident = { trip, report ->
                if (tripsMatch && currentGesture()) tripViewModel.reportIncident(trip, report, renderedEpoch, tripState.generation)
            },
            onLog = { trip, type, text ->
                if (tripsMatch && currentGesture() && mayReviewNow())
                    tripViewModel.log(trip, type, text, renderedEpoch, tripState.generation)
            },
            onReturnCheck = { asset -> checklistViewModel.open(renderedSelected, asset, ChecklistContext.RETURN, renderedEpoch) },
            onFinish = { trip, final ->
                val run = tripState.openTrip?.takeIf { it.trip.tripId == trip && BuildConfig.ENTERPRISE_CHECKLIST_UI_ENABLED }
                    ?.let { com.anpfuel.app.ui.enterprise.trip.returnInspection(it, renderedChecklist)?.run?.runId }
                if (tripsMatch) tripViewModel.finish(trip, final, renderedEpoch, tripState.generation, run)
            },
            finishWarnings = { trip, final -> if (tripsMatch) tripViewModel.finishWarnings(trip, final) else emptyList() },
            onReady = { trip -> if (tripsMatch) tripViewModel.markReady(trip, renderedEpoch, tripState.generation) },
            onReview = { trip, revision ->
                if (tripsMatch && currentGesture()) tripViewModel.review(trip, revision, renderedEpoch, tripState.generation)
            },
            onNote = { trip, text -> if (tripsMatch && currentGesture()) tripViewModel.note(trip, text, renderedEpoch, tripState.generation) },
            onSend = { if (tripsMatch) tripViewModel.sendNow(renderedEpoch, tripState.generation) },
            capture = receiptCapture,
            onAttach = { owner, target, draft -> if (tripsMatch) tripViewModel.attach(owner, target, draft, renderedEpoch, tripState.generation) },
            modifier = Modifier.fillMaxSize().padding(padding),
            checklist = if (BuildConfig.ENTERPRISE_CHECKLIST_UI_ENABLED) renderedChecklist else null,
            onDepartureCheck = { asset -> checklistViewModel.open(renderedSelected, asset, ChecklistContext.DEPARTURE, renderedEpoch) },
            departureContent = if (!BuildConfig.ENTERPRISE_CHECKLIST_UI_ENABLED) null else { _, label, onDone ->
                ChecklistRunPanel(renderedChecklist, connected, label, checklistActions(renderedSelected), onBack = onDone,
                    modifier = Modifier.fillMaxSize().padding(padding))
            },
            tracking = if (!controls.tracking) null else com.anpfuel.app.ui.enterprise.trip.TripTrackingActions(
                onStart = { trip, device -> if (tripsMatch && currentGesture()) tripViewModel.startTracking(trip, device, renderedEpoch, tripState.generation) },
                onStop = { trip -> if (tripsMatch) tripViewModel.stopTracking(trip, renderedEpoch, tripState.generation) },
                onRefresh = { if (tripsMatch) tripViewModel.refreshTrackingPolicy(renderedEpoch, tripState.generation) },
                // EMP-GPS-015: a stored recording session that this phone does not collect says so on its card.
                collecting = { trackingActivity?.sessionId },
                checking = gpsCheck?.takeIf {
                    tripsMatch && it.epoch == renderedEpoch && it.generation == tripState.generation && it.tripId == tripState.openTripId
                }?.checking,
                activity = trackingActivity?.takeIf { tripsMatch && it.partition == renderedSelected.partition },
            ),
            // EMP-TRIP-021: the missions inbox, answers, planned starts and the trip lifecycle, with the same exact-partition guards.
            missionsEnabled = BuildConfig.ENTERPRISE_MISSION_UI_ENABLED,
            onRefreshMissions = { if (tripsMatch) tripViewModel.refreshMissions(renderedEpoch, tripState.generation) },
            onRespond = { mission, response, reason -> if (tripsMatch) tripViewModel.respond(mission, response, reason, renderedEpoch, tripState.generation) },
            onStartMission = { mission, choice, label, departure ->
                if (tripsMatch) tripViewModel.startMission(mission, choice, label, departure, renderedEpoch, tripState.generation,
                    if (BuildConfig.ENTERPRISE_CHECKLIST_UI_ENABLED) departureRun(renderedChecklist, choice.assetId) else null)
            },
            onLifecycle = { trip, command, reason -> if (tripsMatch) tripViewModel.lifecycle(trip, command, reason, renderedEpoch, tripState.generation) },
            tripExtra = { trip ->
                val snapshot = fieldView?.takeIf {
                    tripsMatch && it.context == renderedSelected && it.epoch == renderedEpoch &&
                        it.value.tripId == trip.trip.tripId && tripViewModel.matchesField(it, tripState)
                }
                if (snapshot != null) TripFieldCards(snapshot.value, trip, speed, canReview, busy = tripState.busy,
                    permit = { plan, sequence ->
                        if (currentGesture() && mayReviewNow() && tripViewModel.isCurrent(renderedEpoch, renderedTripGeneration))
                            tripViewModel.stopPermit(snapshot, plan, sequence) else null
                    },
                    onLog = if (renderedSelected.offersNewWork) { type, text ->
                        val safe = type == com.anpfuel.domain.enterprise.trip.TripLogbookType.ARRIVAL || mayReviewNow()
                        if (safe && currentGesture() && tripViewModel.matchesField(snapshot, tripViewModel.state.value))
                            tripViewModel.log(trip.trip.tripId, type, text, renderedEpoch, renderedTripGeneration)
                    } else null) { target ->
                    if (currentGesture() && mayReviewNow() && tripViewModel.isCurrent(renderedEpoch, renderedTripGeneration) &&
                        tripViewModel.matchesField(snapshot, tripViewModel.state.value)) onNavigateTripStop(target)
                }
                if (tripsMatch && canReview && connected && trip.trip.open &&
                    trip.start.sync == com.anpfuel.domain.enterprise.sync.EnterpriseSyncStatus.ACCEPTED) {
                    if (fieldStatus == TripViewModel.FieldStatus.READING) CircularProgressIndicator()
                    if (fieldStatus == TripViewModel.FieldStatus.FAILED) Text(stringResource(R.string.enterprise_work_route_unavailable))
                    OutlinedButton(onClick = {
                        if (currentGesture() && mayReviewNow()) tripViewModel.refreshField(renderedEpoch, renderedTripGeneration)
                    }, enabled = fieldStatus != TripViewModel.FieldStatus.READING,
                        modifier = Modifier.fillMaxWidth().heightIn(min = 56.dp)) {
                        Text(stringResource(R.string.enterprise_work_route_reload))
                    }
                }
            },
            // EMP-ROUTE-004 (B-BR-EMP-532..535): the visible partition's own approved destination only; nothing is recorded or sent.
            onNavigate = if (BuildConfig.ENTERPRISE_MISSION_UI_ENABLED) { query -> if (tripsMatch) onNavigate(query) } else null,
        ) else if (showAssets && resumed && renderedSelected != null && !choosing &&
            assetsFor?.partition == renderedSelected.partition && assetsFor?.membershipId == renderedSelected.membershipId) MyAssetsPanel(
            // A source loss clears the owner; keep only its safe message and withhold every cached fact.
            state = if (assetsMatches) assetsState else assetsState.copy(snapshot = null, detailAssetId = null,
                error = assetsState.error ?: EnterpriseAccessError.STALE),
            connected = connected,
            onBack = {
                if (assetsMatches && assetsState.detail != null) assetsViewModel.backToList(renderedEpoch, assetsState.generation)
                else closeAssets()
            },
            onRefresh = { if (assetsMatches) assetsViewModel.refresh(renderedEpoch, assetsState.generation) },
            onRetry = { assetsViewModel.open(renderedSelected, renderedEpoch); readingViewModel.open(renderedSelected, renderedEpoch) },
            onOpen = { id -> if (assetsMatches) assetsViewModel.detail(id, renderedEpoch, assetsState.generation) },
            modifier = Modifier.fillMaxSize().padding(padding),
            record = { row ->
                val vehicle = row.asset
                val enabled = !assetsState.busy && !state.busy && !assetsState.unlockRequired && !assetsState.unrecoverable
                fun launch(trip: Boolean) {
                    if (!currentGesture() || !showAssets || viewModel.state.value.busy ||
                        !assetsViewModel.canLaunchFromDetail(renderedSelected, vehicle.id, renderedEpoch, assetsState.generation)) return
                    // Keep the protected picker. A shortcut never accepts its warning or starts GPS.
                    workAssetId = vehicle.id
                    assetsViewModel.backToList(renderedEpoch, assetsState.generation)
                    readingViewModel.withdraw()
                    showAssets = false
                    assetsFor = null
                    if (trip) {
                        tripViewModel.open(renderedSelected, renderedEpoch)
                        tripsFor = renderedSelected
                        showTrips = true
                    } else {
                        checklistsFor = renderedSelected
                        showChecklists = true
                    }
                }
                if (renderedSelected.offersNewWork && assetsMatches && assetsState.snapshot?.forbidden == false) {
                    Column(Modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                        if (BuildConfig.ENTERPRISE_TRIP_UI_ENABLED && vehicle.kind != AssetKind.IMPLEMENT) {
                            if (actions != null && enabled) ReservationCard(actions, vehicle.id)
                            Button(onClick = { launch(true) }, enabled = enabled,
                                modifier = Modifier.fillMaxWidth().testTag("enterprise-asset-trip")) {
                                Text(stringResource(R.string.enterprise_trips_start))
                            }
                        }
                        if (BuildConfig.ENTERPRISE_CHECKLIST_UI_ENABLED) {
                            OutlinedButton(onClick = { launch(false) }, enabled = enabled,
                                modifier = Modifier.fillMaxWidth().testTag("enterprise-asset-checklist")) {
                                Text(stringResource(R.string.enterprise_checklists_start))
                            }
                        }
                    }
                }
                val readingsMatch = assetsMatches && readingState.epoch == renderedEpoch && readingState.context == renderedSelected
                // A source loss withholds every kept reading, like the vehicle itself.
                MeterReadingCard(if (readingsMatch) readingState else MeterReadingViewState(error = readingState.error), row.asset, row.reviewWarning, connected,
                    onSave = { meter, raw ->
                        if (readingsMatch && currentGesture()) assetsViewModel.choose(row.asset.id, row.reviewWarning, renderedEpoch, assetsState.generation)
                            ?.let { readingViewModel.record(it, meter, raw, renderedEpoch, readingState.generation) }
                    },
                    onSend = { if (readingsMatch) readingViewModel.sendNow(renderedEpoch, readingState.generation) })
            },
        ) else if (showSync && resumed && renderedSelected != null && !choosing &&
            openedFor?.partition == renderedSelected.partition && openedFor?.membershipId == renderedSelected.membershipId) EnterpriseSyncPanel(
            // A source loss can intentionally clear the flow owner. Keep its safe
            // recovery message visible while withholding every previous private fact.
            state = if (syncMatches) syncState else syncState.copy(items = emptyList(), totals = null,
                detail = null, active = emptySet(), hasMore = false, manualAttention = 0, manualWaitingMillis = null,
                error = syncState.error ?: EnterpriseAccessError.STALE),
            connected = connected,
            onBack = ::syncBack,
            onRefresh = { if (currentGesture()) {
                if (syncMatches) syncViewModel.refresh(renderedEpoch, renderedGeneration)
                else syncViewModel.open(renderedSelected, renderedEpoch, renderedGeneration)
            } },
            onMore = { if (currentGesture()) syncViewModel.loadMore(renderedEpoch, renderedGeneration) },
            onMode = { if (currentGesture()) syncViewModel.changeMode(it, renderedEpoch, renderedGeneration) },
            onDetail = { if (currentGesture()) syncViewModel.detail(it, renderedEpoch, renderedGeneration) },
            onManualCheck = { if (currentGesture()) syncViewModel.manualCheck(renderedEpoch, renderedGeneration) },
            onDismiss = { identity, outcome -> if (currentGesture()) syncViewModel.dismiss(identity, outcome, renderedEpoch, renderedGeneration) },
            modifier = Modifier.fillMaxSize().padding(padding),
        ) else Column(
            Modifier.fillMaxSize().padding(padding).verticalScroll(rememberScrollState()).padding(16.dp),
            verticalArrangement = Arrangement.spacedBy(16.dp),
        ) {
            protectionNotice?.let { Text(stringResource(it), modifier = Modifier.semantics { liveRegion = LiveRegionMode.Polite }) }
            val selected = state.selected
            if (selected == null) {
                ContextChooser(state, connected, renderedEpoch, viewModel, personal, signIn, invitation, ::withdrawForGesture)
            } else {
                Column(Modifier.testTag("enterprise-home"), verticalArrangement = Arrangement.spacedBy(16.dp)) {
                    Text(
                        stringResource(R.string.enterprise_context_current, selected.organizationName),
                        style = MaterialTheme.typography.headlineSmall,
                        modifier = Modifier.testTag("enterprise-context-name").semantics { heading(); liveRegion = LiveRegionMode.Polite },
                    )
                    ContextStatus(state, connected)
                    selected.status?.takeUnless { selected.offersNewWork }?.let { status ->
                        ContextCard { OrganizationNotice(status) }
                    }
                    EnterpriseDataNotice(selected.dataMode)
                    if (!state.selectionConfirmed) Button(
                        onClick = { if (withdrawForGesture()) viewModel.select(selected, renderedEpoch) },
                        enabled = connected && !state.busy,
                        modifier = Modifier.fillMaxWidth().testTag("enterprise-context-reconfirm"),
                    ) { Text(stringResource(R.string.enterprise_context_reconfirm)) }
                    OutlinedButton(
                        onClick = { if (withdrawForGesture()) choosing = true },
                        modifier = Modifier.fillMaxWidth().testTag("enterprise-context-switch"),
                    ) { Text(stringResource(R.string.enterprise_context_switch)) }
                    FreshContextSignIn(state, signIn)
                    state.panelGuide(connected)?.let { guide ->
                        EnterprisePanelCard(guide, enabled = resumed && !choosing) {
                            resumed && !choosing && currentGesture() && renderedEpoch == viewModel.epochs.value &&
                                viewModel.state.value.panelGuide(viewModel.connected.value) == guide
                        }
                    }
                    EnterpriseSyncHomeStatus(if (syncMatches && syncState.error == null && !syncState.unlockRequired && !syncState.unrecoverable) syncState.totals else null,
                        onOpen = {
                            if (currentGesture() && !viewModel.state.value.busy && syncViewModel.open(selected, renderedEpoch, renderedGeneration)) {
                                openedFor = selected
                                showSync = true
                            }
                        })
                    Text(stringResource(R.string.enterprise_context_ownership), style = MaterialTheme.typography.bodyMedium)
                    if (BuildConfig.ENTERPRISE_TRIP_UI_ENABLED) TripsHomeCard(onOpen = {
                        if (currentGesture() && !viewModel.state.value.busy) {
                            tripViewModel.open(selected, renderedEpoch)
                            // The picker and the finish meters read the protected reference cache, offline first.
                            if (BuildConfig.ENTERPRISE_FLEET_UI_ENABLED) assetsViewModel.open(selected, renderedEpoch)
                            tripsFor = selected
                            showTrips = true
                        }
                    })
                    if (BuildConfig.ENTERPRISE_CHECKLIST_UI_ENABLED) ChecklistsHomeCard(onOpen = {
                        if (currentGesture() && !viewModel.state.value.busy) {
                            // The asset is chosen with the FLEET-013 picker from the protected reference cache, offline first.
                            assetsViewModel.open(selected, renderedEpoch)
                            checklistsFor = selected
                            showChecklists = true
                        }
                    })
                    if (BuildConfig.ENTERPRISE_FUELING_UI_ENABLED) FuelingsHomeCard(onOpen = {
                        if (currentGesture() && !viewModel.state.value.busy) {
                            fuelingViewModel.open(selected, renderedEpoch)
                            // The picker reads the protected reference cache, offline first.
                            if (BuildConfig.ENTERPRISE_FLEET_UI_ENABLED) assetsViewModel.open(selected, renderedEpoch)
                            fuelingsFor = selected
                            showFuelings = true
                        }
                    })
                    if (BuildConfig.ENTERPRISE_EXPENSE_UI_ENABLED) ExpensesHomeCard(onOpen = {
                        if (currentGesture() && !viewModel.state.value.busy) {
                            expenseViewModel.open(selected, renderedEpoch)
                            // The picker reads the protected reference cache, offline first.
                            if (BuildConfig.ENTERPRISE_FLEET_UI_ENABLED) assetsViewModel.open(selected, renderedEpoch)
                            expensesFor = selected
                            showExpenses = true
                        }
                    })
                    if (BuildConfig.ENTERPRISE_EXPENSE_UI_ENABLED) ReimbursementsHomeCard(onOpen = {
                        if (currentGesture() && !viewModel.state.value.busy) {
                            reimbursementViewModel.open(selected, renderedEpoch)
                            reimbursementsFor = selected
                            showReimbursements = true
                        }
                    })
                    val mayCount = resumed && connected && !choosing && !state.busy && state.selectionConfirmed
                    LaunchedEffect(selected.partition, selected.membershipId, renderedEpoch, mayCount) {
                        if (mayCount && viewModel.state.value.selected == selected && viewModel.epochs.value == renderedEpoch) {
                            noticeViewModel.badge(selected, renderedEpoch)
                        }
                    }
                    CompanyNoticesHomeCard(unread = noticeState.unread?.label.takeIf { noticesMatch && mayCount }, onOpen = {
                        if (currentGesture() && !viewModel.state.value.busy) {
                            noticeViewModel.open(selected, renderedEpoch)
                            noticesFor = selected
                            showNotices = true
                        }
                    })
                    if (controls.tracking) MyTrackingHomeCard(onOpen = {
                        if (currentGesture() && !viewModel.state.value.busy) {
                            trackingViewModel.open(selected, renderedEpoch)
                            myTrackingFor = selected
                            showMyTracking = true
                        }
                    })
                    if (BuildConfig.ENTERPRISE_FLEET_UI_ENABLED) MyAssetsHomeCard(onOpen = {
                        if (currentGesture() && !viewModel.state.value.busy) {
                            assetsViewModel.open(selected, renderedEpoch)
                            readingViewModel.open(selected, renderedEpoch)
                            assetsFor = selected
                            showAssets = true
                        }
                    })
                }
            }
            if (state.accessEndedLocked) Text(
                stringResource(R.string.enterprise_protection_access_ended),
                modifier = Modifier.testTag("enterprise-protection-access-ended").semantics { liveRegion = LiveRegionMode.Polite },
            )
            if (state.unlockRequired) {
                Text(stringResource(R.string.enterprise_protection_unlock_required))
                Button(onClick = ::requestUnlock, enabled = !state.busy, modifier = Modifier.fillMaxWidth().testTag("enterprise-protection-unlock")) {
                    Text(stringResource(R.string.enterprise_protection_unlock_action))
                }
            }
            state.confirmationTarget?.let { target -> if (state.erasedWorkAcknowledgementRequired) {
                Text(stringResource(R.string.enterprise_protection_recovery_required), modifier = Modifier.semantics { liveRegion = LiveRegionMode.Polite })
                Button(onClick = { if (withdrawForGesture()) recovery = target to renderedEpoch }, enabled = connected && !state.busy,
                    modifier = Modifier.fillMaxWidth().testTag("enterprise-protection-recover")) {
                    Text(stringResource(R.string.enterprise_protection_recovery_action, target.organizationName))
                }
            } }
        }
    }
    recovery?.let { (target, epoch) -> AlertDialog(
        onDismissRequest = { recovery = null },
        title = { Text(stringResource(R.string.enterprise_protection_recovery_title)) },
        text = { Text(stringResource(R.string.enterprise_protection_recovery_copy)) },
        confirmButton = { TextButton(onClick = {
            recovery = null
            if (viewModel.state.value.confirmationTarget == target && epoch == renderedEpoch && withdrawForGesture())
                viewModel.select(target, epoch, acknowledgeErasedWork = true)
        }, enabled = connected && !state.busy) { Text(stringResource(R.string.enterprise_protection_recovery_confirm)) } },
        dismissButton = { TextButton(onClick = { recovery = null }) { Text(stringResource(R.string.action_cancel)) } },
    ) }
    if (choosing && state.selected != null) ModalBottomSheet(
        onDismissRequest = { choosing = false },
        sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true),
    ) {
        Column(
            Modifier.fillMaxWidth().verticalScroll(rememberScrollState()).padding(16.dp),
            verticalArrangement = Arrangement.spacedBy(16.dp),
        ) {
            ContextChooser(state, connected, renderedEpoch, viewModel, personal, signIn, invitation, ::withdrawForGesture)
            TextButton(onClick = { choosing = false }, modifier = Modifier.fillMaxWidth()) {
                Text(stringResource(R.string.enterprise_context_close))
            }
        }
    }
}

@Composable
private fun ContextChooser(
    state: EnterpriseContextState,
    connected: Boolean,
    renderedEpoch: Long,
    viewModel: EnterpriseContextViewModel,
    personal: () -> Unit,
    onSignIn: () -> Unit,
    onInvitation: () -> Unit,
    beforeContextChange: () -> Boolean,
) {
    val waiting by viewModel.waiting.collectAsState()
    LaunchedEffect(renderedEpoch, state.contexts) { viewModel.readWaiting(renderedEpoch) }
    Column(Modifier.testTag("enterprise-context-chooser"), verticalArrangement = Arrangement.spacedBy(16.dp)) {
        Text(stringResource(R.string.enterprise_context_title), style = MaterialTheme.typography.titleLarge, modifier = Modifier.semantics { heading() })
        Text(stringResource(R.string.enterprise_context_intro))
        Button(onClick = personal, modifier = Modifier.fillMaxWidth().testTag("enterprise-context-personal")) {
            Text(stringResource(R.string.enterprise_context_personal))
        }
        ContextStatus(state, connected, catalog = true)
        if (!state.signedIn) Text(stringResource(R.string.enterprise_context_sign_in))
        else if (state.contexts.isEmpty() && state.suspended.isEmpty() && state.nextAfterOrganizationId == null && state.catalogConfirmed && !state.busy) Text(stringResource(R.string.enterprise_context_empty))
        for (context in state.contexts) ContextOption(
            context,
            connected && state.signedIn && !state.busy,
            onSelect = { if (beforeContextChange()) viewModel.select(context, renderedEpoch) },
            waiting = waiting.items[context.partition] ?: 0,
        )
        if (waiting.unchecked) Text(stringResource(R.string.enterprise_context_waiting_unchecked),
            modifier = Modifier.testTag("enterprise-context-waiting-unchecked").semantics { liveRegion = LiveRegionMode.Polite })
        state.suspended.forEach { SuspendedAccess(it) }
        Button(
            onClick = { if (beforeContextChange()) viewModel.refresh(renderedEpoch) },
            enabled = connected && state.signedIn && !state.busy,
            modifier = Modifier.fillMaxWidth().testTag("enterprise-context-refresh"),
        ) { Text(stringResource(R.string.enterprise_context_refresh)) }
        if (state.nextAfterOrganizationId != null) TextButton(
            onClick = { if (beforeContextChange()) viewModel.loadMore(renderedEpoch) },
            enabled = connected && state.signedIn && !state.busy,
            modifier = Modifier.fillMaxWidth().testTag("enterprise-context-next"),
        ) { Text(stringResource(R.string.enterprise_context_next)) }
        FreshContextSignIn(state, onSignIn)
        TextButton(onClick = onInvitation, enabled = !state.busy, modifier = Modifier.fillMaxWidth()) {
            Text(stringResource(R.string.enterprise_context_invitation))
        }
    }
}

@Composable
internal fun EnterpriseOrganizationHeader(selected: EnterpriseContextSummary) {
    Text(
        selected.organizationName,
        style = MaterialTheme.typography.titleMedium,
        maxLines = 2, overflow = TextOverflow.Ellipsis,
        modifier = Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 8.dp)
            .testTag("enterprise-context-header-name").semantics { heading() },
    )
    selected.status?.takeUnless { selected.offersNewWork }?.let { status ->
        Text(stringResource(status.title()), color = MaterialTheme.colorScheme.error,
            style = MaterialTheme.typography.labelLarge,
            modifier = Modifier.fillMaxWidth().padding(horizontal = 16.dp)
                .testTag("enterprise-context-notice").semantics { liveRegion = LiveRegionMode.Polite })
    }
}

@Composable
internal fun ContextOption(context: EnterpriseContextSummary, enabled: Boolean, waiting: Int = 0, onSelect: () -> Unit) {
    ContextCard {
        Text(context.organizationName, style = MaterialTheme.typography.titleMedium)
        // B-BR-EMP-785: read from this company's own store; a switch never moves or sends it.
        if (waiting > 0) Text(stringResource(R.string.enterprise_context_waiting, waiting), style = MaterialTheme.typography.labelLarge,
            modifier = Modifier.testTag("enterprise-context-waiting"))
        EnterpriseDataNotice(context.dataMode)
        context.status?.takeUnless { context.offersNewWork }?.let { status ->
            Text(stringResource(status.title()), style = MaterialTheme.typography.labelLarge)
            OrganizationNotice(status)
        }
        Button(
            onClick = onSelect,
            enabled = enabled,
            modifier = Modifier.fillMaxWidth().testTag("enterprise-context-option-${context.partition.organizationId}"),
        ) { Text(stringResource(R.string.enterprise_context_select, context.organizationName)) }
    }
}

/** B-BR-EMP-644: the company that suspended this access is named, and nothing here can open it. */
@Composable
internal fun SuspendedAccess(organizationName: String) {
    ContextCard {
        Column(Modifier.testTag("enterprise-context-suspended").semantics(mergeDescendants = true) {}) {
            Text(organizationName, style = MaterialTheme.typography.titleMedium)
            Text(stringResource(R.string.enterprise_context_access_suspended))
        }
    }
}

private fun EnterpriseOrganizationStatus.title() = when (state) {
    EnterpriseOrganizationState.SUSPENDED -> R.string.enterprise_context_suspended
    EnterpriseOrganizationState.ARCHIVED -> R.string.enterprise_context_archived
    EnterpriseOrganizationState.PENDING_SETUP -> R.string.enterprise_context_setup
    EnterpriseOrganizationState.ACTIVE -> R.string.enterprise_context_confirmed
}

internal fun EnterpriseSuspensionReason.label(): Int = when (this) {
    EnterpriseSuspensionReason.BILLING -> R.string.enterprise_context_reason_billing
    EnterpriseSuspensionReason.SECURITY -> R.string.enterprise_context_reason_security
    EnterpriseSuspensionReason.TERMS -> R.string.enterprise_context_reason_terms
    EnterpriseSuspensionReason.LEGAL -> R.string.enterprise_context_reason_legal
    EnterpriseSuspensionReason.OWNER_REQUEST -> R.string.enterprise_context_reason_owner
}

/** SCR-ORG-12. Keep the compact warning in the header and the details scrollable at large font scales. */
@Composable
private fun OrganizationNotice(status: EnterpriseOrganizationStatus) {
    val locale = LocalConfiguration.current.locales[0]
    val date = remember(locale, status.observedAt) {
        DateTimeFormatter.ofLocalizedDateTime(FormatStyle.SHORT).withLocale(locale).withZone(ZoneId.systemDefault())
            .format(status.observedAt)
    }
    status.reason?.let { Text(stringResource(it.label())) }
    if (status.state == EnterpriseOrganizationState.SUSPENDED) Text(stringResource(R.string.enterprise_context_finish))
    Text(stringResource(R.string.enterprise_context_pending_help))
    Text(stringResource(R.string.enterprise_context_checked, date), style = MaterialTheme.typography.bodySmall)
}

@Composable
private fun ContextStatus(state: EnterpriseContextState, connected: Boolean, catalog: Boolean = false) {
    if (!connected) {
        if (catalog && state.signedIn && state.selected == null) Text(
            stringResource(R.string.enterprise_context_reconnect),
            modifier = Modifier.testTag("enterprise-context-reconnect").semantics { liveRegion = LiveRegionMode.Polite },
        ) else Text(stringResource(R.string.enterprise_context_offline))
    }
    val unconfirmed = if (catalog) state.contexts.isNotEmpty() && !state.catalogConfirmed
        else state.selected != null && !state.selectionConfirmed
    if (unconfirmed) Text(
        stringResource(R.string.enterprise_context_unconfirmed),
        modifier = Modifier.testTag("enterprise-context-unconfirmed").semantics { liveRegion = LiveRegionMode.Polite },
    )
    else if (!catalog && state.selected != null && state.selectionConfirmed) Text(stringResource(R.string.enterprise_context_confirmed))
    if (state.busy) {
        CircularProgressIndicator()
        Text(stringResource(R.string.enterprise_context_busy), modifier = Modifier.semantics { liveRegion = LiveRegionMode.Polite })
    }
    // EMP-OFFL-011: an access-ended lock has its own message instead of the generic denial.
    state.error?.takeUnless { state.accessEndedLocked }?.let { error -> Text(
        stringResource(when (error) {
            EnterpriseAccessError.ACCESS_DENIED -> R.string.enterprise_context_denied
            EnterpriseAccessError.SIGN_IN_REQUIRED, EnterpriseAccessError.FRESH_AUTH_REQUIRED -> R.string.enterprise_invitation_fresh_required
            EnterpriseAccessError.STALE -> R.string.enterprise_context_unconfirmed
            EnterpriseAccessError.RATE_LIMITED -> R.string.enterprise_invitation_limited
            else -> R.string.enterprise_context_unavailable
        }),
        color = MaterialTheme.colorScheme.error,
        modifier = Modifier.semantics { liveRegion = LiveRegionMode.Polite },
    ) }
}

@Composable
private fun FreshContextSignIn(state: EnterpriseContextState, onSignIn: () -> Unit) {
    if (!state.signedIn || state.error in setOf(EnterpriseAccessError.SIGN_IN_REQUIRED, EnterpriseAccessError.FRESH_AUTH_REQUIRED)) Button(
        onClick = onSignIn,
        enabled = !state.busy,
        modifier = Modifier.fillMaxWidth().testTag("enterprise-context-sign-in"),
    ) { Text(stringResource(R.string.enterprise_invitation_sign_in)) }
}

@Composable
private fun ContextCard(content: @Composable () -> Unit) {
    val fill = MaterialTheme.colorScheme.surfaceContainerLow
    Card(
        modifier = Modifier.fillMaxWidth(),
        shape = AnpContainerDefaults.containerShape(),
        colors = CardDefaults.cardColors(containerColor = fill),
        border = AnpContainerDefaults.borderStroke(fill),
    ) {
        Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) { content() }
    }
}
