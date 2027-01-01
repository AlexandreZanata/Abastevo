package com.anpfuel.app.ui.auth

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Image
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Email
import androidx.compose.material.icons.outlined.Key
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.Font
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.hilt.navigation.compose.hiltViewModel
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LifecycleEventEffect
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.anpfuel.app.BuildConfig
import com.anpfuel.app.R
import com.anpfuel.app.ui.account.AccountStatusCard
import com.anpfuel.app.ui.account.SignedInAccountContent
import com.anpfuel.app.ui.accessibility.liveRegionSemantics
import com.anpfuel.app.ui.components.AnpScaffold
import com.anpfuel.app.ui.components.AnpTopAppBar
import com.anpfuel.app.ui.components.SkeletonCard
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.OutlinedButton
import com.anpfuel.app.ui.designsystem.TextButton
import com.anpfuel.app.ui.theme.AnpContainerDefaults
import com.anpfuel.application.portable.AuthFlow
import com.anpfuel.application.portable.GoogleSignInGateway
import com.anpfuel.domain.portable.PortableAuth

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun AuthRoute(
    onNavigateBack: () -> Unit,
    modifier: Modifier = Modifier,
    viewModel: AuthViewModel = hiltViewModel(),
    requireFreshProof: Boolean = false,
    googleEnabled: Boolean = BuildConfig.GOOGLE_SERVER_CLIENT_ID.isNotBlank(),
    googleGateway: GoogleSignInGateway? = null,
) {
    val state by viewModel.uiState.collectAsStateWithLifecycle()
    LaunchedEffect(viewModel, requireFreshProof) {
        if (requireFreshProof) viewModel.beginReauthentication()
    }
    LaunchedEffect(viewModel) {
        viewModel.navigation.collect { onNavigateBack() }
    }
    LifecycleEventEffect(Lifecycle.Event.ON_RESUME) {
        if (!requireFreshProof) viewModel.refreshAccount()
    }
    LaunchedEffect(state.step, state.profile) {
        if (!requireFreshProof) viewModel.resumePublicNameConfirmation()
    }
    val step = state.formStep
    val canReturnToEntry = !requireFreshProof && step in setOf(
        AuthStep.SIGNUP_FORM, AuthStep.RECOVERY_FORM, AuthStep.KEY_ENTRY, AuthStep.CODE_SENT,
    ) && state.purpose != PortableAuth.CodePurpose.ATTACH
    val canCancelEdit = !requireFreshProof && state.editingProfile && step != AuthStep.CONFIRM_NAME
    val onBack = when {
        canReturnToEntry -> viewModel::onBackToEntry
        canCancelEdit -> viewModel::onCancelProfileEdit
        else -> onNavigateBack
    }
    BackHandler(enabled = canReturnToEntry || canCancelEdit, onBack = onBack)
    SecureAccountWindow()
    AnpScaffold(
        modifier = modifier.fillMaxSize(),
        containerColor = MaterialTheme.colorScheme.background,
        topBar = {
            AnpTopAppBar(title = { Text(stringResource(R.string.auth_title)) }, onNavigateUp = onBack)
        },
    ) { padding ->
        Column(
            modifier = Modifier.fillMaxSize().padding(padding).imePadding()
                .verticalScroll(key(step) { rememberScrollState() })
                .padding(horizontal = 16.dp, vertical = 12.dp),
            verticalArrangement = Arrangement.spacedBy(16.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
        ) {
            when (step) {
                AuthStep.CHECKING -> SkeletonCard(height = 180.dp)
                AuthStep.KEY_ISSUED -> {
                    val recovered = state.purpose == PortableAuth.CodePurpose.RECOVERY
                    AccountStatusCard(
                        title = stringResource(if (recovered) R.string.auth_new_key_title else R.string.auth_key_issued_title),
                        subtitle = stringResource(
                            when {
                                recovered -> R.string.auth_new_key_copy
                                state.issuedKeyCanBeRecovered -> R.string.auth_key_issued_warning
                                else -> R.string.auth_legacy_key_issued_warning
                            },
                        ),
                    )
                    AccountKeyCard(AuthFlow.KeyBackup(state.issuedUsername, state.issuedKey))
                    Button(onClick = viewModel::onLoginWithKey, modifier = Modifier.fillMaxWidth()) {
                        Text(stringResource(R.string.auth_saved_enter))
                    }
                    AuthError(state, viewModel::onDismissError)
                }
                AuthStep.AUTHENTICATED, AuthStep.OFFLINE_ACCOUNT -> {
                    SignedInAccountContent(
                        state = state,
                        viewModel = viewModel,
                        onDelete = { viewModel.onDeletionAsked(state.accountId) },
                        googleEnabled = googleEnabled,
                    )
                    Button(onClick = onNavigateBack, modifier = Modifier.fillMaxWidth()) {
                        Text(stringResource(R.string.auth_continue))
                    }
                }
                else -> {
                    AccountAuthForm(
                        state = state,
                        viewModel = viewModel,
                        onBack = onBack,
                        googleEnabled = googleEnabled,
                        googleGateway = googleGateway,
                    )
                }
            }
        }
    }
}

internal val AuthUiState.formStep: AuthStep
    get() = if (step == AuthStep.BUSY) busyOrigin else step

internal val AuthUiState.editingProfile: Boolean
    get() = formStep in setOf(
        AuthStep.CONFIRM_NAME, AuthStep.EDIT_NAME, AuthStep.ATTACH_EMAIL,
        AuthStep.REAUTHENTICATION, AuthStep.LINK_GOOGLE,
    ) || (formStep == AuthStep.CODE_SENT && purpose == PortableAuth.CodePurpose.ATTACH)

@Composable
internal fun AccountAuthForm(
    state: AuthUiState,
    viewModel: AuthViewModel,
    onBack: () -> Unit,
    googleEnabled: Boolean = BuildConfig.GOOGLE_SERVER_CLIENT_ID.isNotBlank(),
    googleGateway: GoogleSignInGateway? = null,
) {
    val context = LocalContext.current
    val gateway = googleGateway ?: remember(context) { CredentialManagerGoogleSignIn(context) }
    val locale = LocalConfiguration.current.locales[0].toLanguageTag()
    val busy = state.step == AuthStep.BUSY
    val step = state.formStep
    val fill = MaterialTheme.colorScheme.surfaceContainerLow
    val focusManager = LocalFocusManager.current
    val onGoogle = {
        focusManager.clearFocus()
        viewModel.onGoogle(gateway)
    }
    val showGoogleChoice = googleEnabled && (step == AuthStep.ENTRY || step == AuthStep.SIGNUP_FORM)
    val googleError = showGoogleChoice && state.error in setOf(
        AuthUiError.ProviderEmailInUse, AuthUiError.GoogleUnavailable, AuthUiError.GoogleNoAccount, AuthUiError.ProviderDenied,
    )
    val errorField = state.error?.fieldAt(step)
    fun errorAt(field: AuthField): AuthUiError? = state.error.takeIf { errorField == field }
    Card(
        modifier = Modifier.widthIn(max = 520.dp).fillMaxWidth(),
        shape = AnpContainerDefaults.containerShape(),
        colors = CardDefaults.cardColors(containerColor = fill),
        border = AnpContainerDefaults.borderStroke(fill),
    ) {
        Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            if (step == AuthStep.ENTRY || step == AuthStep.SIGNUP_FORM) {
                AccountAccessHeading(signup = step == AuthStep.SIGNUP_FORM)
            }
            if (showGoogleChoice) {
                GoogleSignInButton(enabled = !busy, onClick = onGoogle)
                if (googleError) AuthError(state, viewModel::onDismissError)
                if (step == AuthStep.SIGNUP_FORM) {
                    if (!googleError) AuthHint(R.string.auth_google_existing_key_hint)
                    HorizontalDivider()
                }
            }
            when (step) {
                AuthStep.ENTRY -> {
                    Button(viewModel::beginSignUp, Modifier.fillMaxWidth(), enabled = !busy) {
                        AccessActionLabel(Icons.Outlined.Email, R.string.auth_create_with_email)
                    }
                    HorizontalDivider(Modifier.padding(vertical = 4.dp))
                    if (showGoogleChoice && !googleError) AuthHint(R.string.auth_google_existing_key_hint)
                    OutlinedButton(viewModel::onGoToKeyEntry, Modifier.fillMaxWidth(), enabled = !busy) {
                        AccessActionLabel(Icons.Outlined.Key, R.string.auth_key_login)
                    }
                    RecoverKeyButton(enabled = !busy, onClick = viewModel::beginRecovery)
                }
                AuthStep.SIGNUP_FORM, AuthStep.RECOVERY_FORM, AuthStep.ATTACH_EMAIL -> {
                    val signup = step == AuthStep.SIGNUP_FORM
                    if (signup) {
                        if (showGoogleChoice) {
                            Text(
                                text = stringResource(R.string.auth_signup_with_email),
                                style = MaterialTheme.typography.titleMedium,
                                modifier = Modifier.semantics { heading() },
                            )
                        }
                        PublicNameField(state.name, viewModel::onNameChange, !busy, errorAt(AuthField.NAME), imeAction = ImeAction.Next)
                    } else {
                        AuthHeading(if (step == AuthStep.ATTACH_EMAIL) R.string.auth_recovery_email_title else R.string.auth_lost_key)
                        if (step == AuthStep.RECOVERY_FORM) AuthHint(R.string.auth_recovery_address_hint)
                    }
                    val canSend = !busy && state.email.isNotBlank() && (!signup || state.name.isNotBlank())
                    val sendCode = {
                        focusManager.clearFocus()
                        viewModel.onRequestCode(locale)
                    }
                    OutlinedTextField(
                        value = state.email,
                        onValueChange = viewModel::onEmailChange,
                        label = { Text(stringResource(R.string.auth_email_label)) },
                        isError = errorAt(AuthField.EMAIL) != null,
                        supportingText = fieldMessage(
                            errorAt(AuthField.EMAIL),
                            R.string.auth_email_helper.takeIf { signup || step == AuthStep.ATTACH_EMAIL },
                        ),
                        singleLine = true,
                        keyboardOptions = KeyboardOptions(
                            keyboardType = KeyboardType.Email,
                            autoCorrectEnabled = false,
                            imeAction = ImeAction.Done,
                        ),
                        keyboardActions = KeyboardActions(onDone = { if (canSend) sendCode() }),
                        enabled = !busy,
                        modifier = Modifier.fillMaxWidth(),
                    )
                    Button(
                        onClick = sendCode,
                        modifier = Modifier.fillMaxWidth(),
                        enabled = canSend,
                    ) { Text(stringResource(R.string.auth_send_code)) }
                }
                AuthStep.CODE_SENT -> {
                    AuthHeading(R.string.auth_email_verification_title)
                    Text(
                        text = stringResource(R.string.auth_code_destination, state.email.trim()),
                        style = MaterialTheme.typography.bodyMedium,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                    if (state.purpose == PortableAuth.CodePurpose.RECOVERY) {
                        AuthHint(R.string.auth_recovery_warning)
                    }
                    val canVerify = !busy && PortableAuth.isCodeShape(state.code)
                    val verify = {
                        focusManager.clearFocus()
                        viewModel.onConsumeCode()
                    }
                    OutlinedTextField(
                        value = state.code,
                        onValueChange = viewModel::onCodeChange,
                        label = { Text(stringResource(R.string.auth_code_label)) },
                        isError = errorAt(AuthField.CODE) != null,
                        supportingText = fieldMessage(errorAt(AuthField.CODE), null),
                        singleLine = true,
                        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number, imeAction = ImeAction.Done),
                        keyboardActions = KeyboardActions(onDone = { if (canVerify) verify() }),
                        enabled = !busy,
                        modifier = Modifier.fillMaxWidth(),
                    )
                    Button(
                        onClick = verify,
                        modifier = Modifier.fillMaxWidth(),
                        enabled = canVerify,
                    ) { Text(stringResource(R.string.auth_verify_code)) }
                    AuthHint(R.string.auth_code_help)
                    OutlinedButton(
                        onClick = { viewModel.onRequestCode(locale) },
                        modifier = Modifier.fillMaxWidth(),
                        enabled = !busy && state.resendSeconds == 0,
                    ) {
                        Text(
                            if (state.resendSeconds == 0) stringResource(R.string.auth_resend_code)
                            else stringResource(R.string.auth_resend_after, state.resendSeconds),
                        )
                    }
                    OutlinedButton(onClick = viewModel::onChangeCodeEmail, modifier = Modifier.fillMaxWidth(), enabled = !busy) {
                        Text(stringResource(R.string.auth_change_email))
                    }
                }
                AuthStep.KEY_ENTRY, AuthStep.REAUTHENTICATION -> {
                    val reauth = step == AuthStep.REAUTHENTICATION
                    AuthHeading(if (reauth) R.string.auth_reauthenticate_title else R.string.auth_login_heading)
                    if (!reauth) AuthHint(R.string.auth_key_login_copy)
                    if (!reauth || state.profile?.hasAccountKey != false) {
                        OutlinedTextField(
                            value = state.accountKey,
                            onValueChange = viewModel::onKeyChange,
                            label = { Text(stringResource(R.string.auth_key_label)) },
                            isError = errorAt(AuthField.KEY) != null,
                            supportingText = fieldMessage(errorAt(AuthField.KEY), null),
                            singleLine = true,
                            visualTransformation = PasswordVisualTransformation(),
                            keyboardOptions = KeyboardOptions(
                                keyboardType = KeyboardType.Password,
                                autoCorrectEnabled = false,
                                imeAction = ImeAction.Done,
                            ),
                            keyboardActions = KeyboardActions(onDone = {
                                if (!busy && state.accountKey.isNotBlank()) viewModel.onLoginWithKey()
                            }),
                            enabled = !busy,
                            modifier = Modifier.fillMaxWidth().testTag("account-key-entry"),
                        )
                        Button(
                            onClick = viewModel::onLoginWithKey,
                            modifier = Modifier.fillMaxWidth().testTag("account-key-submit"),
                            enabled = !busy && state.accountKey.isNotBlank(),
                        ) { Text(stringResource(R.string.auth_key_login)) }
                    }
                    if (!reauth) RecoverKeyButton(enabled = !busy, onClick = viewModel::beginRecovery)
                    if (reauth && googleEnabled && state.canReauthenticateWithGoogle) {
                        GoogleSignInButton(enabled = !busy, onClick = onGoogle)
                    }
                    if (reauth && !googleEnabled && state.canReauthenticateWithGoogle && state.profile?.hasAccountKey == false) {
                        AuthHint(R.string.auth_google_proof_unavailable)
                    }
                }
                AuthStep.CONFIRM_NAME, AuthStep.EDIT_NAME -> {
                    AuthHeading(if (step == AuthStep.CONFIRM_NAME) R.string.auth_confirm_public_name else R.string.auth_edit_name)
                    PublicNameField(state.name, viewModel::onNameChange, !busy, errorAt(AuthField.NAME))
                    Button(
                        onClick = viewModel::onSaveName,
                        modifier = Modifier.fillMaxWidth(),
                        enabled = !busy && state.name.isNotBlank(),
                    ) { Text(stringResource(R.string.auth_save_name)) }
                }
                AuthStep.LINK_GOOGLE -> {
                    AuthHeading(R.string.auth_google)
                    if (googleEnabled) GoogleSignInButton(enabled = !busy, onClick = onGoogle)
                }
                else -> Unit
            }
            if (!googleError && errorField == null) AuthError(state, viewModel::onDismissError)
            if (busy) {
                LinearProgressIndicator(modifier = Modifier.fillMaxWidth())
                Text(
                    text = stringResource(R.string.auth_working),
                    style = MaterialTheme.typography.bodyMedium,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    modifier = Modifier.liveRegionSemantics(),
                )
            }
            if (!busy && step != AuthStep.ENTRY && step != AuthStep.CONFIRM_NAME) {
                OutlinedButton(onClick = onBack, modifier = Modifier.fillMaxWidth()) { Text(stringResource(R.string.action_back)) }
            }
        }
    }
}

