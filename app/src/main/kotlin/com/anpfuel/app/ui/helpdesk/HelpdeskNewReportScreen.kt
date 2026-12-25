@file:OptIn(ExperimentalMaterial3Api::class, ExperimentalLayoutApi::class)

package com.anpfuel.app.ui.helpdesk

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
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
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.ArrowUpward
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.hilt.navigation.compose.hiltViewModel
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LifecycleEventEffect
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.anpfuel.app.R
import com.anpfuel.app.ui.components.AnpScaffold
import com.anpfuel.app.ui.components.AnpTopAppBar
import com.anpfuel.app.ui.designsystem.FilterChip
import com.anpfuel.app.ui.designsystem.TextButton
import com.anpfuel.app.ui.theme.AbastevoSpacing
import com.anpfuel.domain.helpdesk.HelpdeskCategory
import com.anpfuel.domain.helpdesk.HelpdeskDiagnostics
import com.anpfuel.domain.helpdesk.HelpdeskError
import com.anpfuel.domain.helpdesk.HelpdeskRules
import com.anpfuel.domain.helpdesk.HelpdeskView

/** What the two forms of a new report can do with the draft. */
internal class NewReportActions(
    val choose: (HelpdeskCategory) -> Unit,
    val editSubject: (String) -> Unit,
    val editBody: (String) -> Unit,
    val send: () -> Unit,
    val signIn: () -> Unit,
)

@Composable
fun HelpdeskNewReportScreen(
    onNavigateBack: () -> Unit,
    onOpened: (String) -> Unit,
    onSignIn: () -> Unit,
    modifier: Modifier = Modifier,
    viewModel: HelpdeskNewReportViewModel = hiltViewModel(),
    switcher: HelpdeskViewSwitchViewModel = hiltViewModel(),
) {
    val draft by viewModel.draft.collectAsStateWithLifecycle()
    val opened by viewModel.opened.collectAsStateWithLifecycle()
    val view by switcher.view.collectAsStateWithLifecycle()
    LifecycleEventEffect(Lifecycle.Event.ON_RESUME) { viewModel.resume() }
    LaunchedEffect(opened) {
        opened?.let {
            viewModel.openedHandled()
            onOpened(it)
        }
    }
    // Held above the two forms, so that changing the view keeps a recording to review.
    val attachments = rememberHelpdeskAttachments(HelpdeskTargets.NEW, draft, viewModel.composer)
    val actions = NewReportActions(viewModel::choose, viewModel::editSubject, viewModel::editBody, viewModel::send, onSignIn)

    AnpScaffold(
        modifier = modifier.fillMaxSize(),
        topBar = {
            HelpdeskBars {
                AnpTopAppBar(
                    title = { HelpdeskBarTitle(stringResource(R.string.helpdesk_new)) },
                    onNavigateUp = onNavigateBack,
                )
                HelpdeskViewSwitch(view, switcher::choose)
            }
        },
    ) { padding ->
        val content = Modifier.fillMaxSize().padding(padding)
        when (view) {
            HelpdeskView.CONVERSA -> ConversationForm(draft, viewModel.diagnostics, attachments, actions, content)
            HelpdeskView.PROTOCOLO -> ProtocolForm(draft, viewModel.diagnostics, attachments, actions, content)
        }
    }
}

