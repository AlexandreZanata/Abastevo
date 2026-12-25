package com.anpfuel.app.ui.helpdesk

import android.text.format.Formatter
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.hilt.navigation.compose.hiltViewModel
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LifecycleEventEffect
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.anpfuel.app.R
import com.anpfuel.app.ui.components.AnpScaffold
import com.anpfuel.app.ui.components.AnpTopAppBar
import com.anpfuel.app.ui.components.LoadingState
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.OutlinedButton
import com.anpfuel.app.ui.designsystem.TextButton
import com.anpfuel.app.ui.theme.AbastevoSpacing
import com.anpfuel.domain.helpdesk.HelpdeskAuthor
import com.anpfuel.domain.helpdesk.HelpdeskError
import com.anpfuel.domain.helpdesk.HelpdeskFile
import com.anpfuel.domain.helpdesk.HelpdeskFileState
import com.anpfuel.domain.helpdesk.HelpdeskMessage
import com.anpfuel.domain.helpdesk.HelpdeskReport
import com.anpfuel.domain.helpdesk.HelpdeskRules
import com.anpfuel.domain.helpdesk.HelpdeskStatus

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun HelpdeskThreadScreen(
    onNavigateBack: () -> Unit,
    onSignIn: () -> Unit,
    modifier: Modifier = Modifier,
    viewModel: HelpdeskThreadViewModel = hiltViewModel(),
) {
    val state by viewModel.state.collectAsStateWithLifecycle()
    val draft by viewModel.draft.collectAsStateWithLifecycle()
    var closing by rememberSaveable { mutableStateOf(false) }
    LifecycleEventEffect(Lifecycle.Event.ON_RESUME) { viewModel.refresh() }

    AnpScaffold(
        modifier = modifier.fillMaxSize(),
        topBar = {
            AnpTopAppBar(
                title = {
                    Text(
                        state.report?.let { stringResource(R.string.helpdesk_number, it.summary.number) }
                            ?: stringResource(R.string.helpdesk_title),
                    )
                },
                onNavigateUp = onNavigateBack,
            )
        },
    ) { padding ->
        LazyColumn(
            modifier = Modifier.fillMaxSize().padding(padding),
            contentPadding = PaddingValues(AbastevoSpacing.screenGutter),
            verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.md),
        ) {
            if (state.loading) item { LoadingState() }
            state.error?.let { error ->
                item {
                    HelpdeskCard {
                        HelpdeskErrorText(stringResource(errorText(error)))
                        if (error == HelpdeskError.SIGNED_OUT) {
                            TextButton(onClick = onSignIn) { Text(stringResource(R.string.helpdesk_sign_in_action)) }
                        } else {
                            TextButton(onClick = viewModel::refresh) { Text(stringResource(R.string.action_retry)) }
                        }
                    }
                }
            }
            val report = state.report ?: return@LazyColumn
            item { ReportHeader(report) }
            items(report.messages, key = { it.id }) { message -> MessageCard(message, onOpen = viewModel::open) }
            if (state.closed) {
                item { Text(stringResource(R.string.helpdesk_closed_note), style = MaterialTheme.typography.bodyMedium) }
                return@LazyColumn
            }
            if (report.summary.status == HelpdeskStatus.RESOLVED) {
                item { Text(stringResource(R.string.helpdesk_resolved_note), style = MaterialTheme.typography.bodyMedium) }
            }
            item {
                BodyField(
                    value = draft.body,
                    label = stringResource(R.string.helpdesk_reply),
                    enabled = !draft.sending,
                    onChange = viewModel::editReply,
                )
            }
            item { HelpdeskAttachmentsSection(viewModel.reportId, draft, viewModel.composer) }
            draft.problem?.let { problem -> item { HelpdeskErrorText(problemText(problem)) } }
            item {
                Button(
                    onClick = viewModel::send,
                    enabled = !draft.busy && HelpdeskRules.isBody(draft.body),
                    modifier = Modifier.fillMaxWidth().testTag("helpdesk-send"),
                ) { Text(stringResource(if (draft.sending) R.string.helpdesk_sending else R.string.helpdesk_send)) }
            }
            item {
                OutlinedButton(
                    onClick = { closing = true },
                    enabled = !state.closing && !draft.sending,
                    modifier = Modifier.fillMaxWidth().testTag("helpdesk-close"),
                ) { Text(stringResource(R.string.helpdesk_close)) }
            }
        }
    }

    if (closing) {
        AlertDialog(
            onDismissRequest = { closing = false },
            title = { Text(stringResource(R.string.helpdesk_close_question)) },
            text = { Text(stringResource(R.string.helpdesk_close_message)) },
            confirmButton = {
                TextButton(
                    onClick = {
                        closing = false
                        viewModel.close()
                    },
                    modifier = Modifier.testTag("helpdesk-close-confirm"),
                ) { Text(stringResource(R.string.helpdesk_close)) }
            },
            dismissButton = { TextButton(onClick = { closing = false }) { Text(stringResource(R.string.action_cancel)) } },
        )
    }
    state.viewing?.let { HelpdeskViewerDialog(it, onDismiss = viewModel::dismissViewer) }
}

