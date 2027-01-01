package com.anpfuel.app.ui.enterprise.trip

import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import com.anpfuel.app.R
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.OutlinedButton
import com.anpfuel.application.enterprise.trip.TripViewState
import com.anpfuel.domain.enterprise.attachment.AttachmentTarget
import com.anpfuel.domain.enterprise.document.DocumentTargetKind
import com.anpfuel.domain.enterprise.meter.MeterKind
import com.anpfuel.domain.enterprise.trip.ClosingItemKind
import com.anpfuel.domain.enterprise.trip.HistoryFilter
import com.anpfuel.domain.enterprise.trip.Journey
import com.anpfuel.domain.enterprise.trip.JourneyTask
import com.anpfuel.domain.enterprise.trip.MissionSlot
import com.anpfuel.domain.enterprise.trip.TripEvidence
import com.anpfuel.domain.enterprise.trip.TripLocalState
import com.anpfuel.domain.enterprise.trip.TripMeterUsage
import com.anpfuel.domain.enterprise.trip.TripOperationFact
import com.anpfuel.domain.enterprise.trip.TripUsageReason
import com.anpfuel.domain.enterprise.trip.TripView
import com.anpfuel.domain.enterprise.trip.Window
import java.math.BigDecimal
import java.time.Duration
import java.time.Instant
import java.time.ZoneId

internal enum class JourneyTab(val title: Int) {
    AGENDA(R.string.enterprise_journey_agenda),
    TASKS(R.string.enterprise_journey_tasks),
    HISTORY(R.string.enterprise_journey_history),
}

/** Transient inputs only. Replaced on every company, session or step change, never saved to the activity bundle. */
internal class JourneySelection(val missions: Boolean) {
    var tab by mutableStateOf(if (missions) JourneyTab.AGENDA else JourneyTab.TASKS)
    var query by mutableStateOf("")
    var filter by mutableStateOf(HistoryFilter.ALL)
    var asOf by mutableStateOf(Instant.now())
}

private val action = Modifier.fillMaxWidth().heightIn(min = 56.dp)

@Composable
private fun Heading(text: String) {
    Text(text, style = MaterialTheme.typography.titleMedium, modifier = Modifier.semantics { heading() })
}

internal fun LazyListScope.journeyBrowser(
    state: TripViewState, selection: JourneySelection, connected: Boolean, onRefresh: () -> Unit,
    onTrip: (String) -> Unit, onMission: (String) -> Unit,
) {
    item(key = "journey-tabs") {
        TripCard(Modifier.testTag("enterprise-journey")) {
            Heading(stringResource(R.string.enterprise_journey_title))
            Text(stringResource(R.string.enterprise_journey_local))
            for (tab in JourneyTab.entries) if (selection.missions || tab != JourneyTab.AGENDA) {
                Choice(stringResource(tab.title), selection.tab == tab, "enterprise-journey-${tab.name.lowercase()}") {
                    selection.tab = tab
                    if (tab == JourneyTab.AGENDA) selection.asOf = Instant.now()
                }
            }
        }
    }
    when (selection.tab) {
        JourneyTab.AGENDA -> {
            val copy = state.missions.takeUnless { state.missionsUnavailable }
            val slots = Journey.agenda(copy?.missions.orEmpty(), selection.asOf, offersNewWork = state.context?.offersNewWork == true)
            item(key = "journey-agenda-status") {
                TripCard {
                    Heading(stringResource(R.string.enterprise_journey_agenda))
                    when {
                        state.missionsUnavailable -> Notice(stringResource(R.string.enterprise_missions_unavailable))
                        copy == null || !copy.refreshed -> Notice(stringResource(R.string.enterprise_missions_never))
                        else -> {
                            Text(stringResource(R.string.enterprise_journey_as_of, formatted(selection.asOf)))
                            if (copy.stale) Notice(stringResource(R.string.enterprise_missions_stale))
                            if (copy.truncated) Notice(stringResource(R.string.enterprise_missions_truncated))
                            if (slots.isEmpty()) Text(stringResource(R.string.enterprise_journey_no_slots))
                            else Text(stringResource(R.string.enterprise_journey_counts, slots.size,
                                slots.count { it.needsReply }, slots.count { it.conflicts.isNotEmpty() }))
                        }
                    }
                    if (state.refreshFailed != null) Notice(stringResource(R.string.enterprise_missions_refresh_failed))
                    Button(onClick = { selection.asOf = Instant.now(); onRefresh() }, enabled = connected && !state.busy,
                        modifier = action.testTag("enterprise-journey-refresh")) {
                        Text(stringResource(R.string.enterprise_missions_refresh))
                    }
                    if (!connected) Text(stringResource(R.string.enterprise_missions_refresh_offline))
                }
            }
            items(slots, key = { "agenda-" + it.mission.missionId }) { slot -> AgendaRow(slot, !state.busy, onMission) }
        }
        JourneyTab.TASKS -> {
            val tasks = Journey.tasks(state.trips)
            item(key = "journey-task-count") {
                Notice(stringResource(if (tasks.isEmpty()) R.string.enterprise_journey_clear else R.string.enterprise_journey_next))
            }
            items(tasks, key = { "task-" + it.view.trip.tripId }) { task ->
                val prompt = when (task.reason) {
                    JourneyTask.REFUSAL -> R.string.enterprise_journey_refused
                    JourneyTask.REVIEW -> R.string.enterprise_journey_review
                    JourneyTask.CLOSE -> R.string.enterprise_journey_close
                    JourneyTask.SEND -> R.string.enterprise_journey_send
                }
                TripRow(task.view, !state.busy, prompt) { onTrip(task.view.trip.tripId) }
            }
        }
        JourneyTab.HISTORY -> {
            val result = Journey.history(state.trips, selection.query, selection.filter, ZoneId.systemDefault())
            item(key = "journey-search") {
                TripCard {
                    OutlinedTextField(value = selection.query, onValueChange = { selection.query = it.take(120) },
                        singleLine = true, label = { Text(stringResource(R.string.enterprise_journey_search)) },
                        supportingText = { Text(stringResource(R.string.enterprise_journey_date)) },
                        modifier = Modifier.fillMaxWidth().testTag("enterprise-journey-query"))
                    for (filter in HistoryFilter.entries) {
                        val label = when (filter) {
                            HistoryFilter.ALL -> R.string.enterprise_journey_all
                            HistoryFilter.OPEN -> R.string.enterprise_journey_open
                            HistoryFilter.FINISHED -> R.string.enterprise_journey_finished
                        }
                        Choice(stringResource(label), selection.filter == filter, "enterprise-history-${filter.name.lowercase()}") {
                            selection.filter = filter
                        }
                    }
                    Notice(stringResource(R.string.enterprise_journey_matches, result.size, state.trips.size))
                    OutlinedButton(onClick = { selection.query = ""; selection.filter = HistoryFilter.ALL }, modifier = action) {
                        Text(stringResource(R.string.enterprise_journey_reset))
                    }
                }
            }
            items(result, key = { "history-" + it.trip.tripId }) { view ->
                TripRow(view, !state.busy) { onTrip(view.trip.tripId) }
            }
        }
    }
}