@Composable
private fun AuthHeading(resource: Int) {
    Text(
        stringResource(resource),
        style = MaterialTheme.typography.headlineSmall,
        modifier = Modifier.semantics { heading() },
    )
}

@Composable
private fun AuthHint(resource: Int) {
    Text(
        text = stringResource(resource),
        style = MaterialTheme.typography.bodyMedium,
        color = MaterialTheme.colorScheme.onSurfaceVariant,
    )
}

@Composable
private fun PublicNameField(
    name: String,
    onChange: (String) -> Unit,
    enabled: Boolean,
    error: AuthUiError?,
    imeAction: ImeAction = ImeAction.Default,
) {
    OutlinedTextField(
        value = name,
        onValueChange = onChange,
        label = { Text(stringResource(R.string.auth_public_name)) },
        isError = error != null,
        supportingText = fieldMessage(error, R.string.auth_name_helper),
        keyboardOptions = KeyboardOptions(imeAction = imeAction),
        singleLine = true,
        enabled = enabled,
        modifier = Modifier.fillMaxWidth(),
    )
}

@Composable
private fun GoogleSignInButton(enabled: Boolean, onClick: () -> Unit) {
    Button(
        onClick = onClick,
        modifier = Modifier.fillMaxWidth(),
        enabled = enabled,
        colors = ButtonDefaults.buttonColors(containerColor = Color.White, contentColor = Color(0xFF1F1F1F)),
        border = BorderStroke(1.dp, Color(0xFF747775)),
        elevation = null,
        contentPadding = PaddingValues(horizontal = 12.dp, vertical = 10.dp),
    ) {
        Image(
            painterResource(R.drawable.google_sign_in_g),
            contentDescription = null,
            modifier = Modifier.size(20.dp),
        )
        Text(
            text = stringResource(R.string.auth_continue_google),
            fontFamily = FontFamily(
                Font(
                    R.font.google_sans,
                    weight = FontWeight.Medium,
                ),
            ),
            fontWeight = FontWeight.Medium,
            fontSize = 14.sp,
            lineHeight = 20.sp,
            textAlign = TextAlign.Center,
            modifier = Modifier.padding(start = 10.dp),
        )
    }
}

