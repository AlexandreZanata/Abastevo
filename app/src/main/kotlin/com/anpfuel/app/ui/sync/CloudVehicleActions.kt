package com.anpfuel.app.ui.sync

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.Text
import androidx.compose.runtime.*
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import androidx.hilt.navigation.compose.hiltViewModel
import androidx.lifecycle.ViewModel
import com.anpfuel.app.R
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.OutlinedButton
import com.anpfuel.data.remote.ledger.CarTransfer
import com.anpfuel.data.remote.ledger.CloudVehicles
import dagger.hilt.android.lifecycle.HiltViewModel
import javax.inject.Inject
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.launch

@HiltViewModel
class CloudVehicleViewModel @Inject constructor(val vehicles: CloudVehicles) : ViewModel()

@Composable
internal fun CloudVehicleActions(owner: String, model: CloudVehicleViewModel = hiltViewModel()) = key(owner) {
    val scope = rememberCoroutineScope()
    var busy by remember { mutableStateOf(false) }
    var notice by remember { mutableIntStateOf(0) }
    var preview by remember { mutableStateOf<List<CarTransfer>?>(null) }
    var withdraw by remember { mutableStateOf(false) }
    fun runRequest(action: suspend () -> Unit) {
        if (busy) return
        busy = true
        notice = 0
        preview = null
        withdraw = false
        scope.launch {
            try {
                action()
            } catch (cancelled: CancellationException) {
                throw cancelled
            } catch (_: Exception) {
                notice = R.string.carcloud_failed
            } finally {
                busy = false
            }
        }
    }
    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        OutlinedButton(modifier = Modifier.fillMaxWidth(), enabled = !busy, onClick = {
            runRequest {
                val cars = model.vehicles.preview(owner)
                if (cars.isEmpty()) notice = R.string.carcloud_empty else preview = cars
            }
        }) { Text(stringResource(R.string.carcloud_review)) }
        OutlinedButton(modifier = Modifier.fillMaxWidth(), enabled = !busy, onClick = { withdraw = true }) {
            Text(stringResource(R.string.carcloud_stop))
        }
        if (busy) LinearProgressIndicator(modifier = Modifier.fillMaxWidth())
        if (notice != 0) Text(stringResource(notice))
    }
    if (preview != null || withdraw) {
        fun close() { preview = null; withdraw = false }
        AlertDialog(
            onDismissRequest = ::close,
            title = { Text(stringResource(R.string.carcloud_title)) },
            text = {
                Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Text(stringResource(if (withdraw) R.string.carcloud_keep else R.string.carcloud_scope))
                    preview?.forEach { choice ->
                        Button(modifier = Modifier.fillMaxWidth(), onClick = {
                            runRequest {
                                model.vehicles.confirm(owner, choice)
                                notice = R.string.carcloud_done
                            }
                        }) {
                            Text(stringResource(if (choice.download) R.string.carcloud_restore else R.string.carcloud_send, choice.name))
                        }
                    }
                    if (withdraw) Button(modifier = Modifier.fillMaxWidth(), onClick = {
                        runRequest {
                            model.vehicles.revoke(owner)
                            notice = R.string.carcloud_done
                        }
                    }) { Text(stringResource(R.string.carcloud_stop)) }
                }
            },
            confirmButton = {
                OutlinedButton(onClick = ::close, modifier = Modifier.fillMaxWidth()) { Text(stringResource(R.string.action_cancel)) }
            },
        )
    }
}
