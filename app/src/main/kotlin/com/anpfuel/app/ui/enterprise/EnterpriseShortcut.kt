package com.anpfuel.app.ui.enterprise

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.KeyboardArrowRight
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.OutlinedButton

/** Each field destination is a single full-width action, with room for wrapping labels. */
@Composable
internal fun EnterpriseShortcut(
    label: Int,
    icon: ImageVector,
    actionTag: String,
    onOpen: () -> Unit,
    modifier: Modifier = Modifier,
    primary: Boolean = false,
    badge: String? = null,
) {
    val action = Modifier.fillMaxWidth().testTag(actionTag)
    val content: @Composable RowScope.() -> Unit = {
        Icon(icon, contentDescription = null)
        Text(stringResource(label), Modifier.weight(1f).padding(horizontal = 12.dp))
        if (badge != null) Text(badge, Modifier.testTag("$actionTag-badge"))
        Icon(Icons.AutoMirrored.Filled.KeyboardArrowRight, contentDescription = null)
    }
    Box(modifier.fillMaxWidth()) {
        if (primary) Button(onClick = onOpen, modifier = action, content = content)
        else OutlinedButton(onClick = onOpen, modifier = action, content = content)
    }
}
