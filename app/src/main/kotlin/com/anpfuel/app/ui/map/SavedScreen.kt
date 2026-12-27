package com.anpfuel.app.ui.map

import android.Manifest
import android.os.Build
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.Saver
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.runtime.getValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import androidx.core.content.ContextCompat
import androidx.hilt.navigation.compose.hiltViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.anpfuel.app.R
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.OutlinedButton
import com.anpfuel.app.ui.designsystem.TextButton
import com.anpfuel.application.usecase.mapsaved.ExchangeFormat
import com.anpfuel.domain.map.saved.SavedBounds
import com.anpfuel.domain.map.saved.SavedOwner
import com.anpfuel.domain.map.saved.SavedTripKind
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale

@Composable
private fun messageText(code: String?): String? = when (code) {
    null -> null
    "favorite-saved" -> stringResource(R.string.map25_msg_favorite_saved)
    "favorite-removed" -> stringResource(R.string.map25_msg_favorite_removed)
    "trip-saved" -> stringResource(R.string.map25_msg_trip_saved)
    "import-done" -> stringResource(R.string.map25_msg_import_done)
    "import-already" -> stringResource(R.string.map25_msg_import_already)
    "import-nothing-new" -> stringResource(R.string.map25_msg_import_nothing_new)
    "export-done" -> stringResource(R.string.map25_msg_export_done)
    "export-too-large" -> stringResource(R.string.map25_msg_export_too_large)
    "recording-full" -> stringResource(R.string.map25_msg_recording_full, SavedBounds.MAX_POINTS_PER_TRIP)
    "recording-saved" -> stringResource(R.string.map25_msg_recording_saved)
    "recording-discarded" -> stringResource(R.string.map25_msg_recording_discarded)
    "place-quota", "trip-quota" -> stringResource(R.string.map25_msg_quota, SavedBounds.MAX_PLACES, SavedBounds.MAX_TRIPS)
    "nothing-to-export" -> stringResource(R.string.map25_msg_nothing_to_export)
    "deleted-records-present" -> stringResource(R.string.map25_msg_deleted_present)
    "no-permission", "gps-off", "notification-blocked" -> stringResource(R.string.map25_msg_recording_blocked)
    "guidance-active" -> stringResource(R.string.map25_msg_guidance_active)
    "recording-exists" -> stringResource(R.string.map25_msg_recording_exists)
    else -> if (code.startsWith("xml-") || code.startsWith("archive-") || code.startsWith("file-") || code.startsWith("format-") ||
        code.startsWith("coordinate-") || code.startsWith("track-") || code.startsWith("too-many") || code.startsWith("duplicate")
    ) stringResource(R.string.map25_msg_file_refused) else stringResource(R.string.map25_msg_error)
}

/** The owner who asked must survive the system window over this screen, which can recreate it before it answers. */
private val AskingOwner = Saver<SavedOwner?, ArrayList<String>>(
    save = { asked -> asked?.let { arrayListOf(it.owner, it.origin) } },
    restore = { SavedOwner(it[0], it[1]) },
)

