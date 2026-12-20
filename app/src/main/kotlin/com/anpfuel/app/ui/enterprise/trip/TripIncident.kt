package com.anpfuel.app.ui.enterprise.trip

import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import com.anpfuel.app.ui.designsystem.Button
import androidx.compose.material3.MaterialTheme
import com.anpfuel.app.ui.designsystem.OutlinedButton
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
import com.anpfuel.app.ui.enterprise.attachment.AttachmentRows
import com.anpfuel.app.ui.enterprise.reasonText
import com.anpfuel.app.ui.enterprise.statusText
import com.anpfuel.domain.enterprise.attachment.AttachmentTarget
import com.anpfuel.domain.enterprise.attachment.AttachmentView
import com.anpfuel.domain.enterprise.document.DocumentTargetKind
import com.anpfuel.domain.enterprise.maintenance.incident.Incident
import com.anpfuel.domain.enterprise.maintenance.incident.IncidentKind
import com.anpfuel.domain.enterprise.maintenance.incident.IncidentReport
import com.anpfuel.domain.enterprise.maintenance.incident.IncidentView
import com.anpfuel.domain.enterprise.sync.EnterpriseSyncStatus

private fun title(kind: IncidentKind?): Int = when (kind) {
    null -> R.string.enterprise_incident_damage
    IncidentKind.BREAKDOWN -> R.string.enterprise_incident_breakdown
    IncidentKind.ACCIDENT -> R.string.enterprise_incident_accident
    IncidentKind.THEFT -> R.string.enterprise_incident_theft
    IncidentKind.FINE_NOTICE -> R.string.enterprise_incident_fine
    IncidentKind.OTHER -> R.string.enterprise_incident_other
}

/** The editor is memory-only. Both the category and the ability to continue require a driver's answer. */
@Composable
internal fun IncidentForm(vehicle: String, busy: Boolean, onCancel: () -> Unit, onSave: (IncidentReport) -> Unit) {
    var category by remember { mutableStateOf<String?>(null) }
    var description by remember { mutableStateOf("") }
    var position by remember { mutableStateOf("") }
    var blocksUse by remember { mutableStateOf<Boolean?>(null) }
    val descriptionValid = Incident.validText(description, Incident.MAX_DESCRIPTION)
    val positionValid = position.isBlank() || Incident.validText(position, Incident.MAX_LOCATION)
    val selected = category
    val blocked = blocksUse
    val draft = if (selected != null && blocked != null && descriptionValid && positionValid) {
        val damage = selected == "DAMAGE"
        IncidentReport.draft(if (damage) "DAMAGE" else "INCIDENT", selected.takeUnless { damage },
            description, position.takeUnless { it.isBlank() }, blocked)
    } else null
    TripCard(Modifier.testTag("enterprise-incident-form")) {
        Text(stringResource(R.string.enterprise_incident_new), style = MaterialTheme.typography.titleMedium,
            modifier = Modifier.semantics { heading() })
        Text(vehicle)
        for (kind in listOf<IncidentKind?>(null) + IncidentKind.entries) {
            val key = kind?.name ?: "DAMAGE"
            Choice(stringResource(title(kind)), category == key, "enterprise-incident-$key") { category = key }
        }
        Text(stringResource(R.string.enterprise_incident_privacy), style = MaterialTheme.typography.bodyMedium)
        OutlinedTextField(description, { description = it }, singleLine = true,
            label = { Text(stringResource(R.string.enterprise_incident_description)) },
            isError = description.isNotEmpty() && !descriptionValid,
            supportingText = { Text("${description.codePointCount(0, description.length)} / ${Incident.MAX_DESCRIPTION}") },
            modifier = Modifier.fillMaxWidth().testTag("enterprise-incident-description"))
        OutlinedTextField(position, { position = it }, singleLine = true,
            label = { Text(stringResource(R.string.enterprise_incident_position)) },
            isError = !positionValid,
            supportingText = { Text("${position.codePointCount(0, position.length)} / ${Incident.MAX_LOCATION}") },
            modifier = Modifier.fillMaxWidth().testTag("enterprise-incident-position"))
        Text(stringResource(R.string.enterprise_incident_question), style = MaterialTheme.typography.titleSmall)
        Choice(stringResource(R.string.enterprise_incident_yes), blocksUse == false, "enterprise-incident-yes") { blocksUse = false }
        Choice(stringResource(R.string.enterprise_incident_no), blocksUse == true, "enterprise-incident-no") { blocksUse = true }
        Button(onClick = { draft?.let(onSave) }, enabled = !busy && draft != null,
            modifier = Modifier.fillMaxWidth().heightIn(min = 56.dp).testTag("enterprise-incident-save")) {
            Text(stringResource(R.string.enterprise_incident_save))
        }
        CancelButton(onCancel)
    }
}

/** B-BR-EMP-371/372. Only the kind and declaration enter the timeline. Each photo keeps its own status. */
@Composable
internal fun IncidentRow(view: IncidentView, busy: Boolean, photos: List<AttachmentView>,
    onPhoto: ((String, AttachmentTarget) -> Unit)?) {
    val fact = view.fact
    val target = AttachmentTarget(DocumentTargetKind.INCIDENT, fact.reportId)
    TripCard(Modifier.testTag("enterprise-trip-incident")) {
        Text(stringResource(title(fact.report.kind)), style = MaterialTheme.typography.titleSmall)
        Text(formatted(fact.declared.occurredAt))
        Notice(stringResource(statusText(view.sync)), Modifier.testTag("enterprise-incident-sync"))
        view.code?.let { Text(stringResource(reasonText(it))) }
        val add = onPhoto?.takeUnless { view.sync == EnterpriseSyncStatus.REJECTED }
        AttachmentRows(photos, "enterprise-incident-photo", add?.let { { it(fact.operationId, target) } })
        if (add != null) OutlinedButton(onClick = { add(fact.operationId, target) }, enabled = !busy,
            modifier = Modifier.fillMaxWidth().heightIn(min = 48.dp).testTag("enterprise-incident-add-photo")) {
            Text(stringResource(R.string.enterprise_incident_photo))
        }
    }
}
