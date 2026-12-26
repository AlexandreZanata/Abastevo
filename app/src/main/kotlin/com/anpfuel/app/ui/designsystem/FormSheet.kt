package com.anpfuel.app.ui.designsystem

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.filled.Close
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheetProperties
import androidx.compose.material3.SheetValue
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import com.anpfuel.app.R
import com.anpfuel.app.ui.theme.AbastevoSpacing

private val SheetMargin = 20.dp
private val SheetShape = RoundedCornerShape(topStart = 24.dp, topEnd = 24.dp)

/** Little room across, or type so large that two things no longer fit side by side. */
@Composable
private fun narrowForSheet(): Boolean =
    LocalDensity.current.fontScale >= 1.3f || LocalConfiguration.current.screenWidthDp < 360

/** So little room down that a fixed header would leave nothing of the form above the keyboard. */
@Composable
private fun shortForSheet(): Boolean =
    LocalConfiguration.current.screenHeightDp / LocalDensity.current.fontScale < 500

/**
 * A bottom sheet with a short form: the title and close button stay on top, [content] scrolls and
 * [footer] stays above the keyboard and the navigation bar. While [dismissible] is false (a send in
 * flight) the sheet cannot be closed by the button, the gesture, the scrim or back.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun FormSheet(
    title: String,
    onDismiss: () -> Unit,
    modifier: Modifier = Modifier,
    dismissible: Boolean = true,
    onBack: (() -> Unit)? = null,
    scrollable: Boolean = true,
    footer: (@Composable ColumnScope.() -> Unit)? = null,
    content: @Composable ColumnScope.() -> Unit,
) {
    val open by rememberUpdatedState(dismissible)
    ModalBottomSheet(
        onDismissRequest = { if (open) onDismiss() },
        sheetState = rememberModalBottomSheetState(
            skipPartiallyExpanded = true,
            confirmValueChange = { it != SheetValue.Hidden || open },
        ),
        shape = SheetShape,
        containerColor = MaterialTheme.colorScheme.surface,
        properties = ModalBottomSheetProperties(shouldDismissOnBackPress = dismissible),
    ) {
        Column(modifier.imePadding()) {
            val headerScrolls = scrollable && shortForSheet()
            if (!headerScrolls) SheetHeader(title, onDismiss, onBack, dismissible)
            val space = Modifier.weight(1f, fill = false).fillMaxWidth()
            Column(if (scrollable) space.verticalScroll(rememberScrollState()) else space) {
                if (headerScrolls) SheetHeader(title, onDismiss, onBack, dismissible)
                Column(Modifier.padding(horizontal = SheetMargin), content = content)
            }
            if (footer != null) {
                Column(
                    Modifier.fillMaxWidth().padding(horizontal = SheetMargin, vertical = AbastevoSpacing.lg),
                    verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.sm),
                    content = footer,
                )
            }
        }
    }
}

@Composable
private fun SheetHeader(title: String, onDismiss: () -> Unit, onBack: (() -> Unit)?, dismissible: Boolean) {
    Row(
        Modifier.fillMaxWidth().padding(start = if (onBack == null) SheetMargin else 4.dp, end = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        if (onBack != null) {
            IconButton(onClick = onBack) {
                Icon(Icons.AutoMirrored.Filled.ArrowBack, contentDescription = stringResource(R.string.action_back))
            }
        }
        Text(
            title,
            modifier = Modifier.weight(1f).semantics { heading() },
            style = MaterialTheme.typography.titleLarge,
            fontWeight = FontWeight.Bold,
        )
        IconButton(onClick = onDismiss, enabled = dismissible) {
            Icon(Icons.Default.Close, contentDescription = stringResource(R.string.feed_close))
        }
    }
}

/**
 * One line of a sheet list: an icon, a name, what is chosen for it and whatever says its state, over
 * a quiet divider. The choice moves under the name when the two no longer fit side by side.
 */
@Composable
fun SheetRow(
    icon: ImageVector,
    label: String,
    modifier: Modifier = Modifier,
    tint: Color = MaterialTheme.colorScheme.onSurface,
    value: String? = null,
    valueColor: Color = MaterialTheme.colorScheme.onSurfaceVariant,
    trailing: @Composable () -> Unit = {},
) {
    val stacked = value != null && narrowForSheet()
    Column {
        Row(
            modifier.fillMaxWidth().heightIn(min = 56.dp).padding(vertical = AbastevoSpacing.sm),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Icon(icon, contentDescription = null, tint = tint, modifier = Modifier.size(24.dp))
            Spacer(Modifier.width(AbastevoSpacing.lg))
            if (value == null || stacked) {
                Column(Modifier.weight(1f)) {
                    Text(label, style = MaterialTheme.typography.titleMedium, color = tint)
                    value?.let { Text(it, style = MaterialTheme.typography.bodyLarge, color = valueColor) }
                }
            } else {
                Text(label, style = MaterialTheme.typography.titleMedium, color = tint)
                Spacer(Modifier.width(AbastevoSpacing.lg))
                Text(
                    value,
                    modifier = Modifier.weight(1f),
                    style = MaterialTheme.typography.bodyLarge,
                    color = valueColor,
                    textAlign = TextAlign.End,
                )
            }
            Spacer(Modifier.width(AbastevoSpacing.sm))
            trailing()
        }
        HorizontalDivider(color = MaterialTheme.colorScheme.outlineVariant)
    }
}

/** The two ways out of a sheet: side by side, or the main one on top when their words would break. */
@Composable
fun SheetActions(
    primary: String,
    onPrimary: () -> Unit,
    secondary: String,
    onSecondary: () -> Unit,
    primaryModifier: Modifier = Modifier,
    secondaryModifier: Modifier = Modifier,
) {
    val main: @Composable (Modifier) -> Unit = { width ->
        Button(onClick = onPrimary, modifier = width.then(primaryModifier)) { Text(primary, textAlign = TextAlign.Center) }
    }
    val other: @Composable (Modifier) -> Unit = { width ->
        OutlinedButton(onClick = onSecondary, modifier = width.then(secondaryModifier)) {
            Text(secondary, textAlign = TextAlign.Center)
        }
    }
    if (narrowForSheet()) {
        main(Modifier.fillMaxWidth())
        other(Modifier.fillMaxWidth())
    } else {
        Row(horizontalArrangement = Arrangement.spacedBy(AbastevoSpacing.md)) {
            other(Modifier.weight(1f))
            main(Modifier.weight(1f))
        }
    }
}
