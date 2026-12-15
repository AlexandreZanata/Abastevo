package com.anpfuel.app.ui.enterprise

import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.selection.toggleable
import androidx.compose.material3.Checkbox
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.unit.dp
import com.anpfuel.app.R

/** An open trip can be selected only by the driver. A stale selection needs an explicit dismissal. */
@Composable
internal fun CostTripPicker(startedAt: String?, selected: Boolean, enabled: Boolean, onToggle: (Boolean) -> Unit) {
    if (startedAt == null && !selected) return
    Row(Modifier.fillMaxWidth().heightIn(min = 48.dp).testTag("enterprise-cost-trip")
        .toggleable(selected, enabled = enabled, role = Role.Checkbox, onValueChange = onToggle),
        verticalAlignment = Alignment.CenterVertically) {
        Checkbox(checked = selected, enabled = enabled, onCheckedChange = null)
        Text(if (startedAt == null) stringResource(R.string.enterprise_cost_trip_changed)
            else stringResource(R.string.enterprise_cost_trip_choice, startedAt), Modifier.padding(start = 12.dp))
    }
}
