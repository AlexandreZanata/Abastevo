package com.anpfuel.app.ui.helpdesk

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.hilt.navigation.compose.hiltViewModel
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LifecycleEventEffect
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.anpfuel.app.R
import com.anpfuel.app.ui.components.AnpScaffold
import com.anpfuel.app.ui.components.AnpTopAppBar
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.FilterChip
import com.anpfuel.app.ui.designsystem.TextButton
import com.anpfuel.app.ui.theme.AbastevoSpacing
import com.anpfuel.domain.helpdesk.HelpdeskCategory
import com.anpfuel.domain.helpdesk.HelpdeskDiagnostics
import com.anpfuel.domain.helpdesk.HelpdeskError
import com.anpfuel.domain.helpdesk.HelpdeskRules

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun HelpdeskNewReportScreen(
    onNavigateBack: () -> Unit,
    onOpened: (String) -> Unit,
    onSignIn: () -> Unit,
    modifier: Modifier = Modifier,
    viewModel: HelpdeskNewReportViewModel = hiltViewModel(),
) {
    val draft by viewModel.draft.collectAsStateWithLifecycle()
    val opened by viewModel.opened.collectAsStateWithLifecycle()
    LifecycleEventEffect(Lifecycle.Event.ON_RESUME) { viewModel.resume() }
    LaunchedEffect(opened) {
        opened?.let {
            viewModel.openedHandled()
            onOpened(it)
        }
    }

    AnpScaffold(
        modifier = modifier.fillMaxSize(),
        topBar = { AnpTopAppBar(title = { Text(stringResource(R.string.helpdesk_new)) }, onNavigateUp = onNavigateBack) },
    ) { padding ->
        LazyColumn(
            modifier = Modifier.fillMaxSize().padding(padding),
            contentPadding = PaddingValues(AbastevoSpacing.screenGutter),
            verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.md),
        ) {
            item { CategoryChoice(draft.category, enabled = !draft.sending, onChoose = viewModel::choose) }
            item {
                OutlinedTextField(
                    value = draft.subject,
                    onValueChange = viewModel::editSubject,
                    enabled = !draft.sending,
                    singleLine = true,
                    label = { Text(stringResource(R.string.helpdesk_subject)) },
                    supportingText = {
                        Text(
                            stringResource(
                                R.string.helpdesk_subject_hint,
                                HelpdeskRules.MIN_SUBJECT,
                                HelpdeskRules.MAX_SUBJECT,
                            ),
                        )
                    },
                    keyboardOptions = KeyboardOptions(capitalization = KeyboardCapitalization.Sentences),
                    modifier = Modifier.fillMaxWidth().testTag("helpdesk-subject"),
                )
            }
            item {
                BodyField(
                    value = draft.body,
                    label = stringResource(R.string.helpdesk_description),
                    enabled = !draft.sending,
                    onChange = viewModel::editBody,
                )
            }
            item { HelpdeskAttachmentsSection(HelpdeskTargets.NEW, draft, viewModel.composer) }
            item { DiagnosticsCard(viewModel.diagnostics) }
            draft.problem?.let { problem ->
                item {
                    HelpdeskErrorText(problemText(problem))
                    if (problem == DraftProblem.Server(HelpdeskError.SIGNED_OUT)) {
                        TextButton(onClick = onSignIn) { Text(stringResource(R.string.helpdesk_sign_in_action)) }
                    }
                }
            }
            item {
                Button(
                    onClick = viewModel::send,
                    enabled = draft.readyToOpen(),
                    modifier = Modifier.fillMaxWidth().testTag("helpdesk-send"),
                ) { Text(stringResource(if (draft.sending) R.string.helpdesk_sending else R.string.helpdesk_send)) }
            }
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun CategoryChoice(selected: HelpdeskCategory?, enabled: Boolean, onChoose: (HelpdeskCategory) -> Unit) {
    HelpdeskCard {
        Text(stringResource(R.string.helpdesk_category), style = MaterialTheme.typography.titleMedium)
        FlowRow(horizontalArrangement = Arrangement.spacedBy(AbastevoSpacing.sm)) {
            HelpdeskCategory.entries.forEach { category ->
                FilterChip(
                    selected = category == selected,
                    onClick = { onChoose(category) },
                    enabled = enabled,
                    label = { Text(stringResource(categoryText(category))) },
                    modifier = Modifier.testTag("helpdesk-category-${category.name}"),
                )
            }
        }
    }
}

@Composable
internal fun BodyField(value: String, label: String, enabled: Boolean, onChange: (String) -> Unit) {
    OutlinedTextField(
        value = value,
        onValueChange = onChange,
        enabled = enabled,
        minLines = 4,
        label = { Text(label) },
        supportingText = {
            Text(stringResource(R.string.helpdesk_counter, HelpdeskRules.characters(value), HelpdeskRules.MAX_BODY))
        },
        keyboardOptions = KeyboardOptions(capitalization = KeyboardCapitalization.Sentences),
        modifier = Modifier.fillMaxWidth().testTag("helpdesk-body"),
    )
}

/** Exactly what is sent about the phone, before it is sent (B-BR-HELP-02). */
@Composable
private fun DiagnosticsCard(diagnostics: HelpdeskDiagnostics) {
    HelpdeskCard(modifier = Modifier.testTag("helpdesk-diagnostics")) {
        Text(stringResource(R.string.helpdesk_diagnostics_title), style = MaterialTheme.typography.titleSmall)
        Text(
            stringResource(
                R.string.helpdesk_diagnostics,
                diagnostics.appVersion,
                diagnostics.osVersion,
                diagnostics.deviceModel,
            ),
            style = MaterialTheme.typography.bodyMedium,
        )
        Text(
            stringResource(R.string.helpdesk_diagnostics_note),
            style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
    }
}
