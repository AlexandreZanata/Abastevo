package com.anpfuel.app.ui.map

import android.content.ActivityNotFoundException
import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.content.Intent
import android.os.PersistableBundle
import androidx.compose.foundation.layout.size
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.AutoAwesome
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import com.anpfuel.app.R
import com.anpfuel.domain.map.AssistantPin
import com.anpfuel.domain.map.MapAssistant
import com.anpfuel.domain.map.MapService
import com.anpfuel.maps.engine.MapOverlayMarker

internal enum class AssistantTarget(val label: Int, val packageName: String?) {
    CHATGPT(R.string.map_assistant_chatgpt, "com.openai.chatgpt"),
    GEMINI(R.string.map_assistant_gemini, "com.google.android.apps.bard"),
    CLAUDE(R.string.map_assistant_claude, "com.anthropic.claude"),
    OTHER(R.string.map_assistant_other, null),
}

/** An unavailable named app never silently falls back to a different receiver. */
internal fun AssistantTarget.intent(preview: String): Intent {
    val send = Intent(Intent.ACTION_SEND).apply {
        type = "text/plain"
        putExtra(Intent.EXTRA_TEXT, preview)
    }
    return if (packageName == null) Intent.createChooser(send, null) else send.setPackage(packageName)
}

private fun Context.shareQuestion(target: AssistantTarget, preview: String): Boolean =
    try {
        startActivity(target.intent(preview))
        true
    } catch (_: ActivityNotFoundException) {
        false
    } catch (_: SecurityException) {
        false
    }

private fun Context.copyQuestion(preview: String): Boolean {
    val clipboard = getSystemService(ClipboardManager::class.java) ?: return false
    return try {
        val clip = ClipData.newPlainText("", preview)
        clip.description.extras = PersistableBundle().apply {
            putBoolean("android.content.extra.IS_SENSITIVE", true)
        }
        clipboard.setPrimaryClip(clip)
        true
    } catch (_: SecurityException) {
        false
    }
}

internal fun MapDiscoveryUi.assistantMatches(reply: String, service: MapService): List<MapOverlayMarker>? {
    val pins = selectableByUuid.values.asSequence()
        .filter { it.toll == null && it.canRouteByCoordinates }
        .map { AssistantPin(it.uuid, it.title, it.legalName, it.fuel, it.charging) }
    return MapAssistant.lookup(reply, service, pins)?.mapNotNull(selectableByUuid::get)
}

internal fun GuidanceUiState.canAskAssistant() = !active && !starting && !arrived

/** BUC-MAP-ASSIST-01. Only the normal station panel can offer directions. */
@Composable
internal fun MapAssistantAction(
    discovery: MapDiscoveryViewModel,
    ui: MapDiscoveryUi,
    onSearchCity: (String) -> Unit,
    modifier: Modifier = Modifier,
) {
    val guidance by GuidanceServiceState.flow.collectAsState()
    if (!guidance.canAskAssistant()) return
    val context = LocalContext.current
    key(ui.municipalityCode, ui.municipalityName) {
        var open by remember { mutableStateOf(false) }
        IconButton(
            modifier = modifier.size(48.dp).testTag("map-assistant"),
            onClick = { open = GuidanceServiceState.current().canAskAssistant() },
        ) {
            Icon(Icons.Default.AutoAwesome, stringResource(R.string.map_assistant_title))
        }
        if (open) {
            fun current(): Boolean {
                val latest = discovery.ui.value
                return open && GuidanceServiceState.current().canAskAssistant() &&
                    latest.municipalityCode == ui.municipalityCode && latest.municipalityName == ui.municipalityName
            }

            MapAssistantSheet(
                ui = ui,
                onShare = { target, preview -> current() && context.shareQuestion(target, preview) },
                onCopy = { preview -> current() && context.copyQuestion(preview) },
                onSelect = { marker ->
                    if (current() && discovery.ui.value.selectableByUuid[marker.uuid] == marker) {
                        open = false
                        discovery.onSelection(marker.uuid)
                    }
                },
                onSearchCity = { name ->
                    if (current()) {
                        open = false
                        onSearchCity(name)
                    }
                },
                onDismiss = { open = false },
            )
        }
    }
}