/** Conversa: support asks, and the answer is written in the composer of a messenger. */
@Composable
internal fun ConversationForm(
    draft: HelpdeskDraftState,
    diagnostics: HelpdeskDiagnostics,
    attachments: HelpdeskAttachments,
    actions: NewReportActions,
    modifier: Modifier = Modifier,
) {
    // Decided by the whole screen and the text size, which the keyboard does not change: the field with
    // the focus must not move from one place to the other while someone types.
    val pinned = LocalConfiguration.current.screenHeightDp >= PINNED_SCREEN * LocalDensity.current.fontScale
    val above: @Composable ColumnScope.() -> Unit = {
        HelpdeskRecordingNotice(attachments)
        if (draft.preparing) HelpdeskPreparing()
        HelpdeskDraftStrip(attachments, width = 68.dp, height = 68.dp, protocol = false)
    }
    // With the field, which stays in view, so that the reason of a refused send does too.
    val field: @Composable ColumnScope.() -> Unit = {
        DraftProblemText(draft, actions.signIn, Modifier.padding(horizontal = AbastevoSpacing.sm))
        HelpdeskComposerRow(
            text = draft.body,
            placeholder = stringResource(R.string.helpdesk_description),
            draft = draft,
            attachments = attachments,
            sendEnabled = draft.readyToOpen(),
            onChange = actions.editBody,
            onSend = actions.send,
        )
    }
    val large = largeText()
    BoxWithConstraints(modifier) {
        val cap = composerCap(maxHeight, large)
        Column(Modifier.fillMaxSize()) {
            LazyColumn(
                modifier = Modifier.weight(1f).fillMaxWidth(),
                contentPadding = PaddingValues(horizontal = AbastevoSpacing.screenGutter, vertical = 6.dp),
                verticalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                item {
                    HelpdeskBubble(mine = false) {
                        Text(stringResource(R.string.helpdesk_ask_category), style = MaterialTheme.typography.bodyMedium)
                    }
                }
                item { CategoryGrid(draft.category, enabled = !draft.sending, onChoose = actions.choose) }
                item {
                    HelpdeskBubble(mine = false) {
                        Text(stringResource(R.string.helpdesk_ask_details), style = MaterialTheme.typography.bodyMedium)
                        // Once files are chosen, the composer counts them and leaves this room to the title.
                        if (draft.files.isEmpty()) {
                            Text(
                                stringResource(R.string.helpdesk_limits, HelpdeskRules.MAX_FILES_PER_MESSAGE),
                                style = MaterialTheme.typography.bodySmall,
                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                            )
                        }
                    }
                }
                item { SubjectField(draft, actions.editSubject, compact = true) }
                // With the form, so that the composer at the bottom stays low.
                item { DiagnosticsText(diagnostics) }
                // On a short screen the composer scrolls with the questions.
                if (!pinned) {
                    item {
                        Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                            above()
                            field()
                        }
                    }
                }
            }
            if (pinned) PinnedComposer(cap, above, field)
        }
    }
}

/**
 * How much of [room] a composer at the bottom takes at most: under half, more only where that would not
 * hold a row of files and the field, and then still leaving a strip of what is above it. With large
 * text those two alone need nearly all of it.
 */
internal fun composerCap(room: Dp, largeText: Boolean = false): Dp =
    maxOf(room * 0.45f, minOf(if (largeText) room else COMPOSER_ROOM, room - 96.dp), minOf(room, FIELD_ROOM))

private val COMPOSER_ROOM = 248.dp

/** Under this height the field, also of several lines or with large text, leaves nothing to share. */
private val FIELD_ROOM = 152.dp

/** The least the files and errors above the field need to be read and used. */
private val ABOVE_ROOM = 96.dp

/**
 * A composer at the bottom: [above] scrolls when it is tall, what is in [field] stays in view. In a very
 * small room the two scroll as one, from the bottom, so that the field keeps its height.
 */
@Composable
internal fun PinnedComposer(
    cap: Dp,
    above: @Composable ColumnScope.() -> Unit,
    field: @Composable ColumnScope.() -> Unit,
) {
    // Only modifiers change with the room, so that the field keeps the focus while the keyboard opens.
    // With less than a usable strip above the field, the files and errors scroll with it.
    val asOne = cap < FIELD_ROOM + ABOVE_ROOM
    val all = rememberScrollState()
    val top = rememberScrollState()
    Surface(color = MaterialTheme.colorScheme.surface, modifier = Modifier.fillMaxWidth()) {
        Column {
            HorizontalDivider(color = MaterialTheme.colorScheme.outlineVariant)
            Column(
                modifier = Modifier.heightIn(max = cap)
                    .then(if (asOne) Modifier.verticalScroll(all, reverseScrolling = true) else Modifier)
                    .padding(AbastevoSpacing.sm),
                verticalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                Column(
                    modifier = (if (asOne) Modifier else Modifier.weight(1f, fill = false).verticalScroll(top))
                        .padding(horizontal = AbastevoSpacing.sm),
                    verticalArrangement = Arrangement.spacedBy(6.dp),
                    content = above,
                )
                field()
            }
        }
    }
}

