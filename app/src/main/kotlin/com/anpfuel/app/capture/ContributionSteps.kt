package com.anpfuel.app.capture

import androidx.annotation.StringRes
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.KeyboardArrowDown
import androidx.compose.material.icons.filled.LocationOn
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.anpfuel.app.R
import com.anpfuel.app.ui.components.AnpTopAppBar
import com.anpfuel.app.ui.theme.AbastevoSpacing
import com.anpfuel.app.ui.theme.LocalAbastevoChromeColors

/** The three steps of a price contribution, in order. */
internal enum class ContributionStep(@StringRes val label: Int) {
    STATION(R.string.capture_step_station),
    PHOTO(R.string.capture_step_photo),
    REVIEW(R.string.capture_step_review),
}

/** Large text or a narrow screen: elements that sit side by side are stacked instead. */
@Composable
internal fun contributionStacked(): Boolean =
    LocalDensity.current.fontScale >= 1.3f || LocalConfiguration.current.screenWidthDp < 350

/** Chrome band shared by the steps: one bar per step, lit up to the current one. */
@Composable
internal fun ContributionSteps(current: ContributionStep, modifier: Modifier = Modifier) {
    val chrome = LocalAbastevoChromeColors.current
    // Large text needs the whole width for the name; the bars already show the order.
    val stacked = contributionStacked()
    val description = stringResource(R.string.capture_step_progress, current.ordinal + 1, stringResource(current.label))
    Row(
        modifier.fillMaxWidth().background(chrome.container)
            .padding(start = AbastevoSpacing.screenGutter, end = AbastevoSpacing.screenGutter, top = 4.dp, bottom = 12.dp)
            .testTag("contribution-steps").clearAndSetSemantics { contentDescription = description },
        horizontalArrangement = Arrangement.spacedBy(AbastevoSpacing.sm),
    ) {
        ContributionStep.entries.forEach { step ->
            val reached = step <= current
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                Box(
                    Modifier.fillMaxWidth().height(4.dp)
                        .background(if (reached) chrome.accent else chrome.contentMuted.copy(alpha = 0.3f), CircleShape),
                )
                Text(
                    if (stacked) stringResource(step.label) else "${step.ordinal + 1}. ${stringResource(step.label)}",
                    style = MaterialTheme.typography.labelMedium,
                    color = if (reached) chrome.content else chrome.contentMuted,
                )
            }
        }
    }
}

/** Title, optional city and the step bar on the solid chrome. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun ContributionTopBar(
    title: String,
    step: ContributionStep,
    onNavigateBack: () -> Unit,
    city: String? = null,
    onChooseCity: (() -> Unit)? = null,
) {
    val stacked = contributionStacked()
    Column(Modifier.background(LocalAbastevoChromeColors.current.container)) {
        AnpTopAppBar(
            title = { Text(title, fontSize = 20.sp, maxLines = 1, overflow = TextOverflow.Ellipsis) },
            onNavigateUp = onNavigateBack,
            actions = {
                if (onChooseCity != null && !stacked) {
                    // A long city name is cut before the screen title is.
                    val room = (LocalConfiguration.current.screenWidthDp - 212).coerceIn(140, 220)
                    CityChip(city, onChooseCity, Modifier.padding(end = AbastevoSpacing.sm).widthIn(max = room.dp))
                }
            },
        )
        if (onChooseCity != null && stacked) {
            CityChip(city, onChooseCity, Modifier.padding(horizontal = AbastevoSpacing.screenGutter).padding(bottom = 8.dp))
        }
        ContributionSteps(step)
    }
}

/** The city whose stations are listed; tapping it opens the city picker. */
@Composable
internal fun CityChip(city: String?, onChooseCity: () -> Unit, modifier: Modifier = Modifier) {
    val chrome = LocalAbastevoChromeColors.current
    val change = stringResource(R.string.capture_choose_city)
    Surface(
        onClick = onChooseCity,
        shape = CircleShape,
        color = chrome.control,
        contentColor = chrome.content,
        modifier = modifier.testTag("contribution-city"),
    ) {
        Row(
            Modifier.heightIn(min = 40.dp).padding(horizontal = 10.dp, vertical = 6.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(4.dp),
        ) {
            Icon(Icons.Default.LocationOn, null, Modifier.size(18.dp), tint = chrome.accent)
            Text(
                city ?: change,
                Modifier.weight(1f, fill = false),
                style = MaterialTheme.typography.labelLarge,
                fontWeight = FontWeight.SemiBold,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            // Read after the city name: what a tap does.
            Icon(Icons.Default.KeyboardArrowDown, if (city != null) change else null, Modifier.size(18.dp))
        }
    }
}
