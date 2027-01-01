package com.anpfuel.app.ui.account

import android.content.ActivityNotFoundException
import android.content.ContentResolver
import android.provider.DocumentsContract
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.DeleteOutline
import androidx.compose.material.icons.filled.Logout
import androidx.compose.material.icons.filled.PersonOutline
import androidx.compose.material.icons.outlined.Block
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import androidx.hilt.navigation.compose.hiltViewModel
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LifecycleEventEffect
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.anpfuel.app.BuildConfig
import com.anpfuel.app.R
import com.anpfuel.app.ui.community.CommunityDriversDialog
import com.anpfuel.app.ui.auth.AccountAuthForm
import com.anpfuel.app.ui.auth.AccountKeyCard
import com.anpfuel.app.ui.auth.AuthError
import com.anpfuel.app.ui.auth.AuthStep
import com.anpfuel.app.ui.auth.AuthUiState
import com.anpfuel.app.ui.auth.AuthViewModel
import com.anpfuel.app.ui.auth.ConfirmAccountDeletion
import com.anpfuel.app.ui.auth.SecureAccountWindow
import com.anpfuel.app.ui.auth.SignOutDialog
import com.anpfuel.app.ui.auth.editingProfile
import com.anpfuel.app.ui.auth.formStep
import com.anpfuel.app.ui.components.AnpScaffold
import com.anpfuel.app.ui.components.AnpTopAppBar
import com.anpfuel.app.ui.components.ProfileActionRow
import com.anpfuel.app.ui.components.SkeletonCard
import com.anpfuel.app.ui.components.SkeletonGroup
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.OutlinedButton
import com.anpfuel.app.ui.designsystem.TextButton
import com.anpfuel.app.ui.premium.PremiumEntryCard
import com.anpfuel.app.ui.theme.AnpContainerDefaults
import com.anpfuel.application.usecase.privacy.AccountArchive
import com.anpfuel.application.usecase.privacy.ArchiveState
import com.anpfuel.application.portable.GoogleSignInGateway
import java.io.IOException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

