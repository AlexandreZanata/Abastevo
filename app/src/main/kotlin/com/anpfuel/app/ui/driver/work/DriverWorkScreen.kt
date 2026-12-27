package com.anpfuel.app.ui.driver.work

import android.Manifest
import android.content.pm.PackageManager
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import androidx.core.content.ContextCompat
import androidx.compose.ui.platform.LocalContext
import androidx.hilt.navigation.compose.hiltViewModel
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LifecycleEventEffect
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.anpfuel.app.R
import com.anpfuel.app.mapper.LedgerValueFormatter
import com.anpfuel.app.ui.components.AnpScaffold
import com.anpfuel.app.ui.components.AnpTopAppBar
import com.anpfuel.app.ui.components.LoadingState
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.FilterChip
import com.anpfuel.app.ui.designsystem.OutlinedButton
import com.anpfuel.app.ui.theme.AnpContainerDefaults
import java.time.LocalDate
import java.time.format.DateTimeFormatter
import java.util.Locale
import java.util.Date
import java.text.DateFormat

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun DriverWorkScreen(
    vehicleId: String,
    onNavigateBack: () -> Unit,
    modifier: Modifier = Modifier,
    viewModel: DriverWorkViewModel = hiltViewModel(),
) {
    val state by viewModel.uiState.collectAsStateWithLifecycle()
    val context = LocalContext.current
    val permission = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { granted -> if (granted) viewModel.startGps() }
    val startGps = {
        if (ContextCompat.checkSelfPermission(context, Manifest.permission.ACCESS_FINE_LOCATION) == PackageManager.PERMISSION_GRANTED) {
            viewModel.startGps()
        } else permission.launch(Manifest.permission.ACCESS_FINE_LOCATION)
    }
    key(vehicleId) {
        LifecycleEventEffect(Lifecycle.Event.ON_RESUME) { viewModel.load(vehicleId) }
    }
    AnpScaffold(
        modifier = modifier.fillMaxSize(), containerColor = MaterialTheme.colorScheme.background,
        topBar = { AnpTopAppBar(title = { Text(stringResource(R.string.driver_hub_open_work)) }, onNavigateUp = onNavigateBack) },
    ) { padding ->
        when {
            state.loading -> LoadingState(modifier = Modifier.padding(padding))
            else -> Column(
                modifier = Modifier.fillMaxSize().padding(padding).verticalScroll(rememberScrollState()).padding(16.dp),
                verticalArrangement = Arrangement.spacedBy(20.dp),
            ) {
                state.message?.let { message ->
                    Card(
                        modifier = Modifier.fillMaxWidth(),
                        colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.errorContainer),
                    ) {
                        Column(Modifier.padding(16.dp)) {
                            Text(message, modifier = Modifier.semantics { liveRegion = LiveRegionMode.Polite })
                            OutlinedButton(onClick = viewModel::clearMessage) { Text("Fechar") }
                        }
                    }
                }
                if (state.shiftBlocked) {
                    if (state.vehicleRemoved) {
                        WorkHeading(stringResource(
                            if (state.removedShiftClosed) R.string.driver_removed_closed else R.string.driver_removed_unavailable,
                        ))
                    }
                    Button(onClick = onNavigateBack, modifier = workButton) {
                        Text(stringResource(R.string.driver_removed_return))
                    }
                    return@Column
                }
                ShiftCard(state, vehicleId, viewModel, startGps, viewModel::stopGps)
                if (state.vehicleRemoved) return@Column
                DayEstimateCard(vehicleId, viewModel)
                EarningsCard(vehicleId, viewModel)
                PayoutCard(vehicleId, viewModel)
                WorkHeading("Conferir resultados")
                SummaryCard(state)
                ResultCard(state, viewModel)
                ReconciliationCard(vehicleId, state, viewModel)
                WorkHeading("Planejamento")
                CostCard(vehicleId, state, viewModel)
                GoalCard(vehicleId, state, viewModel)
                MaintenanceCard(vehicleId, state, viewModel)
                MotorOilCard()
            }
        }
    }
}

@Composable
private fun WorkHeading(title: String) {
    Text(
        title,
        modifier = Modifier.semantics { heading() },
        style = MaterialTheme.typography.titleMedium,
    )
}