/**
 * MAP-25 saved places/trips: private, local-only list with explicit import/export through the system
 * file chooser and an explicit, owner-scoped track recorder. No file is read until the user picks it.
 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
fun SavedScreen(
    onBack: () -> Unit,
    onOpenTrip: (String) -> Unit = {},
    onOpenPremium: () -> Unit = {},
    modifier: Modifier = Modifier,
    viewModel: SavedViewModel = hiltViewModel(),
) {
    val ui by viewModel.ui.collectAsStateWithLifecycle()
    val serviceState by TripRecordingServiceState.state.collectAsStateWithLifecycle()
    val context = LocalContext.current
    val resolver = context.applicationContext.contentResolver
    // A point count tick is not a reason to reload every stored trip and place.
    LaunchedEffect(serviceState.active) { viewModel.refresh() }

    var pickingFor by rememberSaveable(stateSaver = AskingOwner) { mutableStateOf<SavedOwner?>(null) }
    val importer = rememberLauncherForActivityResult(ActivityResultContracts.OpenDocument()) { uri ->
        val owner = pickingFor
        pickingFor = null
        if (uri != null && owner != null) viewModel.readDocument(owner) { resolver.openInputStream(uri) }
    }
    val pending = ui.export
    val exporter = rememberLauncherForActivityResult(ActivityResultContracts.CreateDocument("*/*")) { uri ->
        if (uri != null && pending != null) {
            viewModel.writeDocument(pending) { resolver.openOutputStream(uri, "wt") }
        } else {
            viewModel.exportConsumed(null)
        }
    }
    LaunchedEffect(pending) {
        if (pending != null && pending.claimPicker()) {
            try {
                exporter.launch(pending.fileName)
            } catch (_: android.content.ActivityNotFoundException) {
                viewModel.exportConsumed("export-failed")
            }
        }
    }

    var recordingFor by rememberSaveable(stateSaver = AskingOwner) { mutableStateOf<SavedOwner?>(null) }
    var askingPermission by remember { mutableStateOf(false) }
    val permissions = rememberLauncherForActivityResult(ActivityResultContracts.RequestMultiplePermissions()) { grants ->
        val owner = recordingFor
        recordingFor = null
        askingPermission = false
        if (owner == null) {
            viewModel.refresh()
        } else if (grants[Manifest.permission.ACCESS_FINE_LOCATION] != true) {
            viewModel.exportConsumed("no-permission")
        } else if (Build.VERSION.SDK_INT >= 33 && grants[Manifest.permission.POST_NOTIFICATIONS] != true) {
            viewModel.exportConsumed("notification-blocked")
        } else {
            viewModel.startRecording(owner) {
                val name = "Trip " + SimpleDateFormat("yyyy-MM-dd HH:mm", Locale.US).format(Date())
                try {
                    ContextCompat.startForegroundService(context, TripRecordingService.startIntent(context, name, owner))
                } catch (_: IllegalStateException) {
                    viewModel.exportConsumed("recording-failed")
                } catch (_: SecurityException) {
                    viewModel.exportConsumed("no-permission")
                }
            }
        }
    }

    LazyColumn(
        modifier.fillMaxSize().testTag(if (ui.loading) "saved-loading" else "saved-list"),
        contentPadding = PaddingValues(16.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        item("controls") {
            Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
                Text(stringResource(R.string.map25_title), style = MaterialTheme.typography.titleLarge)
                Text(stringResource(R.string.map25_privacy), style = MaterialTheme.typography.bodySmall)
                messageText(ui.message ?: serviceState.error)?.let {
                    Text(it, color = MaterialTheme.colorScheme.primary, modifier = Modifier.testTag("saved-message"))
                }

                val displayedOwner = ui.owner
                val recording = ui.recording
                Text(stringResource(R.string.map25_recording_title), style = MaterialTheme.typography.titleMedium)
                Text(stringResource(R.string.map25_recording_notice), style = MaterialTheme.typography.bodySmall)
                if (recording == null || displayedOwner == null) {
                    Button(
                        enabled = displayedOwner != null && !serviceState.active && !askingPermission,
                        onClick = {
                            recordingFor = displayedOwner
                            askingPermission = true
                            val needed = buildList {
                                add(Manifest.permission.ACCESS_FINE_LOCATION)
                                if (Build.VERSION.SDK_INT >= 33) add(Manifest.permission.POST_NOTIFICATIONS)
                            }
                            permissions.launch(needed.toTypedArray())
                        },
                        modifier = Modifier.heightIn(min = 48.dp).testTag("saved-record-start"),
                    ) { Text(stringResource(R.string.map25_record_start)) }
                } else {
                    val stateText = if (ui.interrupted && !serviceState.active) R.string.map25_recording_interrupted else R.string.map25_recording_active
                    Text(stringResource(stateText, if (serviceState.active) serviceState.points else recording.pointCount), modifier = Modifier.testTag("saved-recording-state"))
                    FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        Button(
                            onClick = {
                                if (serviceState.active) context.startService(TripRecordingService.stopIntent(context, save = true, id = recording.id))
                                else viewModel.finishRecording(displayedOwner, recording.id, save = true)
                            },
                            modifier = Modifier.heightIn(min = 48.dp).testTag("saved-record-stop"),
                        ) { Text(stringResource(R.string.map25_record_stop_save)) }
                        OutlinedButton(
                            onClick = {
                                if (serviceState.active) context.startService(TripRecordingService.stopIntent(context, save = false, id = recording.id))
                                else viewModel.finishRecording(displayedOwner, recording.id, save = false)
                            },
                            modifier = Modifier.heightIn(min = 48.dp).testTag("saved-record-discard"),
                        ) { Text(stringResource(R.string.map25_record_discard)) }
                    }
                }

                FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    Button(
                        enabled = ui.owner != null,
                        onClick = {
                            pickingFor = ui.owner
                            try {
                                importer.launch(arrayOf("*/*"))
                            } catch (_: android.content.ActivityNotFoundException) {
                                pickingFor = null
                                viewModel.exportConsumed("file-unavailable")
                            }
                        },
                        modifier = Modifier.heightIn(min = 48.dp).testTag("saved-import"),
                    ) { Text(stringResource(R.string.map25_import)) }
                    OutlinedButton(
                        onClick = { viewModel.prepareExport(ExchangeFormat.GPX) },
                        enabled = ui.places.isNotEmpty() || ui.trips.isNotEmpty(),
                        modifier = Modifier.heightIn(min = 48.dp).testTag("saved-export-gpx"),
                    ) { Text(stringResource(R.string.map25_export_gpx)) }
                    OutlinedButton(
                        onClick = { viewModel.prepareExport(ExchangeFormat.KML) },
                        enabled = ui.places.isNotEmpty() || ui.trips.isNotEmpty(),
                        modifier = Modifier.heightIn(min = 48.dp).testTag("saved-export-kml"),
                    ) { Text(stringResource(R.string.map25_export_kml)) }
                }

                Text(stringResource(R.string.map25_places), style = MaterialTheme.typography.titleMedium)
                if (ui.places.isEmpty()) Text(stringResource(R.string.map25_empty), style = MaterialTheme.typography.bodySmall)
            }
        }
        items(ui.places, key = { "place-${it.id}" }) { place ->
            FlowRow(Modifier.fillMaxWidth().testTag("saved-place-${place.id}"), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                Text(place.name, modifier = Modifier.fillMaxWidth().padding(top = 12.dp))
                TextButton(onClick = { viewModel.prepareExport(ExchangeFormat.GPX, placeId = place.id) }, modifier = Modifier.heightIn(min = 48.dp)) {
                    Text(stringResource(R.string.map25_export_one))
                }
                TextButton(onClick = { viewModel.deletePlace(place.id) }, modifier = Modifier.heightIn(min = 48.dp).testTag("saved-delete-place-${place.id}")) {
                    Text(stringResource(R.string.map25_delete))
                }
            }
            if (place.stationId != null) {
                androidx.compose.runtime.key(place.id) { FavoriteWatchAction(place, onOpenPremium) }
            }
        }

        item("trips") {
            Text(stringResource(R.string.map25_trips), style = MaterialTheme.typography.titleMedium)
            if (ui.trips.isEmpty()) Text(stringResource(R.string.map25_empty), style = MaterialTheme.typography.bodySmall)
        }
        items(ui.trips, key = { "trip-${it.id}" }) { trip ->
            val kind = stringResource(
                when (trip.kind) {
                    SavedTripKind.ROUTE_PLAN -> R.string.map25_kind_plan
                    SavedTripKind.RECORDED_TRACK -> R.string.map25_kind_recorded
                    SavedTripKind.IMPORTED_TRACK -> R.string.map25_kind_imported
                },
            )
            FlowRow(Modifier.fillMaxWidth().testTag("saved-trip-${trip.id}"), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                Text("${trip.name} · $kind · ${stringResource(R.string.map25_points, trip.pointCount)}", modifier = Modifier.fillMaxWidth().padding(top = 12.dp))
                if (trip.kind == SavedTripKind.ROUTE_PLAN) {
                    TextButton(
                        onClick = { onOpenTrip(trip.id) },
                        modifier = Modifier.heightIn(min = 48.dp).testTag("saved-open-trip"),
                    ) { Text(stringResource(R.string.map25_open)) }
                }
                TextButton(onClick = { viewModel.prepareExport(ExchangeFormat.GPX, tripId = trip.id) }, modifier = Modifier.heightIn(min = 48.dp)) {
                    Text(stringResource(R.string.map25_export_one))
                }
                TextButton(onClick = { viewModel.deleteTrip(trip.id) }, modifier = Modifier.heightIn(min = 48.dp).testTag("saved-delete-trip-${trip.id}")) {
                    Text(stringResource(R.string.map25_delete))
                }
            }
        }
        item("back") {
            Button(onClick = onBack, modifier = Modifier.fillMaxWidth().heightIn(min = 48.dp).testTag("saved-back")) {
                Text(stringResource(R.string.map_downloads_ok))
            }
        }
    }

    ui.pendingDeletedImport?.let { bytes ->
        AlertDialog(
            onDismissRequest = viewModel::dismissDeletedImport,
            title = { Text(stringResource(R.string.map25_reimport_title)) },
            text = { Text(stringResource(R.string.map25_reimport_body)) },
            confirmButton = {
                TextButton(onClick = { viewModel.importFile(bytes, confirmDeleted = true) }, modifier = Modifier.testTag("saved-reimport-confirm")) {
                    Text(stringResource(R.string.map25_reimport_confirm))
                }
            },
            dismissButton = {
                TextButton(onClick = viewModel::dismissDeletedImport) { Text(stringResource(R.string.action_cancel)) }
            },
        )
    }
}
