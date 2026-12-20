package com.anpfuel.app.ui.enterprise

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.selection.toggleable
import androidx.compose.material3.Checkbox
import androidx.compose.material3.Text
import com.anpfuel.app.ui.designsystem.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.unit.dp
import com.anpfuel.app.R
import com.anpfuel.application.enterprise.trip.TripCostOption
import java.time.Instant

/**
 * Only the driver links a cost to a trip. The open trip is one tap away; finished trips of the same vehicle stay
 * behind one action, for a cost remembered later. A stale selection needs an explicit dismissal.
 */
@Composable
internal fun CostTripPicker(options: List<TripCostOption>, selection: String?, enabled: Boolean, time: @Composable (Instant) -> String,
    onSelect: (String?) -> Unit) {
    val (open, finished) = options.partition { it.finishedAt == null }
    var expanded by rememberSaveable { mutableStateOf(false) }
    if (selection != null && options.none { it.tripId == selection }) {
        TripChoice(stringResource(R.string.enterprise_cost_trip_changed), true, enabled, "enterprise-cost-trip") { onSelect(null) }
        return
    }
    Column(Modifier.fillMaxWidth()) {
        open.forEach { trip ->
            TripChoice(stringResource(R.string.enterprise_cost_trip_choice, time(trip.startedAt)), trip.tripId == selection, enabled,
                "enterprise-cost-trip") { onSelect(if (it) trip.tripId else null) }
        }
        val listed = if (expanded) finished else finished.filter { it.tripId == selection }
        listed.forEach { trip ->
            TripChoice(stringResource(R.string.enterprise_cost_trip_finished, time(trip.startedAt), time(requireNotNull(trip.finishedAt))),
                trip.tripId == selection, enabled, "enterprise-cost-trip-${trip.tripId}") { onSelect(if (it) trip.tripId else null) }
        }
        if (finished.isNotEmpty() && !expanded) TextButton(onClick = { expanded = true }, enabled = enabled,
            modifier = Modifier.fillMaxWidth().heightIn(min = 48.dp).testTag("enterprise-cost-trip-earlier")) {
            Text(stringResource(R.string.enterprise_cost_trip_earlier))
        }
    }
}

@Composable
private fun TripChoice(text: String, selected: Boolean, enabled: Boolean, tag: String, onToggle: (Boolean) -> Unit) {
    Row(Modifier.fillMaxWidth().heightIn(min = 48.dp).testTag(tag)
        .toggleable(selected, enabled = enabled, role = Role.Checkbox, onValueChange = onToggle),
        verticalAlignment = Alignment.CenterVertically) {
        Checkbox(checked = selected, enabled = enabled, onCheckedChange = null)
        Text(text, Modifier.padding(start = 12.dp))
    }
}
