package com.anpfuel.app.community

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Flag
import androidx.compose.material.icons.filled.ThumbDown
import androidx.compose.material.icons.filled.ThumbUp
import androidx.compose.material.icons.filled.Verified
import androidx.compose.material.icons.outlined.Flag
import androidx.compose.material.icons.outlined.Person
import androidx.compose.material.icons.outlined.ThumbDown
import androidx.compose.material.icons.outlined.ThumbUp
import androidx.compose.material.icons.outlined.Verified
import androidx.compose.material3.Card
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import com.anpfuel.app.R
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.forum.ForumReactionToggle
import com.anpfuel.app.ui.forum.formatCompactCount
import com.anpfuel.app.ui.theme.AnpContainerDefaults

/**
 * CS08B — Helpful/unhelpful panel (B-BR-CS01, BUC-CS02, B-BR-C07).
 *
 * Counts render from exact tallies next to forum-style icons; the filled
 * thumb is the owner's choice. Reporting reuses the host dispute flow
 * through [onReport] and confirming through [onConfirm] (this panel never
 * acts by itself). Flag OFF or no prepared target renders nothing (caller
 * keeps surrounding panels intact). Guests see the free-login explanation
 * with [onSignIn]. Single-flight submitting keeps the row, disabled.
 */
@Composable
fun CommunityHelpfulnessPanel(
    state: CommunityHelpfulnessUiState,
    onVote: (choiceWire: String) -> Unit,
    onRemove: () -> Unit,
    onRetry: () -> Unit,
    onReport: () -> Unit,
    onSignIn: () -> Unit,
    modifier: Modifier = Modifier,
    onConfirm: (() -> Unit)? = null,
    confirmed: Boolean = false,
    reported: Boolean = false,
) {
    var last by remember { mutableStateOf<CommunityHelpfulnessUiState.Content?>(null) }
    LaunchedEffect(state) {
        when (state) {
            is CommunityHelpfulnessUiState.Content -> last = state
            is CommunityHelpfulnessUiState.Loading, is CommunityHelpfulnessUiState.Submitting -> Unit
            else -> last = null
        }
    }
    when (state) {
        is CommunityHelpfulnessUiState.Disabled -> Unit
        is CommunityHelpfulnessUiState.Idle -> Unit
        is CommunityHelpfulnessUiState.OwnContribution -> OwnContributionRow(state, modifier)
        is CommunityHelpfulnessUiState.Loading, is CommunityHelpfulnessUiState.Submitting -> {
            // Keep the last tallies in place, disabled, so the card does not jump while voting.
            val shown = last
            if (shown != null) {
                HelpfulnessActionRow(shown, false, onVote, onRemove, onReport, onConfirm, confirmed, reported, modifier)
            } else {
                CircularProgressIndicator(modifier = modifier.padding(16.dp))
            }
        }
        is CommunityHelpfulnessUiState.Guest -> {
            Card(
                modifier = modifier.fillMaxWidth(),
                border = AnpContainerDefaults.borderStroke(MaterialTheme.colorScheme.surfaceContainerHighest),
            ) {
                Column(
                    modifier = Modifier.padding(16.dp),
                    verticalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    Text(
                        text = stringResource(R.string.community_helpful_guest),
                        style = MaterialTheme.typography.titleMedium,
                        modifier = Modifier.semantics { heading() },
                    )
                    Text(
                        text = stringResource(R.string.community_helpful_guest_body),
                        style = MaterialTheme.typography.bodyMedium,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                    Button(onClick = onSignIn, modifier = Modifier.fillMaxWidth()) {
                        Text(text = stringResource(R.string.station_claim_login))
                    }
                }
            }
        }
        is CommunityHelpfulnessUiState.Content ->
            HelpfulnessActionRow(state, true, onVote, onRemove, onReport, onConfirm, confirmed, reported, modifier)
        is CommunityHelpfulnessUiState.Rejected -> {
            Card(
                modifier = modifier.fillMaxWidth(),
                border = AnpContainerDefaults.borderStroke(MaterialTheme.colorScheme.surfaceContainerHighest),
            ) {
                Column(
                    modifier = Modifier.padding(16.dp),
                    verticalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    Text(
                        text = stringResource(R.string.community_helpful_rejected, state.kind.name),
                        style = MaterialTheme.typography.titleMedium,
                        modifier = Modifier.semantics { heading() },
                    )
                    Text(
                        text = state.message,
                        style = MaterialTheme.typography.bodyMedium,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                    Button(onClick = onRetry, modifier = Modifier.fillMaxWidth()) {
                        Text(text = stringResource(R.string.action_retry))
                    }
                }
            }
        }
    }
}

/**
 * One row of icons, as in the forum (B-BR-C07): helpful and not helpful with
 * their counts, confirm and report. Tapping the chosen thumb again removes the
 * vote; the filled icon is the user's choice, so no choice text is shown.
 */
@Composable
private fun HelpfulnessActionRow(
    state: CommunityHelpfulnessUiState.Content,
    enabled: Boolean,
    onVote: (choiceWire: String) -> Unit,
    onRemove: () -> Unit,
    onReport: () -> Unit,
    onConfirm: (() -> Unit)?,
    confirmed: Boolean,
    reported: Boolean,
    modifier: Modifier,
) {
    val on = stringResource(R.string.forum_reaction_on)
    val off = stringResource(R.string.forum_reaction_off)
    val chosen = MaterialTheme.colorScheme.onSurface
    val idle = MaterialTheme.colorScheme.onSurfaceVariant
    fun toggle(tapped: String) = helpfulnessToggle(state.myChoice, tapped)?.let(onVote) ?: onRemove()
    Column(modifier = modifier.fillMaxWidth()) {
        HorizontalDivider(color = MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.5f))
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(top = 4.dp)
                .testTag("community-helpfulness-row"),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            val helpful = state.myChoice == HELPFUL
            val notHelpful = state.myChoice == NOT_HELPFUL
            ForumReactionToggle(
                active = helpful,
                count = state.helpful,
                activeIcon = Icons.Filled.ThumbUp,
                inactiveIcon = Icons.Outlined.ThumbUp,
                activeColor = chosen,
                label = stringResource(R.string.community_helpful_helpful),
                stateLabel = if (helpful) on else off,
                onToggle = { toggle(HELPFUL) },
                enabled = enabled,
            )
            ForumReactionToggle(
                active = notHelpful,
                count = state.notHelpful,
                activeIcon = Icons.Filled.ThumbDown,
                inactiveIcon = Icons.Outlined.ThumbDown,
                activeColor = chosen,
                label = stringResource(R.string.community_helpful_not_helpful),
                stateLabel = if (notHelpful) on else off,
                onToggle = { toggle(NOT_HELPFUL) },
                enabled = enabled,
            )
            if (onConfirm != null) {
                IconButton(onClick = onConfirm, enabled = enabled && !confirmed, modifier = Modifier.size(40.dp)) {
                    Icon(
                        imageVector = if (confirmed) Icons.Filled.Verified else Icons.Outlined.Verified,
                        contentDescription = stringResource(R.string.community_confirm_price),
                        tint = if (confirmed) MaterialTheme.colorScheme.primary else idle,
                        modifier = Modifier.size(19.dp),
                    )
                }
            }
            Spacer(Modifier.weight(1f))
            IconButton(onClick = onReport, enabled = enabled && !reported, modifier = Modifier.size(40.dp)) {
                Icon(
                    imageVector = if (reported) Icons.Filled.Flag else Icons.Outlined.Flag,
                    contentDescription = stringResource(R.string.community_helpful_report),
                    tint = if (reported) MaterialTheme.colorScheme.error else idle,
                    modifier = Modifier.size(19.dp),
                )
            }
        }
        if (state.underReview) {
            Text(
                text = stringResource(R.string.community_helpful_under_review),
                style = MaterialTheme.typography.bodySmall,
                color = idle,
            )
        }
    }
}

