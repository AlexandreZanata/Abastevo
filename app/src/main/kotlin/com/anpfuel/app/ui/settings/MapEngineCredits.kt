package com.anpfuel.app.ui.settings

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Info
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.paneTitle
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import com.anpfuel.app.R
import com.anpfuel.app.ui.components.SettingsRow
import java.io.IOException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

// This immutable public tree contains the complete offer for SDK b4d8bd3d1506.
internal const val MAP_ENGINE_SOURCE =
    "https://github.com/AlexandreZanata/Abastevo/blob/85a0561f6c9f3113fba6322213fbfada4ca6fe15/maps/engine/vendor/SOURCE_OFFER.md"

@Composable
internal fun MapEngineCreditsRow() {
    var open by rememberSaveable { mutableStateOf(false) }
    val title = stringResource(R.string.map_engine_credits)
    val license = stringResource(R.string.map_engine_license)
    SettingsRow(
        icon = Icons.Default.Info,
        title = title,
        subtitle = license,
        onClick = { open = true },
        modifier = Modifier.testTag("map-engine-credits"),
    )
    if (!open) return

    val assets = LocalContext.current.assets
    val notice by produceState<String?>(null, assets) {
        value = withContext(Dispatchers.IO) {
            try {
                assets.open("licenses/CoMaps-NOTICE.txt").bufferedReader().use { it.readText() }
            } catch (_: IOException) {
                ""
            }
        }
    }
    Dialog(
        onDismissRequest = { open = false },
        properties = DialogProperties(usePlatformDefaultWidth = false, decorFitsSystemWindows = false),
    ) {
        Surface(
            modifier = Modifier.windowInsetsPadding(WindowInsets.safeDrawing).padding(horizontal = 16.dp)
                .widthIn(max = 560.dp).fillMaxWidth().fillMaxHeight(0.9f).semantics { paneTitle = title },
            shape = MaterialTheme.shapes.extraLarge,
            color = MaterialTheme.colorScheme.surfaceContainerHigh,
        ) {
            Column(Modifier.padding(horizontal = 24.dp, vertical = 12.dp)) {
                // Keep dismissal reachable even when the title wraps at large font sizes.
                Column(Modifier.weight(1f).fillMaxWidth().verticalScroll(rememberScrollState())) {
                    Text(
                        title, style = MaterialTheme.typography.titleLarge,
                        modifier = Modifier.padding(vertical = 12.dp).semantics { heading() },
                    )
                    Text(license)
                    Text(stringResource(R.string.map_attribution))
                    Text(
                        stringResource(R.string.map_engine_source),
                        modifier = Modifier.padding(top = 16.dp),
                        style = MaterialTheme.typography.titleSmall,
                    )
                    SelectionContainer {
                        Text(MAP_ENGINE_SOURCE, style = MaterialTheme.typography.bodySmall)
                    }
                    val copy = notice
                    Text(
                        when {
                            copy == null -> stringResource(R.string.state_loading)
                            copy.isBlank() -> stringResource(R.string.state_error_title)
                            else -> copy
                        },
                        modifier = Modifier.padding(top = 16.dp).testTag("map-engine-notice"),
                        style = MaterialTheme.typography.bodySmall,
                    )
                }
                TextButton(onClick = { open = false }, modifier = Modifier.align(Alignment.End)) {
                    Text(stringResource(R.string.action_dismiss))
                }
            }
        }
    }
}