/**
 * Dedicated account management page: status, key backup (export) and
 * login/logout/deletion. Reuses the shared session store through
 * [AuthViewModel] plus the reusable [AccountKeyCard]; Perfil links
 * here instead of detouring through the login screen. The only Premium
 * element here is a compact shortcut to the dedicated Premium area.
 *
 * Layout follows the Perfil "tools" pattern: section headings plus
 * rounded cards with icon rows, so the page reads as part of the app.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun AccountScreen(
    onNavigateBack: () -> Unit,
    onNavigateToAuth: () -> Unit,
    onOpenPremium: () -> Unit,
    modifier: Modifier = Modifier,
    onNavigateToLedgerSync: () -> Unit = {},
    onOpenBlockedUsers: () -> Unit = {},
    authViewModel: AuthViewModel = hiltViewModel(),
    googleEnabled: Boolean = BuildConfig.GOOGLE_SERVER_CLIENT_ID.isNotBlank(),
    googleGateway: GoogleSignInGateway? = null,
) {
    val authState by authViewModel.uiState.collectAsStateWithLifecycle()
    val signedIn = authState.formStep in setOf(AuthStep.AUTHENTICATED, AuthStep.OFFLINE_ACCOUNT)
    val editing = authState.editingProfile
    val canCancelEdit = editing && authState.formStep != AuthStep.CONFIRM_NAME
    val onBack = if (canCancelEdit) authViewModel::onCancelProfileEdit else onNavigateBack
    BackHandler(enabled = canCancelEdit, onBack = onBack)
    SecureAccountWindow()
    LifecycleEventEffect(Lifecycle.Event.ON_RESUME) { authViewModel.refreshAccount() }
    LaunchedEffect(authState.step, authState.profile) {
        authViewModel.resumePublicNameConfirmation()
    }
    var showDriverPhoto by rememberSaveable { mutableStateOf(false) }
    if (showDriverPhoto) {
        // B-BR-DRIVER-PHOTO-05: the same page as Community › Contributor ranking › My public profile.
        CommunityDriversDialog(
            city = null,
            onClose = { showDriverPhoto = false },
            onNavigate = {
                showDriverPhoto = false
                onNavigateToAuth()
            },
            mine = true,
        )
    }
    AnpScaffold(
        modifier = modifier.fillMaxSize(),
        topBar = {
            AnpTopAppBar(
                title = { Text(text = stringResource(R.string.account_screen_title)) },
                onNavigateUp = onBack,
            )
        },
    ) { innerPadding ->
        Column(
            modifier = Modifier
                .fillMaxSize()
                .padding(innerPadding)
                .imePadding()
                .verticalScroll(rememberScrollState())
                .padding(horizontal = 16.dp, vertical = 12.dp),
            verticalArrangement = Arrangement.spacedBy(16.dp),
        ) {
            if (authState.step == AuthStep.CHECKING) {
                SkeletonGroup(modifier = Modifier.fillMaxWidth()) {
                    SkeletonCard(height = 96.dp)
                    SkeletonCard(height = 220.dp)
                }
                return@Column
            }
            if (editing) {
                AccountAuthForm(
                    state = authState,
                    viewModel = authViewModel,
                    onBack = onBack,
                    googleEnabled = googleEnabled,
                    googleGateway = googleGateway,
                )
                return@Column
            }
            if (!signedIn) {
                val containerColor = MaterialTheme.colorScheme.surfaceContainerLow
                Card(
                    modifier = Modifier.fillMaxWidth(),
                    shape = AnpContainerDefaults.containerShape(),
                    colors = CardDefaults.cardColors(
                        containerColor = containerColor,
                    ),
                    border = AnpContainerDefaults.borderStroke(containerColor),
                ) {
                    Column(
                        modifier = Modifier.padding(24.dp),
                        verticalArrangement = Arrangement.spacedBy(16.dp),
                    ) {
                        Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                            Icon(
                                Icons.Default.PersonOutline,
                                contentDescription = null,
                                tint = MaterialTheme.colorScheme.primary,
                            )
                            Text(
                                text = stringResource(R.string.account_guest_title),
                                style = MaterialTheme.typography.titleLarge,
                                modifier = Modifier.semantics { heading() },
                            )
                        }
                        Text(
                            text = stringResource(R.string.account_guest_subtitle),
                            style = MaterialTheme.typography.bodyMedium,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                        Button(onClick = onNavigateToAuth, modifier = Modifier.fillMaxWidth()) {
                            Text(text = stringResource(R.string.profile_action_sign_in))
                        }
                    }
                }
                AuthError(authState, authViewModel::onDismissError)
                return@Column
            }
            PremiumEntryCard(
                onClick = onOpenPremium,
                compact = true,
            )
            val ledgerSyncContainer = MaterialTheme.colorScheme.surfaceContainerHighest
            Card(
                modifier = Modifier.fillMaxWidth(),
                colors = CardDefaults.cardColors(containerColor = ledgerSyncContainer),
                border = AnpContainerDefaults.borderStroke(ledgerSyncContainer),
            ) {
                ProfileActionRow(icon = Icons.Default.PersonOutline,
                    title = stringResource(R.string.ledger_sync_title),
                    subtitle = stringResource(R.string.ledger_sync_explanation),
                    onClick = onNavigateToLedgerSync)
            }
            // BUC-SAFE-04: the account manages its own blocks.
            val blockedUsersContainer = MaterialTheme.colorScheme.surface
            Card(
                modifier = Modifier.fillMaxWidth(),
                shape = AnpContainerDefaults.containerShape(),
                colors = CardDefaults.cardColors(containerColor = blockedUsersContainer),
                border = AnpContainerDefaults.borderStroke(blockedUsersContainer),
            ) {
                ProfileActionRow(
                    icon = Icons.Outlined.Block,
                    title = stringResource(R.string.blocked_users_title),
                    subtitle = stringResource(R.string.blocked_users_entry_subtitle),
                    onClick = onOpenBlockedUsers,
                )
            }
            val owner = authState.profile?.accountId
            if (owner != null && authState.step == AuthStep.AUTHENTICATED) {
                authViewModel.accountArchive?.let { archive ->
                    key(owner) { AccountArchiveCard(owner, archive.get()) }
                }
            }
            SignedInAccountContent(
                state = authState,
                viewModel = authViewModel,
                onDelete = { authViewModel.onDeletionAsked(authState.accountId) },
                googleEnabled = googleEnabled,
                onOpenDriverPhoto = { showDriverPhoto = true },
            )
        }
    }
}

/** Shared by account details and login completion; one source for their UI. */
@Composable
internal fun SignedInAccountContent(
    state: AuthUiState,
    viewModel: AuthViewModel,
    onDelete: () -> Unit,
    googleEnabled: Boolean = BuildConfig.GOOGLE_SERVER_CLIENT_ID.isNotBlank(),
    onOpenDriverPhoto: (() -> Unit)? = null,
) {
    val deletion by viewModel.deletionQuestion.collectAsStateWithLifecycle()
    deletion?.takeIf { it.accountId == state.accountId }?.let { question ->
        ConfirmAccountDeletion(
            coins = viewModel.coinsToErase.collectAsStateWithLifecycle().value,
            preview = viewModel.deletionPreview.collectAsStateWithLifecycle().value,
            onRetryPreview = { viewModel.retryDeletionPreview(question) },
            onDismiss = { viewModel.dismissDeletion(question) },
            onConfirm = { viewModel.onDeleteAccount(question) },
        )
    }
    val signOut by viewModel.signOutQuestion.collectAsStateWithLifecycle()
    signOut?.let { SignOutDialog(it, viewModel::onSignOutSend, viewModel::onSignOutLeave, viewModel::onSignOutCancel) }
    Text(
        text = stringResource(R.string.profile_account_section),
        style = MaterialTheme.typography.titleSmall,
        color = MaterialTheme.colorScheme.primary,
        modifier = Modifier.semantics { heading() },
    )
    AccountStatusCard(stringResource(R.string.profile_signed_in_title), stringResource(R.string.profile_signed_in_subtitle))
    state.profile?.let { profile ->
        if (state.showProtectionPrompt) {
            ProfileFieldsCard {
                Text(stringResource(R.string.auth_protect_title), style = MaterialTheme.typography.titleMedium)
                Text(stringResource(R.string.auth_protect_copy))
                if (profile.name == null) {
                    TextButton(viewModel::beginPublicNameEdit) { Text(stringResource(R.string.auth_edit_name)) }
                }
                if (profile.recoveryEmailHint == null) {
                    TextButton(viewModel::beginRecoveryEmailChange) { Text(stringResource(R.string.auth_add_recovery_email)) }
                }
                TextButton(viewModel::dismissProtectionPrompt) { Text(stringResource(R.string.auth_protect_dismiss)) }
            }
        }
        ProfileFieldsCard {
            Text(stringResource(R.string.auth_public_name), style = MaterialTheme.typography.titleMedium)
            Text(profile.publicName)
            TextButton(viewModel::beginPublicNameEdit) { Text(stringResource(R.string.auth_edit_name)) }
            if (onOpenDriverPhoto != null) {
                HorizontalDivider()
                Text(stringResource(R.string.drivers_photo_entry), style = MaterialTheme.typography.titleMedium)
                Text(stringResource(R.string.drivers_photo_entry_account))
                TextButton(onOpenDriverPhoto, Modifier.testTag(ACCOUNT_DRIVER_PHOTO_TAG)) {
                    Text(stringResource(R.string.drivers_photo_change))
                }
            }
            HorizontalDivider()
            Text(stringResource(R.string.auth_recovery_email_title), style = MaterialTheme.typography.titleMedium)
            profile.recoveryEmailHint?.let { Text(it) }
            TextButton(viewModel::beginRecoveryEmailChange) {
                Text(stringResource(if (profile.recoveryEmailHint == null) R.string.auth_add_recovery_email else R.string.auth_change_email))
            }
            val linked = "google" in profile.providers
            if (linked || googleEnabled) {
                HorizontalDivider()
                if (linked) Text(stringResource(R.string.auth_google_linked))
                else TextButton(viewModel::beginGoogleLink) { Text(stringResource(R.string.auth_google)) }
            }
        }
    }
    AuthError(state, viewModel::onDismissError)
    state.keyBackup?.let { backup ->
        AccountKeyCard(backup = backup)
    }
    AssistantConnectionsCard(hasLocalKey = state.keyBackup != null)
    val actionContainer = MaterialTheme.colorScheme.surface
    Card(
        modifier = Modifier.fillMaxWidth(),
        colors = CardDefaults.cardColors(
            containerColor = actionContainer,
        ),
        border = AnpContainerDefaults.borderStroke(actionContainer),
    ) {
        Column {
            ProfileActionRow(
                icon = Icons.Default.Logout,
                title = stringResource(R.string.auth_logout),
                onClick = { viewModel.onLogout(state.accountId) },
            )
            HorizontalDivider()
            ProfileActionRow(
                icon = Icons.Default.DeleteOutline,
                title = stringResource(R.string.auth_delete_account),
                subtitle = stringResource(R.string.auth_delete_copy),
                destructive = true,
                onClick = onDelete,
            )
        }
    }
}

