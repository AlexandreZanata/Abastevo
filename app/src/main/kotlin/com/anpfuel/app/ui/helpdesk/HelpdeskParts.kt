package com.anpfuel.app.ui.helpdesk

import android.text.format.DateFormat
import android.text.format.Formatter
import androidx.annotation.StringRes
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.BugReport
import androidx.compose.material.icons.outlined.CreditCard
import androidx.compose.material.icons.outlined.HelpOutline
import androidx.compose.material.icons.outlined.LocalGasStation
import androidx.compose.material.icons.outlined.Map
import androidx.compose.material.icons.outlined.Person
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextFieldColors
import androidx.compose.runtime.Composable
import androidx.compose.runtime.ReadOnlyComposable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.LayoutDirection
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.anpfuel.app.R
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.theme.AbastevoSpacing
import com.anpfuel.app.ui.theme.LocalAbastevoActionColors
import com.anpfuel.domain.helpdesk.HelpdeskAuthor
import com.anpfuel.domain.helpdesk.HelpdeskCategory
import com.anpfuel.domain.helpdesk.HelpdeskError
import com.anpfuel.domain.helpdesk.HelpdeskFileKind
import com.anpfuel.domain.helpdesk.HelpdeskFileState
import com.anpfuel.domain.helpdesk.HelpdeskMessage
import com.anpfuel.domain.helpdesk.HelpdeskRefusal
import com.anpfuel.domain.helpdesk.HelpdeskReportSummary
import com.anpfuel.domain.helpdesk.HelpdeskStatus
import java.text.SimpleDateFormat
import java.util.Calendar
import java.util.Date
import java.util.Locale

/** The public address of the helpdesk on a computer. */
const val HELPDESK_COMPUTER_ADDRESS = "abastevo.com.br/chamados"

object HelpdeskTargets {
    /** The draft of a report that does not exist yet; replies use the report identifier. */
    const val NEW = "new"
}

/** From this text size on, what shares a line at the normal size gets a line of its own. */
private const val LARGE_TEXT = 1.3f

@Composable
@ReadOnlyComposable
internal fun largeText(): Boolean = LocalDensity.current.fontScale > LARGE_TEXT

/** The title of a top bar, on one line also with large text. */
@Composable
internal fun HelpdeskBarTitle(text: String) {
    Text(text, maxLines = 1, overflow = TextOverflow.Ellipsis)
}

/** The white outlined container of the helpdesk screens. Black and white only, never a gray fill. */
@Composable
internal fun HelpdeskCard(
    modifier: Modifier = Modifier,
    content: @Composable ColumnScope.() -> Unit,
) {
    Surface(
        modifier = modifier.fillMaxWidth(),
        shape = RoundedCornerShape(16.dp),
        color = MaterialTheme.colorScheme.surface,
        border = BorderStroke(1.dp, MaterialTheme.colorScheme.outline),
    ) {
        Column(
            modifier = Modifier.padding(horizontal = AbastevoSpacing.lg, vertical = AbastevoSpacing.md),
            verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.sm),
            content = content,
        )
    }
}

/** The filled action; while it cannot be used it is an outline, not a gray block. */
@Composable
internal fun HelpdeskPrimaryButton(
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
    content: @Composable () -> Unit,
) {
    val action = LocalAbastevoActionColors.current
    Button(
        onClick = onClick,
        modifier = modifier,
        enabled = enabled,
        colors = ButtonDefaults.buttonColors(
            containerColor = action.container,
            contentColor = action.content,
            disabledContainerColor = MaterialTheme.colorScheme.surface,
            disabledContentColor = MaterialTheme.colorScheme.onSurfaceVariant,
        ),
        border = if (enabled) null else BorderStroke(1.5.dp, MaterialTheme.colorScheme.outline),
    ) { content() }
}

/** Text fields are white boxes on the screen. */
@Composable
internal fun helpdeskFieldColors(): TextFieldColors {
    val surface = MaterialTheme.colorScheme.surface
    return OutlinedTextFieldDefaults.colors(
        focusedContainerColor = surface,
        unfocusedContainerColor = surface,
        disabledContainerColor = surface,
        errorContainerColor = surface,
    )
}

