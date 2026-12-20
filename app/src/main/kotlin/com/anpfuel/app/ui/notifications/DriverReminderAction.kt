package com.anpfuel.app.ui.notifications

import androidx.compose.foundation.layout.*
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Checkbox
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import androidx.hilt.navigation.compose.hiltViewModel
import androidx.lifecycle.ViewModel
import com.anpfuel.app.R
import com.anpfuel.app.notification.DriverReminders
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.OutlinedButton
import com.anpfuel.domain.rule.DriverEfficiency
import dagger.hilt.android.lifecycle.HiltViewModel
import javax.inject.Inject

@HiltViewModel
class DriverReminderViewModel @Inject constructor(val reminders: DriverReminders) : ViewModel()

@Composable
internal fun DriverReminderAction(model: DriverReminderViewModel = hiltViewModel()) {
    var open by remember { mutableStateOf(false) }
    OutlinedButton(onClick = { open = true }, modifier = Modifier.fillMaxWidth()) {
        Text(stringResource(R.string.reminder_title))
    }
    if (!open) return
    val reminders = model.reminders
    val owner = remember { reminders.owner() }
    val existing = remember { reminders.car(owner) }
    var report by remember { mutableStateOf(reminders.spending(owner)) }
    var compare by remember { mutableStateOf(existing != null) }
    var ethanol by remember { mutableStateOf(existing?.ethanol?.toPlainString().orEmpty()) }
    var gasoline by remember { mutableStateOf(existing?.gasoline?.toPlainString().orEmpty()) }
    var failed by remember { mutableStateOf(false) }
    val car = if (compare) DriverEfficiency.parse(ethanol, gasoline) else null
    AlertDialog(
        onDismissRequest = { open = false },
        title = { Text(stringResource(R.string.reminder_title)) },
        text = {
            Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Checkbox(report, { report = it })
                    Text(stringResource(R.string.reminder_monthly))
                }
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Checkbox(compare, { compare = it })
                    Text(stringResource(R.string.reminder_compare))
                }
                if (compare) {
                    val keyboard = KeyboardOptions(keyboardType = KeyboardType.Decimal)
                    OutlinedTextField(ethanol, { ethanol = it }, singleLine = true, keyboardOptions = keyboard,
                        label = { Text(stringResource(R.string.reminder_ethanol)) })
                    OutlinedTextField(gasoline, { gasoline = it }, singleLine = true, keyboardOptions = keyboard,
                        label = { Text(stringResource(R.string.reminder_gasoline)) })
                }
                if (failed) Text(stringResource(R.string.weekly_alert_app_blocked))
            }
        },
        confirmButton = {
            Button(enabled = !compare || car != null, onClick = {
                failed = !reminders.save(owner, report, car)
                if (!failed) open = false
            }) { Text(stringResource(R.string.reminder_save)) }
        },
        dismissButton = {
            OutlinedButton(onClick = { open = false }) { Text(stringResource(R.string.action_cancel)) }
        },
    )
}
