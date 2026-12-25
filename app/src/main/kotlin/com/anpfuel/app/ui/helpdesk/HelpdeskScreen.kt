@file:OptIn(ExperimentalMaterial3Api::class, ExperimentalLayoutApi::class)

package com.anpfuel.app.ui.helpdesk

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Edit
import androidx.compose.material.icons.outlined.ChevronRight
import androidx.compose.material.icons.outlined.Computer
import androidx.compose.material.icons.outlined.SupportAgent
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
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
import com.anpfuel.app.ui.designsystem.OutlinedButton
import com.anpfuel.app.ui.designsystem.TextButton
import com.anpfuel.app.ui.theme.AbastevoSpacing
import com.anpfuel.app.ui.theme.LocalAbastevoActionColors
import com.anpfuel.domain.helpdesk.HelpdeskReportSummary
import com.anpfuel.domain.helpdesk.HelpdeskView

@Composable
fun HelpdeskScreen(
    onNavigateBack: () -> Unit,
    onNewReport: () -> Unit,
    onOpenReport: (String) -> Unit,
    onSignIn: () -> Unit,
    modifier: Modifier = Modifier,
    viewModel: HelpdeskViewModel = hiltViewModel(),
    switcher: HelpdeskViewSwitchViewModel = hiltViewModel(),
) {
    val state by viewModel.state.collectAsStateWithLifecycle()
    val view by switcher.view.collectAsStateWithLifecycle()
    LifecycleEventEffect(Lifecycle.Event.ON_RESUME) { viewModel.refresh() }

    HelpdeskListContent(
        state = state,
        view = view,
        onChooseView = switcher::choose,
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
        ComputerCodeSheet(it, onNewCode = viewModel::requestComputerCode, onDismiss = viewModel::dismissComputerCode)
    }
}

@Composable
internal fun HelpdeskListContent(
    state: HelpdeskListState,
    view: HelpdeskView,
    onChooseView: (HelpdeskView) -> Unit,
    onNavigateBack: () -> Unit,
    onNewReport: () -> Unit,
    onOpenReport: (String) -> Unit,
    onSignIn: () -> Unit,
    onRetry: () -> Unit,
    onLoadMore: () -> Unit,
    onComputerCode: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val inbox = view == HelpdeskView.CONVERSA && !state.signedOut
    AnpScaffold(
        modifier = modifier.fillMaxSize(),
        topBar = {
            Column {
                AnpTopAppBar(
                    title = { HelpdeskBarTitle(stringResource(R.string.helpdesk_title)) },
                    onNavigateUp = onNavigateBack,
                    actions = {
                        if (inbox) {
                            IconButton(onClick = onComputerCode, modifier = Modifier.testTag("helpdesk-computer-action")) {
                                Icon(Icons.Outlined.Computer, contentDescription = stringResource(R.string.helpdesk_computer))
                            }
                        }
                    },
                )
                if (!state.signedOut) HelpdeskViewSwitch(view, onChooseView)
            }
        },
        floatingActionButton = {
            if (inbox && state.offersNewReport) NewReportButton(enabled = !state.atOpenLimit, onClick = onNewReport)
        },
        containerColor = if (inbox) MaterialTheme.colorScheme.surface else MaterialTheme.colorScheme.background,
    ) { padding ->
        val content = Modifier.fillMaxSize().padding(padding)
        when {
            state.signedOut -> Box(content.padding(AbastevoSpacing.screenGutter)) {
                EmptyState(
                    message = stringResource(R.string.helpdesk_sign_in),
                    icon = Icons.Outlined.SupportAgent,
                    actionLabel = stringResource(R.string.helpdesk_sign_in_action),
                    onAction = onSignIn,
                )
            }
            view == HelpdeskView.CONVERSA -> Inbox(state, onOpenReport, onRetry, onLoadMore, onComputerCode, content)
            else -> Protocols(state, onNewReport, onOpenReport, onRetry, onLoadMore, onComputerCode, content)
        }
    }
}

/** Loading, a failed read and an account without reports, the same in both views. */
private fun LazyListScope.listStates(state: HelpdeskListState, onRetry: () -> Unit, padding: PaddingValues) {
    if (state.loading) item { LoadingState() }
    state.error?.let { error ->
        item {
            HelpdeskCard(modifier = Modifier.padding(padding)) {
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
                modifier = Modifier.padding(padding),
            )
        }
    }
}

private fun LazyListScope.loadMore(state: HelpdeskListState, onLoadMore: () -> Unit, padding: PaddingValues) {
    if (state.nextCursor == null) return
    item {
        OutlinedButton(
            onClick = onLoadMore,
            enabled = !state.loadingMore,
            modifier = Modifier.fillMaxWidth().padding(padding),
        ) { Text(stringResource(R.string.helpdesk_load_more)) }
    }
}