/** The solid mark of an answer that was not read. */
@Composable
internal fun HelpdeskPill(text: String, modifier: Modifier = Modifier) {
    Surface(modifier = modifier, shape = CircleShape, color = MaterialTheme.colorScheme.primary) {
        Text(
            text,
            modifier = Modifier.padding(horizontal = 8.dp, vertical = 2.dp),
            style = MaterialTheme.typography.labelSmall,
            color = MaterialTheme.colorScheme.onPrimary,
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

/** A numbered step of the Protocolo view; the line joins it to the next one. */
@Composable
internal fun HelpdeskNumberedStep(
    number: Int,
    title: String,
    last: Boolean = false,
    content: @Composable ColumnScope.() -> Unit,
) {
    val ink = MaterialTheme.colorScheme.primary
    val mark = markSize(28)
    Row(
        Modifier.fillMaxWidth().drawBehind {
            if (!last) {
                val middle = mark.toPx() / 2
                val x = if (layoutDirection == LayoutDirection.Ltr) middle else size.width - middle
                drawLine(ink, Offset(x, mark.toPx()), Offset(x, size.height), 2.dp.toPx())
            }
        },
        horizontalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        Box(Modifier.size(mark).clip(CircleShape).background(ink), contentAlignment = Alignment.Center) {
            Text("$number", style = MaterialTheme.typography.titleSmall, color = MaterialTheme.colorScheme.onPrimary)
        }
        Column(
            modifier = Modifier.weight(1f).padding(bottom = if (last) 0.dp else AbastevoSpacing.md),
            verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.sm),
        ) {
            Text(title, style = MaterialTheme.typography.titleMedium, modifier = Modifier.padding(top = 2.dp))
            content()
        }
    }
}

/** A circle that holds a digit: [normal] dp, and as much larger as the text is. */
@Composable
@ReadOnlyComposable
private fun markSize(normal: Int): Dp = with(LocalDensity.current) { maxOf(normal.dp, normal.sp.toDp()) }

/** Under review, answered, and the end of a report (B-BR-HELP-06). */
internal fun protocolStep(status: HelpdeskStatus): Int = when (status) {
    HelpdeskStatus.WAITING_SUPPORT -> 0
    HelpdeskStatus.WAITING_USER -> 1
    HelpdeskStatus.RESOLVED, HelpdeskStatus.CLOSED -> 2
}

/** The names of the three steps; the last one says which end it was. */
internal fun protocolStepTexts(status: HelpdeskStatus): List<Int> = listOf(
    R.string.helpdesk_step_review,
    R.string.helpdesk_step_answered,
    if (status == HelpdeskStatus.CLOSED) R.string.helpdesk_status_closed else R.string.helpdesk_status_resolved,
)

/**
 * The step bar of a protocol; with [dots] each step also has its mark. A screen reader hears only the
 * step reached, and nothing when [spoken] is false because the status is already written beside it.
 */
@Composable
internal fun HelpdeskStepBar(
    status: HelpdeskStatus,
    modifier: Modifier = Modifier,
    dots: Boolean = false,
    spoken: Boolean = true,
) {
    val ink = MaterialTheme.colorScheme.primary
    val paper = MaterialTheme.colorScheme.surface
    val outline = MaterialTheme.colorScheme.outline
    val current = protocolStep(status)
    val names = protocolStepTexts(status)
    val reachedStep = stringResource(
        R.string.helpdesk_step_progress,
        current + 1,
        names.size,
        stringResource(names[current]),
    )
    val mark = markSize(24)
    // With large text a name does not fit in a third of the line and would break inside a word.
    val large = largeText()
    Column(modifier.fillMaxWidth().clearAndSetSemantics { if (spoken) contentDescription = reachedStep }) {
        Row(horizontalArrangement = Arrangement.spacedBy(AbastevoSpacing.xs)) {
            names.forEachIndexed { index, name ->
                val reached = index <= current
                Column(Modifier.weight(1f), horizontalAlignment = Alignment.CenterHorizontally) {
                    if (dots) {
                        Box(
                            Modifier.padding(bottom = 4.dp).size(mark).clip(CircleShape)
                                .background(if (reached) ink else paper)
                                .border(1.5.dp, ink, CircleShape),
                            contentAlignment = Alignment.Center,
                        ) {
                            Text(
                                if (index < current) "✓" else "${index + 1}",
                                style = MaterialTheme.typography.labelMedium,
                                color = if (reached) MaterialTheme.colorScheme.onPrimary else ink,
                            )
                        }
                    }
                    Box(
                        Modifier.fillMaxWidth().padding(bottom = 2.dp).height(6.dp).clip(CircleShape)
                            .background(if (reached) ink else paper)
                            .border(1.dp, if (reached) ink else outline, CircleShape),
                    )
                    if (!large) {
                        Text(
                            stringResource(name),
                            style = MaterialTheme.typography.labelSmall,
                            fontWeight = if (index == current) FontWeight.ExtraBold else FontWeight.Medium,
                            color = if (reached) {
                                MaterialTheme.colorScheme.onSurface
                            } else {
                                MaterialTheme.colorScheme.onSurfaceVariant
                            },
                            textAlign = TextAlign.Center,
                        )
                    }
                }
            }
        }
        // Then the step reached is written alone, on the whole line.
        if (large) {
            Text(
                reachedStep,
                modifier = Modifier.fillMaxWidth(),
                style = MaterialTheme.typography.labelSmall,
                fontWeight = FontWeight.ExtraBold,
                textAlign = TextAlign.Center,
            )
        }
    }
}

/** The line of an inbox row; [author] is null when the server does not say who wrote it. */
internal data class InboxPreview(val author: HelpdeskAuthor?, val line: String)

/** Null when there is nothing to show: an older server, or a message without text. */
internal fun inboxPreview(report: HelpdeskReportSummary): InboxPreview? =
    report.lastMessagePreview?.replace('\n', ' ')?.trim()?.takeIf(String::isNotEmpty)
        ?.let { InboxPreview(report.lastMessageAuthor, it) }

@Composable
internal fun inboxPreviewText(preview: InboxPreview): String = when (preview.author) {
    HelpdeskAuthor.OWNER -> stringResource(R.string.helpdesk_preview_you, preview.line)
    HelpdeskAuthor.SUPPORT -> stringResource(R.string.helpdesk_preview_support, preview.line)
    null -> preview.line
}

/** One entry of a conversation: a message, or the mark that opens its day. */
internal sealed interface ThreadRow {
    data class Message(val message: HelpdeskMessage) : ThreadRow

    data class Day(val atMillis: Long) : ThreadRow
}

/** Newest first, for a list that starts at the bottom: a day mark follows the first message of its day. */
internal fun conversationRows(messages: List<HelpdeskMessage>): List<ThreadRow> = buildList {
    for (index in messages.indices.reversed()) {
        val message = messages[index]
        add(ThreadRow.Message(message))
        val before = messages.getOrNull(index - 1)
        if (before == null || !sameDay(before.createdAtMillis, message.createdAtMillis)) {
            add(ThreadRow.Day(message.createdAtMillis))
        }
    }
}

internal fun sameDay(first: Long, second: Long): Boolean {
    val calendar = Calendar.getInstance()
    fun day(millis: Long): Pair<Int, Int> {
        calendar.timeInMillis = millis
        return calendar.get(Calendar.YEAR) to calendar.get(Calendar.DAY_OF_YEAR)
    }
    return day(first) == day(second)
}

private fun sameYear(first: Long, second: Long): Boolean {
    val calendar = Calendar.getInstance()
    calendar.timeInMillis = first
    val year = calendar.get(Calendar.YEAR)
    calendar.timeInMillis = second
    return calendar.get(Calendar.YEAR) == year
}

/** The language chosen in the app, which dates follow as the texts do. */
@Composable
@ReadOnlyComposable
internal fun currentLocale(): Locale = LocalConfiguration.current.locales[0]

private fun patterned(millis: Long, skeleton: String, locale: Locale): String =
    SimpleDateFormat(DateFormat.getBestDateTimePattern(locale, skeleton), locale).format(Date(millis))

/** The hour of a message. */
internal fun clockText(millis: Long, locale: Locale): String =
    java.text.DateFormat.getTimeInstance(java.text.DateFormat.SHORT, locale).format(Date(millis))

/** The date an inbox row writes, in figures so that it leaves the line to the subject; null for today. */
internal fun inboxDateSkeleton(millis: Long, now: Long): String? = when {
    sameDay(millis, now) -> null
    sameYear(millis, now) -> "ddMM"
    else -> "ddMMyy"
}

/** The hour for today, the day before that. */
internal fun inboxTimeText(millis: Long, locale: Locale, now: Long = System.currentTimeMillis()): String =
    inboxDateSkeleton(millis, now)?.let { patterned(millis, it, locale) } ?: clockText(millis, locale)

/** Day and hour of a protocol entry. */
internal fun stampText(millis: Long, locale: Locale, now: Long = System.currentTimeMillis()): String =
    patterned(millis, if (sameYear(millis, now)) "ddMMHm" else "ddMMyyHm", locale)

/** The mark above the messages of one day. */
@Composable
internal fun dayText(millis: Long): String {
    val now = System.currentTimeMillis()
    return when {
        sameDay(millis, now) -> stringResource(R.string.helpdesk_today)
        sameYear(millis, now) -> patterned(millis, "dMMMM", currentLocale())
        else -> patterned(millis, "dMMMMy", currentLocale())
    }
}

/** Minutes and seconds of a recording. */
internal fun durationText(millis: Long): String {
    val seconds = millis / 1_000
    return "%d:%02d".format(seconds / 60, seconds % 60)
}

@Composable
internal fun sizeText(bytes: Long): String = Formatter.formatShortFileSize(LocalContext.current, bytes)

internal fun categoryIcon(category: HelpdeskCategory): ImageVector = when (category) {
    HelpdeskCategory.APP_ERROR -> Icons.Outlined.BugReport
    HelpdeskCategory.MAP -> Icons.Outlined.Map
    HelpdeskCategory.PRICES -> Icons.Outlined.LocalGasStation
    HelpdeskCategory.ACCOUNT -> Icons.Outlined.Person
    HelpdeskCategory.PAYMENT -> Icons.Outlined.CreditCard
    HelpdeskCategory.OTHER -> Icons.Outlined.HelpOutline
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

internal fun kindText(kind: HelpdeskFileKind): Int =
    if (kind == HelpdeskFileKind.PICTURE) R.string.helpdesk_picture else R.string.helpdesk_video

/** What a file that cannot be opened says, or null for one that can. */
internal fun fileStateText(state: HelpdeskFileState): Int? = when (state) {
    HelpdeskFileState.READY -> null
    HelpdeskFileState.RESERVED, HelpdeskFileState.UPLOADED -> R.string.helpdesk_file_processing
    HelpdeskFileState.REFUSED -> R.string.helpdesk_file_refused
    HelpdeskFileState.REMOVED -> R.string.helpdesk_file_removed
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
    HelpdeskError.OFFLINE -> R.string.helpdesk_error_offline_read
    HelpdeskError.LINK_EXPIRED, HelpdeskError.UNAVAILABLE, HelpdeskError.INVALID -> R.string.helpdesk_error_unavailable
}

@Composable
internal fun problemText(problem: DraftProblem): String = stringResource(problemTextId(problem))

@StringRes
internal fun problemTextId(problem: DraftProblem): Int = when (problem) {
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
    // Only a send has something written to reassure about.
    is DraftProblem.Server ->
        if (problem.error == HelpdeskError.OFFLINE) R.string.helpdesk_error_offline else errorText(problem.error)
}
