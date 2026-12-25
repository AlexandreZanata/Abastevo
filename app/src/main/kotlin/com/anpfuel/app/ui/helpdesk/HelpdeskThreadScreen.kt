@file:OptIn(ExperimentalMaterial3Api::class, ExperimentalLayoutApi::class)

package com.anpfuel.app.ui.helpdesk

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.isImeVisible
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.text.selection.LocalTextSelectionColors
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.text.selection.TextSelectionColors
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.MoreVert
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshots.Snapshot
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.LayoutDirection
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.hilt.navigation.compose.hiltViewModel
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LifecycleEventEffect
import androidx.lifecycle.compose.LifecycleStartEffect
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.anpfuel.app.R
import com.anpfuel.app.ui.components.AnpScaffold
import com.anpfuel.app.ui.components.AnpTopAppBar
import com.anpfuel.app.ui.components.LoadingState
import com.anpfuel.app.ui.designsystem.TextButton
import com.anpfuel.app.ui.theme.AbastevoSpacing
import com.anpfuel.app.ui.theme.LocalAbastevoChromeColors
import com.anpfuel.domain.helpdesk.HelpdeskAuthor
import com.anpfuel.domain.helpdesk.HelpdeskError
import com.anpfuel.domain.helpdesk.HelpdeskFile
import com.anpfuel.domain.helpdesk.HelpdeskMessage
import com.anpfuel.domain.helpdesk.HelpdeskReport
import com.anpfuel.domain.helpdesk.HelpdeskRules
import com.anpfuel.domain.helpdesk.HelpdeskStatus
import com.anpfuel.domain.helpdesk.HelpdeskView

/** What both forms of a report can do with it. */
internal class ThreadActions(
    val answer: () -> Unit,
    val editReply: (String) -> Unit,
    val send: () -> Unit,
    val close: () -> Unit,
    val open: (HelpdeskFile) -> Unit,
    val thumbnail: suspend (HelpdeskFile) -> ByteArray?,
    val retry: () -> Unit,
    val signIn: () -> Unit,
)

