package com.anpfuel.app.ui.coins

import androidx.annotation.DrawableRes
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Image
import androidx.compose.foundation.ScrollState
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.ChevronRight
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.LocalContentColor
import androidx.compose.material3.LocalTextStyle
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.anpfuel.app.R
import com.anpfuel.app.ui.header.WholeText
import com.anpfuel.app.ui.theme.AbastevoSpacing
import com.anpfuel.app.ui.theme.AnpContainerDefaults
import com.anpfuel.app.ui.theme.CoinsColors

/** Text sizes of the approved Abastevo Coins screens, over the app's type scale. */
internal object CoinsType {
    val rowTitle: TextStyle
        @Composable get() = MaterialTheme.typography.titleMedium.copy(fontSize = 15.sp, lineHeight = 21.sp)
    val support: TextStyle
        @Composable get() = MaterialTheme.typography.bodyMedium.copy(fontSize = 14.sp, lineHeight = 19.sp)
    val amount: TextStyle
        @Composable get() = MaterialTheme.typography.titleMedium.copy(fontWeight = FontWeight.Bold, lineHeight = 22.sp)
    val number: TextStyle
        @Composable get() = MaterialTheme.typography.titleLarge.copy(fontWeight = FontWeight.ExtraBold, lineHeight = 27.sp)
}

/** Text this large leaves no room for two things side by side. */
internal const val LARGE_TEXT = 1.3f

internal val isLargeText: Boolean
    @Composable get() = LocalDensity.current.fontScale > LARGE_TEXT

/** Grows with the text of the phone only up to [max] times, for letters inside a drawing or a narrow column. */
@Composable
internal fun TextStyle.growingUpTo(max: Float): TextStyle {
    val scale = (max / LocalDensity.current.fontScale).coerceAtMost(1f)
    return if (scale == 1f) this else copy(fontSize = fontSize * scale, lineHeight = lineHeight * scale)
}

/** A station name at the largest text: big, and still not a word per line. */
internal const val HEADING_TEXT = 1.5f

private val DETAILED_COIN_FROM = 40.dp

/** The drawing with fine relief needs room; below 40 dp the simpler one stays sharp. */
@DrawableRes
internal fun coinDrawable(size: Dp): Int =
    if (size >= DETAILED_COIN_FROM) R.drawable.ic_abastevo_coin else R.drawable.ic_abastevo_coin_small

/** Always decorative: the text beside it says the coins. */
@Composable
internal fun Coin(size: Dp, modifier: Modifier = Modifier) {
    Image(painterResource(coinDrawable(size)), contentDescription = null, modifier = modifier.size(size))
}

/** An amount with its coin, read as [description] instead of a sign and a number. */
@Composable
internal fun CoinAmount(
    text: String,
    description: String,
    modifier: Modifier = Modifier,
    color: Color = MaterialTheme.colorScheme.onSurface,
    icon: @Composable () -> Unit = { Coin(22.dp) },
) {
    Row(
        modifier.clearAndSetSemantics { contentDescription = description },
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        icon()
        Text(text, style = CoinsType.amount, color = color, maxLines = 1, softWrap = false)
    }
}

/** White outlined card of the design system. With [onClick] the whole card is one button. */
@Composable
internal fun CoinsCard(
    modifier: Modifier = Modifier,
    onClick: (() -> Unit)? = null,
    onClickLabel: String? = null,
    contentPadding: PaddingValues = PaddingValues(0.dp),
    border: BorderStroke? = null,
    content: @Composable ColumnScope.() -> Unit,
) {
    val containerColor = MaterialTheme.colorScheme.surfaceContainerLow
    Card(
        modifier = modifier.fillMaxWidth(),
        shape = AnpContainerDefaults.containerShape(),
        colors = CardDefaults.cardColors(containerColor = containerColor, contentColor = MaterialTheme.colorScheme.onSurface),
        border = border ?: AnpContainerDefaults.borderStroke(containerColor),
    ) {
        Column(
            Modifier
                .fillMaxWidth()
                .then(if (onClick != null) Modifier.clickable(onClickLabel = onClickLabel, role = Role.Button, onClick = onClick) else Modifier)
                .padding(contentPadding),
            content = content,
        )
    }
}

@Composable
internal fun CoinsDivider() = HorizontalDivider(color = MaterialTheme.colorScheme.outlineVariant)