@Composable
internal fun ProfileFieldsCard(content: @Composable () -> Unit) {
    val fill = MaterialTheme.colorScheme.surfaceContainerLow
    Card(
        modifier = Modifier.fillMaxWidth(),
        shape = AnpContainerDefaults.containerShape(),
        colors = CardDefaults.cardColors(containerColor = fill),
        border = AnpContainerDefaults.borderStroke(fill),
    ) {
        Column(Modifier.padding(20.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            content()
        }
    }
}

@Composable
internal fun AccountStatusCard(title: String, subtitle: String) {
    val containerColor = MaterialTheme.colorScheme.surfaceContainerLow
    Card(
        modifier = Modifier.fillMaxWidth(),
        shape = AnpContainerDefaults.containerShape(),
        colors = CardDefaults.cardColors(
            containerColor = containerColor,
        ),
        border = AnpContainerDefaults.borderStroke(containerColor),
    ) {
        Column(
            modifier = Modifier.padding(20.dp),
            verticalArrangement = Arrangement.spacedBy(4.dp),
        ) {
            Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                Icon(
                    Icons.Default.PersonOutline,
                    contentDescription = null,
                    tint = MaterialTheme.colorScheme.primary,
                )
                Text(
                    text = title,
                    style = MaterialTheme.typography.titleMedium,
                    modifier = Modifier.semantics { heading() },
                )
            }
            Text(
                text = subtitle,
                style = MaterialTheme.typography.bodyMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
    }

}

const val ACCOUNT_DRIVER_PHOTO_TAG = "account-driver-photo"

/** A picker result can only consume the ticket that launched it in this account composition. */
@Composable
internal fun AccountArchiveCard(owner: String, archive: AccountArchive) {
    val resolver = LocalContext.current.contentResolver
    val scope = rememberCoroutineScope()
    var ticket by remember { mutableStateOf<AccountArchive.Ticket?>(null) }
    var picking by remember { mutableStateOf<AccountArchive.Ticket?>(null) }
    var busy by remember { mutableStateOf(false) }
    var confirmed by remember { mutableStateOf(false) }
    var pickerError by remember { mutableStateOf(false) }

    fun update(operation: () -> AccountArchive.Ticket?) {
        if (busy) return
        busy = true
        pickerError = false
        // Return even a fast status response to the main looper. Retain the
        // composition job so leaving this account still cancels the update.
        scope.launch(Dispatchers.Main.immediate) {
            try {
                val result = withContext(Dispatchers.IO) { operation() }
                ticket = result
                when (result?.state) {
                    null, ArchiveState.Off -> confirmed = false
                    ArchiveState.SignIn, ArchiveState.Limited, ArchiveState.Unavailable -> Unit
                    else -> confirmed = true
                }
            } finally {
                busy = false
            }
        }
    }

    LaunchedEffect(archive, owner) { update { archive.status(owner) } }
    val picker = rememberLauncherForActivityResult(ActivityResultContracts.CreateDocument("application/json")) { uri ->
        val selected = picking
        picking = null
        if (uri != null && selected != null && selected === ticket && uri.scheme == ContentResolver.SCHEME_CONTENT) {
            update {
                var opened = false
                val result = archive.save(selected, {
                    try {
                        val stream = resolver.openOutputStream(uri, "wt") ?: throw IOException("No output stream")
                        opened = true
                        stream
                    } catch (_: RuntimeException) {
                        throw IOException("Document provider unavailable")
                    }
                }) { scope.isActive }
                if (opened && result.state != ArchiveState.Saved) {
                    // ACTION_CREATE_DOCUMENT always selects a new file. Remove an incomplete copy when supported.
                    runCatching { DocumentsContract.deleteDocument(resolver, uri) }
                }
                result
            }
        }
    }

    val visible = ticket ?: return
    if (!confirmed) return
    val state = visible.state
    val message = when (state) {
        ArchiveState.Off -> return
        ArchiveState.Available -> R.string.account_archive_hint
        ArchiveState.Pending -> R.string.account_archive_pending
        ArchiveState.Failed -> R.string.account_archive_failed
        ArchiveState.Expired -> R.string.account_archive_expired
        ArchiveState.SignIn -> R.string.account_archive_sign_in
        ArchiveState.Unavailable -> R.string.account_archive_error
        ArchiveState.Limited -> R.string.account_archive_limit
        ArchiveState.Saved -> R.string.account_archive_saved
        is ArchiveState.Ready -> R.string.account_archive_ready
    }
    ProfileFieldsCard {
        Text(stringResource(R.string.account_archive_title), style = MaterialTheme.typography.titleMedium)
        Text(stringResource(if (busy) R.string.account_archive_loading else message))
        if (pickerError) Text(stringResource(R.string.account_archive_error))
        val enabled = !busy && picking == null
        when (state) {
            ArchiveState.Available, ArchiveState.Expired, ArchiveState.Failed ->
                Button({ update { archive.request(visible) } }, Modifier.fillMaxWidth(), enabled = enabled) {
                    Text(stringResource(R.string.account_archive_request))
                }
            is ArchiveState.Ready ->
                Button({
                    picking = visible
                    try {
                        picker.launch("abastevo-account-export.json")
                    } catch (_: ActivityNotFoundException) {
                        picking = null
                        pickerError = true
                    }
                }, Modifier.fillMaxWidth(), enabled = enabled) {
                    Text(stringResource(R.string.account_archive_save))
                }
            else -> Unit
        }
        if (state != ArchiveState.Available && state != ArchiveState.SignIn) {
            OutlinedButton({ update { archive.status(owner) } }, Modifier.fillMaxWidth(), enabled = enabled) {
                Text(stringResource(R.string.account_archive_check))
            }
        }
    }
}
