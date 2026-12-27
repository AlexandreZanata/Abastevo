@file:OptIn(ExperimentalMaterial3Api::class)

package com.anpfuel.app.ui.helpdesk

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Computer
import androidx.compose.material.icons.outlined.Notifications
import androidx.compose.material.icons.outlined.Policy
import androidx.compose.material.icons.outlined.Videocam
import androidx.compose.material.icons.outlined.Visibility
import androidx.compose.material3.BottomSheetDefaults
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import com.anpfuel.app.R
import com.anpfuel.app.ui.components.LoadingState
import com.anpfuel.app.ui.designsystem.ModalBottomSheet
import com.anpfuel.app.ui.designsystem.OutlinedButton
import com.anpfuel.app.ui.theme.AbastevoSpacing
import kotlinx.coroutines.delay

/** The sheet of both views: white, with a black handle. */
@Composable
private fun HelpdeskSheet(onDismiss: () -> Unit, content: @Composable ColumnScope.() -> Unit) {
    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true),
        containerColor = MaterialTheme.colorScheme.surface,
        dragHandle = { BottomSheetDefaults.DragHandle(color = MaterialTheme.colorScheme.onSurface) },
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .verticalScroll(rememberScrollState())
                .padding(start = 20.dp, end = 20.dp, bottom = 24.dp),
            verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.md),
            content = content,
        )
    }
}

/** The single-use code that opens the reports on a computer (B-BR-HELP-08). */
@Composable
internal fun ComputerCodeSheet(computer: ComputerCodeState, onNewCode: () -> Unit, onDismiss: () -> Unit) {
    var now by remember { mutableLongStateOf(System.currentTimeMillis()) }
    LaunchedEffect(computer.code) {
        while (computer.code != null) {
            now = System.currentTimeMillis()
            delay(1_000)
        }
    }
    val left = computer.code?.let { ((it.expiresAtMillis - now) / 1_000).coerceAtLeast(0) }
    HelpdeskSheet(onDismiss) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Icon(Icons.Outlined.Computer, contentDescription = null, modifier = Modifier.size(28.dp))
            Spacer(Modifier.width(AbastevoSpacing.md))
            Text(
                stringResource(R.string.helpdesk_computer),
                style = MaterialTheme.typography.titleLarge,
                modifier = Modifier.semantics { heading() },
            )
        }
        when {
            computer.loading -> LoadingState()
            computer.error != null -> HelpdeskErrorText(stringResource(errorText(computer.error)))
            computer.code != null && left == 0L -> Text(stringResource(R.string.helpdesk_computer_expired))
            computer.code != null -> {
                Text(
                    stringResource(R.string.helpdesk_computer_address, HELPDESK_COMPUTER_ADDRESS),
                    style = MaterialTheme.typography.bodyLarge,
                )
                CodeBoxes(computer.code.code)
                Text(
                    stringResource(R.string.helpdesk_computer_expires, "%d:%02d".format((left ?: 0) / 60, (left ?: 0) % 60)),
                    modifier = Modifier.fillMaxWidth(),
                    textAlign = TextAlign.Center,
                    style = MaterialTheme.typography.titleSmall,
                )
            }
        }
        Text(stringResource(R.string.helpdesk_computer_warning), style = MaterialTheme.typography.bodyMedium)
        if (!computer.loading && (computer.error != null || left == 0L)) {
            HelpdeskPrimaryButton(onClick = onNewCode, modifier = Modifier.fillMaxWidth()) {
                Text(stringResource(R.string.helpdesk_computer_new_code))
            }
        }
        OutlinedButton(onClick = onDismiss, modifier = Modifier.fillMaxWidth()) {
            Text(stringResource(R.string.helpdesk_viewer_close))
        }
    }
}

