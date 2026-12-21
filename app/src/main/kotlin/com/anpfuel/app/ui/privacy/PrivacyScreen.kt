package com.anpfuel.app.ui.privacy

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.OpenInNew
import androidx.compose.material.icons.filled.Check
import androidx.compose.material.icons.filled.ChevronRight
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.hilt.navigation.compose.hiltViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.anpfuel.app.R
import com.anpfuel.app.settings.TrainingConsentSettings
import com.anpfuel.app.ui.components.AnpScaffold
import com.anpfuel.app.ui.components.AnpTopAppBar
import com.anpfuel.app.ui.terms.TermsDocumentLinks
import com.anpfuel.app.ui.terms.TermsGateViewModel
import com.anpfuel.app.ui.terms.acceptedAtText
import com.anpfuel.app.ui.theme.AnpContainerDefaults
import com.anpfuel.app.ui.theme.LocalAnpDarkTheme
import com.anpfuel.application.usecase.legal.TermsStatus
import com.anpfuel.domain.legal.TermsAcceptance

private val PrivacyGreenLight = Color(0xFF0E7A43)
private val PrivacyGreenDark = Color(0xFF4ADE80)
private val PrivacyBulletLight = Color(0xFF157A3A)
private val PrivacyBulletDark = Color(0xFF4ADE80)

