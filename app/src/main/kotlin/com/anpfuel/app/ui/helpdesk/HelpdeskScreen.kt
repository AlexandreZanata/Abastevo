package com.anpfuel.app.ui.helpdesk

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.SupportAgent
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.hilt.navigation.compose.hiltViewModel
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LifecycleEventEffect
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.anpfuel.app.R
import com.anpfuel.app.ui.components.AnpScaffold
import com.anpfuel.app.ui.components.AnpTopAppBar
import com.anpfuel.app.ui.components.EmptyState
import com.anpfuel.app.ui.components.LoadingState
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.OutlinedButton
import com.anpfuel.app.ui.designsystem.TextButton
import com.anpfuel.app.ui.theme.AbastevoSpacing
import com.anpfuel.domain.helpdesk.HelpdeskReportSummary
import kotlinx.coroutines.delay

@Composable
fun HelpdeskScreen(
    onNavigateBack: () -> Unit,
    onNewReport: () -> Unit,
    onOpenReport: (String) -> Unit,
    onSignIn: () -> Unit,
    modifier: Modifier = Modifier,
    viewModel: HelpdeskViewModel = hiltViewModel(),
) {
    val state by viewModel.state.collectAsStateWithLifecycle()
    LifecycleEventEffect(Lifecycle.Event.ON_RESUME) { viewModel.refresh() }

    HelpdeskListContent(
        state = state,
        onNavigateBack = onNavigateBack,
        onNewReport = onNewReport,
        onOpenReport = onOpenReport,
        onSignIn = onSignIn,
        onRetry = viewModel::refresh,
        onLoadMore = viewModel::loadMore,
        onComputerCode = viewModel::requestComputerCode,
        modifier = modifier,
    )
    state.computer?.let {
        ComputerCodeDialog(it, onNewCode = viewModel::requestComputerCode, onDismiss = viewModel::dismissComputerCode)
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun HelpdeskListContent(
    state: HelpdeskListState,
    onNavigateBack: () -> Unit,
    onNewReport: () -> Unit,
    onOpenReport: (String) -> Unit,
    onSignIn: () -> Unit,
    onRetry: () -> Unit,
    onLoadMore: () -> Unit,
    onComputerCode: () -> Unit,
    modifier: Modifier = Modifier,
) {
    AnpScaffold(
        modifier = modifier.fillMaxSize(),
        topBar = { AnpTopAppBar(title = { Text(stringResource(R.string.helpdesk_title)) }, onNavigateUp = onNavigateBack) },
    ) { padding ->
        LazyColumn(
            modifier = Modifier.fillMaxSize().padding(padding),
            contentPadding = PaddingValues(AbastevoSpacing.screenGutter),
            verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.md),
        ) {
            if (state.signedOut) {
                item {
                    EmptyState(
                        message = stringResource(R.string.helpdesk_sign_in),
                        icon = Icons.Outlined.SupportAgent,
                        actionLabel = stringResource(R.string.helpdesk_sign_in_action),
                        onAction = onSignIn,
                    )
                }
                return@LazyColumn
            }
            item {
                Column(verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.sm)) {
                    Text(stringResource(R.string.helpdesk_intro), style = MaterialTheme.typography.bodyMedium)
                    Button(
                        onClick = onNewReport,
                        enabled = !state.atOpenLimit,
                        modifier = Modifier.fillMaxWidth().testTag("helpdesk-new"),
                    ) { Text(stringResource(R.string.helpdesk_new)) }
                    if (state.atOpenLimit) {
                        Text(
                            stringResource(R.string.helpdesk_open_limit_reached, state.openCount),
                            style = MaterialTheme.typography.bodySmall,
                        )
                    } else if (state.openLimit > 0) {
                        Text(
                            stringResource(R.string.helpdesk_open_count, state.openCount, state.openLimit),
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    }
                }
            }
            if (state.loading) item { LoadingState() }
            state.error?.let { error ->
                item {
                    HelpdeskCard {
                        HelpdeskErrorText(stringResource(errorText(error)))
                        TextButton(onClick = onRetry) { Text(stringResource(R.string.action_retry)) }
                    }
                }
            }
            if (!state.loading && state.error == null && state.items.isEmpty()) {
                item {
                    EmptyState(
                        message = stringResource(R.string.helpdesk_empty),
                        hint = stringResource(R.string.helpdesk_empty_hint),
                        icon = Icons.Outlined.SupportAgent,
                    )
                }
            }
            items(state.items, key = { it.id }) { report -> ReportRow(report, onOpenReport) }
            if (state.nextCursor != null) {
                item {
                    OutlinedButton(onClick = onLoadMore, enabled = !state.loadingMore, modifier = Modifier.fillMaxWidth()) {
                        Text(stringResource(R.string.helpdesk_load_more))
                    }
                }
            }
            item {
                HelpdeskCard {
                    Text(
                        stringResource(R.string.helpdesk_computer_hint),
                        style = MaterialTheme.typography.bodyMedium,
                    )
                    OutlinedButton(onClick = onComputerCode, modifier = Modifier.fillMaxWidth().testTag("helpdesk-computer")) {
                        Text(stringResource(R.string.helpdesk_computer))
                    }
                }
            }
        }
    }
}

@Composable
private fun ReportRow(report: HelpdeskReportSummary, onOpen: (String) -> Unit) {
    HelpdeskCard(modifier = Modifier.clickable(role = Role.Button) { onOpen(report.id) }.testTag("helpdesk-report-${report.number}")) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.spacedBy(AbastevoSpacing.sm),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text(
                "${stringResource(R.string.helpdesk_number, report.number)} · ${stringResource(categoryText(report.category))}",
                modifier = Modifier.weight(1f),
                style = MaterialTheme.typography.labelMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
            if (report.unread) {
                Surface(shape = MaterialTheme.shapes.small, color = MaterialTheme.colorScheme.primary) {
                    Text(
                        stringResource(R.string.helpdesk_unread),
                        modifier = Modifier.padding(horizontal = 8.dp, vertical = 2.dp),
                        style = MaterialTheme.typography.labelSmall,
                        color = MaterialTheme.colorScheme.onPrimary,
                    )
                }
            }
        }
        Text(
            report.subject,
            style = MaterialTheme.typography.titleMedium,
            fontWeight = if (report.unread) FontWeight.Bold else FontWeight.Medium,
        )
        Text(
            "${stringResource(statusText(report.status))} · ${dateTimeText(report.lastMessageAtMillis)}",
            style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
    }
}

@Composable
private fun ComputerCodeDialog(computer: ComputerCodeState, onNewCode: () -> Unit, onDismiss: () -> Unit) {
    var now by remember { mutableLongStateOf(System.currentTimeMillis()) }
    LaunchedEffect(computer.code) {
        while (computer.code != null) {
            now = System.currentTimeMillis()
            delay(1_000)
        }
    }
    val left = computer.code?.let { ((it.expiresAtMillis - now) / 1_000).coerceAtLeast(0) }
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(stringResource(R.string.helpdesk_computer_code_title)) },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.sm)) {
                when {
                    computer.loading -> LoadingState()
                    computer.error != null -> HelpdeskErrorText(stringResource(errorText(computer.error)))
                    computer.code != null && left == 0L -> Text(stringResource(R.string.helpdesk_computer_expired))
                    computer.code != null -> {
                        Text(stringResource(R.string.helpdesk_computer_address, HELPDESK_COMPUTER_ADDRESS))
                        SelectionContainer {
                            Text(
                                computer.code.code.chunked(4).joinToString(" "),
                                style = MaterialTheme.typography.headlineMedium,
                                fontFamily = FontFamily.Monospace,
                                fontWeight = FontWeight.Bold,
                                modifier = Modifier.testTag("helpdesk-code"),
                            )
                        }
                        Text(
                            stringResource(
                                R.string.helpdesk_computer_expires,
                                "%d:%02d".format((left ?: 0) / 60, (left ?: 0) % 60),
                            ),
                            style = MaterialTheme.typography.bodySmall,
                        )
                    }
                }
                Text(stringResource(R.string.helpdesk_computer_warning), style = MaterialTheme.typography.bodySmall)
            }
        },
        confirmButton = { TextButton(onClick = onDismiss) { Text(stringResource(R.string.helpdesk_viewer_close)) } },
        dismissButton = {
            if (!computer.loading && (computer.error != null || left == 0L)) {
                TextButton(onClick = onNewCode) { Text(stringResource(R.string.helpdesk_computer_new_code)) }
            }
        },
    )
}
