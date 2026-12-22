package com.anpfuel.app.capture

import androidx.compose.foundation.layout.Column
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.res.stringResource
import com.anpfuel.app.R
import com.anpfuel.app.ui.designsystem.TextButton

/** Visible receipt feedback; local persistence never claims server acceptance. */
@Composable
internal fun PhotoSubmissionFeedback(
    submit: CaptureOcrViewModel.SubmitState?,
    onReturnCommunity: () -> Unit,
) {
    if (submit !is CaptureOcrViewModel.SubmitState.Queued &&
        submit !is CaptureOcrViewModel.SubmitState.Sent &&
        submit !is CaptureOcrViewModel.SubmitState.Partial) return
    AlertDialog(
        onDismissRequest = onReturnCommunity,
        title = { Text(stringResource(when (submit) {
            is CaptureOcrViewModel.SubmitState.Sent -> R.string.capture_sent_title
            is CaptureOcrViewModel.SubmitState.Partial ->
                if (submit.sent == 0) R.string.capture_refused_title else R.string.capture_partial_title
            else -> R.string.capture_saved_title
        })) },
        text = {
            Column {
                when (submit) {
                    is CaptureOcrViewModel.SubmitState.Queued -> {
                        Text(stringResource(R.string.capture_sent_count, submit.count))
                        Text(stringResource(if (submit.retrying) R.string.capture_queue_retrying
                            else R.string.capture_queue_background))
                    }
                    is CaptureOcrViewModel.SubmitState.Sent -> {
                        Text(stringResource(R.string.capture_sent, submit.count))
                        if (submit.pendingValidation) Text(stringResource(R.string.capture_sent_pending_validation))
                    }
                    is CaptureOcrViewModel.SubmitState.Partial -> {
                        Text(if (submit.sent == 0) stringResource(R.string.capture_refused_none)
                            else stringResource(R.string.capture_partial, submit.sent))
                        Text(stringResource(refusalAdvice(submit.reason)))
                    }
                    else -> Unit
                }
            }
        },
        confirmButton = {
            TextButton(onClick = onReturnCommunity) { Text(stringResource(R.string.capture_back_community)) }
        },
    )
}

/** What the driver can do about a refusal; the stored reason is an internal code and is never shown. */
internal fun refusalAdvice(reason: String): Int = when (reason) {
    "contribution.photo-expired" -> R.string.capture_refused_photo_expired
    "contribution.photo-rejected" -> R.string.capture_refused_photo_rejected
    else -> R.string.capture_refused_check
}
