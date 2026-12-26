package com.anpfuel.app.ui.header

import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.KeyboardArrowDown
import androidx.compose.material.icons.filled.LocationOn
import androidx.compose.material.icons.outlined.CalendarMonth
import androidx.compose.material.icons.outlined.Notifications
import androidx.compose.material.icons.outlined.Person
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.IconButtonDefaults
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.onClick
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.rememberTextMeasurer
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.anpfuel.app.R
import com.anpfuel.app.ui.coins.countText
import com.anpfuel.app.mapper.SurveyWeekFormatter
import com.anpfuel.app.ui.coins.coinsNumber
import com.anpfuel.app.ui.theme.AbastevoSpacing
import com.anpfuel.app.ui.theme.LocalAbastevoChromeColors
import com.anpfuel.app.ui.weekpicker.SurveyWeekChipAction
import com.anpfuel.domain.valueobject.SurveyWeek

private val FieldHeight = 52.dp
private val WeekChipHeight = 40.dp
private val LogoSize = 32.dp

/**
 * Shared brand header on the solid black chrome, under the status bar:
 * logo and name with notification and profile buttons. When [locationLabel]
 * is set, one pill field shows the city on the left and, when [onWeekChanged]
 * is set, the survey week as a light chip on the right. [coins] puts the
 * Abastevo Coins balance in the place of the profile button.
 */
@Composable
fun AbastevoHeader(
    onNotificationsClick: () -> Unit,
    onProfileClick: () -> Unit,
    modifier: Modifier = Modifier,
    locationLabel: String? = null,
    onLocationClick: () -> Unit = {},
    onWeekChanged: (() -> Unit)? = null,
    shownWeek: SurveyWeek? = null,
    showProfileButton: Boolean = true,
    coins: HeaderCoins? = null,
) {
    val chrome = LocalAbastevoChromeColors.current
    Column(
        modifier = modifier
            .fillMaxWidth()
            .background(chrome.container)
            .statusBarsPadding(),
    ) {
        Column(
            modifier = Modifier.padding(
                start = AbastevoSpacing.screenGutter,
                end = AbastevoSpacing.sm,
                top = AbastevoSpacing.xs,
                bottom = AbastevoSpacing.md,
            ),
            verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.sm),
        ) {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(AbastevoSpacing.sm),
            ) {
                Image(
                    painter = painterResource(R.drawable.ic_abastevo_logo),
                    contentDescription = null,
                    modifier = Modifier.size(LogoSize),
                )
                val name = stringResource(R.string.app_name).replaceFirstChar { it.titlecase() }
                val nameStyle = MaterialTheme.typography.headlineSmall.copy(fontWeight = FontWeight.ExtraBold)
                if (coins != null) {
                    WholeText(name, nameStyle, chrome.content, Modifier.weight(1f))
                    HeaderCoinsPill(coins)
                } else {
                    Text(
                        text = name,
                        modifier = Modifier.weight(1f),
                        style = nameStyle,
                        color = chrome.content,
                        maxLines = 1,
                    )
                }
                HeaderIconButton(
                    icon = Icons.Outlined.Notifications,
                    contentDescription = stringResource(R.string.settings_notifications_section),
                    onClick = onNotificationsClick,
                )
                if (showProfileButton && coins == null) {
                    HeaderIconButton(
                        icon = Icons.Outlined.Person,
                        contentDescription = stringResource(R.string.nav_profile),
                        onClick = onProfileClick,
                    )
                }
            }
            if (locationLabel != null) {
                Row(
                    modifier = Modifier
                        .padding(end = AbastevoSpacing.sm)
                        .fillMaxWidth()
                        .height(FieldHeight)
                        .clip(CircleShape)
                        .background(chrome.control),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Row(
                        modifier = Modifier
                            .weight(1f)
                            .fillMaxHeight()
                            .clickable(role = Role.Button, onClick = onLocationClick)
                            .padding(start = AbastevoSpacing.lg, end = AbastevoSpacing.sm),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(AbastevoSpacing.sm),
                    ) {
                        Icon(
                            imageVector = Icons.Filled.LocationOn,
                            contentDescription = null,
                            tint = chrome.accent,
                            modifier = Modifier.size(20.dp),
                        )
                        Text(
                            text = locationLabel,
                            modifier = Modifier.weight(1f, fill = false),
                            style = MaterialTheme.typography.titleMedium,
                            fontWeight = FontWeight.Bold,
                            color = chrome.content,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                        Icon(
                            imageVector = Icons.Filled.KeyboardArrowDown,
                            contentDescription = null,
                            tint = chrome.contentMuted,
                            modifier = Modifier.size(20.dp),
                        )
                    }
                    onWeekChanged?.let { HeaderWeekAction(onWeekChanged = it, shownWeek = shownWeek) }
                }
            }
        }
    }
}

/** Survey week shown inside the header field; opens the week picker. */
@Composable
fun HeaderWeekAction(onWeekChanged: () -> Unit, shownWeek: SurveyWeek? = null) {
    SurveyWeekChipAction(
        onWeekChanged = onWeekChanged,
        shownWeek = shownWeek,
        hasTrailingAction = true,
        trigger = { surveyWeek, isLatest, isStale, onClick, modifier ->
            HeaderWeekLabel(surveyWeek, isLatest, isStale, onClick, modifier)
        },
        placeholder = { modifier -> HeaderWeekPlaceholder(modifier) },
    )
}