@Composable
fun HelpdeskThreadScreen(
    onNavigateBack: () -> Unit,
    onSignIn: () -> Unit,
    modifier: Modifier = Modifier,
    viewModel: HelpdeskThreadViewModel = hiltViewModel(),
    switcher: HelpdeskViewSwitchViewModel = hiltViewModel(),
) {
    val state by viewModel.state.collectAsStateWithLifecycle()
    val draft by viewModel.draft.collectAsStateWithLifecycle()
    val view by switcher.view.collectAsStateWithLifecycle()
    var closing by rememberSaveable { mutableStateOf(false) }
    LifecycleEventEffect(Lifecycle.Event.ON_RESUME) { viewModel.refresh() }
    // The report is read again only while this screen is shown.
    LifecycleStartEffect(viewModel) {
        viewModel.watch()
        onStopOrDispose { viewModel.unwatch() }
    }
    // Held above the two forms, so that changing the view keeps a recording to review.
    val attachments = rememberHelpdeskAttachments(viewModel.reportId, draft, viewModel.composer)
    val actions = ThreadActions(
        answer = viewModel::answer,
        editReply = viewModel::editReply,
        send = viewModel::send,
        close = { closing = true },
        open = viewModel::open,
        thumbnail = viewModel::thumbnail,
        retry = viewModel::refresh,
        signIn = onSignIn,
    )
    // Each form keeps its own place when the person switches between them.
    val conversation = rememberLazyListState()
    val timeline = rememberLazyListState()

    AnpScaffold(
        modifier = modifier.fillMaxSize(),
        topBar = {
            HelpdeskBars {
                when (view) {
                    HelpdeskView.CONVERSA -> ConversationTopBar(state, draft, actions, onNavigateBack)
                    HelpdeskView.PROTOCOLO -> AnpTopAppBar(
                        title = { HelpdeskBarTitle(stringResource(R.string.helpdesk_view_protocol)) },
                        onNavigateUp = onNavigateBack,
                    )
                }
                HelpdeskViewSwitch(view, switcher::choose)
            }
        },
    ) { padding ->
        val content = Modifier.fillMaxSize().padding(padding)
        val report = state.report
        when {
            report == null -> Column(
                content.verticalScroll(rememberScrollState()).padding(AbastevoSpacing.screenGutter),
                verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.md),
            ) {
                if (state.loading) LoadingState()
                state.error?.let { ThreadError(it, actions) }
            }
            view == HelpdeskView.CONVERSA -> Conversation(state, report, draft, attachments, actions, conversation, content)
            else -> Timeline(state, report, draft, attachments, actions, timeline, content)
        }
    }

    if (closing) {
        AlertDialog(
            onDismissRequest = { closing = false },
            containerColor = MaterialTheme.colorScheme.surface,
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
private fun ThreadError(error: HelpdeskError, actions: ThreadActions) {
    HelpdeskCard {
        HelpdeskErrorText(stringResource(errorText(error)))
        if (error == HelpdeskError.SIGNED_OUT) {
            TextButton(onClick = actions.signIn) { Text(stringResource(R.string.helpdesk_sign_in_action)) }
        } else {
            TextButton(onClick = actions.retry) { Text(stringResource(R.string.action_retry)) }
        }
    }
}

/** What a resolved or closed report says, or null. */
private fun endNote(status: HelpdeskStatus): Int? = when (status) {
    HelpdeskStatus.RESOLVED -> R.string.helpdesk_resolved_note
    HelpdeskStatus.CLOSED -> R.string.helpdesk_closed_note
    HelpdeskStatus.WAITING_SUPPORT, HelpdeskStatus.WAITING_USER -> null
}

/** The category and what was sent about the phone, when there is something to tell. */
@Composable
private fun aboutText(report: HelpdeskReport): String {
    val category = stringResource(categoryText(report.summary.category))
    val phone = report.diagnostics
    if (phone.appVersion.isBlank()) return category
    val sent = stringResource(R.string.helpdesk_diagnostics, phone.appVersion, phone.osVersion, phone.deviceModel)
    return "$category · $sent"
}

/** True when the list rested at its newest end before [key] changed. */
@Composable
private fun rememberWasAtEnd(key: Any?, atEnd: () -> Boolean): Boolean =
    remember(key) { Snapshot.withoutReadObservation(atEnd) }

@Composable
private fun ConversationTopBar(
    state: HelpdeskThreadState,
    draft: HelpdeskDraftState,
    actions: ThreadActions,
    onNavigateBack: () -> Unit,
) {
    val report = state.report
    var menu by rememberSaveable { mutableStateOf(false) }
    // The bar has one height: with large text only the subject fits in it, and the rest goes under it.
    val large = largeText()
    AnpTopAppBar(
        title = {
            if (report == null) {
                HelpdeskBarTitle(stringResource(R.string.helpdesk_title))
            } else {
                Column {
                    Text(
                        report.summary.subject,
                        style = MaterialTheme.typography.titleMedium,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                    if (!large) {
                        Text(
                            numberAndStatus(report),
                            style = MaterialTheme.typography.labelMedium,
                            color = LocalAbastevoChromeColors.current.contentMuted,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                }
            }
        },
        onNavigateUp = onNavigateBack,
        actions = {
            if (report != null && !state.closed) {
                Box {
                    IconButton(onClick = { menu = true }, modifier = Modifier.testTag("helpdesk-more")) {
                        Icon(Icons.Filled.MoreVert, contentDescription = stringResource(R.string.helpdesk_more_options))
                    }
                    DropdownMenu(
                        expanded = menu,
                        onDismissRequest = { menu = false },
                        containerColor = MaterialTheme.colorScheme.surface,
                    ) {
                        DropdownMenuItem(
                            text = { Text(stringResource(R.string.helpdesk_close)) },
                            enabled = !state.closing && !draft.sending,
                            onClick = {
                                menu = false
                                actions.close()
                            },
                            modifier = Modifier.testTag("helpdesk-close"),
                        )
                    }
                }
            }
        },
    )
    if (large && report != null) {
        val chrome = LocalAbastevoChromeColors.current
        Surface(color = chrome.container, contentColor = chrome.contentMuted, modifier = Modifier.fillMaxWidth()) {
            Text(
                numberAndStatus(report),
                modifier = Modifier.padding(horizontal = AbastevoSpacing.screenGutter, vertical = AbastevoSpacing.xs),
                style = MaterialTheme.typography.labelMedium,
            )
        }
    }
}

@Composable
private fun numberAndStatus(report: HelpdeskReport): String {
    val number = stringResource(R.string.helpdesk_number, report.summary.number)
    val status = stringResource(statusText(report.summary.status))
    return "$number · $status"
}

/** Conversa: the messages anchored at the newest one, with the composer under them. */
@Composable
internal fun Conversation(
    state: HelpdeskThreadState,
    report: HelpdeskReport,
    draft: HelpdeskDraftState,
    attachments: HelpdeskAttachments,
    actions: ThreadActions,
    list: LazyListState,
    modifier: Modifier = Modifier,
) {
    val rows = remember(report.messages) { conversationRows(report.messages) }
    val newest = report.messages.lastOrNull()?.id to report.summary.status
    // The list starts at the newest message; it moves there again only for a person who was there.
    val wasAtEnd = rememberWasAtEnd(newest) { !list.canScrollBackward }
    LaunchedEffect(newest) { if (wasAtEnd) list.scrollToItem(0) }
    // After a reply from here, also for a person who had scrolled up.
    var sent by rememberSaveable { mutableIntStateOf(state.sent) }
    LaunchedEffect(state.sent) {
        if (state.sent != sent) {
            sent = state.sent
            list.scrollToItem(0)
        }
    }

    val large = largeText()
    BoxWithConstraints(modifier) {
        val cap = composerCap(maxHeight, large)
        Column(Modifier.fillMaxSize()) {
            LazyColumn(
                state = list,
                reverseLayout = true,
                modifier = Modifier.weight(1f).fillMaxWidth(),
                contentPadding = PaddingValues(horizontal = AbastevoSpacing.md, vertical = AbastevoSpacing.sm),
                // A short conversation also sits above the composer.
                verticalArrangement = Arrangement.spacedBy(6.dp, Alignment.Bottom),
            ) {
                state.error?.let { error -> item(key = "error") { ThreadError(error, actions) } }
                endNote(report.summary.status)?.let { note ->
                    item(key = "note") { CenteredNote(stringResource(note)) }
                }
                items(
                    rows,
                    key = { row ->
                        when (row) {
                            is ThreadRow.Message -> row.message.id
                            is ThreadRow.Day -> "day-${row.atMillis}"
                        }
                    },
                ) { row ->
                    when (row) {
                        is ThreadRow.Day -> DayMark(dayText(row.atMillis))
                        is ThreadRow.Message -> MessageBubble(row.message, actions)
                    }
                }
                item(key = "about") { CenteredNote(aboutText(report)) }
            }
            if (!state.closed) {
                PinnedComposer(
                    cap = cap,
                    above = {
                        HelpdeskRecordingNotice(attachments)
                        if (draft.preparing) HelpdeskPreparing()
                        if (draft.files.isNotEmpty()) {
                            HelpdeskDraftStrip(attachments, width = 68.dp, height = 68.dp, protocol = false)
                        }
                    },
                ) {
                    DraftProblemText(draft, actions.signIn, Modifier.padding(horizontal = AbastevoSpacing.sm))
                    HelpdeskComposerRow(
                        text = draft.body,
                        placeholder = stringResource(R.string.helpdesk_reply_hint),
                        draft = draft,
                        attachments = attachments,
                        sendEnabled = !draft.busy && HelpdeskRules.isBody(draft.body),
                        onChange = actions.editReply,
                        onSend = actions.send,
                    )
                }
            } else if (draft.unsentOn(state.closed)) {
                Surface(color = MaterialTheme.colorScheme.surface, modifier = Modifier.fillMaxWidth()) {
                    Column {
                        HorizontalDivider(color = MaterialTheme.colorScheme.outlineVariant)
                        Column(
                            Modifier.heightIn(max = cap).verticalScroll(rememberScrollState())
                                .padding(AbastevoSpacing.md),
                        ) { UnsentReply(draft) }
                    }
                }
            }
        }
    }
}

/** What was written or chosen for a report that ended meanwhile, to be read and copied. */
@Composable
private fun UnsentReply(draft: HelpdeskDraftState) {
    Column(
        modifier = Modifier.testTag("helpdesk-unsent"),
        verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.sm),
    ) {
        HelpdeskErrorText(stringResource(R.string.helpdesk_unsent))
        if (draft.body.isNotBlank()) HelpdeskCard { MessageBody(draft.body) }
        if (draft.files.isNotEmpty()) {
            Text(
                stringResource(R.string.helpdesk_unsent_files, draft.files.size),
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
    }
}

/** The pill above the messages of one day. */
@Composable
private fun DayMark(text: String) {
    Box(Modifier.fillMaxWidth(), contentAlignment = Alignment.Center) {
        Surface(
            shape = CircleShape,
            color = MaterialTheme.colorScheme.surface,
            border = BorderStroke(1.dp, MaterialTheme.colorScheme.outlineVariant),
        ) {
            Text(
                text,
                modifier = Modifier.padding(horizontal = AbastevoSpacing.md, vertical = 2.dp),
                style = MaterialTheme.typography.labelMedium,
            )
        }
    }
}

@Composable
private fun CenteredNote(text: String) {
    Text(
        text,
        modifier = Modifier.fillMaxWidth().padding(horizontal = AbastevoSpacing.lg, vertical = 2.dp),
        textAlign = TextAlign.Center,
        style = MaterialTheme.typography.labelSmall,
        color = MaterialTheme.colorScheme.onSurfaceVariant,
    )
}

@Composable
private fun MessageBubble(message: HelpdeskMessage, actions: ThreadActions) {
    val mine = message.author == HelpdeskAuthor.OWNER
    HelpdeskBubble(mine) {
        if (!mine) {
            Text(
                stringResource(R.string.helpdesk_author_support),
                style = MaterialTheme.typography.labelMedium,
                fontWeight = FontWeight.ExtraBold,
            )
        }
        if (message.files.isNotEmpty()) {
            FlowRow(
                horizontalArrangement = Arrangement.spacedBy(6.dp),
                verticalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                message.files.forEach { file ->
                    HelpdeskFileTile(file, actions.thumbnail, actions.open, width = 120.dp, height = 90.dp, caption = false)
                }
            }
        }
        if (mine) {
            // A selection in the black bubble has to be seen on black.
            val selection = TextSelectionColors(
                handleColor = MaterialTheme.colorScheme.primary,
                backgroundColor = MaterialTheme.colorScheme.onPrimary.copy(alpha = 0.4f),
            )
            CompositionLocalProvider(LocalTextSelectionColors provides selection) { MessageBody(message.body) }
        } else {
            MessageBody(message.body)
        }
        Text(
            clockText(message.createdAtMillis, currentLocale()),
            modifier = Modifier.align(Alignment.End),
            style = MaterialTheme.typography.labelSmall,
        )
    }
}

/** Plain text: what people and support write is never read as markup or as a link. */
@Composable
private fun MessageBody(body: String) {
    if (body.isEmpty()) return
    SelectionContainer { Text(body, style = MaterialTheme.typography.bodyMedium) }
}

/** What an entry of the protocol says happened. */
internal fun timelineText(index: Int, author: HelpdeskAuthor): Int = when {
    author == HelpdeskAuthor.SUPPORT -> R.string.helpdesk_timeline_support
    index == 0 -> R.string.helpdesk_timeline_opened
    else -> R.string.helpdesk_timeline_you
}

/** Protocolo: the protocol sheet, then what happened in order, then the answer. */
@Composable
internal fun Timeline(
    state: HelpdeskThreadState,
    report: HelpdeskReport,
    draft: HelpdeskDraftState,
    attachments: HelpdeskAttachments,
    actions: ThreadActions,
    list: LazyListState,
    modifier: Modifier = Modifier,
) {
    var focus by remember { mutableIntStateOf(0) }
    val field = remember { FocusRequester() }
    // Once open the answer stays open, so that a field being rewritten does not leave under the finger.
    val replying = !state.closed && (state.answering || draft.hasContent || attachments.recordingToShow)
    val newest = report.messages.lastOrNull()?.id
    var seen by rememberSaveable { mutableStateOf<String?>(null) }
    val wasAtEnd = rememberWasAtEnd(newest) { !list.canScrollForward }
    LaunchedEffect(newest) {
        // The first time the sheet is at the top; later a new entry is followed only from the end.
        if (seen != null && seen != newest && wasAtEnd) list.scrollToEnd()
        seen = newest
    }
    var sent by rememberSaveable { mutableIntStateOf(state.sent) }
    LaunchedEffect(state.sent) {
        if (state.sent != sent) {
            sent = state.sent
            list.scrollToEnd()
        }
    }
    LaunchedEffect(focus) {
        if (focus == 0) return@LaunchedEffect
        list.scrollToEnd()
        withFrameNanos {}
        // On a very low screen the buttons that follow the reply fill the list by themselves, and a
        // reply that is not there cannot take the focus.
        if (list.layoutInfo.visibleItemsInfo.none { it.key == "reply" }) {
            list.scrollToItem((list.layoutInfo.totalItemsCount - 2).coerceAtLeast(0))
            withFrameNanos {}
        }
        runCatching { field.requestFocus() }
    }

    val keyboard = WindowInsets.isImeVisible
    val large = largeText()
    val buttons: @Composable (Modifier) -> Unit = { place ->
        ProtocolActions(
            replying = replying,
            closing = state.closing,
            draft = draft,
            actions = actions,
            onAnswer = {
                actions.answer()
                focus++
            },
            modifier = place,
        )
    }
    BoxWithConstraints(modifier) {
        val pinned = protocolActionsPinned(maxHeight, keyboard, large)
        Column(Modifier.fillMaxSize()) {
            LazyColumn(
                state = list,
                modifier = Modifier.weight(1f).fillMaxWidth(),
                contentPadding = PaddingValues(horizontal = AbastevoSpacing.screenGutter, vertical = 10.dp),
            ) {
                state.error?.let { error ->
                    item(key = "error") {
                        Column(Modifier.padding(bottom = AbastevoSpacing.md)) { ThreadError(error, actions) }
                    }
                }
                item(key = "sheet") { ProtocolSheet(report) }
                val entries = report.messages.size
                items(entries, key = { report.messages[it].id }) { index ->
                    TimelineEntry(index, report.messages[index], last = index == entries - 1, actions = actions)
                }
                endNote(report.summary.status)?.let { note ->
                    item(key = "note") {
                        Text(
                            stringResource(note),
                            modifier = Modifier.padding(bottom = AbastevoSpacing.sm),
                            style = MaterialTheme.typography.bodyMedium,
                        )
                    }
                }
                if (replying) {
                    item(key = "reply") { ReplyForm(draft, attachments, actions, field) }
                }
                if (draft.unsentOn(state.closed)) {
                    item(key = "unsent") { UnsentReply(draft) }
                }
                if (!state.closed && !pinned) {
                    item(key = "actions") { buttons(Modifier.padding(top = AbastevoSpacing.sm)) }
                }
            }
            if (!state.closed && pinned) {
                Surface(color = MaterialTheme.colorScheme.surface, modifier = Modifier.fillMaxWidth()) {
                    Column {
                        HorizontalDivider(color = MaterialTheme.colorScheme.outlineVariant)
                        buttons(
                            Modifier.padding(horizontal = AbastevoSpacing.screenGutter, vertical = AbastevoSpacing.sm),
                        )
                    }
                }
            }
        }
    }
}

/** Closing and answering, side by side while the words fit and stacked when they do not. */
@Composable
private fun ProtocolActions(
    replying: Boolean,
    closing: Boolean,
    draft: HelpdeskDraftState,
    actions: ThreadActions,
    onAnswer: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val close: @Composable (Modifier) -> Unit = { modifier ->
        TextButton(
            onClick = actions.close,
            enabled = !closing && !draft.sending,
            modifier = modifier.testTag("helpdesk-close"),
        ) { Text(stringResource(R.string.helpdesk_close)) }
    }
    val answer: @Composable (Modifier) -> Unit = { modifier ->
        if (replying) {
            HelpdeskPrimaryButton(
                onClick = actions.send,
                enabled = !draft.busy && HelpdeskRules.isBody(draft.body),
                modifier = modifier.testTag("helpdesk-send"),
            ) { Text(stringResource(if (draft.sending) R.string.helpdesk_sending else R.string.helpdesk_send)) }
        } else {
            HelpdeskPrimaryButton(onClick = onAnswer, modifier = modifier.testTag("helpdesk-answer")) {
                Text(stringResource(R.string.helpdesk_answer))
            }
        }
    }
    val fontScale = LocalDensity.current.fontScale
    BoxWithConstraints(modifier.fillMaxWidth()) {
        if (maxWidth < SIDE_BY_SIDE * fontScale) {
            Column(verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.xs)) {
                answer(Modifier.fillMaxWidth())
                close(Modifier.fillMaxWidth())
            }
        } else {
            Row(
                horizontalArrangement = Arrangement.spacedBy(AbastevoSpacing.sm),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                close(Modifier)
                answer(Modifier.weight(1f))
            }
        }
    }
}

/** The width that both buttons of a protocol take at the normal text size. */
private val SIDE_BY_SIDE = 320.dp

private suspend fun LazyListState.scrollToEnd() {
    // One frame, so that an entry that has just appeared is counted.
    withFrameNanos {}
    val last = layoutInfo.totalItemsCount - 1
    if (last >= 0) scrollToItem(last, Int.MAX_VALUE / 2)
}

@Composable
private fun ProtocolSheet(report: HelpdeskReport) {
    HelpdeskCard(modifier = Modifier.padding(bottom = 14.dp)) {
        Text(
            stringResource(R.string.helpdesk_view_protocol).uppercase(currentLocale()),
            style = MaterialTheme.typography.labelSmall,
            letterSpacing = 2.sp,
        )
        Text("#${report.summary.number}", style = MaterialTheme.typography.displaySmall, fontWeight = FontWeight.ExtraBold)
        Text(report.summary.subject, style = MaterialTheme.typography.titleMedium)
        Text(
            aboutText(report),
            style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
        Text(stringResource(statusText(report.summary.status)), style = MaterialTheme.typography.titleSmall)
        HelpdeskStepBar(report.summary.status, dots = true)
    }
}

@Composable
private fun TimelineEntry(index: Int, message: HelpdeskMessage, last: Boolean, actions: ThreadActions) {
    val ink = MaterialTheme.colorScheme.primary
    val mine = message.author == HelpdeskAuthor.OWNER
    Row(
        Modifier.fillMaxWidth().drawBehind {
            if (!last) {
                val x = if (layoutDirection == LayoutDirection.Ltr) 9.dp.toPx() else size.width - 9.dp.toPx()
                drawLine(ink, Offset(x, 18.dp.toPx()), Offset(x, size.height), 2.dp.toPx())
            }
        },
        horizontalArrangement = Arrangement.spacedBy(AbastevoSpacing.md),
    ) {
        Box(Modifier.size(width = 18.dp, height = 18.dp), contentAlignment = Alignment.Center) {
            Box(
                Modifier.size(16.dp).clip(CircleShape)
                    .background(if (mine) ink else MaterialTheme.colorScheme.surface)
                    .border(3.dp, ink, CircleShape),
            )
        }
        Column(
            modifier = Modifier.weight(1f).padding(bottom = AbastevoSpacing.md),
            verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.xs),
        ) {
            Text(
                "${stampText(message.createdAtMillis, currentLocale())} · ${stringResource(timelineText(index, message.author))}",
                style = MaterialTheme.typography.labelMedium,
                fontWeight = FontWeight.Bold,
            )
            if (message.body.isNotEmpty()) HelpdeskCard { MessageBody(message.body) }
            if (message.files.isNotEmpty()) {
                FlowRow(
                    horizontalArrangement = Arrangement.spacedBy(AbastevoSpacing.sm),
                    verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.sm),
                ) {
                    message.files.forEach { file ->
                        HelpdeskFileTile(file, actions.thumbnail, actions.open, width = 140.dp, height = 104.dp, caption = true)
                    }
                }
            }
        }
    }
}

@Composable
private fun ReplyForm(
    draft: HelpdeskDraftState,
    attachments: HelpdeskAttachments,
    actions: ThreadActions,
    field: FocusRequester,
) {
    Column(verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.sm)) {
        val lines = protocolLines(largeText(), keyboardLeavesNoRoom())
        OutlinedTextField(
            value = draft.body,
            onValueChange = actions.editReply,
            enabled = !draft.sending,
            minLines = lines.first,
            maxLines = lines.last,
            label = { Text(stringResource(R.string.helpdesk_reply)) },
            supportingText = {
                Text(stringResource(R.string.helpdesk_counter, HelpdeskRules.characters(draft.body), HelpdeskRules.MAX_BODY))
            },
            keyboardOptions = KeyboardOptions(capitalization = KeyboardCapitalization.Sentences),
            colors = helpdeskFieldColors(),
            modifier = Modifier.fillMaxWidth().then(keptInView(draft.body)).focusRequester(field).testTag("helpdesk-body"),
        )
        HelpdeskDraftStrip(attachments, width = 74.dp, height = 96.dp, protocol = true)
        if (draft.preparing) HelpdeskPreparing()
        Text(
            stringResource(R.string.helpdesk_files_summary, draft.files.size, HelpdeskRules.MAX_FILES_PER_MESSAGE),
            style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
        HelpdeskRecordingNotice(attachments)
        DraftProblemText(draft, actions.signIn)
    }
}