/** The screen height, in dp at the normal text size, from which the composer stays at the bottom. */
private const val PINNED_SCREEN = 780

/** Protocolo: three numbered steps and one button that opens the protocol. */
@Composable
internal fun ProtocolForm(
    draft: HelpdeskDraftState,
    diagnostics: HelpdeskDiagnostics,
    attachments: HelpdeskAttachments,
    actions: NewReportActions,
    modifier: Modifier = Modifier,
) {
    val large = largeText()
    val fontScale = LocalDensity.current.fontScale
    BoxWithConstraints(modifier) {
        // The button stays in view while there is room; with the keyboard open it scrolls with the form.
        val pinned = protocolSubmitPinned(maxHeight, large, fontScale)
        // With the button scrolled along, a reason about a picked file stays by the files and any
        // other by the button, and either is brought into view.
        val byFiles = !pinned && draft.problem.isAboutFiles()
        val reason = broughtIntoView(draft.problem)
        val submit: @Composable () -> Unit = {
            Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                DiagnosticsText(diagnostics)
                // Brought on screen together, so that a failed send can be tried again at once.
                Column(if (byFiles) Modifier else reason, verticalArrangement = Arrangement.spacedBy(6.dp)) {
                    if (!byFiles) DraftProblemText(draft, actions.signIn)
                    HelpdeskPrimaryButton(
                        onClick = actions.send,
                        enabled = draft.readyToOpen(),
                        modifier = Modifier.fillMaxWidth().testTag("helpdesk-send"),
                    ) {
                        Text(stringResource(if (draft.sending) R.string.helpdesk_sending else R.string.helpdesk_open_protocol))
                    }
                }
            }
        }
        Column(Modifier.fillMaxSize()) {
            LazyColumn(
                modifier = Modifier.weight(1f).fillMaxWidth(),
                contentPadding = PaddingValues(horizontal = AbastevoSpacing.screenGutter, vertical = AbastevoSpacing.md),
            ) {
                item {
                    HelpdeskNumberedStep(1, stringResource(R.string.helpdesk_step_subject)) {
                        FlowRow(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                            HelpdeskCategory.entries.forEach { category ->
                                FilterChip(
                                    selected = category == draft.category,
                                    onClick = { actions.choose(category) },
                                    enabled = !draft.sending,
                                    label = { Text(stringResource(categoryText(category))) },
                                    modifier = Modifier.testTag("helpdesk-category-${category.name}"),
                                )
                            }
                        }
                        SubjectField(draft, actions.editSubject, compact = false)
                    }
                }
                item {
                    HelpdeskNumberedStep(2, stringResource(R.string.helpdesk_step_description)) {
                        val lines = protocolLines(largeText(), keyboardLeavesNoRoom())
                        OutlinedTextField(
                            value = draft.body,
                            onValueChange = actions.editBody,
                            enabled = !draft.sending,
                            minLines = lines.first,
                            maxLines = lines.last,
                            label = { Text(stringResource(R.string.helpdesk_description)) },
                            supportingText = {
                                Text(
                                    stringResource(
                                        R.string.helpdesk_counter,
                                        HelpdeskRules.characters(draft.body),
                                        HelpdeskRules.MAX_BODY,
                                    ),
                                )
                            },
                            keyboardOptions = KeyboardOptions(capitalization = KeyboardCapitalization.Sentences),
                            colors = helpdeskFieldColors(),
                            modifier = Modifier.fillMaxWidth().then(keptInView(draft.body)).testTag("helpdesk-body"),
                        )
                    }
                }
                item {
                    HelpdeskNumberedStep(3, stringResource(R.string.helpdesk_step_evidence), last = true) {
                        HelpdeskDraftStrip(attachments, width = 74.dp, height = 96.dp, protocol = true)
                        if (draft.preparing) HelpdeskPreparing()
                        HelpdeskRecordingNotice(attachments)
                        Text(
                            stringResource(
                                R.string.helpdesk_files_summary,
                                draft.files.size,
                                HelpdeskRules.MAX_FILES_PER_MESSAGE,
                            ),
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                        if (byFiles) DraftProblemText(draft, actions.signIn, reason)
                    }
                }
                if (!pinned) item { Column(Modifier.padding(top = AbastevoSpacing.md)) { submit() } }
            }
            if (pinned) {
                Column(Modifier.padding(horizontal = AbastevoSpacing.screenGutter, vertical = AbastevoSpacing.sm)) { submit() }
            }
        }
    }
}

