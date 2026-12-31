package com.anpfuel.app.ui.enterprise.trip

import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import com.anpfuel.app.R
import com.anpfuel.app.ui.designsystem.OutlinedButton
import com.anpfuel.app.ui.enterprise.checklist.outcomeText
import com.anpfuel.application.enterprise.checklist.ChecklistViewState
import com.anpfuel.domain.enterprise.maintenance.checklist.ChecklistContext
import com.anpfuel.domain.enterprise.maintenance.checklist.ChecklistRunView
import com.anpfuel.domain.enterprise.maintenance.checklist.ReturnCondition
import com.anpfuel.domain.enterprise.maintenance.checklist.ReturnInspection
import com.anpfuel.domain.enterprise.sync.EnterpriseSyncStatus
import com.anpfuel.domain.enterprise.trip.TripOperationFact
import com.anpfuel.domain.enterprise.trip.TripView

internal fun returnInspection(view: TripView, state: ChecklistViewState): ChecklistRunView? =
    state.latest?.takeIf {
        state.loaded && state.error == null && state.assetId == view.trip.assetId &&
            state.checklistContext == ChecklistContext.RETURN && it.run.context == ChecklistContext.RETURN &&
            it.run.assetId == view.trip.assetId && !it.run.startedAt.isBefore(view.trip.startedAt) &&
            !it.expired && it.run.completed && it.sync != EnterpriseSyncStatus.REJECTED
    }

@Composable
internal fun ReturnInspectionLine(view: TripView, state: ChecklistViewState, onOpen: () -> Unit) {
    TripCard(Modifier.testTag("enterprise-return-checklist")) {
        Text(stringResource(R.string.enterprise_work_return_title), style = MaterialTheme.typography.titleMedium)
        returnInspection(view, state)?.let { returned ->
            returned.outcome?.let { Text(stringResource(outcomeText(it))) }
            val startId = (view.start.fact as TripOperationFact.Start).departureRunId
            val departure = state.previousDepartures.singleOrNull {
                it.runId == startId && !it.completedAt!!.isAfter(returned.run.startedAt)
            }
            ReturnInspection.compare(departure, returned.run).forEach { difference ->
                val status = when (difference.condition) {
                    ReturnCondition.NEW -> R.string.enterprise_work_new
                    ReturnCondition.PREVIOUS -> R.string.enterprise_work_previous
                    ReturnCondition.CLEARED -> R.string.enterprise_work_cleared
                    ReturnCondition.UNKNOWN -> R.string.enterprise_work_unknown
                }
                Text(stringResource(status, difference.label))
            }
        }
        OutlinedButton(onClick = onOpen, enabled = !state.busy && state.assetId == view.trip.assetId &&
            state.checklistContext == ChecklistContext.RETURN, modifier = Modifier.fillMaxWidth().heightIn(min = 56.dp)) {
            Text(stringResource(R.string.enterprise_checklists_open))
        }
    }
}
