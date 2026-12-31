package com.anpfuel.app.ui.enterprise.expense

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
import androidx.compose.material.icons.filled.Payments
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
import androidx.compose.ui.unit.dp
import com.anpfuel.app.R
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.OutlinedButton
import com.anpfuel.app.ui.designsystem.TextButton
import com.anpfuel.app.ui.enterprise.EnterpriseDataNotice
import com.anpfuel.app.ui.enterprise.EnterpriseShortcut
import com.anpfuel.app.ui.theme.AnpContainerDefaults
import com.anpfuel.application.enterprise.EnterpriseAccessError
import com.anpfuel.application.enterprise.expense.OwnReimbursementViewState
import com.anpfuel.domain.enterprise.expense.OwnReimbursement
import com.anpfuel.domain.enterprise.expense.ReimbursementState
import java.math.BigDecimal
import java.math.BigInteger
import java.time.Instant
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.time.format.FormatStyle

/*
 * B-BR-EMP-780, 781 (BUC-EMP-401): what the company still owes the member. Every amount is the server's own answer with
 * the time of the consultation; nothing here is added up, estimated or kept on the device.
 */
@Composable
internal fun OwnReimbursementPanel(
    state: OwnReimbursementViewState,
    connected: Boolean,
    onBack: () -> Unit,
    onRefresh: (history: Boolean) -> Unit,
    onMore: () -> Unit,
    onRetry: () -> Unit,
    modifier: Modifier = Modifier,
    advances: (@Composable () -> Unit)? = null,
) {
    val page = state.page
    LazyColumn(modifier.testTag("enterprise-reimbursement-panel").padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        item {
            Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
                Text(stringResource(R.string.enterprise_reimbursements_title), style = MaterialTheme.typography.headlineSmall,
                    modifier = Modifier.semantics { heading() })
                TextButton(onClick = onBack, modifier = Modifier.fillMaxWidth().testTag("enterprise-reimbursement-back")) {
                    Text(stringResource(R.string.enterprise_expenses_back_home))
                }
                state.context?.let { EnterpriseDataNotice(it.dataMode, R.string.enterprise_expenses_synthetic_notice) }
                Text(stringResource(R.string.enterprise_reimbursements_copy))
                if (!connected) Notice(stringResource(if (page == null) R.string.enterprise_reimbursements_offline else R.string.enterprise_reimbursements_offline_kept),
                    "enterprise-reimbursement-offline")
                if (state.error != null) Notice(stringResource(when {
                    state.error == EnterpriseAccessError.ACCESS_DENIED -> R.string.enterprise_reimbursements_denied
                    page != null -> R.string.enterprise_reimbursements_failed_kept
                    else -> R.string.enterprise_reimbursements_failed
                }), "enterprise-reimbursement-error")
                if (state.busy) CircularProgressIndicator(Modifier.testTag("enterprise-reimbursement-loading"))
            }
        }
        if (advances != null) item(key = "advances") { advances() }
        if (page != null) item {
            PanelCard(Modifier.testTag("enterprise-reimbursement-total")) {
                Text(stringResource(R.string.enterprise_reimbursements_total), style = MaterialTheme.typography.titleMedium)
                Text(stringResource(R.string.enterprise_reimbursements_money, reais(page.openTotal)), style = MaterialTheme.typography.headlineSmall)
                state.checkedAt?.let { Text(stringResource(R.string.enterprise_reimbursements_checked, moment(it)), style = MaterialTheme.typography.bodySmall,
                    modifier = Modifier.testTag("enterprise-reimbursement-checked")) }
            }
        }
        item {
            // Without an owner (a lost session or company) only a new opening can ask again.
            Button(onClick = { if (state.context == null) onRetry() else onRefresh(state.history) }, enabled = connected && !state.busy,
                modifier = Modifier.fillMaxWidth().heightIn(min = 48.dp).testTag("enterprise-reimbursement-refresh")) {
                Text(stringResource(R.string.enterprise_reimbursements_refresh))
            }
        }
        if (page != null) {
            item {
                Row(Modifier.fillMaxWidth().heightIn(min = 48.dp)
                    .toggleable(state.history, enabled = connected && !state.busy, role = Role.Checkbox) { onRefresh(it) }
                    .testTag("enterprise-reimbursement-history"), verticalAlignment = Alignment.CenterVertically) {
                    Checkbox(checked = state.history, onCheckedChange = null, enabled = connected && !state.busy)
                    Text(stringResource(R.string.enterprise_reimbursements_history), Modifier.padding(start = 8.dp))
                }
            }
            if (page.items.isEmpty()) item {
                PanelCard(Modifier.testTag("enterprise-reimbursement-empty")) {
                    Text(stringResource(if (state.history) R.string.enterprise_reimbursements_empty_history else R.string.enterprise_reimbursements_empty))
                }
            }
            items(page.items, key = { it.expenseId }) { Cost(it) }
            if (page.next != null) item {
                OutlinedButton(onClick = onMore, enabled = connected && !state.busy,
                    modifier = Modifier.fillMaxWidth().heightIn(min = 48.dp).testTag("enterprise-reimbursement-more")) {
                    Text(stringResource(R.string.enterprise_reimbursements_more))
                }
            }
        }
    }
}