@Composable
private fun authErrorText(error: AuthUiError): String = when (error) {
    AuthUiError.InvalidInput -> stringResource(R.string.auth_error_input)
    AuthUiError.WrongCode -> stringResource(R.string.auth_error_code)
    AuthUiError.MailDeliveryUnavailable -> stringResource(R.string.auth_error_mail_delivery)
    AuthUiError.CodeCooldown -> stringResource(R.string.auth_error_code_cooldown)
    AuthUiError.WrongKey -> stringResource(R.string.auth_error_key)
    AuthUiError.ExpiredCode -> stringResource(R.string.auth_error_expired)
    AuthUiError.LockedCode -> stringResource(R.string.auth_error_locked)
    AuthUiError.SessionExpired -> stringResource(R.string.auth_error_session)
    AuthUiError.Suspended -> stringResource(R.string.auth_error_suspended)
    AuthUiError.Deleted -> stringResource(R.string.auth_error_deleted)
    AuthUiError.RevendasRenewal -> stringResource(R.string.auth_error_revendas_renewal)
    AuthUiError.PautaRenewal -> stringResource(R.string.auth_error_pauta_renewal)
    AuthUiError.Offline -> stringResource(R.string.auth_error_offline)
    AuthUiError.ProviderDenied -> stringResource(R.string.auth_error_provider)
    AuthUiError.SecureStorage -> stringResource(R.string.auth_error_secure_storage)
    AuthUiError.Unknown -> stringResource(R.string.auth_error_unknown)
    AuthUiError.InvalidName -> stringResource(R.string.auth_error_public_name)
    AuthUiError.AddressLinked -> stringResource(R.string.auth_error_address_linked)
    AuthUiError.RecoveryNoAccount -> stringResource(R.string.auth_error_recovery_no_account)
    AuthUiError.ProviderEmailInUse -> stringResource(R.string.auth_error_provider_email_in_use)
    AuthUiError.ReauthenticationRequired -> stringResource(R.string.auth_error_fresh_login)
    AuthUiError.EmailLoginRetired -> stringResource(R.string.auth_error_email_login_retired)
    AuthUiError.GoogleUnavailable -> stringResource(R.string.auth_error_google_unavailable)
    AuthUiError.GoogleNoAccount -> stringResource(R.string.auth_error_google_no_account)
    AuthUiError.InvalidEmail -> stringResource(R.string.auth_error_email)
    AuthUiError.InvalidKeyFormat -> stringResource(R.string.auth_error_key_format)
    AuthUiError.UsedCode -> stringResource(R.string.auth_error_code_used)
    is AuthUiError.TooManyRequests -> error.minutes?.let { stringResource(R.string.auth_error_too_many_minutes, it) }
        ?: stringResource(R.string.auth_error_too_many)
    AuthUiError.SignupsFull -> stringResource(R.string.auth_error_signups_full)
    AuthUiError.DeviceLimit -> stringResource(R.string.auth_error_device_limit)
    AuthUiError.ServerUnavailable -> stringResource(R.string.auth_error_server)
    AuthUiError.LastOwner -> stringResource(R.string.auth_error_last_owner)
    AuthUiError.OtherAccount -> stringResource(R.string.auth_error_other_account)
}