/** Main actions that stay under a scrolling text; a line says that there is more above them. */
@Composable
internal fun PinnedActions(scroll: ScrollState, modifier: Modifier = Modifier, content: @Composable ColumnScope.() -> Unit) {
    Column(modifier) {
        HorizontalDivider(color = if (scroll.canScrollForward) MaterialTheme.colorScheme.outlineVariant else Color.Transparent)
        Column(
            Modifier.padding(top = AbastevoSpacing.md, bottom = AbastevoSpacing.lg),
            verticalArrangement = Arrangement.spacedBy(10.dp),
            content = content,
        )
    }
}

@Composable
internal fun RowChevron(muted: Boolean = false) = Icon(
    Icons.Default.ChevronRight,
    contentDescription = null,
    modifier = if (muted) Modifier.size(20.dp) else Modifier,
    tint = if (muted) MaterialTheme.colorScheme.onSurfaceVariant else MaterialTheme.colorScheme.onSurface,
)

/** Title over one line of explanation. */
@Composable
internal fun RowTexts(title: String, detail: String?, modifier: Modifier = Modifier, titleStyle: TextStyle = CoinsType.rowTitle) {
    Column(modifier) {
        Text(title, style = titleStyle)
        if (detail != null) Text(detail, style = CoinsType.support, color = MaterialTheme.colorScheme.onSurfaceVariant)
    }
}

/** Round badge with an icon; black unless the meaning has its own color. */
@Composable
internal fun RoundBadge(
    icon: ImageVector,
    size: Dp = 40.dp,
    container: Color = MaterialTheme.colorScheme.primary,
    content: Color = MaterialTheme.colorScheme.onPrimary,
) {
    Surface(shape = CircleShape, color = container, contentColor = content, modifier = Modifier.size(size)) {
        Box(contentAlignment = Alignment.Center) { Icon(icon, contentDescription = null, modifier = Modifier.size(size * ICON_SHARE)) }
    }
}

private const val ICON_SHARE = 0.52f

/** One tappable white row card: badge, title, one line and a chevron. */
@Composable
internal fun EntryRowCard(
    icon: ImageVector,
    title: String,
    detail: String,
    onClick: () -> Unit,
    onClickLabel: String?,
    modifier: Modifier = Modifier,
    badgeContainer: Color = MaterialTheme.colorScheme.primary,
    badgeContent: Color = MaterialTheme.colorScheme.onPrimary,
) {
    CoinsCard(modifier, onClick, onClickLabel) {
        Row(
            Modifier.fillMaxWidth().padding(14.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(AbastevoSpacing.md),
        ) {
            RoundBadge(icon, container = badgeContainer, content = badgeContent)
            RowTexts(title, detail, Modifier.weight(1f))
            RowChevron()
        }
    }
}

/** Progress to the next exchange. The text beside it carries the meaning. */
@Composable
internal fun CoinsProgressBar(fraction: Float, modifier: Modifier = Modifier) {
    Box(
        modifier
            .fillMaxWidth()
            .height(8.dp)
            .clip(CircleShape)
            .background(MaterialTheme.colorScheme.surfaceVariant),
    ) {
        Box(
            Modifier
                .fillMaxWidth(fraction.coerceIn(0f, 1f))
                .fillMaxHeight()
                .clip(CircleShape)
                .background(CoinsColors.current().progress),
        )
    }
}

/** Badge, title and explanation, top aligned, for lists that only inform. */
@Composable
internal fun InfoRow(icon: ImageVector, title: String, detail: String) {
    Row(
        Modifier.fillMaxWidth().heightIn(min = AbastevoSpacing.controlMinHeight).padding(horizontal = 14.dp, vertical = 11.dp),
        horizontalArrangement = Arrangement.spacedBy(AbastevoSpacing.md),
    ) {
        RoundBadge(icon, size = 36.dp)
        RowTexts(title, detail, Modifier.weight(1f))
    }
}

/** The name of the program in a top bar, whole even with large text. */
@Composable
internal fun CoinsBarTitle() = WholeText(stringResource(R.string.coins_title), LocalTextStyle.current, LocalContentColor.current)

/** A button label that stays centered when large text needs two lines. */
@Composable
internal fun ButtonLabel(text: String) = Text(text, textAlign = TextAlign.Center)
