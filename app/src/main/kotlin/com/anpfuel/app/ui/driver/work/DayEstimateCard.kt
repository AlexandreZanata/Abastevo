package com.anpfuel.app.ui.driver.work

import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.input.KeyboardType
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LifecycleEventEffect
import com.anpfuel.app.R
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.FilterChip
import com.anpfuel.app.ui.designsystem.OutlinedButton
import com.anpfuel.data.local.preferences.DriverDayStore
import com.anpfuel.domain.driver.DayInput
import com.anpfuel.domain.driver.EstimateCalendar
import java.text.DecimalFormatSymbols
import java.text.NumberFormat
import java.time.LocalDate
import java.time.ZonedDateTime
import java.time.format.DateTimeFormatter
import java.time.format.FormatStyle
import java.util.Locale
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

@Composable
internal fun DayEstimateCard(vehicleId: String, vm: DriverWorkViewModel) {
    val estimate = vm.estimate
    if (estimate == null) {
        OutlinedButton(onClick = { vm.openEstimate(vehicleId) }, modifier = Modifier.fillMaxWidth()) {
            Text(stringResource(R.string.estimate_today))
        }
        return
    }
    val locale = LocalConfiguration.current.locales[0]
    val mark = if (DecimalFormatSymbols.getInstance(locale).decimalSeparator == ',') ',' else '.'
    var calendar by remember { mutableStateOf(EstimateCalendar(ZonedDateTime.now())) }
    val draft = estimate.draft
    val day = draft.day
    LifecycleEventEffect(Lifecycle.Event.ON_RESUME) { calendar = EstimateCalendar(ZonedDateTime.now()) }
    LaunchedEffect(calendar) {
        delay(calendar.millisUntilTomorrow)
        calendar = EstimateCalendar(ZonedDateTime.now())
    }
    val format = DateTimeFormatter.ofLocalizedDate(FormatStyle.MEDIUM).withLocale(locale)
    WorkSection(stringResource(R.string.estimate_today), stringResource(R.string.estimate_intro)) {
        for (date in calendar.choices(day)) {
            FilterChip(selected = day == date, enabled = true, onClick = { draft.choose(date) }, label = { Text(date.format(format)) })
        }
        key(draft, day, mark) { EstimateFields(estimate.store, day, mark, draft) }
    }
}

@Composable
internal fun EstimateFields(
    store: DriverDayStore,
    day: LocalDate,
    mark: Char,
    draft: DayEstimateDraft = remember { DayEstimateDraft(day) },
) {
    LaunchedEffect(store) { if (draft.input(mark) == null) draft.show(store.load(day, mark) ?: DayInput(), mark) }
    val values = draft.input(mark) ?: return
    val coroutine = rememberCoroutineScope()
    var saving by remember { mutableStateOf(false) }
    var message by remember { mutableStateOf<Int?>(null) }
    fun edit(next: DayInput) {
        if (saving) return
        draft.type(next)
        message = null
    }
    fun save(next: DayInput?) {
        if (saving) return
        saving = true
        coroutine.launch {
            val success = store.save(day, mark, next)
            if (success && next == null) draft.show(DayInput(), mark) else if (success) draft.saved()
            message = if (!success) R.string.estimate_failed else if (next == null) null else R.string.estimate_saved
            saving = false
        }
    }
    WorkField(values.earned, { edit(values.copy(earned = it)) }, stringResource(R.string.estimate_earned))
    WorkField(values.fuel, { edit(values.copy(fuel = it)) }, stringResource(R.string.estimate_fuel))
    WorkField(values.weeklyRent, { edit(values.copy(weeklyRent = it)) }, stringResource(R.string.estimate_rent))
    WorkField(values.days, { edit(values.copy(days = it)) }, stringResource(R.string.estimate_days), KeyboardType.Number)
    WorkField(values.kilometres, { edit(values.copy(kilometres = it)) }, stringResource(R.string.estimate_distance))
    WorkField(values.costPerKm, { edit(values.copy(costPerKm = it)) }, stringResource(R.string.estimate_cost))
    WorkField(values.goal, { edit(values.copy(goal = it)) }, stringResource(R.string.estimate_goal))
    val result = values.estimate(mark)
    if (result == null) {
        if (values != DayInput()) Text(stringResource(R.string.estimate_invalid))
    } else {
        val format = NumberFormat.getCurrencyInstance(Locale.forLanguageTag("pt-BR"))
        fun money(value: Long) = format.format(value.toBigDecimal().movePointLeft(2))
        Text(stringResource(R.string.estimate_today), style = MaterialTheme.typography.labelLarge)
        Text(money(result.takeHome), style = MaterialTheme.typography.headlineMedium)
        Text(stringResource(R.string.estimate_parts, money(result.dailyRent), money(result.distanceCost)))
        Text(stringResource(R.string.estimate_rate, result.minimumPerKm?.let(::money) ?: "—"))
        result.progress?.let { percent ->
            Text(stringResource(R.string.estimate_progress, percent))
            LinearProgressIndicator(progress = { percent / 100f }, modifier = Modifier.fillMaxWidth())
        }
    }
    Button(onClick = { save(values) }, enabled = !saving && result != null, modifier = Modifier.fillMaxWidth()) {
        Text(stringResource(R.string.estimate_save))
    }
    OutlinedButton(onClick = { save(null) }, enabled = !saving, modifier = Modifier.fillMaxWidth()) {
        Text(stringResource(R.string.estimate_clear))
    }
    message?.let { Text(stringResource(it)) }
}