/** What sits under a field: its error, or the help text when there is none. */
private fun fieldMessage(error: AuthUiError?, helper: Int?): (@Composable () -> Unit)? = when {
    error != null -> { { Text(authErrorText(error), modifier = Modifier.liveRegionSemantics()) } }
    helper != null -> { { Text(stringResource(helper)) } }
    else -> null
}

@Composable
internal fun AuthError(state: AuthUiState, onDismiss: () -> Unit) {
    state.error?.let { error ->
        Text(
            text = authErrorText(error),
            color = MaterialTheme.colorScheme.error,
            style = MaterialTheme.typography.bodyMedium,
            modifier = Modifier.liveRegionSemantics(),
        )
        OutlinedButton(onClick = onDismiss, modifier = Modifier.fillMaxWidth()) {
            Text(stringResource(R.string.action_dismiss))
        }
    }
}

@Composable
internal fun ConfirmAccountDeletion(
    coins: Boolean,
    onDismiss: () -> Unit,
    onConfirm: () -> Unit,
    preview: AuthViewModel.DeletionPreviewState = AuthViewModel.DeletionPreviewState.Ready(emptyList()),
    onRetryPreview: () -> Unit = {},
) {
    val canConfirm = preview is AuthViewModel.DeletionPreviewState.Ready && !preview.hasLastOwner
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(stringResource(R.string.auth_delete_title)) },
        text = {
            Column(
                modifier = Modifier.verticalScroll(rememberScrollState()),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                val copy = listOfNotNull(R.string.auth_delete_copy, R.string.coins_delete_note.takeIf { coins }).map { stringResource(it) }.joinToString(" ")
                // The store goes on charging after the account ends (B-BR-STORE-09).
                Text(copy + "\n\n" + stringResource(R.string.auth_delete_subscription_note))
                when (preview) {
                    AuthViewModel.DeletionPreviewState.Loading -> {
                        Text(
                            stringResource(R.string.auth_delete_preview_loading),
                            style = MaterialTheme.typography.bodySmall,
                        )
                    }
                    is AuthViewModel.DeletionPreviewState.Failed -> {
                        Text(
                            stringResource(R.string.auth_delete_preview_error),
                            color = MaterialTheme.colorScheme.error,
                            style = MaterialTheme.typography.bodySmall,
                        )
                        OutlinedButton(onClick = onRetryPreview) {
                            Text(stringResource(R.string.auth_delete_preview_retry))
                        }
                    }
                    is AuthViewModel.DeletionPreviewState.Ready -> {
                        if (preview.organizations.isNotEmpty()) {
                            Text(
                                stringResource(R.string.auth_delete_orgs_title),
                                style = MaterialTheme.typography.titleSmall,
                            )
                            val employeeLabel = stringResource(R.string.auth_delete_retains_employee)
                            val businessLabel = stringResource(R.string.auth_delete_retains_business)
                            preview.organizations.forEach { org ->
                                val retains = org.retains.joinToString(", ") { category ->
                                    when (category) {
                                        "EMPLOYEE_RECORD" -> employeeLabel
                                        "BUSINESS_RECORDS" -> businessLabel
                                        else -> category
                                    }
                                }
                                val displayName = org.name.ifBlank { org.organizationId }
                                Text(
                                    text = if (org.lastOwner) {
                                        stringResource(R.string.auth_delete_org_last_owner_item, displayName, retains)
                                    } else {
                                        stringResource(R.string.auth_delete_org_item, displayName, retains)
                                    },
                                    color = if (org.lastOwner) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurfaceVariant,
                                    style = MaterialTheme.typography.bodySmall,
                                )
                            }
                            if (preview.hasLastOwner) {
                                Text(
                                    stringResource(R.string.auth_delete_last_owner_blocked),
                                    color = MaterialTheme.colorScheme.error,
                                    style = MaterialTheme.typography.bodySmall,
                                )
                            }
                        }
                    }
                }
            }
        },
        confirmButton = {
            Button(onClick = onConfirm, enabled = canConfirm) {
                Text(stringResource(R.string.auth_delete_confirm))
            }
        },
        dismissButton = {
            OutlinedButton(onClick = onDismiss) {
                Text(stringResource(R.string.action_back))
            }
        },
    )
}