/**
 * Perfil > Privacidade (B-BR-CS06 / BUC-CS05 / B-BR-TA04).
 *
 * Organized into clear scannable groups: community guarantees, legal documents
 * with local acceptance/revocation, account rights & web deletion, followed by
 * the shared optional training-consent control.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun PrivacyScreen(
    onNavigateBack: () -> Unit,
    onNavigateToAuth: () -> Unit,
    modifier: Modifier = Modifier,
    termsViewModel: TermsGateViewModel = hiltViewModel(),
) {
    val uriHandler = LocalUriHandler.current
    val termsStatus by termsViewModel.status.collectAsStateWithLifecycle()
    val acceptedRecord = (termsStatus as? TermsStatus.Accepted)?.record
    PrivacyScreenContent(
        acceptedRecord = acceptedRecord,
        onNavigateBack = onNavigateBack,
        onNavigateToAuth = onNavigateToAuth,
        onOpenUrl = uriHandler::openUri,
        onRevokeTerms = termsViewModel::revoke,
        modifier = modifier,
        showTrainingConsent = true,
    )
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun PrivacyScreenContent(
    acceptedRecord: TermsAcceptance?,
    onNavigateBack: () -> Unit,
    onNavigateToAuth: () -> Unit,
    onOpenUrl: (String) -> Unit,
    onRevokeTerms: () -> Boolean,
    modifier: Modifier = Modifier,
    showTrainingConsent: Boolean = false,
) {
    val isDark = LocalAnpDarkTheme.current
    val greenAccent = if (isDark) PrivacyGreenDark else PrivacyGreenLight
    val bulletColor = if (isDark) PrivacyBulletDark else PrivacyBulletLight
    val surfaceColor = MaterialTheme.colorScheme.surface
    val cardShape = RoundedCornerShape(18.dp)
    val cardBorder = AnpContainerDefaults.borderStroke(surfaceColor)
    val dividerColor = MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.55f)

    var failedDocUrl by rememberSaveable { mutableStateOf<String?>(null) }
    var failedTermsUrl by rememberSaveable { mutableStateOf<String?>(null) }
    var confirmingRevoke by rememberSaveable { mutableStateOf(false) }
    var revokeFailed by rememberSaveable { mutableStateOf(false) }
    var showRightsDialog by rememberSaveable { mutableStateOf(false) }

    val openPolicyOrDeletion: (String) -> Unit = { url ->
        failedDocUrl = null
        try {
            onOpenUrl(url)
        } catch (_: IllegalArgumentException) {
            failedDocUrl = url
        }
    }
    val openTerms: () -> Unit = {
        failedTermsUrl = null
        try {
            onOpenUrl(TermsDocumentLinks.TERMS)
        } catch (_: IllegalArgumentException) {
            failedTermsUrl = TermsDocumentLinks.TERMS
        }
    }

    AnpScaffold(
        modifier = modifier.fillMaxSize(),
        containerColor = MaterialTheme.colorScheme.background,
        topBar = {
            AnpTopAppBar(
                title = { Text(text = stringResource(R.string.privacy_screen_title)) },
                onNavigateUp = onNavigateBack,
            )
        },
    ) { innerPadding ->
        Column(
            modifier = Modifier
                .fillMaxSize()
                .padding(innerPadding)
                .verticalScroll(rememberScrollState())
                .padding(horizontal = 16.dp, vertical = 12.dp),
            verticalArrangement = Arrangement.spacedBy(14.dp),
        ) {
            // Section 1: Community guarantees
            Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                PrivacySectionHeader(stringResource(R.string.privacy_section_community))
                Card(
                    modifier = Modifier.fillMaxWidth(),
                    shape = cardShape,
                    colors = CardDefaults.cardColors(containerColor = surfaceColor),
                    border = cardBorder,
                ) {
                    Column {
                        PrivacyBulletRow(
                            text = stringResource(R.string.privacy_bullet_location),
                            dotColor = bulletColor,
                        )
                        HorizontalDivider(color = dividerColor)
                        PrivacyBulletRow(
                            text = stringResource(R.string.privacy_bullet_photos),
                            dotColor = bulletColor,
                        )
                        HorizontalDivider(color = dividerColor)
                        PrivacyBulletRow(
                            text = stringResource(R.string.privacy_bullet_ranking),
                            dotColor = bulletColor,
                        )
                    }
                }
            }

            // Section 2: Legal documents & stored acceptance
            Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                PrivacySectionHeader(stringResource(R.string.privacy_section_documents))
                Card(
                    modifier = Modifier.fillMaxWidth(),
                    shape = cardShape,
                    colors = CardDefaults.cardColors(containerColor = surfaceColor),
                    border = cardBorder,
                ) {
                    Column {
                        PrivacyLinkRow(
                            title = stringResource(R.string.privacy_doc_policy_title),
                            version = acceptedRecord?.let { "v${it.privacyVersion}" },
                            tint = greenAccent,
                            onClick = { openPolicyOrDeletion(PrivacyDocumentLinks.POLICY) },
                            modifier = Modifier.testTag("privacy-full-policy"),
                        )
                        HorizontalDivider(color = dividerColor)
                        PrivacyLinkRow(
                            title = stringResource(R.string.privacy_doc_terms_title),
                            version = acceptedRecord?.let { "v${it.termsVersion}" },
                            tint = greenAccent,
                            onClick = openTerms,
                        )
                        if (acceptedRecord != null) {
                            HorizontalDivider(color = dividerColor)
                            Row(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .padding(start = 16.dp, end = 8.dp, top = 10.dp, bottom = 10.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(8.dp),
                            ) {
                                Icon(
                                    imageVector = Icons.Default.Check,
                                    contentDescription = null,
                                    tint = greenAccent,
                                    modifier = Modifier.size(18.dp),
                                )
                                Column(
                                    modifier = Modifier.weight(1f).testTag("terms-record"),
                                    verticalArrangement = Arrangement.spacedBy(2.dp),
                                ) {
                                    Text(
                                        text = stringResource(R.string.privacy_terms_accepted_title),
                                        style = MaterialTheme.typography.bodyMedium.copy(
                                            fontSize = 13.5.sp,
                                            fontWeight = FontWeight.Bold,
                                        ),
                                        color = MaterialTheme.colorScheme.onSurface,
                                    )
                                    Text(
                                        text = acceptedAtText(acceptedRecord.acceptedAtMillis),
                                        style = MaterialTheme.typography.bodySmall,
                                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                                    )
                                }
                                TextButton(
                                    onClick = { confirmingRevoke = true },
                                    contentPadding = PaddingValues(horizontal = 8.dp, vertical = 4.dp),
                                    modifier = Modifier.testTag("terms-revoke"),
                                ) {
                                    Text(
                                        text = stringResource(R.string.privacy_terms_revoke_short),
                                        fontSize = 13.5.sp,
                                        maxLines = 1,
                                        color = greenAccent,
                                        fontWeight = FontWeight.SemiBold,
                                    )
                                }
                            }
                        }
                        failedDocUrl?.let { url ->
                            Text(
                                text = stringResource(R.string.privacy_document_open_failed, url),
                                color = MaterialTheme.colorScheme.error,
                                style = MaterialTheme.typography.bodySmall,
                                modifier = Modifier
                                    .padding(horizontal = 16.dp, vertical = 8.dp)
                                    .testTag("privacy-document-error")
                                    .semantics { liveRegion = LiveRegionMode.Polite },
                            )
                        }
                        failedTermsUrl?.let { url ->
                            Text(
                                text = stringResource(R.string.terms_gate_open_failed, url),
                                color = MaterialTheme.colorScheme.error,
                                style = MaterialTheme.typography.bodySmall,
                                modifier = Modifier
                                    .padding(horizontal = 16.dp, vertical = 8.dp)
                                    .semantics { liveRegion = LiveRegionMode.Polite },
                            )
                        }
                        if (revokeFailed) {
                            Text(
                                text = stringResource(R.string.terms_revoke_failed),
                                color = MaterialTheme.colorScheme.error,
                                style = MaterialTheme.typography.bodySmall,
                                modifier = Modifier
                                    .padding(horizontal = 16.dp, vertical = 8.dp)
                                    .semantics { liveRegion = LiveRegionMode.Polite },
                            )
                        }
                    }
                }
            }

            // Section 3: Account & data
            Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                PrivacySectionHeader(stringResource(R.string.privacy_section_account_data))
                Card(
                    modifier = Modifier.fillMaxWidth(),
                    shape = cardShape,
                    colors = CardDefaults.cardColors(containerColor = surfaceColor),
                    border = cardBorder,
                ) {
                    Column {
                        Row(
                            modifier = Modifier
                                .fillMaxWidth()
                                .heightIn(min = 48.dp)
                                .clickable(role = Role.Button) { showRightsDialog = true }
                                .padding(horizontal = 16.dp, vertical = 11.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(12.dp),
                        ) {
                            Text(
                                text = stringResource(R.string.privacy_rights_heading),
                                modifier = Modifier.weight(1f),
                                style = MaterialTheme.typography.bodyLarge.copy(fontWeight = FontWeight.SemiBold),
                                color = MaterialTheme.colorScheme.onSurface,
                            )
                            Icon(
                                imageVector = Icons.Default.ChevronRight,
                                contentDescription = null,
                                tint = MaterialTheme.colorScheme.onSurfaceVariant,
                                modifier = Modifier.size(20.dp),
                            )
                        }
                        HorizontalDivider(color = dividerColor)
                        Row(
                            modifier = Modifier
                                .fillMaxWidth()
                                .heightIn(min = 48.dp)
                                .testTag("privacy-external-deletion")
                                .clickable(role = Role.Button) { openPolicyOrDeletion(PrivacyDocumentLinks.DELETION) }
                                .padding(horizontal = 16.dp, vertical = 11.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(12.dp),
                        ) {
                            Text(
                                text = stringResource(R.string.privacy_external_deletion),
                                modifier = Modifier.weight(1f),
                                style = MaterialTheme.typography.bodyLarge.copy(fontWeight = FontWeight.Medium),
                                color = MaterialTheme.colorScheme.error,
                            )
                            Icon(
                                imageVector = Icons.AutoMirrored.Filled.OpenInNew,
                                contentDescription = null,
                                tint = MaterialTheme.colorScheme.error,
                                modifier = Modifier.size(20.dp),
                            )
                        }
                    }
                }
            }

            if (showTrainingConsent) {
                TrainingConsentSettings(onSignIn = onNavigateToAuth)
            }
        }
    }

    if (showRightsDialog) {
        AlertDialog(
            onDismissRequest = { showRightsDialog = false },
            title = { Text(stringResource(R.string.privacy_rights_heading)) },
            text = {
                SelectionContainer {
                    Text(
                        text = stringResource(R.string.privacy_rights_body),
                        style = MaterialTheme.typography.bodyMedium,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
            },
            confirmButton = {
                TextButton(onClick = { showRightsDialog = false }) {
                    Text(stringResource(R.string.feed_close))
                }
            },
        )
    }

    if (confirmingRevoke) {
        AlertDialog(
            onDismissRequest = { confirmingRevoke = false },
            title = { Text(stringResource(R.string.terms_revoke_title)) },
            text = { Text(stringResource(R.string.terms_revoke_body)) },
            confirmButton = {
                TextButton(onClick = {
                    confirmingRevoke = false
                    revokeFailed = !onRevokeTerms()
                }) {
                    Text(stringResource(R.string.terms_revoke_confirm))
                }
            },
            dismissButton = {
                TextButton(onClick = { confirmingRevoke = false }) {
                    Text(stringResource(R.string.action_cancel))
                }
            },
        )
    }
}

@Composable
private fun PrivacySectionHeader(title: String) {
    Text(
        text = title,
        style = MaterialTheme.typography.titleMedium.copy(fontWeight = FontWeight.Bold),
        color = MaterialTheme.colorScheme.onBackground,
        modifier = Modifier.semantics { heading() },
    )
}

@Composable
private fun PrivacyBulletRow(text: String, dotColor: Color) {
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .padding(horizontal = 16.dp, vertical = 10.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Box(
            modifier = Modifier
                .size(7.dp)
                .background(dotColor, CircleShape),
        )
        Text(
            text = text,
            modifier = Modifier.weight(1f),
            style = MaterialTheme.typography.bodyMedium,
            color = MaterialTheme.colorScheme.onSurface,
        )
    }
}

@Composable
private fun PrivacyLinkRow(
    title: String,
    version: String?,
    tint: Color,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    Row(
        modifier = modifier
            .fillMaxWidth()
            .heightIn(min = 48.dp)
            .clickable(role = Role.Button, onClick = onClick)
            .padding(horizontal = 16.dp, vertical = 11.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Text(
            text = title,
            modifier = Modifier.weight(1f),
            style = MaterialTheme.typography.bodyLarge.copy(fontWeight = FontWeight.SemiBold),
            color = MaterialTheme.colorScheme.onSurface,
        )
        if (!version.isNullOrBlank()) {
            Text(
                text = version,
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
        Icon(
            imageVector = Icons.AutoMirrored.Filled.OpenInNew,
            contentDescription = null,
            tint = tint,
            modifier = Modifier.size(20.dp),
        )
    }
}
