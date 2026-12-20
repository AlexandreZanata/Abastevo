package com.anpfuel.app.ui.map

import android.Manifest
import android.content.pm.PackageManager
import android.os.Build
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.runtime.*
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import androidx.core.content.ContextCompat
import androidx.hilt.navigation.compose.hiltViewModel
import androidx.lifecycle.ViewModel
import com.anpfuel.app.R
import com.anpfuel.app.notification.FavoriteWatches
import com.anpfuel.app.ui.components.FuelProductSelectorButton
import com.anpfuel.app.ui.components.FuelProductSelectorDialog
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.OutlinedButton
import com.anpfuel.data.mapper.WireFuelMapper
import com.anpfuel.domain.map.saved.SavedPlace
import com.anpfuel.domain.rule.FavoriteTarget
import com.anpfuel.domain.valueobject.FuelProduct
import dagger.hilt.android.lifecycle.HiltViewModel
import java.math.BigDecimal
import javax.inject.Inject
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.launch

@HiltViewModel
class WatchViewModel @Inject constructor(val watches: FavoriteWatches) : ViewModel()

@Composable
internal fun FavoriteWatchAction(place: SavedPlace, premium: () -> Unit, model: WatchViewModel = hiltViewModel()) {
    var current by remember(place.id) { mutableStateOf(model.watches.read(place)) }
    var open by remember(place.id) { mutableStateOf(false) }
    OutlinedButton(onClick = { open = true }, modifier = Modifier.fillMaxWidth()) {
        Text(stringResource(if (current == null) R.string.watch_title else R.string.watch_active))
    }
    if (!open) return
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    var amount by remember { mutableStateOf(current?.let { BigDecimal.valueOf(it.milliBrl, 3).toPlainString().replace('.', ',') }.orEmpty()) }
    var fuel by remember { mutableStateOf(current?.let { WireFuelMapper.fromWire(it.product).getOrNull() } ?: FuelProduct.GASOLINE_REGULAR) }
    var selecting by remember { mutableStateOf(false) }
    var busy by remember { mutableStateOf(false) }
    var failed by remember { mutableStateOf(false) }
    val threshold = FavoriteTarget.parse(amount)
    val liquid = fuel != FuelProduct.CNG && fuel != FuelProduct.LPG_P13
    fun save() {
        if (busy || !liquid || threshold == null) return
        val target = FavoriteTarget(WireFuelMapper.toWire(fuel), threshold)
        busy = true
        scope.launch {
            try {
                failed = !model.watches.enable(place, target)
                if (!failed) {
                    current = target
                    open = false
                }
            } catch (cancelled: CancellationException) {
                throw cancelled
            } catch (_: Exception) {
                failed = true
            } finally {
                busy = false
            }
        }
    }
    val permission = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) {
        if (it) save() else failed = true
    }
    AlertDialog(
        onDismissRequest = { if (!busy) open = false },
        title = { Text(place.name) },
        text = {
            Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                Text(stringResource(R.string.watch_hint))
                FuelProductSelectorButton(fuel, { selecting = true }, enabled = !busy)
                OutlinedTextField(
                    value = amount, onValueChange = { amount = it }, enabled = !busy,
                    label = { Text(stringResource(R.string.watch_amount)) },
                    isError = !liquid || (amount.isNotEmpty() && threshold == null),
                    keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Decimal), singleLine = true,
                )
                if (failed) {
                    Text(stringResource(R.string.watch_failed))
                    OutlinedButton(onClick = { open = false; premium() }, modifier = Modifier.fillMaxWidth()) {
                        Text(stringResource(R.string.watch_title))
                    }
                }
                if (current != null) {
                    OutlinedButton(
                        onClick = { model.watches.disable(place); current = null; open = false },
                        enabled = !busy, modifier = Modifier.fillMaxWidth(),
                    ) { Text(stringResource(R.string.watch_disable)) }
                }
            }
        },
        confirmButton = {
            Button(enabled = threshold != null && liquid && !busy, onClick = {
                if (Build.VERSION.SDK_INT >= 33 &&
                    ContextCompat.checkSelfPermission(context, Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED
                ) permission.launch(Manifest.permission.POST_NOTIFICATIONS) else save()
            }) { Text(stringResource(R.string.watch_enable)) }
        },
        dismissButton = {
            OutlinedButton(onClick = { open = false }, enabled = !busy) { Text(stringResource(R.string.feed_close)) }
        },
    )
    if (selecting) FuelProductSelectorDialog(fuel, { fuel = it; selecting = false }, { selecting = false })
}
