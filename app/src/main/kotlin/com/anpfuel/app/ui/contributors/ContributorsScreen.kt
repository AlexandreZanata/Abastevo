package com.anpfuel.app.ui.contributors

import android.content.ActivityNotFoundException
import android.content.Intent
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.OpenInNew
import androidx.compose.material.icons.filled.Check
import androidx.compose.material.icons.filled.Close
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ColorFilter
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.core.net.toUri
import androidx.hilt.navigation.compose.hiltViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.anpfuel.app.R
import com.anpfuel.app.ui.components.SkeletonCard
import com.anpfuel.app.ui.components.SkeletonGroup
import com.anpfuel.app.ui.components.SkeletonLine
import com.anpfuel.app.ui.designsystem.AssistChip
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.OutlinedButton
import com.anpfuel.app.ui.theme.LocalAnpDarkTheme
import com.anpfuel.domain.contributor.Contributor
import com.anpfuel.domain.contributor.ContributorLinkHosts
import com.anpfuel.domain.contributor.GitHubContributorStat
import java.text.NumberFormat
import java.util.Locale

private const val CREATOR_GITHUB_LOGIN = "alexandrezanata"
private const val CREATOR_DISPLAY_NAME = "AlexandreZanata"
private const val CREATOR_GITHUB_URL = "https://github.com/AlexandreZanata"
private const val CREATOR_AVATAR_URL = "https://avatars.githubusercontent.com/u/163176324?v=4"
private val SAFE_GITHUB_LOGIN = Regex("^[A-Za-z0-9](?:[A-Za-z0-9-]{0,37}[A-Za-z0-9])?$")

private fun githubAvatarUrlForLogin(login: String?): String? {
    val clean = login?.trim() ?: return null
    if (!SAFE_GITHUB_LOGIN.matches(clean)) return null
    return "https://avatars.githubusercontent.com/$clean?size=160"
}

const val CONTRIBUTORS_CLAIM_ENTRY_TAG = "contributors-claim-entry"

/**
 * B-BR-CTB public project contributors sheet/screen (CTB-09/10) plus
 * repository commit statistics from `GET /v1/contributors/stats`.
 *
 * Anonymous reads only. External links are validated against `https` and the
 * CTB-08 host allowlist before launching `ACTION_VIEW`.
 */
@Composable
fun ContributorsScreen(
    onNavigateBack: () -> Unit,
    onClaimClick: () -> Unit,
    modifier: Modifier = Modifier,
    viewModel: ContributorsViewModel = hiltViewModel(),
    onOpenLink: (String) -> Unit = defaultOpenLink(),
) {
    val state by viewModel.uiState.collectAsStateWithLifecycle()
    LaunchedEffect(viewModel) { viewModel.refresh() }
    ContributorsContent(
        state = state,
        onNavigateBack = onNavigateBack,
        onClaimClick = onClaimClick,
        onRetry = viewModel::refresh,
        onLoadMore = viewModel::loadMore,
        onOpenLink = onOpenLink,
        modifier = modifier,
    )
}

@Composable
private fun defaultOpenLink(): (String) -> Unit {
    val context = LocalContext.current
    return { url ->
        if (ContributorLinkHosts.isAllowedUrl(url)) {
            try {
                context.startActivity(Intent(Intent.ACTION_VIEW, url.toUri()))
            } catch (_: ActivityNotFoundException) {
                // No browser installed: stay inert instead of crashing.
            }
        }
    }
}