/**
 * The author's view of the same row (B-BR-C07): the counts others gave, read
 * only, and the ownership label where the report action would be.
 */
@Composable
private fun OwnContributionRow(state: CommunityHelpfulnessUiState.OwnContribution, modifier: Modifier) {
    val idle = MaterialTheme.colorScheme.onSurfaceVariant
    Column(modifier = modifier.fillMaxWidth()) {
        HorizontalDivider(color = MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.5f))
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(top = 4.dp)
                .heightIn(min = 40.dp)
                .testTag("community-own-row"),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            val helpful = state.helpful
            val notHelpful = state.notHelpful
            if (helpful != null && notHelpful != null) {
                val counts = stringResource(R.string.community_helpful_counts, helpful, notHelpful)
                Row(
                    modifier = Modifier
                        .clearAndSetSemantics { contentDescription = counts }
                        .padding(horizontal = 8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    ReadOnlyCount(Icons.Outlined.ThumbUp, helpful, idle)
                    Spacer(Modifier.width(10.dp))
                    ReadOnlyCount(Icons.Outlined.ThumbDown, notHelpful, idle)
                }
            }
            Spacer(Modifier.weight(1f))
            Row(
                modifier = Modifier.padding(horizontal = 8.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                Icon(Icons.Outlined.Person, contentDescription = null, tint = idle, modifier = Modifier.size(17.dp))
                Text(
                    text = stringResource(R.string.community_own_contribution),
                    style = MaterialTheme.typography.labelMedium,
                    color = idle,
                )
            }
        }
    }
}

@Composable
private fun ReadOnlyCount(icon: ImageVector, count: Long, tint: Color) {
    Icon(icon, contentDescription = null, tint = tint, modifier = Modifier.size(19.dp))
    if (count > 0) {
        Text(text = formatCompactCount(count), style = MaterialTheme.typography.labelMedium, color = tint)
    }
}

internal const val HELPFUL = "HELPFUL"
internal const val NOT_HELPFUL = "NOT_HELPFUL"

/** The vote a tap sends: the tapped choice, or null to remove the vote when it was already chosen. */
internal fun helpfulnessToggle(myChoice: String?, tapped: String): String? = tapped.takeUnless { it == myChoice }
