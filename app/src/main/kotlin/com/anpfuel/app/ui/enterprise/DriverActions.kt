package com.anpfuel.app.ui.enterprise

import androidx.compose.foundation.layout.*
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.OutlinedButton
import androidx.compose.runtime.*
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.anpfuel.app.R
import com.anpfuel.app.ui.enterprise.expense.categoryText
import com.anpfuel.app.ui.enterprise.expense.reais
import com.anpfuel.app.ui.enterprise.fleet.AssetCard
import com.anpfuel.app.ui.enterprise.fleet.Notice
import com.anpfuel.app.ui.enterprise.fleet.formatted
import com.anpfuel.application.enterprise.*
import dagger.hilt.android.lifecycle.HiltViewModel
import java.time.LocalDate
import javax.inject.Inject
import kotlinx.coroutines.Job
import kotlinx.coroutines.launch

@HiltViewModel
class DriverWorkViewModel @Inject constructor(private val operations: DriverOperations) : ViewModel() {
    val state = operations.state
    private var job: Job? = null

    fun execute(context: EnterpriseContextSummary, epoch: Long, task: DriverTask) {
        if (job?.isActive == true) return
        job = viewModelScope.launch { operations.run(context, epoch, task) }
    }

    fun withdraw() {
        job?.cancel()
        operations.withdraw()
    }
    override fun onCleared() = withdraw()
}

internal class DriverActions(
    val state: DriverViewState,
    val online: Boolean,
    val enabled: Boolean,
    val run: (DriverTask) -> Unit,
)

private val actionSize = Modifier.fillMaxWidth().heightIn(min = 56.dp)

@Composable
private fun stage(code: String) = stringResource(when (code) {
    "AVAILABLE" -> R.string.enterprise_work_available
    "REQUESTED", "PENDING" -> R.string.enterprise_work_pending
    "APPROVED", "ACCEPTED" -> R.string.enterprise_work_accepted
    "CONFIRMED" -> R.string.enterprise_work_reserved
    "QUOTED" -> R.string.enterprise_work_quoted
    "SCHEDULED" -> R.string.enterprise_work_scheduled
    "IN_EXECUTION" -> R.string.enterprise_work_repair
    "CLOSED", "COMPLETED", "FULFILLED", "ENDED" -> R.string.enterprise_work_done
    "CANCELLED" -> R.string.enterprise_work_cancelled
    "REJECTED", "DECLINED" -> R.string.enterprise_work_declined
    "NO_SHOW" -> R.string.enterprise_work_no_show
    "EXPIRED" -> R.string.enterprise_work_expired
    "GIVEN" -> R.string.enterprise_work_given
    "SETTLEMENT" -> R.string.enterprise_work_settlement
    "RETURN" -> R.string.enterprise_work_returned
    "REVERSAL", "REVERSED" -> R.string.enterprise_work_reversed
    else -> R.string.enterprise_work_changed
})

@Composable
private fun DriverCard(actions: DriverActions, title: Int, tag: String, start: DriverTask,
    body: @Composable (DriverReply) -> Unit) {
    val state = actions.state
    val task = state.task?.takeIf { it.resource == start.resource || start is DriverTask.Advances &&
        (it is DriverTask.Statement || it is DriverTask.Offer) }
    AssetCard(Modifier.testTag(tag)) {
        Text(stringResource(title), style = MaterialTheme.typography.titleMedium, modifier = Modifier.semantics { heading() })
        if (!actions.online) Notice(stringResource(R.string.enterprise_work_online))
        if (task != null && state.busy) LinearProgressIndicator(Modifier.fillMaxWidth())
        if (task != null && state.error != null) {
            Notice(stringResource(when (state.error) {
                EnterpriseAccessError.ACCESS_DENIED -> R.string.enterprise_work_denied
                EnterpriseAccessError.CONFLICT -> R.string.enterprise_work_changed
                else -> R.string.enterprise_context_unavailable
            }))
            if (state.error == EnterpriseAccessError.UNAVAILABLE || state.error == EnterpriseAccessError.RATE_LIMITED) {
                OutlinedButton({ actions.run(task) }, actionSize, enabled = actions.enabled) {
                    Text(stringResource(R.string.enterprise_assets_retry))
                }
            }
        }
        if (task != null) state.result?.let { result ->
            if (result is DriverReply.Receipt) Notice(stage(result.state))
            else body(result)
        }
        val refresh = when (task) {
            is DriverTask.Schedule, is DriverTask.Statement -> task
            is DriverTask.Offer -> DriverTask.Statement(task.advance)
            else -> start
        }
        OutlinedButton({ actions.run(refresh) }, actionSize.testTag("$tag-open"), enabled = actions.enabled) {
            Text(stringResource(R.string.enterprise_reimbursements_refresh))
        }
        if (refresh is DriverTask.Statement || task is DriverTask.Advances && task.cursor.isNotEmpty()) {
            OutlinedButton({ actions.run(start) }, actionSize, enabled = actions.enabled) {
                Text(stringResource(R.string.enterprise_work_advances))
            }
        }
    }
}

