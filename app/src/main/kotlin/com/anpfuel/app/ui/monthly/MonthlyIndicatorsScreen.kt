package com.anpfuel.app.ui.monthly

import android.content.Intent
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.automirrored.filled.ArrowForward
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import kotlinx.coroutines.launch
import androidx.compose.runtime.getValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.tooling.preview.Preview
import androidx.compose.ui.unit.dp
import androidx.hilt.navigation.compose.hiltViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.anpfuel.app.R
import com.anpfuel.app.ui.components.AnpScaffold
import com.anpfuel.app.ui.components.AnpTopAppBar
import com.anpfuel.app.ui.components.EmptyState
import com.anpfuel.app.ui.components.ErrorState
import com.anpfuel.app.ui.designsystem.TextButton
import com.anpfuel.app.ui.theme.AnpFuelTheme
import com.anpfuel.application.usecase.ledger.MonthlyVehicleIndicators
import com.anpfuel.domain.valueobject.DomainId
import com.anpfuel.app.ui.theme.AnpContainerDefaults
import java.time.YearMonth
import java.time.ZoneId
import java.util.Locale

@Composable
fun MonthlyIndicatorsScreen(
    vehicleId: String,
    onNavigateBack: () -> Unit,
    modifier: Modifier = Modifier,
    viewModel: MonthlyIndicatorsViewModel = hiltViewModel(),
) {
    val uiState by viewModel.uiState.collectAsStateWithLifecycle()
    val locale = LocalConfiguration.current.locales[0]
    val context = LocalContext.current

    LaunchedEffect(vehicleId) {
        val now = java.time.LocalDate.now()
        viewModel.load(DomainId.from(vehicleId), now.year, now.monthValue, ZoneId.systemDefault())
    }
    LaunchedEffect(uiState.exportCsv) {
        uiState.exportCsv?.let { csv ->
            val intent = Intent(Intent.ACTION_SEND).apply {
                type = "text/plain"
                putExtra(Intent.EXTRA_SUBJECT, context.getString(R.string.monthly_export_subject))
                putExtra(Intent.EXTRA_TEXT, csv)
            }
            context.startActivity(Intent.createChooser(intent, context.getString(R.string.monthly_export_title)))
            viewModel.onExportConsumed()
        }
    }

    MonthlyIndicatorsContent(
        uiState = uiState,
        locale = locale,
        onNavigateBack = onNavigateBack,
        onPreviousMonth = viewModel::previousMonth,
        onNextMonth = viewModel::nextMonth,
        onRetry = viewModel::reload,
        onExport = viewModel::prepareExport,
        onDismissError = viewModel::dismissError,
        onGarage = viewModel::garageReport,
        modifier = modifier,
    )
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun MonthlyIndicatorsContent(
    uiState: MonthlyIndicatorsUiState,
    locale: Locale,
    onNavigateBack: () -> Unit,
    onPreviousMonth: () -> Unit,
    onNextMonth: () -> Unit,
    onRetry: () -> Unit,
    onExport: () -> Unit,
    onDismissError: () -> Unit,
    onGarage: (suspend (Int, Int) -> List<MonthlyVehicleIndicators>?)? = null,
    modifier: Modifier = Modifier,
) {
    val sentences = rememberMonthlySentences(locale)
    val monthLabel = sentences.month(uiState.year, uiState.month)

    AnpScaffold(
        modifier = modifier.fillMaxSize(),
        containerColor = MaterialTheme.colorScheme.background,
        topBar = {
            AnpTopAppBar(
                title = {
                    Text(
                        text = uiState.vehicleName.ifBlank { stringResource(R.string.monthly_title) },
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                },
                onNavigateUp = onNavigateBack,
            )
        },
    ) { innerPadding ->
        Column(
            modifier = Modifier
                .fillMaxSize()
                .padding(innerPadding)
                .padding(horizontal = 16.dp, vertical = 8.dp)
                .verticalScroll(rememberScrollState()),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                IconButton(onClick = onPreviousMonth) {
                    Icon(
                        imageVector = Icons.AutoMirrored.Filled.ArrowBack,
                        contentDescription = stringResource(R.string.monthly_previous),
                    )
                }
                Text(text = monthLabel, style = MaterialTheme.typography.titleMedium)
                IconButton(onClick = onNextMonth) {
                    Icon(
                        imageVector = Icons.AutoMirrored.Filled.ArrowForward,
                        contentDescription = stringResource(R.string.monthly_next),
                    )
                }
            }
            if (uiState.isLoading) {
                CircularProgressIndicator(modifier = Modifier.align(Alignment.CenterHorizontally))
            } else if (uiState.rows.isEmpty()) {
                EmptyState(
                    message = stringResource(R.string.monthly_empty),
                    modifier = Modifier.fillMaxWidth(),
                )
            } else {
                uiState.rows.forEach { row ->
                    MonthlyIndicatorCard(row = row, sentences = sentences)
                }
                TextButton(onClick = onExport, modifier = Modifier.fillMaxWidth()) {
                    Text(text = stringResource(R.string.monthly_export))
                }
                if (onGarage != null) {
                    androidx.compose.runtime.key(uiState.year, uiState.month) {
                        GarageReportActions(uiState.year, uiState.month, sentences, onGarage)
                    }
                }
            }
            uiState.errorMessage?.let { message ->
                ErrorState(message = message, modifier = Modifier.fillMaxWidth(), onRetry = onDismissError)
            }
        }
    }
}

/** B-BR-PR26: every vehicle of the month in words, or as a spreadsheet. The driver picks where it goes. */
@Composable
private fun GarageReportActions(
    year: Int,
    month: Int,
    sentences: MonthlySentences,
    onGarage: suspend (Int, Int) -> List<MonthlyVehicleIndicators>?,
) {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val busy = remember { mutableStateOf(false) }
    val failed = remember { mutableStateOf(false) }

    fun share(write: (List<MonthlyVehicleIndicators>) -> String) {
        busy.value = true
        scope.launch {
            try {
                val rows = onGarage(year, month)
                failed.value = rows == null
                if (rows != null) {
                    val send = Intent(Intent.ACTION_SEND).setType("text/plain")
                        .putExtra(Intent.EXTRA_SUBJECT, context.getString(R.string.garage_name))
                        .putExtra(Intent.EXTRA_TEXT, write(rows))
                    context.startActivity(Intent.createChooser(send, context.getString(R.string.monthly_export_title)))
                }
            } finally {
                busy.value = false
            }
        }
    }

    Text(stringResource(R.string.garage_hint), style = MaterialTheme.typography.bodySmall)
    TextButton(
        enabled = !busy.value,
        modifier = Modifier.fillMaxWidth(),
        onClick = { share { rows -> sentences.report(year, month, rows) } },
    ) { Text(stringResource(R.string.garage_action)) }
    TextButton(
        enabled = !busy.value,
        modifier = Modifier.fillMaxWidth(),
        onClick = { share { rows -> garageSheet(YearMonth.of(year, month), rows) } },
    ) { Text(stringResource(R.string.garage_sheet)) }
    if (failed.value) Text(stringResource(R.string.garage_unavailable))
}

@Composable
private fun rememberMonthlySentences(locale: Locale): MonthlySentences {
    val context = LocalContext.current
    return remember(context, locale) { MonthlySentences(locale) { id, values -> context.getString(id, *values) } }
}

@Composable
private fun MonthlyIndicatorCard(row: MonthlyVehicleIndicators, sentences: MonthlySentences) {
    val containerColor = MaterialTheme.colorScheme.surfaceContainerLow
    Card(
        modifier = Modifier.fillMaxWidth(),
        colors = CardDefaults.cardColors(containerColor = containerColor),
        border = AnpContainerDefaults.borderStroke(containerColor),
    ) {
        Column(modifier = Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
            Text(text = row.vehicleName, style = MaterialTheme.typography.titleMedium)
            sentences.of(row).forEach { sentence ->
                Text(
                    text = sentence.text,
                    style = when (sentence.tone) {
                        MonthlyTone.BODY -> MaterialTheme.typography.bodyMedium
                        MonthlyTone.SMALL, MonthlyTone.MUTED -> MaterialTheme.typography.bodySmall
                    },
                    color = when (sentence.tone) {
                        MonthlyTone.MUTED -> MaterialTheme.colorScheme.onSurfaceVariant
                        else -> Color.Unspecified
                    },
                )
            }
        }
    }
}

@Preview(showBackground = true, name = "Monthly indicators")
@Composable
private fun MonthlyIndicatorsPreview() {
    AnpFuelTheme {
        MonthlyIndicatorsContent(
            uiState = MonthlyIndicatorsUiState(isLoading = false, vehicleName = "Gol", year = 2026, month = 3),
            locale = Locale.US,
            onNavigateBack = {},
            onPreviousMonth = {},
            onNextMonth = {},
            onRetry = {},
            onExport = {},
            onDismissError = {},
        )
    }
}