/** One box per symbol, in two groups of four; a screen reader spells the code. */
@Composable
private fun CodeBoxes(code: String) {
    val spelled = code.chunked(4).joinToString(", ") { group -> group.toList().joinToString(" ") }
    Box(Modifier.fillMaxWidth(), contentAlignment = Alignment.Center) {
        Row(
            Modifier
                .widthIn(max = 320.dp)
                .fillMaxWidth()
                .testTag("helpdesk-code")
                .clearAndSetSemantics { contentDescription = spelled },
        ) {
            code.forEachIndexed { index, symbol ->
                if (index > 0) Spacer(Modifier.width(if (index == 4) 12.dp else 4.dp))
                Surface(
                    modifier = Modifier.weight(1f),
                    shape = RoundedCornerShape(10.dp),
                    color = MaterialTheme.colorScheme.surface,
                    border = BorderStroke(1.5.dp, MaterialTheme.colorScheme.primary),
                ) {
                    Box(Modifier.height(54.dp), contentAlignment = Alignment.Center) {
                        Text(
                            "$symbol",
                            style = MaterialTheme.typography.headlineSmall,
                            fontWeight = FontWeight.ExtraBold,
                            softWrap = false,
                        )
                    }
                }
            }
        }
    }
}

/** What is told before the system is asked to record (B-BR-HELP-09). */
@Composable
internal fun RecordExplanationSheet(onStart: () -> Unit, onDismiss: () -> Unit) {
    HelpdeskSheet(onDismiss) {
        Text(
            stringResource(R.string.helpdesk_record_title),
            style = MaterialTheme.typography.titleLarge,
            modifier = Modifier.semantics { heading() },
        )
        RecordFact(Icons.Outlined.Visibility, stringResource(R.string.helpdesk_record_fact_screen))
        RecordFact(Icons.Outlined.Policy, stringResource(R.string.helpdesk_record_fact_permission))
        RecordFact(Icons.Outlined.Notifications, stringResource(R.string.helpdesk_record_fact_stop))
        RecordFact(Icons.Outlined.Videocam, stringResource(R.string.helpdesk_record_fact_review))
        HelpdeskPrimaryButton(onClick = onStart, modifier = Modifier.fillMaxWidth().testTag("helpdesk-record-continue")) {
            Text(stringResource(R.string.helpdesk_record_start))
        }
        OutlinedButton(onClick = onDismiss, modifier = Modifier.fillMaxWidth()) {
            Text(stringResource(R.string.action_cancel))
        }
    }
}

/** Builds without the app's recorder say how to use the phone's one, and lead to the picker. */
@Composable
internal fun SystemRecorderSheet(canPick: Boolean, onPick: () -> Unit, onDismiss: () -> Unit) {
    HelpdeskSheet(onDismiss) {
        Text(
            stringResource(R.string.helpdesk_record),
            style = MaterialTheme.typography.titleLarge,
            modifier = Modifier.semantics { heading() },
        )
        Text(
            stringResource(R.string.helpdesk_record_system),
            style = MaterialTheme.typography.bodyMedium,
            modifier = Modifier.testTag("helpdesk-record-system"),
        )
        HelpdeskPrimaryButton(onClick = onPick, enabled = canPick, modifier = Modifier.fillMaxWidth()) {
            Text(stringResource(R.string.helpdesk_add_files))
        }
        OutlinedButton(onClick = onDismiss, modifier = Modifier.fillMaxWidth()) {
            Text(stringResource(R.string.action_cancel))
        }
    }
}

@Composable
private fun RecordFact(icon: ImageVector, text: String) {
    Row(verticalAlignment = Alignment.CenterVertically) {
        Box(
            Modifier.size(40.dp).clip(CircleShape).background(MaterialTheme.colorScheme.primary),
            contentAlignment = Alignment.Center,
        ) {
            Icon(
                icon,
                contentDescription = null,
                tint = MaterialTheme.colorScheme.onPrimary,
                modifier = Modifier.size(22.dp),
            )
        }
        Spacer(Modifier.width(AbastevoSpacing.md))
        Text(text, modifier = Modifier.weight(1f), style = MaterialTheme.typography.bodyMedium)
    }
}