@Composable
internal fun WorkshopCard(actions: DriverActions, report: String) {
    DriverCard(actions, R.string.enterprise_work_workshop, "enterprise-repair", DriverTask.Workshop(report, false)) { reply ->
        if (reply is DriverReply.Order && reply.report == report) {
            val status = stage(reply.state)
            Text(reply.number?.let { stringResource(R.string.enterprise_work_order, it, status) } ?: status)
            if (reply.hold) Notice(stringResource(R.string.enterprise_work_hold))
            if (reply.state == "AVAILABLE") {
                Button({ actions.run(DriverTask.Workshop(report, true)) }, actionSize, enabled = actions.enabled) {
                    Text(stringResource(R.string.enterprise_work_send_repair))
                }
            }
        }
    }
}

@Composable
private fun period(value: DriverPeriod) = formatted(value.start) + " – " + formatted(value.end)

@Composable
internal fun ReservationCard(actions: DriverActions, asset: String) {
    var date by remember(asset) { mutableStateOf(LocalDate.now()) }
    val query = DriverTask.Schedule(asset, date)
    DriverCard(actions, R.string.enterprise_work_reservations, "enterprise-reservations", query) { result ->
        if (result is DriverReply.Schedule && result.asset == asset) {
            val day = (actions.state.task as DriverTask.Schedule).day
            Text(stringResource(R.string.enterprise_work_checked, formatted(result.observed)), style = MaterialTheme.typography.bodySmall)
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                for (step in listOf(-1L, 1L)) {
                    val target = day.plusDays(step)
                    OutlinedButton({ date = target; actions.run(query.copy(day = target)) },
                        Modifier.weight(1f).heightIn(min = 56.dp), enabled = actions.enabled) {
                        Text(stringResource(if (step < 0) R.string.enterprise_work_prev_day else R.string.enterprise_work_next))
                    }
                }
            }
            Text(day.toString(), style = MaterialTheme.typography.titleMedium)
            var cancelling by remember(result) { mutableStateOf<String?>(null) }
            result.own.forEach { booking ->
                HorizontalDivider()
                Text(stage(booking.state) + " · " + period(booking.period))
                if (booking.state == "REQUESTED" || booking.state == "CONFIRMED") {
                    val confirm = cancelling == booking.id
                    OutlinedButton({
                        if (!confirm) cancelling = booking.id else actions.run(DriverTask.Cancel(asset, booking.id))
                    }, actionSize, enabled = actions.enabled) {
                        Text(stringResource(if (confirm) R.string.enterprise_work_confirm_cancel else R.string.enterprise_work_cancel_booking))
                    }
                    if (confirm) OutlinedButton({ cancelling = null }, actionSize) { Text(stringResource(R.string.enterprise_trips_cancel)) }
                }
            }
            Text(stringResource(R.string.enterprise_work_free), style = MaterialTheme.typography.titleSmall)
            if (result.free.isEmpty()) Text(stringResource(R.string.enterprise_work_no_window))
            result.free.forEach { Text(period(it)) }
            if (result.free.isNotEmpty()) {
                var from by remember(result) { mutableStateOf("") }
                var to by remember(result) { mutableStateOf("") }
                var purpose by remember(result) { mutableStateOf("") }
                val time = DriverPeriod.parse(day.toString(), from, to)
                val fits = time != null && result.free.any { time.start >= it.start && time.end <= it.end }
                OutlinedTextField(from, { if (it.length <= 5) from = it }, Modifier.fillMaxWidth(), singleLine = true,
                    label = { Text(stringResource(R.string.enterprise_work_from)) })
                OutlinedTextField(to, { if (it.length <= 5) to = it }, Modifier.fillMaxWidth(), singleLine = true,
                    label = { Text(stringResource(R.string.enterprise_work_to)) })
                if (from.isNotBlank() && to.isNotBlank() && !fits) Notice(stringResource(R.string.enterprise_work_no_window))
                OutlinedTextField(purpose, { if (it.length <= 140 && it.none(Char::isISOControl)) purpose = it },
                    Modifier.fillMaxWidth(), singleLine = true, label = { Text(stringResource(R.string.enterprise_work_purpose)) })
                Button({ if (time != null) actions.run(DriverTask.Reserve(asset, time, purpose.trim())) },
                    actionSize, enabled = actions.enabled && purpose.isNotBlank() && fits) {
                    Text(stringResource(R.string.enterprise_work_request_reservation))
                }
            }
        }
    }
}