/** The clip, the field and the round send button of a messenger. */
@Composable
internal fun HelpdeskComposerRow(
    text: String,
    placeholder: String,
    draft: HelpdeskDraftState,
    attachments: HelpdeskAttachments,
    sendEnabled: Boolean,
    onChange: (String) -> Unit,
    onSend: () -> Unit,
) {
    Column(keptInView(text)) {
        Row(verticalAlignment = Alignment.Bottom) {
            HelpdeskAttachButton(attachments)
            OutlinedTextField(
                value = text,
                onValueChange = onChange,
                enabled = !draft.sending,
                placeholder = { Text(placeholder) },
                maxLines = composerLines(largeText(), keyboardLeavesNoRoom()),
                shape = RoundedCornerShape(24.dp),
                keyboardOptions = KeyboardOptions(capitalization = KeyboardCapitalization.Sentences),
                colors = helpdeskFieldColors(),
                modifier = Modifier.weight(1f).testTag("helpdesk-body"),
            )
            Spacer(Modifier.width(AbastevoSpacing.xs))
            RoundSend(sending = draft.sending, enabled = sendEnabled, onClick = onSend)
        }
        // A messenger shows the count only when the end of the room is near.
        val characters = HelpdeskRules.characters(text)
        if (characters > HelpdeskRules.MAX_BODY - COUNTER_FROM) {
            Text(
                stringResource(R.string.helpdesk_counter, characters, HelpdeskRules.MAX_BODY),
                style = MaterialTheme.typography.bodySmall,
                modifier = Modifier.align(Alignment.End),
            )
        }
    }
}

private const val COUNTER_FROM = 500
private const val SUBJECT_COUNTER_FROM = 20

@Composable
private fun RoundSend(sending: Boolean, enabled: Boolean, onClick: () -> Unit) {
    val label = stringResource(if (sending) R.string.helpdesk_sending else R.string.helpdesk_send)
    Surface(
        onClick = onClick,
        enabled = enabled,
        modifier = Modifier
            .padding(bottom = 4.dp)
            .size(48.dp)
            .testTag("helpdesk-send")
            .semantics {
                contentDescription = label
                role = Role.Button
            },
        shape = CircleShape,
        color = if (enabled) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.surface,
        contentColor = if (enabled) MaterialTheme.colorScheme.onPrimary else MaterialTheme.colorScheme.onSurfaceVariant,
        border = if (enabled) null else BorderStroke(1.5.dp, MaterialTheme.colorScheme.outline),
    ) {
        if (sending) {
            CircularProgressIndicator(Modifier.padding(12.dp), strokeWidth = 2.dp)
        } else {
            Icon(Icons.Filled.ArrowUpward, contentDescription = null, modifier = Modifier.padding(12.dp))
        }
    }
}

