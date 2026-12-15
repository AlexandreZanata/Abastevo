package com.anpfuel.app.ui.auth

import androidx.compose.foundation.Image
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.LockReset
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ColorFilter
import androidx.compose.ui.graphics.luminance
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import com.anpfuel.app.R
import com.anpfuel.app.ui.designsystem.OutlinedButton
import com.anpfuel.app.ui.theme.AbastevoSpacing

/** Keep the original mark and wordmark together without pushing the sign-in choices below the fold. */
@Composable
internal fun AccountAccessHeading(signup: Boolean) {
    Column(
        modifier = Modifier.fillMaxWidth().padding(vertical = AbastevoSpacing.sm),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.sm),
    ) {
        Row(
            horizontalArrangement = Arrangement.spacedBy(AbastevoSpacing.sm),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Image(
                painterResource(R.drawable.ic_abastevo_logo),
                contentDescription = null,
                modifier = Modifier.size(40.dp),
            )
            val dark = MaterialTheme.colorScheme.surfaceContainerLow.luminance() < 0.5f
            Image(
                painterResource(R.drawable.abastevo_wordmark),
                contentDescription = stringResource(R.string.auth_brand_wordmark),
                modifier = Modifier.width(148.dp).aspectRatio(415f / 50f),
                colorFilter = if (dark) ColorFilter.tint(Color.White) else null,
            )
        }
        Text(
            text = stringResource(if (signup) R.string.auth_create_account else R.string.auth_signup_heading),
            style = MaterialTheme.typography.headlineSmall,
            textAlign = TextAlign.Center,
            modifier = Modifier.semantics { heading() },
        )
        if (!signup) {
            Text(
                text = stringResource(R.string.auth_entry_benefits),
                style = MaterialTheme.typography.bodyMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                textAlign = TextAlign.Center,
            )
        }
    }
}

@Composable
internal fun AccessActionLabel(icon: ImageVector, label: Int) {
    Icon(icon, contentDescription = null, modifier = Modifier.size(20.dp))
    Text(
        text = stringResource(label),
        textAlign = TextAlign.Center,
        modifier = Modifier.padding(start = AbastevoSpacing.sm),
    )
}

@Composable
internal fun RecoverKeyButton(enabled: Boolean, onClick: () -> Unit) {
    OutlinedButton(onClick, Modifier.fillMaxWidth(), enabled = enabled) {
        AccessActionLabel(Icons.Outlined.LockReset, R.string.auth_lost_key)
    }
}
