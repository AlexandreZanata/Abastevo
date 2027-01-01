package com.anpfuel.app.ui.account

import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.OpenInNew
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import com.anpfuel.app.R
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.OutlinedButton
import java.net.URI

/** B-BR-CHAT-01. The browser owns sign-in, consent and revocation. */
@Composable
internal fun AssistantConnectionsCard(hasLocalKey: Boolean) {
    val browser = LocalUriHandler.current
    val locale = LocalConfiguration.current.locales[0]
    var failed by remember(hasLocalKey) { mutableStateOf<AssistantLink?>(null) }
    fun open(link: AssistantLink) {
        failed = if (link.open(locale, browser::openUri)) null else link
    }

    ProfileFieldsCard {
        Text(
            stringResource(R.string.account_assistants_title),
            style = MaterialTheme.typography.titleMedium,
            modifier = Modifier.semantics { heading() },
        )
        Text(
            stringResource(R.string.account_assistants_access),
            style = MaterialTheme.typography.bodyMedium,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
        Button(
            onClick = { open(AssistantLink.GUIDE) },
            modifier = Modifier.fillMaxWidth().testTag("assistants-guide"),
        ) {
            Text(stringResource(R.string.account_assistants_guide), modifier = Modifier.weight(1f))
            Icon(Icons.AutoMirrored.Filled.OpenInNew, contentDescription = null, modifier = Modifier.padding(start = 8.dp))
        }
        Text(
            text = if (hasLocalKey) {
                stringResource(
                    R.string.account_assistants_key_path,
                    stringResource(R.string.nav_profile),
                    stringResource(R.string.profile_action_manage_account),
                    stringResource(R.string.profile_backup_title),
                    stringResource(R.string.profile_backup_show),
                )
            } else {
                stringResource(R.string.account_assistants_key_missing)
            },
            style = MaterialTheme.typography.bodyMedium,
            modifier = Modifier.testTag("assistants-key-hint"),
        )
        Text(
            stringResource(R.string.account_assistants_key_warning, URI.create(AssistantLink.CONNECTIONS.url(locale)).host),
            style = MaterialTheme.typography.bodyMedium,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
        OutlinedButton(
            onClick = { open(AssistantLink.CONNECTIONS) },
            modifier = Modifier.fillMaxWidth().testTag("assistants-manage"),
        ) {
            Text(stringResource(R.string.account_assistants_manage), modifier = Modifier.weight(1f))
            Icon(Icons.AutoMirrored.Filled.OpenInNew, contentDescription = null, modifier = Modifier.padding(start = 8.dp))
        }
        failed?.let {
            Text(
                stringResource(R.string.privacy_document_open_failed, it.url(locale)),
                color = MaterialTheme.colorScheme.error,
                style = MaterialTheme.typography.bodyMedium,
                modifier = Modifier.testTag("assistants-error").semantics { liveRegion = LiveRegionMode.Polite },
            )
        }
    }
}
