package com.anpfuel.app.settings

import androidx.compose.foundation.layout.*
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.ui.semantics.Role
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.graphics.luminance
import com.anpfuel.app.ui.components.WholeScreenWindow
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import androidx.hilt.navigation.compose.hiltViewModel
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.anpfuel.app.R
import com.anpfuel.app.ui.components.AnpTopAppBar
import com.anpfuel.app.ui.components.LocalBottomSafePadding
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.OutlinedButton
import com.anpfuel.app.ui.theme.AnpContainerDefaults
import com.anpfuel.domain.repository.TrainingConsentPurpose
import com.anpfuel.domain.repository.TrainingConsentReview

@Composable
fun TrainingConsentSettings(onSignIn:()->Unit,host:TrainingConsentHostViewModel=hiltViewModel(),vm:TrainingConsentViewModel=hiltViewModel()) {
    val state by host.state.collectAsStateWithLifecycle()
    val consent by vm.state.collectAsStateWithLifecycle()
    val preparedCaller by vm.preparedCaller.collectAsStateWithLifecycle()
    val lifecycle=LocalLifecycleOwner.current
    DisposableEffect(lifecycle,host) {
        val observer=LifecycleEventObserver { _,event -> if(event==Lifecycle.Event.ON_RESUME) host.refresh() }
        lifecycle.lifecycle.addObserver(observer)
        onDispose { lifecycle.lifecycle.removeObserver(observer) }
    }
    val caller=state.caller
    LaunchedEffect(state) { vm.prepare(caller?.accountId.orEmpty(),caller?.scope) }
    TrainingConsentContent(
        state,
        if (preparedCaller == caller) consent else TrainingConsentUiState.Loading,
        onDecision = { enabled, version, digest ->
            if (vm.preparedCaller.value == caller) vm.setEnabled(enabled, version, digest)
        },
        onRetry = vm::retry,
        onSignIn = onSignIn,
    )
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun TrainingConsentContent(
    state:ConsentHostState,
    consent:TrainingConsentUiState,
    onDecision:(Boolean,String,String)->Unit,
    onRetry:()->Unit,
    onSignIn:()->Unit,
) {
    val caller=state.caller
    val document=state.terms
    val ownerKey=caller?.scope?.let { it.origin+"|"+it.ownerScope }.orEmpty()
    var review by remember(ownerKey,document?.version,document?.digest,state.loaded) {
        mutableStateOf(TrainingConsentReview(ownerKey,document?.version.orEmpty(),document?.digest.orEmpty()))
    }
    var reader by remember(ownerKey,document?.digest,state.loaded) { mutableStateOf(false) }
    // The modal box starts unticked every time the complete document is opened.
    var modalChecked by remember(reader) { mutableStateOf(false) }
    val busy=consent is TrainingConsentUiState.Updating || consent is TrainingConsentUiState.Loading
    val content = consent as? TrainingConsentUiState.Content
    val currentGrant = document != null && content?.granted == true && !content.needsRegrant &&
        content.purpose == TrainingConsentPurpose.OCR_EVALUATION &&
        content.termsVersion == document.version && content.termsDigest == document.digest
    val canGrant = caller != null && !currentGrant
    val containerColor = MaterialTheme.colorScheme.surfaceContainerHighest
    Card(
        Modifier.fillMaxWidth(),
        colors = CardDefaults.cardColors(containerColor = containerColor),
        border = AnpContainerDefaults.borderStroke(containerColor),
    ) {
        Column(Modifier.padding(16.dp),verticalArrangement=Arrangement.spacedBy(12.dp)) {
            Text(stringResource(R.string.privacy_training_heading),style=MaterialTheme.typography.titleMedium,modifier=Modifier.semantics {heading()})
            Text(stringResource(R.string.privacy_ocr_evaluation_body))
            Text(stringResource(R.string.privacy_training_optional))
            if(document!=null) {
                Text(stringResource(R.string.privacy_terms_language))
                OutlinedButton(onClick={reader=true},shape=RoundedCornerShape(12.dp),modifier=Modifier.fillMaxWidth()) {Text(stringResource(R.string.privacy_read_terms))}
                Text(document.version,style=MaterialTheme.typography.bodySmall)
            } else if(state.loaded) Text(stringResource(R.string.privacy_terms_unavailable))
            if(!state.loaded) CircularProgressIndicator()
            else if(caller==null) OutlinedButton(onClick=onSignIn, modifier=Modifier.fillMaxWidth()) {
                Text(stringResource(R.string.privacy_sign_in))
            }
            else {
                Text(stringResource(when {
                    consent is TrainingConsentUiState.Pending || content?.pendingRevocation==true -> R.string.privacy_revocation_pending
                    consent is TrainingConsentUiState.Offline -> R.string.privacy_offline
                    consent is TrainingConsentUiState.Rejected -> R.string.privacy_request_failed
                    currentGrant -> R.string.privacy_preference_received
                    else -> R.string.privacy_preference_off
                }))
                if(currentGrant && content!=null) {
                    val version=content.termsVersion
                    val decided=content.decidedAt?.let(::consentDecisionText)
                    if(version!=null && decided!=null) Text(stringResource(R.string.privacy_recorded_details,version,decided),style=MaterialTheme.typography.bodySmall)
                }
                if(content?.needsRegrant==true || (content?.granted==true && !currentGrant)) Text(stringResource(R.string.training_consent_regrant))
                if(document!=null && canGrant) {
                    Row(
                        // A tap is never a no-op: before the complete document was displayed it opens the modal.
                        Modifier.fillMaxWidth().toggleable(value=review.checked,enabled=!busy,role=Role.Checkbox,onValueChange={ if(review.read) review=review.check(it) else reader=true }),
                        verticalAlignment=Alignment.Top,
                        horizontalArrangement=Arrangement.spacedBy(12.dp),
                    ) {
                        Checkbox(checked=review.checked,onCheckedChange=null,enabled=!busy,modifier=Modifier.padding(top=2.dp))
                        Text(stringResource(R.string.privacy_consent_check),style=MaterialTheme.typography.bodyMedium,modifier=Modifier.weight(1f))
                    }
                    Button(onClick={ if(review.canConfirm) { onDecision(true,review.version,review.digest);review=review.copy(checked=false) } },enabled=review.canConfirm && !busy,shape=RoundedCornerShape(12.dp),modifier=Modifier.fillMaxWidth()) {
                        Text(stringResource(R.string.privacy_confirm_preference))
                    }
                }
                // OFF remains available without review, connectivity, terms, or a completed ON request.
                OutlinedButton(onClick={review=review.copy(checked=false);onDecision(false,"","")},shape=RoundedCornerShape(12.dp),modifier=Modifier.fillMaxWidth()) {
                    Text(stringResource(R.string.privacy_revoke_delete))
                }
                Text(stringResource(R.string.privacy_deletion_receipt_note),style=MaterialTheme.typography.bodySmall)
                if (consent is TrainingConsentUiState.Offline || consent is TrainingConsentUiState.Pending ||
                    consent is TrainingConsentUiState.Rejected) {
                    OutlinedButton(onClick=onRetry,modifier=Modifier.fillMaxWidth()) {Text(stringResource(R.string.action_retry))}
                }
            }
        }
    }
    if(reader && document!=null) {
        // Give Compose one full-window coordinate space for the document and actions.
        // A floating window can start below the cutout yet measure to the screen height.
        Dialog(
            onDismissRequest = { reader = false },
            properties = DialogProperties(usePlatformDefaultWidth = false, decorFitsSystemWindows = false),
        ) {
            WholeScreenWindow(darkIcons = MaterialTheme.colorScheme.surface.luminance() > .5f)
            Surface(Modifier.fillMaxSize()) {
                // Back the framework bottom value with the shell-provided
                // safe padding: dialog windows on some devices report a
                // partial bottom inset while the main window reports the
                // full navigation height. maxOf keeps a single pass on
                // devices where both agree.
                val frameworkBottom = WindowInsets.safeDrawing
                    .asPaddingValues()
                    .calculateBottomPadding()
                val shellBottom = LocalBottomSafePadding.current
                Column(
                    Modifier
                        .fillMaxSize()
                        .windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Top + WindowInsetsSides.Horizontal))
                        .padding(bottom = 32.dp + maxOf(frameworkBottom, shellBottom)),
                ) {
                    AnpTopAppBar(
                        title = { Text(stringResource(R.string.privacy_read_terms)) },
                        onNavigateUp = { reader = false },
                        applyStatusBarInsets = false,
                    )
                    BoxWithConstraints(Modifier.weight(1f).fillMaxWidth()) {
                        val actionsHeight = maxHeight * .55f
                        Column(Modifier.fillMaxSize()) {
                            Column(Modifier.weight(1f).verticalScroll(rememberScrollState()).padding(horizontal = 20.dp, vertical = 12.dp),verticalArrangement=Arrangement.spacedBy(16.dp)) {
                                SelectionContainer {Text(document.text)}
                                Text(stringResource(R.string.privacy_digest,document.digest),style=MaterialTheme.typography.bodySmall)
                            }
                            Column(
                                Modifier.fillMaxWidth()
                                    .heightIn(max = actionsHeight)
                                    .verticalScroll(rememberScrollState()),
                            ) {
                                // B-BR-CS06: the complete document and the unticked box share this modal.
                                if (canGrant) {
                                    Text(
                                        stringResource(R.string.privacy_modal_hint),
                                        style = MaterialTheme.typography.bodySmall,
                                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                                        modifier = Modifier.padding(horizontal = 20.dp, vertical = 4.dp),
                                    )
                                    Row(
                                        Modifier
                                            .fillMaxWidth()
                                            .toggleable(value = modalChecked, enabled = !busy, role = Role.Checkbox, onValueChange = { modalChecked = it })
                                            .padding(horizontal = 20.dp, vertical = 8.dp),
                                        verticalAlignment = Alignment.Top,
                                        horizontalArrangement = Arrangement.spacedBy(12.dp),
                                    ) {
                                        Checkbox(checked = modalChecked, onCheckedChange = null, enabled = !busy, modifier = Modifier.padding(top = 2.dp))
                                        Text(stringResource(R.string.privacy_consent_check), style = MaterialTheme.typography.bodyMedium, modifier = Modifier.weight(1f))
                                    }
                                    Button(
                                        onClick = {
                                            val accepted = review.finishReading().check(modalChecked)
                                            if (accepted.canConfirm) onDecision(true, accepted.version, accepted.digest)
                                            review = accepted.copy(checked = false)
                                            reader = false
                                        },
                                        enabled = modalChecked && !busy,
                                        modifier = Modifier
                                            .fillMaxWidth()
                                            .padding(horizontal = 20.dp),
                                    ) {
                                        Text(stringResource(R.string.privacy_accept_record))
                                    }
                                }
                                OutlinedButton(
                                    onClick = { review = review.finishReading(); reader = false },
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .padding(horizontal = 20.dp),
                                ) {
                                    Text(stringResource(R.string.privacy_finish_reading))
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
 * Rights contact card (B-BR-CS06): access, correction, revocation or
 * erasure without accepting training. Account-container standard
 * (rounded 24 dp, low container, 24 dp padding), same formatting as
 * the guarantees card; shown right below it on the Privacy screen.
 */
@Composable
fun TrainingConsentRightsCard(modifier: Modifier = Modifier) {
    val containerColor = MaterialTheme.colorScheme.surfaceContainerLow
    Card(
        modifier = modifier.fillMaxWidth(),
        shape = CardDefaults.shape,
        colors = CardDefaults.cardColors(
            containerColor = containerColor,
        ),
        border = AnpContainerDefaults.borderStroke(containerColor),
    ) {
        Column(
            modifier = Modifier.padding(24.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Text(
                text = stringResource(R.string.privacy_rights_heading),
                style = MaterialTheme.typography.titleLarge,
                modifier = Modifier.semantics { heading() },
            )
            SelectionContainer {
                Text(
                    text = stringResource(R.string.privacy_rights_body),
                    style = MaterialTheme.typography.bodyMedium,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
        }
    }
}

/** Server decision instant (RFC 3339) in the device locale and zone; null when it cannot be read. */
internal fun consentDecisionText(decidedAt:String,zone:java.time.ZoneId=java.time.ZoneId.systemDefault()):String? = runCatching {
    java.time.format.DateTimeFormatter.ofLocalizedDateTime(java.time.format.FormatStyle.MEDIUM,java.time.format.FormatStyle.SHORT)
        .format(java.time.OffsetDateTime.parse(decidedAt).atZoneSameInstant(zone))
}.getOrNull()