/** Holds the header week label's space and shape while the active week loads. */
@Composable
private fun HeaderWeekPlaceholder(modifier: Modifier) {
    val chrome = LocalAbastevoChromeColors.current
    val description = stringResource(R.string.a11y_loading)
    Box(
        modifier = modifier
            .fillMaxHeight()
            .semantics { contentDescription = description }
            .padding(start = AbastevoSpacing.xs, end = 6.dp),
        contentAlignment = Alignment.Center,
    ) {
        Box(
            Modifier
                .size(width = HeaderWeekPlaceholderWidth, height = WeekChipHeight)
                .background(chrome.selected.copy(alpha = HEADER_PLACEHOLDER_ALPHA), CircleShape),
        )
    }
}

private const val HEADER_PLACEHOLDER_ALPHA = 0.35f
private val HeaderWeekPlaceholderWidth = 116.dp

@Composable
private fun HeaderWeekLabel(
    surveyWeek: SurveyWeek,
    isLatest: Boolean,
    isStale: Boolean,
    onClick: () -> Unit,
    modifier: Modifier,
) {
    val chrome = LocalAbastevoChromeColors.current
    val locale = LocalConfiguration.current.locales[0]
    val label = SurveyWeekFormatter.formatRangeCompact(surveyWeek, locale)
    val description = stringResource(
        when {
            isLatest && !isStale -> R.string.a11y_survey_week_chip_latest
            isLatest -> R.string.a11y_survey_week_chip_stale_latest
            else -> R.string.a11y_survey_week_chip
        },
        SurveyWeekFormatter.formatRange(surveyWeek, locale),
    )
    // The whole right end of the field is the touch target; the chip is its visual.
    Box(
        modifier = modifier
            .fillMaxHeight()
            .clickable(role = Role.Button, onClick = onClick)
            .semantics { contentDescription = description }
            .padding(start = AbastevoSpacing.xs, end = 6.dp),
        contentAlignment = Alignment.Center,
    ) {
        Row(
            modifier = Modifier
                .height(WeekChipHeight)
                .background(chrome.selected, CircleShape)
                .padding(horizontal = AbastevoSpacing.md),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            Icon(
                imageVector = Icons.Outlined.CalendarMonth,
                contentDescription = null,
                tint = chrome.onSelected,
                modifier = Modifier.size(18.dp),
            )
            Text(
                text = label,
                style = MaterialTheme.typography.labelLarge,
                color = chrome.onSelected,
                maxLines = 1,
            )
        }
    }
}

/** The Abastevo Coins pill: the [balance], or an invitation to join when it is null. */
data class HeaderCoins(val balance: Int?, val onClick: () -> Unit)

private const val PILL_MAX_FONT_SCALE = 1.3f

@Composable
internal fun HeaderCoinsPill(coins: HeaderCoins) {
    val chrome = LocalAbastevoChromeColors.current
    val description = coins.balance?.let {
        stringResource(R.string.coins_pill_open, countText(R.plurals.coins_balance, it))
    } ?: stringResource(R.string.coins_pill_join_description)
    val label = MaterialTheme.typography.labelLarge
    // The app name shares this line; with very large text the pill stops growing, as the bottom bar does.
    val scale = (PILL_MAX_FONT_SCALE / LocalDensity.current.fontScale).coerceAtMost(1f)
    // Like the round buttons: 40dp to see, 48dp to touch.
    Box(
        Modifier
            .heightIn(min = AbastevoSpacing.controlMinHeight)
            .clip(CircleShape)
            .clickable(role = Role.Button, onClick = coins.onClick)
            .clearAndSetSemantics {
                contentDescription = description
                role = Role.Button
                onClick { coins.onClick(); true }
            },
        contentAlignment = Alignment.Center,
    ) {
        Row(
            Modifier
                .heightIn(min = 40.dp)
                .background(chrome.control, CircleShape)
                .padding(start = AbastevoSpacing.sm, end = 14.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            Image(painterResource(R.drawable.ic_abastevo_coin_small), contentDescription = null, modifier = Modifier.size(24.dp))
            Text(
                text = coins.balance?.let { coinsNumber(it) } ?: stringResource(R.string.coins_pill_join),
                style = label.copy(fontSize = label.fontSize * scale, lineHeight = label.lineHeight * scale),
                color = chrome.content,
                maxLines = 1,
                softWrap = false,
            )
        }
    }
}

/** One line that gets smaller, down to a readable size, before it ends in an ellipsis. */
@Composable
internal fun WholeText(text: String, style: TextStyle, color: Color, modifier: Modifier = Modifier, smallestSize: Dp = SMALLEST_NAME) {
    val measurer = rememberTextMeasurer()
    val smallest = with(LocalDensity.current) { smallestSize.toSp() }
    BoxWithConstraints(modifier) {
        var fitted = style
        // Spacing and rounding do not shrink with the letters, so every size is measured.
        while (fitted.fontSize > smallest && measurer.measure(text, fitted, softWrap = false, maxLines = 1).size.width > constraints.maxWidth) {
            fitted = fitted.copy(fontSize = maxOf(smallest.value, fitted.fontSize.value * SHRINK_STEP).sp)
        }
        Text(text, style = fitted, color = color, maxLines = 1, overflow = TextOverflow.Ellipsis)
    }
}

private val SMALLEST_NAME = 15.dp
private const val SHRINK_STEP = 0.95f

@Composable
private fun HeaderIconButton(icon: ImageVector, contentDescription: String, onClick: () -> Unit) {
    val chrome = LocalAbastevoChromeColors.current
    IconButton(
        onClick = onClick,
        colors = IconButtonDefaults.iconButtonColors(
            containerColor = chrome.control,
            contentColor = chrome.content,
        ),
    ) {
        Icon(
            imageVector = icon,
            contentDescription = contentDescription,
            modifier = Modifier.size(22.dp),
        )
    }
}