private fun amount(value: Long) = reais(value.toBigInteger())

@Composable
private fun category(code: String) =
    stringResource(if (code == "FUEL") R.string.enterprise_reimbursements_fuel else categoryText(code))

@Composable
private fun AdvanceDetail(actions: DriverActions, detail: DriverReply.Statement) {
    val row = detail.advance
    Text(stringResource(R.string.enterprise_work_balance, row.issued, amount(row.given), amount(row.balance)),
        style = MaterialTheme.typography.titleSmall)
    for (entry in row.movements) {
        Text(listOfNotNull(entry.day.toString(), stage(entry.kind), entry.category?.let { category(it) },
            stringResource(R.string.enterprise_work_brl, amount(entry.amount))).joinToString(" · "))
    }
    for (proposal in detail.proposals) {
        val bill = detail.costs.firstOrNull { it.id == proposal.expense }
        Text(listOfNotNull(stringResource(R.string.enterprise_work_offer), bill?.let { category(it.category) },
            stringResource(R.string.enterprise_work_brl, amount(proposal.amount)), stage(proposal.state)).joinToString(" · "))
    }
    if (row.balance <= 0) return
    Text(stringResource(R.string.enterprise_work_explain))
    if (detail.costs.isEmpty()) Text(stringResource(R.string.enterprise_work_no_cost))
    var selected by remember(detail) { mutableStateOf<AdvanceBill?>(null) }
    var value by remember(detail) { mutableStateOf("") }
    for (bill in detail.costs) {
        val label = category(bill.category) + " · " + bill.day + " · " + stringResource(R.string.enterprise_work_brl, amount(bill.left))
        if (selected == bill) {
            Text(label, style = MaterialTheme.typography.titleSmall)
            OutlinedTextField(value, { if (it.length <= 16) value = it }, Modifier.fillMaxWidth(), singleLine = true,
                label = { Text(stringResource(R.string.enterprise_work_offer_value)) },
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Decimal))
            val cents = bill.cents(value, row.balance)
            Button({ if (cents != null) actions.run(DriverTask.Offer(row.id, row.revision, bill, cents)) },
                actionSize, enabled = cents != null && actions.enabled) {
                Text(stringResource(R.string.enterprise_work_offer_send))
            }
        } else OutlinedButton({ selected = bill; value = amount(minOf(bill.left, row.balance)) }, actionSize,
            enabled = actions.enabled && detail.proposals.none { it.expense == bill.id && it.state == "PENDING" }) { Text(label) }
    }
    if (detail.more) Text(stringResource(R.string.enterprise_work_cost_limit))
}

@Composable
internal fun AdvancesCard(actions: DriverActions) {
    DriverCard(actions, R.string.enterprise_work_advances, "enterprise-advances", DriverTask.Advances()) { reply ->
        when (reply) {
            is DriverReply.Advances -> {
                Text(stringResource(R.string.enterprise_work_total, reais(reply.open.toBigInteger())))
                if (reply.list.isEmpty()) Text(stringResource(R.string.enterprise_work_no_advance))
                for (row in reply.list) OutlinedButton({ actions.run(DriverTask.Statement(row.id)) }, actionSize, enabled = actions.enabled) {
                    Text(stringResource(R.string.enterprise_work_balance, row.issued, amount(row.given), amount(row.balance)))
                }
                if (reply.next.isNotBlank()) OutlinedButton({ actions.run(DriverTask.Advances(reply.next)) }, actionSize,
                    enabled = actions.enabled) { Text(stringResource(R.string.enterprise_work_more)) }
            }
            is DriverReply.Statement -> AdvanceDetail(actions, reply)
            else -> Unit
        }
    }
}
