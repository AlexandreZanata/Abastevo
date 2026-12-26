package com.anpfuel.app.diagnostics

import android.widget.Toast
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.navigation.NavHostController
import androidx.navigation.compose.currentBackStackEntryAsState
import com.anpfuel.app.BuildConfig
import com.anpfuel.app.R
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.OutlinedButton
import com.anpfuel.data.diagnostics.CrashUpload
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

@Composable
internal fun CrashConsent(controller: NavHostController, upload: dagger.Lazy<CrashUpload>) {
    if (!BuildConfig.CRASH_REPORTS_ENABLED) return
    val context = LocalContext.current.applicationContext
    val entry by controller.currentBackStackEntryAsState()
    SideEffect { CrashRecorder.screen(entry?.destination?.route) }
    val scope = rememberCoroutineScope()
    var pending by remember { mutableStateOf<String?>(null) }
    LaunchedEffect(Unit) {
        pending = withContext(Dispatchers.IO) { CrashRecorder.take(context) }
    }
    if (pending == null) return
    AlertDialog(
        onDismissRequest = { pending = null },
        text = { Text(stringResource(R.string.crash_consent)) },
        confirmButton = {
            Button(onClick = {
                val body = pending
                pending = null
                if (body != null) scope.launch {
                    val sent = withContext(Dispatchers.IO) {
                        upload.get().submit(body, BuildConfig.CRASH_REPORTS_ENABLED, consent = true)
                    }
                    if (!sent) Toast.makeText(context, R.string.crash_not_sent, Toast.LENGTH_LONG).show()
                }
            }) { Text(stringResource(R.string.crash_send)) }
        },
        dismissButton = {
            OutlinedButton(onClick = { pending = null }) { Text(stringResource(R.string.crash_discard)) }
        },
    )
}