@Composable
private fun AgendaRow(slot: MissionSlot, enabled: Boolean, onOpen: (String) -> Unit) {
    TripCard {
        Heading(stringResource(when (slot.window) {
            Window.NOW -> R.string.enterprise_journey_now
            Window.NEXT -> R.string.enterprise_journey_next_slot
            Window.PAST -> R.string.enterprise_journey_past
        }))
        MissionSummary(slot.mission)
        if (slot.needsReply) Text(stringResource(R.string.enterprise_journey_answer), style = MaterialTheme.typography.labelLarge)
        Button(onClick = { onOpen(slot.mission.missionId) }, enabled = enabled, modifier = action) {
            Text(stringResource(R.string.enterprise_missions_open))
        }
        if (slot.conflicts.isNotEmpty()) {
            var expanded by remember(slot.mission) { mutableStateOf(false) }
            OutlinedButton(onClick = { expanded = !expanded }, modifier = action.testTag("enterprise-journey-overlaps")) {
                Text(if (expanded) stringResource(R.string.enterprise_journey_hide)
                    else stringResource(R.string.enterprise_journey_overlap, slot.conflicts.size))
            }
            if (expanded) for (other in slot.conflicts) {
                val item = other.item ?: continue
                Text(stringResource(R.string.enterprise_missions_window, formatted(item.startsAt), formatted(item.endsAt)))
                OutlinedButton(onClick = { onOpen(other.missionId) }, enabled = enabled, modifier = action) {
                    Text(stringResource(R.string.enterprise_journey_compare, item.title))
                }
            }
        }
    }
}

@Composable
private fun interval(value: Duration): String = stringResource(R.string.enterprise_journey_duration,
    value.seconds / 3600, value.seconds / 60 % 60, value.seconds % 60)

@Composable
private fun usageText(usage: TripMeterUsage): String {
    val amount = usage.delta
    return when {
        amount != null && usage.kind == MeterKind.ODOMETER -> stringResource(R.string.enterprise_trips_reading_km,
            BigDecimal.valueOf(amount, 3).stripTrailingZeros().toPlainString())
        amount != null -> interval(Duration.ofSeconds(amount))
        usage.reason == TripUsageReason.DECREASING -> stringResource(R.string.enterprise_journey_decrease)
        usage.reason == TripUsageReason.DIFFERENT_SEGMENT -> stringResource(R.string.enterprise_journey_mismatch)
        else -> stringResource(R.string.enterprise_journey_absent)
    }
}

