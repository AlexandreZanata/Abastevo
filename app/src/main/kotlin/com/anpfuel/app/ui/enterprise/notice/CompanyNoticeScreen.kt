package com.anpfuel.app.ui.enterprise.notice

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.selection.toggleable
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Notifications
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.Checkbox
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import com.anpfuel.app.R
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.OutlinedButton
import com.anpfuel.app.ui.designsystem.TextButton
import com.anpfuel.app.ui.enterprise.EnterpriseDataNotice
import com.anpfuel.app.ui.enterprise.EnterpriseShortcut
import com.anpfuel.app.ui.theme.AnpContainerDefaults
import com.anpfuel.application.enterprise.EnterpriseAccessError
import com.anpfuel.application.enterprise.notice.CompanyNoticeViewState
import com.anpfuel.domain.enterprise.notice.CompanyNotice
import com.anpfuel.domain.enterprise.notice.CompanyNoticeSubject
import com.anpfuel.domain.enterprise.notice.CompanyNoticeSubject.Advance
import com.anpfuel.domain.enterprise.notice.CompanyNoticeSubject.Decision
import com.anpfuel.domain.enterprise.notice.CompanyNoticeSubject.Delegation
import java.time.Instant
import java.time.LocalDate
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.time.format.FormatStyle

/*
 * B-BR-EMP-844 (BUC-EMP-421): the own notices of one company. The app writes each sentence from the kind that the server
 * registered. A notice opens nothing by itself, so the text says where to look.
 */
@Composable
internal fun CompanyNoticePanel(
    state: CompanyNoticeViewState,
    connected: Boolean,
    onBack: () -> Unit,
    onRefresh: (unreadOnly: Boolean) -> Unit,
    onMore: () -> Unit,
    onRead: (notice: String) -> Unit,
    onRetry: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val page = state.page
    val ready = connected && !state.busy
    LazyColumn(modifier.testTag("enterprise-notice-panel").padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        item {
            Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
                Text(stringResource(R.string.enterprise_notices_title), style = MaterialTheme.typography.headlineSmall,
                    modifier = Modifier.semantics { heading() })
                TextButton(onClick = onBack, modifier = Modifier.fillMaxWidth().testTag("enterprise-notice-back")) {
                    Text(stringResource(R.string.enterprise_expenses_back_home))
                }
                state.context?.let { EnterpriseDataNotice(it.dataMode, R.string.enterprise_expenses_synthetic_notice) }
                Text(stringResource(R.string.enterprise_notices_copy))
                if (!connected) Message(stringResource(if (page == null) R.string.enterprise_notices_offline else R.string.enterprise_notices_offline_kept),
                    "enterprise-notice-offline")
                if (state.error != null) Message(stringResource(when {
                    state.error == EnterpriseAccessError.ACCESS_DENIED -> R.string.enterprise_notices_denied
                    state.unconfirmed != null -> R.string.enterprise_notices_unconfirmed
                    page != null -> R.string.enterprise_notices_failed_kept
                    else -> R.string.enterprise_notices_failed
                }), "enterprise-notice-error")
                if (state.busy) CircularProgressIndicator(Modifier.testTag("enterprise-notice-loading"))
                state.checkedAt?.let { Text(stringResource(R.string.enterprise_notices_checked, moment(it)), style = MaterialTheme.typography.bodySmall,
                    modifier = Modifier.testTag("enterprise-notice-checked")) }
                // Without an owner (a lost session or company) only a new opening can ask again.
                Button(onClick = { if (state.context == null) onRetry() else onRefresh(state.unreadOnly) }, enabled = ready,
                    modifier = Modifier.fillMaxWidth().heightIn(min = 48.dp).testTag("enterprise-notice-refresh")) {
                    Text(stringResource(R.string.enterprise_notices_refresh))
                }
            }
        }
        if (page != null) {
            item {
                Row(Modifier.fillMaxWidth().heightIn(min = 48.dp)
                    .toggleable(state.unreadOnly, enabled = ready, role = Role.Checkbox) { onRefresh(it) }
                    .testTag("enterprise-notice-unread"), verticalAlignment = Alignment.CenterVertically) {
                    Checkbox(checked = state.unreadOnly, onCheckedChange = null, enabled = ready)
                    Text(stringResource(R.string.enterprise_notices_unread_only), Modifier.padding(start = 8.dp))
                }
            }
            if (page.items.isEmpty()) item {
                PanelCard(Modifier.testTag("enterprise-notice-empty")) {
                    Text(stringResource(if (state.unreadOnly) R.string.enterprise_notices_empty_unread else R.string.enterprise_notices_empty))
                }
            }
            items(page.items, key = { it.id }) { Notice(it, ready, unconfirmed = state.unconfirmed == it.id, onRead) }
            if (page.next != null) item {
                OutlinedButton(onClick = onMore, enabled = ready, modifier = Modifier.fillMaxWidth().heightIn(min = 48.dp).testTag("enterprise-notice-more")) {
                    Text(stringResource(R.string.enterprise_notices_more))
                }
            }
        }
    }
}