@Composable
fun ContributorsContent(
    state: ContributorsUiState,
    onNavigateBack: () -> Unit,
    onClaimClick: () -> Unit,
    onRetry: () -> Unit,
    onLoadMore: () -> Unit,
    onOpenLink: (String) -> Unit,
    modifier: Modifier = Modifier,
) {
    val isDark = LocalAnpDarkTheme.current
    val locale = LocalConfiguration.current.locales[0] ?: Locale.getDefault()
    val dividerColor = MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.5f)
    val sheetBg = MaterialTheme.colorScheme.surface

    val statsList = state.stats?.contributors.orEmpty()
    val statsByLogin = statsList.associateBy { it.login.lowercase() }
    val creatorStat = statsByLogin[CREATOR_GITHUB_LOGIN]
    val otherStats = statsList.filterNot { it.login.lowercase() == CREATOR_GITHUB_LOGIN }
    val shownStatLogins = (listOf(CREATOR_GITHUB_LOGIN) + otherStats.map { it.login.lowercase() }).toSet()

    // Keep linked profiles visible if they are not already matched to a GitHub stats row;
    // when a profile shares the same github_login as a stats row, attach its roles/links there.
    val profilesByLogin = state.items
        .filter { !it.githubLogin.isNullOrBlank() }
        .associateBy { it.githubLogin!!.lowercase() }
    val unmatchedProfiles = state.items.filter { item ->
        val login = item.githubLogin?.lowercase()
        login.isNullOrBlank() || login !in shownStatLogins
    }

    Column(
        modifier = modifier
            .fillMaxSize()
            .background(ContributorsHeroBgStart),
    ) {
        ContributorsHeroHeader(onClose = onNavigateBack)

        Surface(
            modifier = Modifier
                .fillMaxWidth()
                .weight(1f),
            shape = RoundedCornerShape(topStart = 24.dp, topEnd = 24.dp),
            color = sheetBg,
        ) {
            when {
                state.loading -> SkeletonGroup(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(horizontal = 20.dp, vertical = 20.dp),
                ) {
                    SkeletonLine(width = 200.dp, height = 22.dp)
                    SkeletonCard(height = 72.dp)
                    SkeletonCard(height = 72.dp)
                }

                state.notice != null -> ContributorsNotice(
                    notice = state.notice,
                    onRetry = onRetry,
                    modifier = Modifier.fillMaxSize(),
                )

                else -> LazyColumn(
                    modifier = Modifier.fillMaxSize(),
                    contentPadding = PaddingValues(horizontal = 20.dp, vertical = 20.dp),
                ) {
                    item(key = "section-title") {
                        Column(
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(bottom = 12.dp),
                            verticalArrangement = Arrangement.spacedBy(4.dp),
                        ) {
                            Text(
                                text = stringResource(R.string.contributors_screen_title),
                                style = MaterialTheme.typography.titleLarge.copy(
                                    fontSize = 21.sp,
                                    fontWeight = FontWeight.ExtraBold,
                                ),
                                color = MaterialTheme.colorScheme.onSurface,
                                modifier = Modifier.semantics { heading() },
                            )
                            val totalCommits = state.stats?.totalCommits ?: 0
                            if (totalCommits > 0) {
                                val nf = NumberFormat.getIntegerInstance(locale)
                                Text(
                                    text = stringResource(
                                        R.string.contributors_total_commits,
                                        nf.format(totalCommits),
                                    ),
                                    style = MaterialTheme.typography.bodySmall,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                                )
                            }
                        }
                    }

                    // Pinned creator & maintainer entry requested by the project owner.
                    item(key = "creator-alexandrezanata") {
                        val creatorProfile = profilesByLogin[CREATOR_GITHUB_LOGIN]
                        GitHubContributorRow(
                            displayName = creatorProfile?.displayName ?: (creatorStat?.displayName ?: CREATOR_DISPLAY_NAME),
                            roleLabel = stringResource(R.string.contributors_creator_role),
                            avatarUrl = creatorStat?.avatarUrl ?: CREATOR_AVATAR_URL,
                            githubUrl = creatorStat?.githubUrl ?: CREATOR_GITHUB_URL,
                            stat = creatorStat,
                            locale = locale,
                            isDark = isDark,
                            onOpenLink = onOpenLink,
                        )
                        HorizontalDivider(color = dividerColor)
                    }

                    // Other GitHub contributors from live backend statistics (e.g. claude, codex).
                    items(otherStats, key = { "gh:${it.login}" }) { stat ->
                        val profile = profilesByLogin[stat.login.lowercase()]
                        val roleLabel = profile?.roles?.firstOrNull()
                            ?: stringResource(R.string.contributors_stats_role_github)
                        GitHubContributorRow(
                            displayName = profile?.displayName ?: stat.displayName,
                            roleLabel = roleLabel,
                            avatarUrl = stat.avatarUrl ?: githubAvatarUrlForLogin(stat.displayName),
                            githubUrl = stat.githubUrl,
                            stat = stat,
                            locale = locale,
                            isDark = isDark,
                            onOpenLink = onOpenLink,
                        )
                        HorizontalDivider(color = dividerColor)
                    }

                    // Approved community contributor profiles not already shown above.
                    itemsIndexed(unmatchedProfiles, key = { index, _ -> "contributor:$index" }) { _, item ->
                        CommunityContributorRow(item = item, onOpenLink = onOpenLink, isDark = isDark)
                        HorizontalDivider(color = dividerColor)
                    }

                    if (state.hasMore) {
                        item(key = "more") {
                            OutlinedButton(
                                onClick = onLoadMore,
                                enabled = !state.loadingMore,
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .padding(top = 16.dp),
                            ) {
                                Text(stringResource(R.string.contributors_load_more))
                            }
                        }
                    }

                    item(key = "claim-entry") {
                        OutlinedButton(
                            onClick = onClaimClick,
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(top = 20.dp)
                                .testTag(CONTRIBUTORS_CLAIM_ENTRY_TAG),
                        ) {
                            Text(stringResource(R.string.claim_entry_button))
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun ContributorsHeroHeader(onClose: () -> Unit) {
    Box(
        modifier = Modifier
            .fillMaxWidth()
            .contributorsHeroBackground()
            .statusBarsPadding()
            .padding(start = 20.dp, end = 14.dp, top = 10.dp, bottom = 22.dp),
    ) {
        // Subtle drag handle pill matching the reference modal header.
        Box(
            modifier = Modifier
                .align(Alignment.TopCenter)
                .width(38.dp)
                .height(4.dp)
                .clip(CircleShape)
                .background(Color.White.copy(alpha = 0.65f)),
        )

        IconButton(
            onClick = onClose,
            modifier = Modifier
                .align(Alignment.TopEnd)
                .size(36.dp)
                .clip(CircleShape)
                .background(Color.White.copy(alpha = 0.16f)),
        ) {
            Icon(
                imageVector = Icons.Default.Close,
                contentDescription = stringResource(R.string.feed_close),
                tint = Color.White,
                modifier = Modifier.size(18.dp),
            )
        }

        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(top = 36.dp, end = 6.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Column(modifier = Modifier.weight(1f)) {
                Text(
                    text = stringResource(R.string.contributors_hero_line1),
                    style = MaterialTheme.typography.headlineMedium.copy(
                        fontSize = 26.sp,
                        lineHeight = 30.sp,
                        fontWeight = FontWeight.ExtraBold,
                    ),
                    color = Color.White,
                )
                Text(
                    text = stringResource(R.string.contributors_hero_line2),
                    style = MaterialTheme.typography.headlineMedium.copy(
                        fontSize = 26.sp,
                        lineHeight = 30.sp,
                        fontWeight = FontWeight.ExtraBold,
                    ),
                    color = ContributorsHeroAccent,
                )
            }
            Image(
                painter = painterResource(R.drawable.ic_contributors_group_3d),
                contentDescription = null,
                contentScale = ContentScale.Fit,
                modifier = Modifier
                    .width(114.dp)
                    .height(80.dp),
            )
        }
    }
}

@Composable
private fun GitHubContributorRow(
    displayName: String,
    roleLabel: String,
    avatarUrl: String?,
    githubUrl: String,
    stat: GitHubContributorStat?,
    locale: Locale,
    isDark: Boolean,
    onOpenLink: (String) -> Unit,
) {
    val barColor = if (isDark) ContributorsHeroAccent else Color(0xFF0E7A43)
    val barTrack = if (isDark) Color(0xFF23302A) else Color(0xFFE5EAE7)
    val pillBg = if (isDark) Color(0xFF262A28) else Color(0xFFF1F2F0)
    val pillFg = MaterialTheme.colorScheme.onSurface
    val openCd = stringResource(R.string.contributors_github_open, displayName)

    Row(
        modifier = Modifier
            .fillMaxWidth()
            .padding(vertical = 14.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(14.dp),
    ) {
        GitHubAvatarCircle(
            displayName = displayName,
            avatarUrl = avatarUrl,
            size = 50.dp,
        )
        Column(
            modifier = Modifier.weight(1f),
            verticalArrangement = Arrangement.spacedBy(3.dp),
        ) {
            Text(
                text = displayName,
                style = MaterialTheme.typography.titleMedium.copy(
                    fontWeight = FontWeight.Bold,
                ),
                color = MaterialTheme.colorScheme.onSurface,
            )
            Text(
                text = roleLabel,
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
            if (stat != null) {
                val intFmt = NumberFormat.getIntegerInstance(locale)
                val pctFmt = NumberFormat.getNumberInstance(locale).apply {
                    minimumFractionDigits = 1
                    maximumFractionDigits = 1
                }
                Text(
                    text = stringResource(
                        R.string.contributors_commits_share,
                        intFmt.format(stat.commits),
                        pctFmt.format(stat.percentage),
                    ),
                    style = MaterialTheme.typography.labelSmall.copy(fontWeight = FontWeight.SemiBold),
                    color = barColor,
                )
                LinearProgressIndicator(
                    progress = { (stat.percentage / 100.0).toFloat().coerceIn(0f, 1f) },
                    modifier = Modifier
                        .fillMaxWidth()
                        .height(5.dp)
                        .clip(CircleShape),
                    color = barColor,
                    trackColor = barTrack,
                    strokeCap = StrokeCap.Round,
                    gapSize = 0.dp,
                    drawStopIndicator = {},
                )
            }
        }
        Surface(
            shape = CircleShape,
            color = pillBg,
            modifier = Modifier
                .heightIn(min = 38.dp)
                .clip(CircleShape)
                .clickable(role = Role.Button) { onOpenLink(githubUrl) }
                .semantics { contentDescription = openCd },
        ) {
            Row(
                modifier = Modifier.padding(horizontal = 12.dp, vertical = 8.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                Image(
                    painter = painterResource(R.drawable.ic_github_mark),
                    contentDescription = null,
                    colorFilter = ColorFilter.tint(pillFg),
                    modifier = Modifier.size(18.dp),
                )
                Icon(
                    imageVector = Icons.AutoMirrored.Filled.OpenInNew,
                    contentDescription = null,
                    tint = pillFg,
                    modifier = Modifier.size(15.dp),
                )
            }
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun CommunityContributorRow(
    item: Contributor,
    onOpenLink: (String) -> Unit,
    isDark: Boolean,
) {
    val pillBg = if (isDark) Color(0xFF262A28) else Color(0xFFF1F2F0)
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .padding(vertical = 14.dp),
        verticalAlignment = Alignment.Top,
        horizontalArrangement = Arrangement.spacedBy(14.dp),
    ) {
        GitHubAvatarCircle(
            displayName = item.displayName,
            avatarUrl = githubAvatarUrlForLogin(item.githubLogin),
            size = 50.dp,
        )
        Column(
            modifier = Modifier.weight(1f),
            verticalArrangement = Arrangement.spacedBy(4.dp),
        ) {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                Text(
                    text = item.displayName,
                    style = MaterialTheme.typography.titleMedium.copy(fontWeight = FontWeight.Bold),
                    color = MaterialTheme.colorScheme.onSurface,
                )
                if (item.githubLogin != null) {
                    Icon(
                        imageVector = Icons.Default.Check,
                        contentDescription = stringResource(R.string.contributors_verified_badge),
                        tint = if (isDark) ContributorsHeroAccent else Color(0xFF0E7A43),
                        modifier = Modifier.size(16.dp),
                    )
                }
            }
            if (item.contributorSince.isNotEmpty()) {
                Text(
                    text = stringResource(R.string.contributors_since, item.contributorSince),
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
            if (item.roles.isNotEmpty()) {
                FlowRow(
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    verticalArrangement = Arrangement.spacedBy(4.dp),
                ) {
                    item.roles.forEach { role ->
                        Surface(shape = CircleShape, color = pillBg) {
                            Text(
                                text = role,
                                style = MaterialTheme.typography.labelSmall,
                                color = MaterialTheme.colorScheme.onSurface,
                                modifier = Modifier.padding(horizontal = 10.dp, vertical = 4.dp),
                            )
                        }
                    }
                }
            }
            if (item.links.isNotEmpty()) {
                FlowRow(
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    verticalArrangement = Arrangement.spacedBy(4.dp),
                ) {
                    item.links.forEach { link ->
                        AssistChip(
                            onClick = { onOpenLink(link.url) },
                            label = { Text(link.handle) },
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun ContributorsNotice(
    notice: ContributorsNotice,
    onRetry: () -> Unit,
    modifier: Modifier = Modifier,
) {
    Column(
        modifier = modifier.padding(24.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp, Alignment.CenterVertically),
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        Text(
            text = stringResource(
                when (notice) {
                    ContributorsNotice.OFFLINE -> R.string.contributors_offline
                    ContributorsNotice.DENIED -> R.string.contributors_denied
                    ContributorsNotice.ERROR -> R.string.contributors_error
                },
            ),
            style = MaterialTheme.typography.bodyLarge,
            color = MaterialTheme.colorScheme.onSurface,
        )
        Button(onClick = onRetry) {
            Text(stringResource(R.string.contributors_retry))
        }
    }
}
