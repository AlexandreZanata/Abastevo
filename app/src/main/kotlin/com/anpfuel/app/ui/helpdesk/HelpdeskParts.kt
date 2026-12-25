package com.anpfuel.app.ui.helpdesk

import androidx.annotation.StringRes
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import com.anpfuel.app.R
import com.anpfuel.app.ui.theme.AbastevoSpacing
import com.anpfuel.app.ui.theme.AnpContainerDefaults
import com.anpfuel.domain.helpdesk.HelpdeskCategory
import com.anpfuel.domain.helpdesk.HelpdeskError
import com.anpfuel.domain.helpdesk.HelpdeskRefusal
import com.anpfuel.domain.helpdesk.HelpdeskStatus
import java.text.DateFormat
import java.util.Date

/** The public address of the helpdesk on a computer. */
const val HELPDESK_COMPUTER_ADDRESS = "abastevo.com.br/chamados"

object HelpdeskTargets {
    /** The draft of a report that does not exist yet; replies use the report identifier. */
    const val NEW = "new"
}

/** The white outlined container of the helpdesk screens. */
@Composable
internal fun HelpdeskCard(
    modifier: Modifier = Modifier,
    content: @Composable ColumnScope.() -> Unit,
) {
    val container = MaterialTheme.colorScheme.surface
    Surface(
        modifier = modifier.fillMaxWidth(),
        shape = AnpContainerDefaults.containerShape(),
        color = container,
        border = AnpContainerDefaults.borderStroke(container),
    ) {
        Column(
            modifier = Modifier.padding(AbastevoSpacing.lg),
            verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.sm),
            content = content,
        )
    }
}

@Composable
internal fun HelpdeskErrorText(text: String, modifier: Modifier = Modifier) {
    Text(
        text = text,
        style = MaterialTheme.typography.bodyMedium,
        color = MaterialTheme.colorScheme.error,
        modifier = modifier,
    )
}

@StringRes
internal fun categoryText(category: HelpdeskCategory): Int = when (category) {
    HelpdeskCategory.APP_ERROR -> R.string.helpdesk_category_app_error
    HelpdeskCategory.MAP -> R.string.helpdesk_category_map
    HelpdeskCategory.PRICES -> R.string.helpdesk_category_prices
    HelpdeskCategory.ACCOUNT -> R.string.helpdesk_category_account
    HelpdeskCategory.PAYMENT -> R.string.helpdesk_category_payment
    HelpdeskCategory.OTHER -> R.string.helpdesk_category_other
}

@StringRes
internal fun statusText(status: HelpdeskStatus): Int = when (status) {
    HelpdeskStatus.WAITING_SUPPORT -> R.string.helpdesk_status_waiting_support
    HelpdeskStatus.WAITING_USER -> R.string.helpdesk_status_waiting_user
    HelpdeskStatus.RESOLVED -> R.string.helpdesk_status_resolved
    HelpdeskStatus.CLOSED -> R.string.helpdesk_status_closed
}

@StringRes
internal fun errorText(error: HelpdeskError): Int = when (error) {
    HelpdeskError.SIGNED_OUT -> R.string.helpdesk_error_signed_out
    HelpdeskError.NOT_FOUND -> R.string.helpdesk_error_not_found
    HelpdeskError.CONFLICT -> R.string.helpdesk_error_conflict
    HelpdeskError.OPEN_LIMIT -> R.string.helpdesk_error_open_limit
    HelpdeskError.TOO_LARGE -> R.string.helpdesk_error_too_large
    HelpdeskError.RATE_LIMITED -> R.string.helpdesk_error_rate_limited
    HelpdeskError.STORAGE_FULL -> R.string.helpdesk_error_storage_full
    HelpdeskError.OFFLINE -> R.string.helpdesk_error_offline
    HelpdeskError.LINK_EXPIRED, HelpdeskError.UNAVAILABLE, HelpdeskError.INVALID -> R.string.helpdesk_error_unavailable
}

@Composable
internal fun problemText(problem: DraftProblem): String = stringResource(
    when (problem) {
        is DraftProblem.Rejected -> when (problem.reason) {
            HelpdeskRefusal.UNREADABLE -> R.string.helpdesk_refused_unreadable
            HelpdeskRefusal.NOT_SUPPORTED -> R.string.helpdesk_refused_not_supported
            HelpdeskRefusal.TOO_LARGE -> R.string.helpdesk_refused_too_large
            HelpdeskRefusal.TOO_LONG -> R.string.helpdesk_refused_too_long
        }
        DraftProblem.FileRefused -> R.string.helpdesk_server_refused
        DraftProblem.StillProcessing -> R.string.helpdesk_still_processing
        DraftProblem.TooManyFiles -> R.string.helpdesk_too_many_files
        DraftProblem.FilesExpired -> R.string.helpdesk_files_expired
        is DraftProblem.Server -> errorText(problem.error)
    },
)

internal fun dateTimeText(millis: Long): String =
    DateFormat.getDateTimeInstance(DateFormat.SHORT, DateFormat.SHORT).format(Date(millis))