/** The title; [compact] says nothing about its length until that matters. */
@Composable
private fun SubjectField(draft: HelpdeskDraftState, onChange: (String) -> Unit, compact: Boolean) {
    val characters = HelpdeskRules.characters(draft.subject)
    val short = characters < HelpdeskRules.MIN_SUBJECT
    val silent = compact && (characters == 0 || (!short && characters <= HelpdeskRules.MAX_SUBJECT - SUBJECT_COUNTER_FROM))
    val count: @Composable () -> Unit = {
        Text(
            if (short) {
                stringResource(R.string.helpdesk_subject_hint, HelpdeskRules.MIN_SUBJECT, HelpdeskRules.MAX_SUBJECT)
            } else {
                stringResource(R.string.helpdesk_counter, characters, HelpdeskRules.MAX_SUBJECT)
            },
        )
    }
    OutlinedTextField(
        value = draft.subject,
        onValueChange = onChange,
        enabled = !draft.sending,
        singleLine = true,
        label = { Text(stringResource(R.string.helpdesk_subject)) },
        supportingText = count.takeUnless { silent },
        keyboardOptions = KeyboardOptions(capitalization = KeyboardCapitalization.Sentences),
        colors = helpdeskFieldColors(),
        modifier = Modifier.fillMaxWidth().then(keptInView(draft.subject)).testTag("helpdesk-subject"),
    )
}

/** The subject areas as two columns of large buttons; one column when the text is large. */
@Composable
private fun CategoryGrid(selected: HelpdeskCategory?, enabled: Boolean, onChoose: (HelpdeskCategory) -> Unit) {
    val columns = if (LocalDensity.current.fontScale > 1.3f) 1 else 2
    Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
        HelpdeskCategory.entries.chunked(columns).forEach { pair ->
            Row(horizontalArrangement = Arrangement.spacedBy(AbastevoSpacing.sm)) {
                pair.forEach { category ->
                    val chosen = category == selected
                    Surface(
                        selected = chosen,
                        onClick = { onChoose(category) },
                        enabled = enabled,
                        modifier = Modifier
                            .weight(1f)
                            .testTag("helpdesk-category-${category.name}")
                            .semantics { role = Role.RadioButton },
                        shape = RoundedCornerShape(14.dp),
                        color = if (chosen) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.surface,
                        contentColor = if (chosen) MaterialTheme.colorScheme.onPrimary else MaterialTheme.colorScheme.onSurface,
                        border = BorderStroke(1.5.dp, MaterialTheme.colorScheme.primary),
                    ) {
                        Row(
                            Modifier.heightIn(min = 48.dp).padding(horizontal = 10.dp, vertical = 6.dp),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Icon(categoryIcon(category), contentDescription = null, modifier = Modifier.size(22.dp))
                            Spacer(Modifier.width(AbastevoSpacing.sm))
                            Text(stringResource(categoryText(category)), style = MaterialTheme.typography.titleSmall)
                        }
                    }
                }
            }
        }
    }
}

private fun DraftProblem?.isAboutFiles(): Boolean =
    this is DraftProblem.Rejected || this == DraftProblem.TooManyFiles || this == DraftProblem.FileRefused

/** Why the draft was not sent; an ended session leads to signing in again. */
@Composable
internal fun DraftProblemText(draft: HelpdeskDraftState, onSignIn: () -> Unit, modifier: Modifier = Modifier) {
    val problem = draft.problem ?: return
    Column(modifier) {
        HelpdeskErrorText(problemText(problem))
        if (problem == DraftProblem.Server(HelpdeskError.SIGNED_OUT)) {
            TextButton(onClick = onSignIn) { Text(stringResource(R.string.helpdesk_sign_in_action)) }
        }
    }
}

/** Exactly what is sent about the phone, before it is sent (B-BR-HELP-02). */
@Composable
private fun DiagnosticsText(diagnostics: HelpdeskDiagnostics, modifier: Modifier = Modifier) {
    val sent = stringResource(
        R.string.helpdesk_diagnostics,
        diagnostics.appVersion,
        diagnostics.osVersion,
        diagnostics.deviceModel,
    )
    // Both texts stay outside a template, where the iPhone parity check can see them.
    val along = stringResource(R.string.helpdesk_sent_along, sent)
    val note = stringResource(R.string.helpdesk_diagnostics_note)
    Text(
        "$along $note",
        style = MaterialTheme.typography.bodySmall,
        color = MaterialTheme.colorScheme.onSurfaceVariant,
        modifier = modifier.testTag("helpdesk-diagnostics"),
    )
}
