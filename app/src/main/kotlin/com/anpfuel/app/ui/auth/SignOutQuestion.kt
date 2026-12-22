package com.anpfuel.app.ui.auth

import android.text.format.Formatter
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import com.anpfuel.app.R
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.OutlinedButton
import com.anpfuel.app.ui.designsystem.TextButton
import com.anpfuel.application.enterprise.queue.EnterpriseDeviceWork

/** B-BR-EMP-783, 784: what the person decides before the account leaves this device. */
data class SignOutQuestion(
    val stage: Stage,
    val records: Int,
    val photos: Int,
    val bytes: Long,
    val unchecked: Boolean,
    val online: Boolean,
    val sending: Boolean = false,
    /** "Send now" ran and something is still here. */
    val sendIncomplete: Boolean = false,
) {
    enum class Stage { TRIP, WORK }
    val unsent: Boolean get() = records > 0 || photos > 0
    val canSend: Boolean get() = stage == Stage.WORK && unsent && online && !sending

    companion object {
        /** Null when nothing has to be asked, as for a person without company data. */
        fun of(work: EnterpriseDeviceWork, online: Boolean, tripAnswered: Boolean = false, sendIncomplete: Boolean = false): SignOutQuestion? {
            val stage = when {
                work.tripInProgress && !tripAnswered -> Stage.TRIP
                work.unsent || work.unchecked -> Stage.WORK
                else -> return null
            }
            return SignOutQuestion(stage, work.records, work.photos, work.bytes, work.unchecked, online, sendIncomplete = sendIncomplete)
        }
    }
}

@Composable
internal fun SignOutDialog(question: SignOutQuestion, onSend: () -> Unit, onLeave: () -> Unit, onCancel: () -> Unit) {
    val trip = question.stage == SignOutQuestion.Stage.TRIP
    val action = Modifier.fillMaxWidth().heightIn(min = 48.dp)
    AlertDialog(
        onDismissRequest = onCancel,
        modifier = Modifier.testTag("sign-out-question"),
        title = {
            Text(stringResource(when {
                trip -> R.string.sign_out_trip_title
                question.unsent -> R.string.sign_out_work_title
                else -> R.string.sign_out_unchecked_title
            }), Modifier.semantics { heading() })
        },
        text = {
            Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(12.dp)) {
                if (trip) Text(stringResource(R.string.sign_out_trip_copy)) else WorkCopy(question)
            }
        },
        confirmButton = {
            // One action per line: the labels stay whole at large font sizes.
            Column(Modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                if (trip) {
                    Button(onClick = onCancel, modifier = action.testTag("sign-out-cancel")) { Text(stringResource(R.string.action_back)) }
                    TextButton(onClick = onLeave, modifier = action.testTag("sign-out-leave")) { Text(stringResource(R.string.sign_out_leave_anyway)) }
                } else {
                    if (question.unsent) Button(onClick = onSend, enabled = question.canSend, modifier = action.testTag("sign-out-send")) {
                        Text(stringResource(if (question.sending) R.string.sign_out_sending else R.string.sign_out_send))
                    }
                    OutlinedButton(onClick = onLeave, enabled = !question.sending, modifier = action.testTag("sign-out-leave")) {
                        Text(stringResource(if (question.unsent) R.string.sign_out_keep else R.string.sign_out_leave_anyway))
                    }
                    TextButton(onClick = onCancel, modifier = action.testTag("sign-out-cancel")) { Text(stringResource(R.string.action_cancel)) }
                }
            }
        },
    )
}

@Composable
private fun WorkCopy(question: SignOutQuestion) {
    val polite = Modifier.semantics { liveRegion = LiveRegionMode.Polite }
    if (question.unsent) {
        val size = Formatter.formatShortFileSize(LocalContext.current, question.bytes)
        Column(polite.testTag("sign-out-count"), verticalArrangement = Arrangement.spacedBy(4.dp)) {
            if (question.records > 0) Text(stringResource(R.string.sign_out_records, question.records), style = MaterialTheme.typography.titleMedium)
            if (question.photos > 0) Text(stringResource(R.string.sign_out_photos, question.photos), style = MaterialTheme.typography.titleMedium)
            Text(stringResource(R.string.sign_out_size, size))
        }
        if (question.sendIncomplete) Text(stringResource(R.string.sign_out_incomplete), polite.testTag("sign-out-incomplete"),
            color = MaterialTheme.colorScheme.error)
        if (!question.online) Text(stringResource(R.string.sign_out_offline), polite.testTag("sign-out-offline"))
        Text(stringResource(R.string.sign_out_keep_copy))
        Text(stringResource(R.string.sign_out_loss_copy))
    }
    if (question.unchecked) Text(stringResource(R.string.sign_out_unchecked_copy), Modifier.testTag("sign-out-unchecked"))
}