@Composable
private fun Cost(value: OwnReimbursement) {
    PanelCard(Modifier.testTag("enterprise-reimbursement-row-${value.expenseId}").semantics(mergeDescendants = true) {}) {
        Text(stringResource(if (value.category == OwnReimbursement.FUEL) R.string.enterprise_reimbursements_fuel else categoryText(value.category)),
            style = MaterialTheme.typography.titleMedium)
        Text(day(value))
        Text(stringResource(stateText(value.state)), style = MaterialTheme.typography.labelLarge)
        Text(stringResource(R.string.enterprise_reimbursements_due, reais(value.due)))
        Text(stringResource(R.string.enterprise_reimbursements_paid, reais(value.paid)))
        when (value.state) {
            ReimbursementState.OPEN, ReimbursementState.PARTIALLY_SETTLED ->
                Text(stringResource(R.string.enterprise_reimbursements_remaining, reais(value.remaining)), style = MaterialTheme.typography.titleSmall)
            ReimbursementState.OVERPAID -> Text(stringResource(R.string.enterprise_reimbursements_to_return, reais(value.toReturn)))
            ReimbursementState.SETTLED -> Unit
        }
    }
}

private fun stateText(state: ReimbursementState): Int = when (state) {
    ReimbursementState.OPEN -> R.string.enterprise_reimbursements_state_open
    ReimbursementState.PARTIALLY_SETTLED -> R.string.enterprise_reimbursements_state_part
    ReimbursementState.SETTLED -> R.string.enterprise_reimbursements_state_settled
    ReimbursementState.OVERPAID -> R.string.enterprise_reimbursements_state_overpaid
}

/** Home entry; the balances are asked only when the member opens them. */
@Composable
internal fun ReimbursementsHomeCard(onOpen: () -> Unit, modifier: Modifier = Modifier) {
    EnterpriseShortcut(
        label = R.string.enterprise_reimbursements_open, icon = Icons.Default.Payments,
        actionTag = "enterprise-reimbursements-open", onOpen = onOpen,
        modifier = modifier.testTag("enterprise-reimbursements-home"),
    )
}

/** The whole-list total can pass a 64-bit number (B-BR-EMP-780); it is shown exactly, like every other amount. */
internal fun reais(centavos: BigInteger): String = BigDecimal(centavos, 2).toPlainString().replace('.', ',')

@Composable
private fun PanelCard(modifier: Modifier = Modifier, content: @Composable () -> Unit) {
    val fill = MaterialTheme.colorScheme.surfaceContainerLow
    Card(modifier.fillMaxWidth(), shape = AnpContainerDefaults.containerShape(),
        colors = CardDefaults.cardColors(containerColor = fill), border = AnpContainerDefaults.borderStroke(fill)) {
        Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) { content() }
    }
}

@Composable
private fun Notice(message: String, tag: String) {
    Text(message, Modifier.testTag(tag).semantics { liveRegion = LiveRegionMode.Polite })
}

@Composable
private fun day(value: OwnReimbursement): String {
    val locale = LocalConfiguration.current.locales[0]
    return remember(value.reportingDay, locale) { DateTimeFormatter.ofLocalizedDate(FormatStyle.MEDIUM).withLocale(locale).format(value.reportingDay) }
}

@Composable
private fun moment(instant: Instant): String {
    val locale = LocalConfiguration.current.locales[0]
    return remember(instant, locale) {
        DateTimeFormatter.ofLocalizedDateTime(FormatStyle.MEDIUM, FormatStyle.SHORT).withLocale(locale).withZone(ZoneId.systemDefault()).format(instant)
    }
}