@Composable
internal fun WorkSection(
    title: String,
    description: String? = null,
    content: @Composable ColumnScope.() -> Unit,
) {
    val surface = MaterialTheme.colorScheme.surfaceContainerLow
    Card(
        modifier = Modifier.fillMaxWidth(),
        shape = AnpContainerDefaults.containerShape(),
        colors = CardDefaults.cardColors(containerColor = surface),
        border = AnpContainerDefaults.borderStroke(surface),
    ) {
        Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            WorkHeading(title)
            description?.let {
                Text(it, style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
            content()
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun WorkChoice(title: String, words: List<Pair<String, String>>, chosen: String, onChoose: (String) -> Unit) {
    Column(Modifier.fillMaxWidth()) {
        Text(title, style = MaterialTheme.typography.labelLarge)
        FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            words.forEach { (code, word) ->
                FilterChip(selected = code == chosen, onClick = { onChoose(code) }, label = { Text(word) })
            }
        }
    }
}

@Composable
internal fun WorkField(
    value: String,
    onValueChange: (String) -> Unit,
    label: String,
    keyboard: KeyboardType = KeyboardType.Decimal,
) {
    OutlinedTextField(
        value = value,
        onValueChange = onValueChange,
        modifier = Modifier.fillMaxWidth(),
        label = { Text(label) },
        singleLine = true,
        keyboardOptions = KeyboardOptions(keyboardType = keyboard),
    )
}

private val brazil = Locale("pt", "BR")

/** Metres as km; a value that is not known is a dash, never zero. */
private fun kilometres(metres: Long?): String = metres?.let { "${LedgerValueFormatter.kilometres(it, brazil)} km" } ?: "—"

private fun brazilianDate(value: LocalDate): String = value.format(DateTimeFormatter.ofPattern("dd/MM/yyyy", brazil))

private val workButton = Modifier.fillMaxWidth().heightIn(min = 48.dp)

@Composable
private fun ShiftCard(state: DriverWorkState, vehicleId: String, vm: DriverWorkViewModel, onStartGps: () -> Unit, onStopGps: () -> Unit) {
    var startKm by remember(vehicleId) { mutableStateOf("") }
    var endKm by remember(state.shift?.shiftId) { mutableStateOf("") }
    val shift = state.shift
    val status = when {
        state.vehicleRemoved -> stringResource(R.string.driver_removed_body)
        shift == null || shift.state == "CLOSED" -> "Nenhum turno ativo. Informe a quilometragem atual do veículo para começar."
        else -> {
            val label = if (shift.state == "PAUSED") "Turno pausado" else "Turno em andamento"
            "$label · ${state.activeMillis / 60000} min registrados"
        }
    }
    val title = if (state.vehicleRemoved) stringResource(R.string.driver_removed_heading) else "Controle do turno"
    WorkSection(title, status) {
        if (shift == null || shift.state == "CLOSED") {
            WorkField(startKm, { startKm = it }, "Hodômetro inicial (km)")
            Button(onClick = { vm.start(vehicleId, startKm) }, modifier = workButton, enabled = startKm.isNotBlank()) {
                Text("Iniciar turno")
            }
        } else {
            if (!state.vehicleRemoved) {
                when (shift.state) {
                    "RUNNING" -> Button(onClick = { vm.pause(vehicleId) }, modifier = workButton) { Text("Pausar") }
                    "PAUSED" -> Button(onClick = { vm.resume(vehicleId) }, modifier = workButton) { Text("Retomar") }
                }
                HorizontalDivider()
            }
            WorkHeading("Encerramento")
            Text("Informe a leitura do painel ao terminar.", style = MaterialTheme.typography.bodyMedium)
            WorkField(endKm, { endKm = it }, "Hodômetro final (km)")
            OutlinedButton(onClick = { vm.end(vehicleId, endKm) }, modifier = workButton, enabled = endKm.isNotBlank()) {
                Text("Encerrar turno")
            }
            state.gaps.filter { !it.reviewed || it.reviewedWorkMillis == null }.forEach { gap ->
                key(gap.gapId) {
                    var reviewedMinutes by remember(gap.gapId) { mutableStateOf("") }
                    val formatter = DateFormat.getDateTimeInstance(DateFormat.SHORT, DateFormat.SHORT)
                    val previous = formatter.format(Date(gap.previousUtcMillis))
                    val next = formatter.format(Date(gap.nextUtcMillis))
                    Text("Lacuna pendente: ${DriverWorkWords.gap(gap.reason)}. Revise o tempo antes de encerrar.")
                    Text("Último registro: $previous · Retomada: $next (horário local)")
                    if (gap.nextUtcMillis < gap.previousUtcMillis) Text("Relógio regressivo: duração da lacuna desconhecida.")
                    WorkField(reviewedMinutes, { reviewedMinutes = it }, "Minutos trabalhados confirmados", KeyboardType.Number)
                    OutlinedButton(
                        onClick = { vm.reviewGap(vehicleId, gap.gapId, reviewedMinutes); reviewedMinutes = "" },
                        modifier = workButton,
                    ) {
                        Text("Confirmar revisão da lacuna")
                    }
                }
            }
            if (state.vehicleRemoved) return@WorkSection
            HorizontalDivider()
            WorkHeading("Distância por GPS")
            Text("Opcional. Inicie o registro durante o turno para estimar a distância.", style = MaterialTheme.typography.bodyMedium)
            OutlinedButton(onClick = onStartGps, modifier = workButton, enabled = shift.state == "RUNNING") {
                Text("Iniciar registro por GPS")
            }
            OutlinedButton(onClick = onStopGps, modifier = workButton) { Text("Parar registro por GPS") }
        }
    }
}

@Composable
private fun EarningsCard(vehicleId: String, vm: DriverWorkViewModel) {
    var platform by remember(vehicleId) { mutableStateOf("UBER") }
    var otherPlatform by remember(vehicleId) { mutableStateOf("") }
    var net by remember(vehicleId) { mutableStateOf("") }
    var tips by remember(vehicleId) { mutableStateOf("") }
    var fees by remember(vehicleId) { mutableStateOf("") }
    WorkSection("Registrar ganhos", "Informe a plataforma e o valor líquido do dia. Preencha gorjetas e taxas se quiser detalhar o ganho.") {
        WorkChoice("Plataforma", DriverWorkWords.platforms, platform) { platform = it }
        if (platform == DriverWorkWords.OTHER) {
            WorkField(otherPlatform, { otherPlatform = it }, "Nome da plataforma (opcional)", KeyboardType.Text)
        }
        WorkField(net, { net = it }, "Valor líquido (R$)")
        WorkField(tips, { tips = it }, "Gorjetas (R$, opcional)")
        WorkField(fees, { fees = it }, "Taxas (R$, opcional)")
        Button(
            onClick = { vm.saveEarning(vehicleId, DriverWorkWords.chosen(platform, otherPlatform), net, tips, fees) },
            modifier = workButton,
            enabled = net.isNotBlank(),
        ) {
            Text("Salvar ganho")
        }
    }
}

@Composable
private fun PayoutCard(vehicleId: String, vm: DriverWorkViewModel) {
    var amount by remember { mutableStateOf("") }
    WorkSection("Repasse recebido", "Registre o dinheiro transferido pela plataforma. O repasse fica separado dos ganhos.") {
        WorkField(amount, { amount = it }, "Valor do repasse (R$)")
        Button(onClick = { vm.savePayout(vehicleId, amount, "PAYOUT") }, modifier = workButton, enabled = amount.isNotBlank()) {
            Text("Registrar repasse")
        }
    }
}

@Composable
private fun CostCard(vehicleId: String, state: DriverWorkState, vm: DriverWorkViewModel) {
    var ownership by remember { mutableStateOf(DriverWorkWords.choice(DriverWorkWords.ownerships, state.cost?.ownership)) }
    var amount by remember { mutableStateOf("") }
    var personal by remember { mutableStateOf("0") }
    WorkSection("Custo do veículo") {
        WorkChoice("Posse do veículo", DriverWorkWords.ownerships, ownership) { ownership = it }
        WorkField(amount, { amount = it }, "Valor mensal (R$)")
        WorkField(personal, { personal = it }, "Uso pessoal (%)", KeyboardType.Number)
        Text("Estimativa separada do gasto real; o combustível não é tratado como consumo do turno.")
        Button(onClick = { vm.saveCost(vehicleId, ownership, amount, personal) }, modifier = workButton) { Text("Salvar configuração") }
    }
}

@Composable
private fun SummaryCard(state: DriverWorkState) {
    val earned = state.earnings.sumOf { it.netCentavos ?: 0L }
    val payouts = state.payouts.sumOf { it.amountCentavos }
    WorkSection("Resumo local") {
        Text("Ganhos: R$ ${"%.2f".format(Locale("pt", "BR"), earned / 100.0)}")
        Text("Repasses: R$ ${"%.2f".format(Locale("pt", "BR"), payouts / 100.0)}")
        Text("Distâncias registradas: ${state.distances.size}")
        Text("Ganhos e repasses são registrados separadamente.")
    }
}

@Composable
private fun ReconciliationCard(vehicleId: String, state: DriverWorkState, vm: DriverWorkViewModel) {
    var basis by remember { mutableStateOf("ODOMETER") }
    var odo by remember { mutableStateOf("") }
    var gps by remember { mutableStateOf("") }
    var paid by remember { mutableStateOf("") }
    var personal by remember { mutableStateOf("") }
    WorkSection("Conciliação de distância") {
        WorkChoice("Base", DriverWorkWords.bases, basis) { basis = it }
        WorkField(odo, { odo = it }, "Km rodados no dia (hodômetro)")
        WorkField(gps, { gps = it }, "GPS (km, opcional)")
        WorkField(paid, { paid = it }, "Km pagos")
        WorkField(personal, { personal = it }, "Km pessoais")
        Button(onClick = { vm.saveReconciliation(vehicleId, basis, odo, gps, paid, personal) }, modifier = workButton) { Text("Salvar conciliação") }
        state.reconciliations.firstOrNull()?.let {
            val status = if (it.complete) "completa" else "incompleta"
            Text("Última: total ${kilometres(it.odometerMetres ?: it.gpsMetres)} · pagos ${kilometres(it.paidMetres)} · vazios ${kilometres(it.emptyMetres)} · $status")
        }
    }
}

@Composable
private fun ResultCard(state: DriverWorkState, vm: DriverWorkViewModel) {
    val result = vm.recordedResult()
    WorkSection("Resultado registrado") {
        Text("Ganhos: R$ ${"%.2f".format(Locale("pt", "BR"), state.earnings.sumOf { it.netCentavos ?: 0L } / 100.0)}")
        Text("Custo configurado (estimado): R$ ${"%.2f".format(Locale("pt", "BR"), (state.cost?.monthlyAmountCentavos ?: 0L) / 100.0)}")
        Text("Resultado estimado: R$ ${"%.2f".format(Locale("pt", "BR"), result / 100.0)}")
        Text("O resultado usa os ganhos registrados e o custo estimado.")
        val rate = DriverWorkViewModel.dayEarnings(state.earnings, state.reconciliations.firstOrNull())
        Text(
            if (rate == null) {
                "Ganhos por km: indisponível sem ganho e distância salvos no mesmo dia"
            } else {
                "Ganhos por km em ${brazilianDate(rate.day)}: R$ ${"%.2f".format(brazil, rate.centavosPerKm / 100.0)}"
            },
        )
    }
}

@Composable
private fun GoalCard(vehicleId: String, state: DriverWorkState, vm: DriverWorkViewModel) {
    var period by remember { mutableStateOf("DAILY") }
    var target by remember { mutableStateOf("") }
    WorkSection("Metas") {
        WorkChoice("Período", DriverWorkWords.periods, period) { period = it }
        WorkField(target, { target = it }, "Meta (R$)")
        Button(onClick = { vm.saveGoal(vehicleId, period, "RESULT", target) }, modifier = workButton) { Text("Salvar meta") }
        state.goals.firstOrNull()?.let { Text("${DriverWorkWords.read(DriverWorkWords.periods, it.period)}: R$ ${"%.2f".format(Locale("pt", "BR"), it.targetCentavos / 100.0)} · progresso usa resultado local") }
    }
}

@Composable
private fun MaintenanceCard(vehicleId: String, state: DriverWorkState, vm: DriverWorkViewModel) {
    var kind by remember { mutableStateOf("OIL") }
    var otherKind by remember { mutableStateOf("") }
    var interval by remember { mutableStateOf("") }
    var days by remember { mutableStateOf("") }
    var baseline by remember { mutableStateOf("") }
    WorkSection("Manutenção") {
        WorkChoice("Tipo", DriverWorkWords.services, kind) { kind = it }
        if (kind == DriverWorkWords.OTHER) WorkField(otherKind, { otherKind = it }, "Nome do serviço (opcional)", KeyboardType.Text)
        WorkField(interval, { interval = it }, "Intervalo (km)")
        WorkField(days, { days = it }, "Intervalo (dias)", KeyboardType.Number)
        WorkField(baseline, { baseline = it }, "Km atual/base")
        Button(onClick = { vm.saveMaintenance(vehicleId, DriverWorkWords.chosen(kind, otherKind), interval, days, baseline) }, modifier = workButton) { Text("Salvar plano") }
        state.maintenance.forEach { item ->
            key(item.itemId) {
                var serviceKm by remember { mutableStateOf("") }
                HorizontalDivider()
                Text("${DriverWorkWords.read(DriverWorkWords.services, item.kind)}: próximo ${kilometres(item.nextDueKm)} / ${item.nextDueDay?.let { brazilianDate(LocalDate.parse(it)) } ?: "—"}")
                WorkField(serviceKm, { serviceKm = it }, "Km do serviço realizado")
                OutlinedButton(onClick = { vm.markService(vehicleId, item, serviceKm) }, modifier = workButton) {
                    Text("Marcar serviço realizado")
                }
            }
        }
    }
}