/** How many reports are open, or why no other can be opened (B-BR-HELP-01). */
@Composable
private fun OpenCount(state: HelpdeskListState, modifier: Modifier = Modifier) {
    val text = when {
        state.atOpenLimit -> stringResource(R.string.helpdesk_open_limit_reached, state.openCount)
        state.openLimit > 0 -> stringResource(R.string.helpdesk_open_count, state.openCount, state.openLimit)
        else -> return
    }
    Text(
        text,
        modifier = modifier,
        style = MaterialTheme.typography.bodySmall,
        color = MaterialTheme.colorScheme.onSurfaceVariant,
    )
}

/** Conversa: the reports like the inbox of a messenger. */
@Composable
private fun Inbox(
    state: HelpdeskListState,
    onOpenReport: (String) -> Unit,
    onRetry: () -> Unit,
    onLoadMore: () -> Unit,
    onComputerCode: () -> Unit,
    modifier: Modifier,
) {
    val gutter = PaddingValues(horizontal = AbastevoSpacing.screenGutter, vertical = AbastevoSpacing.sm)
    // Room for the button that floats over the end of the list.
    LazyColumn(modifier = modifier, contentPadding = PaddingValues(bottom = 96.dp)) {
        if (state.openLimit > 0) {
            item {
                OpenCount(state, Modifier.padding(horizontal = AbastevoSpacing.screenGutter, vertical = 10.dp))
                HorizontalDivider(color = MaterialTheme.colorScheme.outlineVariant)
            }
        }
        listStates(state, onRetry, gutter)
        items(state.items, key = { it.id }) { report ->
            InboxRow(report, onOpenReport)
            HorizontalDivider(color = MaterialTheme.colorScheme.outlineVariant, modifier = Modifier.padding(start = 76.dp))
        }
        loadMore(state, onLoadMore, gutter)
        item {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .clickable(role = Role.Button, onClick = onComputerCode)
                    .testTag("helpdesk-computer")
                    .heightIn(min = 56.dp)
                    .padding(horizontal = AbastevoSpacing.screenGutter, vertical = AbastevoSpacing.md),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Icon(Icons.Outlined.Computer, contentDescription = null)
                Spacer(Modifier.width(AbastevoSpacing.lg))
                Text(
                    stringResource(R.string.helpdesk_computer),
                    modifier = Modifier.weight(1f),
                    style = MaterialTheme.typography.titleSmall,
                )
                Icon(Icons.Outlined.ChevronRight, contentDescription = null)
            }
        }
    }
}

@Composable
private fun InboxRow(report: HelpdeskReportSummary, onOpen: (String) -> Unit) {
    val ink = MaterialTheme.colorScheme.primary
    val paper = MaterialTheme.colorScheme.surface
    val muted = MaterialTheme.colorScheme.onSurfaceVariant
    val strong = MaterialTheme.colorScheme.onSurface
    val unread = report.unread
    val large = largeText()
    val time: @Composable () -> Unit = {
        Text(
            inboxTimeText(report.lastMessageAtMillis, currentLocale()),
            style = MaterialTheme.typography.labelMedium,
            color = if (unread) strong else muted,
        )
    }
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .clickable(role = Role.Button) { onOpen(report.id) }
            .testTag("helpdesk-report-${report.number}")
            .padding(horizontal = AbastevoSpacing.screenGutter, vertical = AbastevoSpacing.md),
    ) {
        Box(
            Modifier.size(48.dp).clip(CircleShape).background(if (unread) ink else paper).border(1.5.dp, ink, CircleShape),
            contentAlignment = Alignment.Center,
        ) {
            Icon(
                categoryIcon(report.category),
                contentDescription = null,
                tint = if (unread) MaterialTheme.colorScheme.onPrimary else ink,
            )
        }
        Spacer(Modifier.width(AbastevoSpacing.md))
        Column(Modifier.weight(1f)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text(
                    report.subject,
                    modifier = Modifier.weight(1f),
                    style = MaterialTheme.typography.titleMedium,
                    fontWeight = if (unread) FontWeight.ExtraBold else FontWeight.Medium,
                    maxLines = if (large) 2 else 1,
                    overflow = TextOverflow.Ellipsis,
                )
                if (!large) {
                    Spacer(Modifier.width(AbastevoSpacing.sm))
                    time()
                }
            }
            // With large text the date would leave no room for the subject.
            if (large) time()
            val preview = inboxPreview(report)
            if (preview != null || unread) {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Text(
                        preview?.let { inboxPreviewText(it) }.orEmpty(),
                        modifier = Modifier.weight(1f),
                        style = MaterialTheme.typography.bodyMedium,
                        fontWeight = if (unread) FontWeight.SemiBold else FontWeight.Normal,
                        color = if (unread) strong else muted,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                    if (unread) {
                        val label = stringResource(R.string.helpdesk_unread)
                        Spacer(Modifier.width(10.dp))
                        Box(Modifier.size(12.dp).clip(CircleShape).background(ink).semantics { contentDescription = label })
                    }
                }
            }
            Text(
                "${stringResource(categoryText(report.category))} · ${stringResource(statusText(report.status))}",
                style = MaterialTheme.typography.labelSmall,
                color = muted,
            )
        }
    }
}