@Composable
private fun Notice(value: CompanyNotice, ready: Boolean, unconfirmed: Boolean, onRead: (String) -> Unit) {
    PanelCard(Modifier.testTag("enterprise-notice-row-${value.id}")) {
        Column(Modifier.semantics(mergeDescendants = true) {}, verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Text(stringResource(title(value.subject)), style = MaterialTheme.typography.titleMedium)
            Text(sentence(value.subject))
            Text(moment(value.createdAt), style = MaterialTheme.typography.bodySmall)
            Text(stringResource(if (value.unread) R.string.enterprise_notices_state_new else R.string.enterprise_notices_state_read),
                style = MaterialTheme.typography.labelLarge)
        }
        if (value.unread) OutlinedButton(onClick = { onRead(value.id) }, enabled = ready,
            modifier = Modifier.fillMaxWidth().heightIn(min = 48.dp).testTag("enterprise-notice-read-${value.id}")) {
            Text(stringResource(if (unconfirmed) R.string.enterprise_notices_read_again else R.string.enterprise_notices_read), textAlign = TextAlign.Center)
        }
    }
}

private fun title(subject: CompanyNoticeSubject): Int = when (subject) {
    is CompanyNoticeSubject.Closure -> R.string.enterprise_notices_closure_title
    is CompanyNoticeSubject.Reimbursement -> R.string.enterprise_notices_reimbursement_title
    is Advance -> R.string.enterprise_notices_advance_title
    is Delegation -> R.string.enterprise_notices_delegation_title
    is Decision -> if (subject.rejected) R.string.enterprise_notices_rejected_title else R.string.enterprise_notices_returned_title
    is CompanyNoticeSubject.Findings -> R.string.enterprise_notices_findings_title
    is CompanyNoticeSubject.PriceSeries -> R.string.enterprise_notices_prices_title
    CompanyNoticeSubject.Other -> R.string.enterprise_notices_other_title
}

@Composable
private fun sentence(subject: CompanyNoticeSubject): String = when (subject) {
    is CompanyNoticeSubject.Closure -> stringResource(R.string.enterprise_notices_closure, day(subject.closesOn))
    is CompanyNoticeSubject.Reimbursement ->
        stringResource(if (subject.reversed) R.string.enterprise_notices_reimbursement_reversed else R.string.enterprise_notices_reimbursement_paid)
    is Advance -> stringResource(when (subject.change) {
        Advance.Change.GIVEN -> R.string.enterprise_notices_advance_given
        Advance.Change.SETTLEMENT -> R.string.enterprise_notices_advance_settled
        Advance.Change.RETURN -> R.string.enterprise_notices_advance_returned
        Advance.Change.REVERSAL -> R.string.enterprise_notices_advance_reversed
    })
    is Delegation -> stringResource(if (subject.ended) R.string.enterprise_notices_delegation_ended else R.string.enterprise_notices_delegation_given,
        stringResource(when (subject.role) {
            Delegation.Role.FLEET_MANAGER -> R.string.enterprise_role_fleet_manager
            Delegation.Role.SUPERVISOR -> R.string.enterprise_role_supervisor
            Delegation.Role.FINANCE -> R.string.enterprise_role_finance
            Delegation.Role.APPROVER -> R.string.enterprise_role_approver
        }))
    is Decision -> stringResource(when (subject.record) {
        Decision.Record.FUELING -> if (subject.rejected) R.string.enterprise_notices_rejected_fueling else R.string.enterprise_notices_returned_fueling
        Decision.Record.EXPENSE -> if (subject.rejected) R.string.enterprise_notices_rejected_expense else R.string.enterprise_notices_returned_expense
        Decision.Record.TRIP -> if (subject.rejected) R.string.enterprise_notices_rejected_trip else R.string.enterprise_notices_returned_trip
    })
    is CompanyNoticeSubject.Findings -> stringResource(R.string.enterprise_notices_findings, subject.count.toString())
    is CompanyNoticeSubject.PriceSeries ->
        stringResource(if (subject.rose) R.string.enterprise_notices_prices_up else R.string.enterprise_notices_prices_down, day(subject.surveyEnd))
    CompanyNoticeSubject.Other -> stringResource(R.string.enterprise_notices_other)
}

/** Home entry; the notices are asked only when the member opens them. */
@Composable
internal fun CompanyNoticesHomeCard(onOpen: () -> Unit, modifier: Modifier = Modifier) {
    EnterpriseShortcut(
        label = R.string.enterprise_notices_open, icon = Icons.Default.Notifications,
        actionTag = "enterprise-notices-open", onOpen = onOpen,
        modifier = modifier.testTag("enterprise-notices-home"),
    )
}

@Composable
private fun PanelCard(modifier: Modifier = Modifier, content: @Composable () -> Unit) {
    val fill = MaterialTheme.colorScheme.surfaceContainerLow
    Card(modifier.fillMaxWidth(), shape = AnpContainerDefaults.containerShape(),
        colors = CardDefaults.cardColors(containerColor = fill), border = AnpContainerDefaults.borderStroke(fill)) {
        Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) { content() }
    }
}

@Composable
private fun Message(message: String, tag: String) {
    Text(message, Modifier.testTag(tag).semantics { liveRegion = LiveRegionMode.Polite })
}

@Composable
private fun day(value: LocalDate): String {
    val locale = LocalConfiguration.current.locales[0]
    return remember(value, locale) { DateTimeFormatter.ofLocalizedDate(FormatStyle.MEDIUM).withLocale(locale).format(value) }
}

@Composable
private fun moment(instant: Instant): String {
    val locale = LocalConfiguration.current.locales[0]
    return remember(instant, locale) {
        DateTimeFormatter.ofLocalizedDateTime(FormatStyle.MEDIUM, FormatStyle.SHORT).withLocale(locale).withZone(ZoneId.systemDefault()).format(instant)
    }
}