internal fun LazyListScope.journeySummary(
    view: TripView, state: TripViewState, onPhoto: ((String, AttachmentTarget) -> Unit)?, onTrip: (String) -> Unit,
) {
    val finished = view.trip.state == TripLocalState.FINISHED
    val previous = Journey.continuity(view, state.trips)
    val times = Journey.timing(view)
    val stops = Journey.stops(view)
    item(key = "summary") {
        TripCard(Modifier.testTag("enterprise-journey-meters")) {
            Heading(stringResource(R.string.enterprise_journey_summary))
            Text(label(view.trip.label), style = MaterialTheme.typography.titleSmall)
            Text(stringResource(R.string.enterprise_trips_started_at, formatted(view.trip.startedAt)))
            Text(stringResource(R.string.enterprise_journey_local))
            if (finished) Text(stringResource(R.string.enterprise_journey_difference, usageText(Journey.usage(view))))
            if (previous == null) Text(stringResource(R.string.enterprise_journey_no_earlier)) else {
                Text(stringResource(R.string.enterprise_journey_earlier, formatted(checkNotNull(previous.previous.trip.finishedAt)),
                    usageText(previous.change)))
                OutlinedButton(onClick = { onTrip(previous.previous.trip.tripId) }, enabled = !state.busy, modifier = action) {
                    Text(stringResource(R.string.enterprise_journey_previous))
                }
            }
        }
    }
    if (finished) item(key = "times") {
        TripCard(Modifier.testTag("enterprise-journey-time")) {
            Heading(stringResource(R.string.enterprise_journey_elapsed))
            if (times == null) Notice(stringResource(R.string.enterprise_journey_gap)) else {
                Text(stringResource(R.string.enterprise_journey_breakdown, interval(times.paused + times.unpaused),
                    interval(times.paused), interval(times.unpaused)))
            }
            Text(stringResource(R.string.enterprise_journey_intervals), style = MaterialTheme.typography.bodySmall)
        }
    }
    item(key = "stops") {
        Heading(stringResource(R.string.enterprise_journey_stops))
        when {
            stops == null -> Notice(stringResource(R.string.enterprise_journey_gap))
            stops.afterEnd > 0 -> Notice(stringResource(R.string.enterprise_journey_after, stops.afterEnd))
            stops.stops.isEmpty() -> Text(stringResource(R.string.enterprise_journey_no_stops))
        }
    }
    if (stops != null) items(stops.stops, key = { "stop-" + it.sequence }) { stop ->
        TripCard {
            Heading(stringResource(R.string.enterprise_journey_stop, stop.sequence))
            Text(stop.arrival?.let { stringResource(R.string.enterprise_journey_arrival, formatted(it.at)) }
                ?: stringResource(R.string.enterprise_journey_no_arrival))
            Text(stop.departure?.let { stringResource(R.string.enterprise_journey_departure, formatted(it.at)) }
                ?: stringResource(R.string.enterprise_journey_no_departure))
            stops.duration(stop)?.let { Text(stringResource(R.string.enterprise_journey_stay, interval(it))) }
        }
    }
    if (!finished) return
    val closing = state.closing(view.trip.tripId) ?: return
    val review = Journey.closing(view, closing)
    item(key = "proof") {
        TripCard(Modifier.testTag("enterprise-journey-proof")) {
            Heading(stringResource(R.string.enterprise_journey_attachments))
            Text(stringResource(R.string.enterprise_journey_proof_counts, review.missing.size, review.pending.size))
            if (review.incomplete) Notice(stringResource(R.string.enterprise_journey_partial))
            if (ClosingItemKind.DEPARTURE_READING in review.absentReadings) Text(stringResource(R.string.enterprise_journey_no_start))
            if (ClosingItemKind.FINAL_READING in review.absentReadings) Text(stringResource(R.string.enterprise_journey_no_finish))
            Text(stringResource(R.string.enterprise_trip_closing_no_decision), style = MaterialTheme.typography.bodySmall)
        }
    }
    items(review.missing + review.pending, key = { "proof-" + it.operationId }) { item ->
        TripCard {
            ClosingRow(item)
            val evidence = when (item.kind) {
                ClosingItemKind.DEPARTURE_READING -> (view.start.fact as? TripOperationFact.Start)?.evidence
                ClosingItemKind.FINAL_READING -> (view.finish?.fact as? TripOperationFact.Finish)?.evidence
                else -> null
            }
            if (onPhoto != null && item in review.missing && evidence is TripEvidence.Reading && item.recordId == evidence.readingId) {
                OutlinedButton(onClick = { onPhoto(item.operationId, AttachmentTarget(DocumentTargetKind.METER_READING, evidence.readingId)) },
                    enabled = !state.busy, modifier = action) { Text(stringResource(R.string.enterprise_receipts_add_reading_photo)) }
            }
        }
    }
}
