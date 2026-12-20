package com.anpfuel.app.ui.enterprise

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.OpenInNew
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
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
import com.anpfuel.app.ui.theme.AnpContainerDefaults
import com.anpfuel.app.ui.theme.abastevoBusinessColors
import com.anpfuel.domain.enterprise.EnterpriseDataMode
import com.anpfuel.domain.enterprise.EnterprisePanelGuide

@Composable
internal fun EnterpriseDataNotice(mode: EnterpriseDataMode, syntheticText: Int = R.string.enterprise_test_environment) {
    val message = when (mode) {
        EnterpriseDataMode.PILOT -> R.string.enterprise_pilot_notice
        EnterpriseDataMode.SYNTHETIC -> syntheticText
    }
    Text(stringResource(message), style = MaterialTheme.typography.bodyMedium, modifier = Modifier.testTag("enterprise-data-mode"))
}

/** B-BR-EMP-ANDROID-HOME-02. A separate browser session with no mobile identifiers or authentication. */
@Composable
internal fun EnterprisePanelCard(guide: EnterprisePanelGuide?, enabled: Boolean, canOpen: () -> Boolean) {
    val colors = abastevoBusinessColors
    val browser = LocalUriHandler.current
    var failed by remember(guide) { mutableStateOf(false) }
    val description = when (guide) {
        null -> R.string.enterprise_pilot_apply_body
        EnterprisePanelGuide.TEAM -> R.string.enterprise_panel_team
        EnterprisePanelGuide.FLEET -> R.string.enterprise_panel_fleet
        EnterprisePanelGuide.REVIEW -> R.string.enterprise_panel_review
    }
    Card(
        modifier = Modifier.fillMaxWidth(),
        shape = AnpContainerDefaults.containerShape(),
        colors = CardDefaults.cardColors(containerColor = colors.container, contentColor = colors.content),
        border = AnpContainerDefaults.borderStroke(colors.container),
    ) {
        Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            Text(
                stringResource(if (guide == null) R.string.enterprise_pilot_apply_title else R.string.enterprise_panel_title),
                style = MaterialTheme.typography.titleLarge,
                modifier = Modifier.semantics { heading() },
            )
            Text(stringResource(description), style = MaterialTheme.typography.bodyMedium, color = colors.contentMuted)
            Button(
                onClick = {
                    failed = EnterprisePanelBrowser.open(canOpen, browser::openUri) == EnterprisePanelBrowser.Result.UNAVAILABLE
                },
                modifier = Modifier.fillMaxWidth().testTag(if (guide == null) "enterprise-pilot-apply" else "enterprise-panel-open"),
                enabled = enabled,
                colors = ButtonDefaults.buttonColors(
                    containerColor = colors.action, contentColor = colors.onAction,
                    disabledContainerColor = colors.contentMuted, disabledContentColor = colors.onAction,
                ),
            ) {
                Text(stringResource(if (guide == null) R.string.enterprise_pilot_apply else R.string.enterprise_panel_open),
                    modifier = Modifier.weight(1f, fill = false))
                Icon(Icons.AutoMirrored.Filled.OpenInNew, contentDescription = null, modifier = Modifier.padding(start = 8.dp))
            }
            if (failed) Text(
                stringResource(R.string.enterprise_panel_failed, EnterprisePanelBrowser.URL),
                modifier = Modifier.semantics { liveRegion = LiveRegionMode.Polite },
            )
        }
    }
}
