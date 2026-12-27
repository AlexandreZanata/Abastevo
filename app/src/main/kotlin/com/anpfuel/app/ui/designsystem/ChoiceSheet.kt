package com.anpfuel.app.ui.designsystem

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Check
import androidx.compose.material.icons.filled.Close
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import com.anpfuel.app.R
import com.anpfuel.app.ui.theme.AbastevoSpacing

/**
 * One option out of a short list: the app's white sheet with its title and close button, the current
 * option on the accent fill with a check. Choosing applies at once; the caller closes the sheet.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun <T> ChoiceSheet(
    title: String,
    options: List<T>,
    selected: T,
    onSelect: (T) -> Unit,
    onDismiss: () -> Unit,
    label: @Composable (T) -> String,
    modifier: Modifier = Modifier,
    icon: @Composable (T) -> Unit,
) {
    val colors = MaterialTheme.colorScheme
    ModalBottomSheet(
        onDismissRequest = onDismiss,
        modifier = modifier,
        sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true),
        containerColor = colors.surface,
    ) {
        Column(Modifier.fillMaxWidth().padding(horizontal = AbastevoSpacing.lg).padding(bottom = AbastevoSpacing.lg)) {
            Row(
                Modifier.fillMaxWidth().padding(start = AbastevoSpacing.sm, bottom = AbastevoSpacing.sm),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text(
                    title,
                    Modifier.weight(1f).semantics { heading() },
                    style = MaterialTheme.typography.titleLarge,
                    fontWeight = FontWeight.Bold,
                )
                IconButton(onClick = onDismiss) { Icon(Icons.Default.Close, stringResource(R.string.feed_close)) }
            }
            Column(
                Modifier.verticalScroll(rememberScrollState()).selectableGroup(),
                verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.xs),
            ) {
                options.forEach { option ->
                    val chosen = option == selected
                    Row(
                        Modifier
                            .fillMaxWidth()
                            .clip(MaterialTheme.shapes.medium)
                            .background(if (chosen) colors.secondaryContainer else colors.surface)
                            .selectable(selected = chosen, role = Role.RadioButton, onClick = { onSelect(option) })
                            .heightIn(min = AbastevoSpacing.controlMinHeight)
                            .padding(horizontal = AbastevoSpacing.md, vertical = AbastevoSpacing.md),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(AbastevoSpacing.md),
                    ) {
                        icon(option)
                        Text(
                            label(option),
                            Modifier.weight(1f),
                            style = MaterialTheme.typography.titleMedium,
                            color = if (chosen) colors.onSecondaryContainer else colors.onSurface,
                        )
                        if (chosen) Icon(Icons.Default.Check, null, tint = colors.secondary)
                    }
                }
            }
        }
    }
}