@Composable
private fun ReportHeader(report: HelpdeskReport) {
    HelpdeskCard {
        Text(report.summary.subject, style = MaterialTheme.typography.titleLarge, fontWeight = FontWeight.Bold)
        Text(
            "${stringResource(categoryText(report.summary.category))} · ${stringResource(statusText(report.summary.status))}",
            style = MaterialTheme.typography.bodyMedium,
        )
        val diagnostics = report.diagnostics
        Text(
            stringResource(
                R.string.helpdesk_diagnostics,
                diagnostics.appVersion,
                diagnostics.osVersion,
                diagnostics.deviceModel,
            ),
            style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
    }
}

@Composable
private fun MessageCard(message: HelpdeskMessage, onOpen: (HelpdeskFile) -> Unit) {
    HelpdeskCard {
        val author = if (message.author == HelpdeskAuthor.OWNER) R.string.helpdesk_author_you else R.string.helpdesk_author_support
        Text(
            "${stringResource(author)} · ${dateTimeText(message.createdAtMillis)}",
            style = MaterialTheme.typography.labelMedium,
            fontWeight = FontWeight.Bold,
        )
        // Plain text: what people and support write is never read as markup or as a link.
        SelectionContainer { Text(message.body, style = MaterialTheme.typography.bodyMedium) }
        message.files.forEach { file -> FileRow(file, onOpen) }
    }
}

@Composable
private fun FileRow(file: HelpdeskFile, onOpen: (HelpdeskFile) -> Unit) {
    val context = LocalContext.current
    Row(modifier = Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
        val size = if (file.bytes > 0) " · " + Formatter.formatShortFileSize(context, file.bytes) else ""
        Text(
            stringResource(kindText(file.kind)) + size,
            modifier = Modifier.weight(1f),
            style = MaterialTheme.typography.bodyMedium,
        )
        when (file.state) {
            HelpdeskFileState.READY -> TextButton(
                onClick = { onOpen(file) },
                modifier = Modifier.testTag("helpdesk-file-${file.id}"),
            ) { Text(stringResource(R.string.helpdesk_view)) }
            HelpdeskFileState.RESERVED, HelpdeskFileState.UPLOADED ->
                Text(stringResource(R.string.helpdesk_file_processing), style = MaterialTheme.typography.bodySmall)
            HelpdeskFileState.REFUSED -> HelpdeskErrorText(stringResource(R.string.helpdesk_file_refused))
            HelpdeskFileState.REMOVED ->
                Text(stringResource(R.string.helpdesk_file_removed), style = MaterialTheme.typography.bodySmall)
        }
    }
}
