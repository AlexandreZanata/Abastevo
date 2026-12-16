package com.anpfuel.app.ui.home

import android.Manifest
import android.os.Build
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.TrendingDown
import androidx.compose.material.icons.filled.Close
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.tooling.preview.Preview
import androidx.compose.ui.unit.dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LifecycleEventEffect
import com.anpfuel.app.R
import com.anpfuel.app.notification.NotificationPermissionHandler
import com.anpfuel.app.notification.WeeklyAlertAccess
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.theme.AnpContainerDefaults
import com.anpfuel.app.ui.theme.AnpFuelTheme
import com.anpfuel.app.ui.accessibility.headingSemantics

/** Android's side of B-BR-NOTIF-06: whether the permission question can still be shown, and how. */
internal class HomeAlertPermission(val canAsk: Boolean, val ask: () -> Unit)

@Composable
internal fun rememberHomeAlertPermission(onAnswered: (granted: Boolean) -> Unit): HomeAlertPermission {
    val context = LocalContext.current
    val handler = remember(context) { NotificationPermissionHandler(context.applicationContext) }
    var access by remember(handler) { mutableStateOf(handler.weeklyAlertAccess(context)) }
    val launcher = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { granted ->
        access = handler.weeklyAlertAccess(context)
        onAnswered(granted)
    }
    LifecycleEventEffect(Lifecycle.Event.ON_RESUME) { access = handler.weeklyAlertAccess(context) }
    return HomeAlertPermission(canAsk = access == WeeklyAlertAccess.REQUEST_PERMISSION) {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
            handler.recordNotificationRequest()
            launcher.launch(Manifest.permission.POST_NOTIFICATIONS)
        }
    }
}

/** Offers the city price alert where the driver has just compared prices. */
@Composable
internal fun HomeAlertOfferCard(city: String, onEnable: () -> Unit, onDismiss: () -> Unit) {
    val scheme = MaterialTheme.colorScheme
    Surface(
        modifier = Modifier.fillMaxWidth().testTag("home_alert_offer"),
        color = scheme.surfaceContainerLow,
        border = AnpContainerDefaults.borderStroke(scheme.surfaceContainerLow),
        shape = AnpContainerDefaults.containerShape(),
    ) {
        Column(
            modifier = Modifier.padding(start = 16.dp, top = 8.dp, end = 4.dp, bottom = 16.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                Surface(shape = CircleShape, color = scheme.primary, modifier = Modifier.size(40.dp)) {
                    Box(contentAlignment = Alignment.Center) {
                        Icon(Icons.AutoMirrored.Outlined.TrendingDown, contentDescription = null)
                    }
                }
                Text(
                    stringResource(R.string.home_alert_offer_title, city),
                    modifier = Modifier.weight(1f).headingSemantics(),
                    style = MaterialTheme.typography.titleMedium,
                    fontWeight = FontWeight.Bold,
                )
                IconButton(onClick = onDismiss, modifier = Modifier.testTag("home_alert_offer_dismiss")) {
                    Icon(
                        Icons.Default.Close,
                        contentDescription = stringResource(R.string.home_alert_offer_later),
                        tint = scheme.onSurfaceVariant,
                        modifier = Modifier.size(20.dp),
                    )
                }
            }
            Column(
                modifier = Modifier.padding(end = 12.dp),
                verticalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                Text(
                    stringResource(R.string.weekly_alert_intro),
                    style = MaterialTheme.typography.bodyMedium,
                    color = scheme.onSurfaceVariant,
                )
                Button(onClick = onEnable, modifier = Modifier.fillMaxWidth()) {
                    Text(
                        stringResource(R.string.weekly_alert_allow),
                        modifier = Modifier.fillMaxWidth(),
                        textAlign = TextAlign.Center,
                    )
                }
            }
        }
    }
}

@Preview(showBackground = true)
@Composable
private fun HomeAlertOfferPreview() {
    AnpFuelTheme(darkTheme = false, dynamicColor = false) {
        HomeAlertOfferCard("São Paulo", onEnable = {}, onDismiss = {})
    }
}