@Composable
private fun NewReportButton(enabled: Boolean, onClick: () -> Unit) {
    val action = LocalAbastevoActionColors.current
    Surface(
        onClick = onClick,
        enabled = enabled,
        modifier = Modifier.testTag("helpdesk-new"),
        shape = RoundedCornerShape(20.dp),
        color = if (enabled) action.container else MaterialTheme.colorScheme.surface,
        contentColor = if (enabled) action.content else MaterialTheme.colorScheme.onSurfaceVariant,
        border = if (enabled) null else BorderStroke(1.5.dp, MaterialTheme.colorScheme.outline),
        shadowElevation = if (enabled) 6.dp else 0.dp,
    ) {
        Row(
            Modifier.heightIn(min = 56.dp).padding(horizontal = 20.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Icon(Icons.Filled.Edit, contentDescription = null, modifier = Modifier.size(20.dp))
            Spacer(Modifier.width(10.dp))
            Text(stringResource(R.string.helpdesk_new), style = MaterialTheme.typography.labelLarge)
        }
    }
}

/** Protocolo: each report as a numbered protocol with its progress. */
@Composable
private fun Protocols(
    state: HelpdeskListState,
    onNewReport: () -> Unit,
    onOpenReport: (String) -> Unit,
    onRetry: () -> Unit,
    onLoadMore: () -> Unit,
    onComputerCode: () -> Unit,
    modifier: Modifier,
) {
    val none = PaddingValues(0.dp)
    LazyColumn(
        modifier = modifier,
        contentPadding = PaddingValues(AbastevoSpacing.screenGutter),
        verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.sm),
    ) {
        item {
            // The button goes under the title when the two do not fit side by side.
            FlowRow(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.sm),
            ) {
                Column(Modifier.align(Alignment.CenterVertically).padding(end = AbastevoSpacing.sm)) {
                    Text(stringResource(R.string.helpdesk_list_heading), style = MaterialTheme.typography.titleMedium)
                    OpenCount(state)
                }
                if (state.offersNewReport) {
                    HelpdeskPrimaryButton(
                        onClick = onNewReport,
                        enabled = !state.atOpenLimit,
                        modifier = Modifier.align(Alignment.CenterVertically).testTag("helpdesk-new"),
                    ) { Text(stringResource(R.string.helpdesk_new)) }
                }
            }
        }
        listStates(state, onRetry, none)
        items(state.items, key = { it.id }) { report -> ProtocolRow(report, onOpenReport) }
        loadMore(state, onLoadMore, none)
        item {
            OutlinedButton(onClick = onComputerCode, modifier = Modifier.fillMaxWidth().testTag("helpdesk-computer")) {
                Icon(Icons.Outlined.Computer, contentDescription = null, modifier = Modifier.size(20.dp))
                Spacer(Modifier.width(AbastevoSpacing.sm))
                Text(stringResource(R.string.helpdesk_computer))
            }
        }
    }
}

@Composable
private fun ProtocolRow(report: HelpdeskReportSummary, onOpen: (String) -> Unit) {
    val muted = MaterialTheme.colorScheme.onSurfaceVariant
    HelpdeskCard(
        modifier = Modifier
            .clip(RoundedCornerShape(16.dp))
            .clickable(role = Role.Button) { onOpen(report.id) }
            .testTag("helpdesk-report-${report.number}"),
    ) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Text(
                "#${report.number}",
                style = MaterialTheme.typography.headlineSmall,
                fontWeight = FontWeight.ExtraBold,
            )
            Spacer(Modifier.width(AbastevoSpacing.sm))
            Text(
                stringResource(categoryText(report.category)),
                modifier = Modifier.weight(1f),
                style = MaterialTheme.typography.labelMedium,
                color = muted,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            if (report.unread) {
                HelpdeskPill(stringResource(R.string.helpdesk_unread))
            } else {
                Text(
                    stampText(report.lastMessageAtMillis, currentLocale()),
                    style = MaterialTheme.typography.labelSmall,
                    color = muted,
                )
            }
        }
        Text(
            report.subject,
            style = MaterialTheme.typography.titleSmall,
            fontWeight = if (report.unread) FontWeight.Bold else FontWeight.Medium,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
        Text(stringResource(statusText(report.status)), style = MaterialTheme.typography.bodySmall, color = muted)
        HelpdeskStepBar(report.status, spoken = false)
    }
}
