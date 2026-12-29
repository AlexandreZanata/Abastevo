package com.anpfuel.app.settings

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.selection.toggleable
import androidx.compose.material3.Checkbox
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.unit.dp
import com.anpfuel.app.R

/** One optional decision for a photo that already passed the account-consent gate. */
@Composable
fun TrainingPhotoOptInRow(
    allowed: Boolean,
    onChange: (allowed: Boolean) -> Unit,
    modifier: Modifier = Modifier,
) {
    Row(
        modifier = modifier
            .fillMaxWidth()
            .toggleable(allowed, role = Role.Checkbox, onValueChange = onChange)
            .padding(horizontal = 16.dp, vertical = 8.dp),
        horizontalArrangement = Arrangement.spacedBy(12.dp),
        verticalAlignment = Alignment.Top,
    ) {
        Checkbox(checked = allowed, onCheckedChange = null)
        Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
            Text(
                text = stringResource(R.string.training_photo_opt_in),
                style = MaterialTheme.typography.bodyMedium,
            )
            Text(
                text = stringResource(R.string.training_photo_evaluation_details),
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
    }
}

/**
 * CS11C TalkBack description: the photo label plus the opt-in
 * outcome and the consent gate, never a bare checkbox alone. Pure
 * for unit tests.
 */
internal fun trainingPhotoOptInTalkBackDescription(
    photoLabel: String,
    allowed: Boolean,
    consentGranted: Boolean,
): String {
    val label = photoLabel.trim().takeIf { it.isNotBlank() } ?: "Photo"
    if (allowed && consentGranted) {
        return "$label, allowed for training review, consent granted"
    }
    if (allowed) {
        return "$label, not allowed, needs consent first"
    }
    return "$label, not allowed"
}
