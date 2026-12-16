package com.anpfuel.app.ui.community

import android.graphics.Bitmap
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.PickVisualMediaRequest
import androidx.activity.result.contract.ActivityResultContracts.PickVisualMedia
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.filled.ChevronRight
import androidx.compose.material.icons.filled.Close
import androidx.compose.material.icons.filled.Flag
import androidx.compose.material.icons.filled.Person
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import androidx.hilt.navigation.compose.hiltViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.anpfuel.app.R
import com.anpfuel.app.navigation.Routes
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.OutlinedButton
import com.anpfuel.app.ui.theme.AnpContainerDefaults
import com.anpfuel.domain.community.DriverArea
import com.anpfuel.domain.community.DriverPhoto
import com.anpfuel.domain.community.DriverPhotoReason
import com.anpfuel.domain.community.DriverPhotoReport
import com.anpfuel.domain.community.DriverProfile
import com.anpfuel.domain.community.FeedCity
import java.text.NumberFormat
import kotlinx.coroutines.CancellationException

@Composable
internal fun CommunityDriversDialog(
    city: FeedCity?,
    onClose: () -> Unit,
    onNavigate: (String) -> Unit,
    viewModel: CommunityDriversViewModel = hiltViewModel(),
) {
    val state by viewModel.state.collectAsStateWithLifecycle()
    LaunchedEffect(city) { viewModel.open(city) }
    val picker = rememberLauncherForActivityResult(PickVisualMedia()) { viewModel.picked(it) }
    val pick = {
        viewModel.beginPick()
        try {
            picker.launch(PickVisualMediaRequest(PickVisualMedia.ImageOnly))
        } catch (_: Exception) {
            viewModel.picked(null, failed = true)
        }
    }
    val back = { if (!viewModel.back()) onClose() }
    fun navigate(route: String) {
        viewModel.close()
        onNavigate(route)
    }

    Dialog(onDismissRequest = back, properties = DialogProperties(usePlatformDefaultWidth = false)) {
        val list = state.page == DriverPage.RANKING
        val title = when (state.page) {
            DriverPage.RANKING -> R.string.drivers_ranking
            DriverPage.PROFILE -> R.string.drivers_public
            DriverPage.MINE -> R.string.drivers_mine
            DriverPage.PREVIEW -> R.string.drivers_preview
            DriverPage.REMOVE -> R.string.drivers_remove
            DriverPage.REPORT -> R.string.drivers_report
        }
        Surface(modifier = Modifier.fillMaxSize(), color = MaterialTheme.colorScheme.surface) {
            Column(Modifier.fillMaxSize().safeDrawingPadding()) {
                Row(
                    Modifier.fillMaxWidth().padding(8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    IconButton(onClick = back, enabled = !state.sending) {
                        Icon(
                            if (list) Icons.Default.Close else Icons.AutoMirrored.Filled.ArrowBack,
                            stringResource(if (list) R.string.feed_close else R.string.action_back),
                        )
                    }
                    Text(
                        stringResource(title),
                        style = MaterialTheme.typography.titleLarge,
                        modifier = Modifier.weight(1f).semantics { heading() },
                    )
                }
                HorizontalDivider()
                key(state.page) {
                    LazyColumn(
                        Modifier.fillMaxSize(),
                        contentPadding = PaddingValues(16.dp),
                        verticalArrangement = Arrangement.spacedBy(12.dp),
                        horizontalAlignment = Alignment.CenterHorizontally,
                    ) {
                        if (list) {
                            item {
                                AreaSelector(city, state.area, viewModel::ranking) { navigate(Routes.LOCATION) }
                            }
                            item {
                                Button(onClick = { viewModel.profile(null) }, modifier = Modifier.fillMaxWidth()) {
                                    Icon(Icons.Default.Person, null, Modifier.size(20.dp))
                                    Spacer(Modifier.width(8.dp))
                                    Text(stringResource(R.string.drivers_mine))
                                }
                            }
                        }
                        when {
                            state.busy -> item { CircularProgressIndicator() }
                            state.issue == DriverIssue.SIGN_IN -> item {
                                Button(onClick = { navigate(Routes.PROFILE) }, modifier = Modifier.fillMaxWidth()) {
                                    Text(stringResource(R.string.profile_action_sign_in))
                                }
                            }
                            state.issue == DriverIssue.NETWORK -> item {
                                Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
                                    Text(stringResource(R.string.drivers_error))
                                    OutlinedButton(onClick = viewModel::retry, modifier = Modifier.fillMaxWidth()) {
                                        Text(stringResource(R.string.feed_retry))
                                    }
                                }
                            }
                            list && state.rows.isEmpty() -> item { Text(stringResource(R.string.drivers_empty)) }
                            list -> itemsIndexed(state.rows, key = { _, driver -> driver.alias }) { index, driver ->
                                RankedDriver(index + 1, driver, viewModel)
                            }
                            state.confirming -> item { ConfirmPhoto(state.preview, viewModel) }
                            state.page == DriverPage.REPORT -> item { ReportPhoto(state, viewModel) }
                            else -> state.profile?.let { driver ->
                                item { PublicDriver(driver, viewModel) }
                                if (state.owner != null) {
                                    if (state.issue == DriverIssue.IMAGE) item { PhotoFailure() }
                                    if (state.issue == DriverIssue.REMOVED) item {
                                        PhotoFailure(R.string.drivers_photo_removed)
                                    }
                                    item {
                                        Button(onClick = pick, modifier = Modifier.fillMaxWidth()) {
                                            Text(stringResource(R.string.drivers_pick))
                                        }
                                    }
                                    if (driver.hasPhoto) item {
                                        OutlinedButton(onClick = viewModel::askRemoval, modifier = Modifier.fillMaxWidth()) {
                                            Text(stringResource(R.string.drivers_remove))
                                        }
                                    }
                                } else if (driver.hasPhoto) item {
                                    OutlinedButton(onClick = viewModel::askReport, modifier = Modifier.fillMaxWidth()) {
                                        Icon(Icons.Default.Flag, null, Modifier.size(20.dp))
                                        Spacer(Modifier.width(8.dp))
                                        Text(stringResource(R.string.drivers_report))
                                    }
                                }
                            }
                        }
                    }
                }
            }
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun AreaSelector(city: FeedCity?, selected: DriverArea, onSelect: (DriverArea) -> Unit, onCity: () -> Unit) {
    Column(Modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            for (area in DriverArea.entries) {
                val label = when (area) {
                    DriverArea.CITY -> R.string.drivers_city
                    DriverArea.STATE -> R.string.drivers_state
                    DriverArea.BRAZIL -> R.string.drivers_brazil
                }
                FilterChip(
                    selected = selected == area,
                    onClick = { if (area != DriverArea.BRAZIL && city == null) onCity() else onSelect(area) },
                    label = { Text(stringResource(label)) },
                )
            }
        }
        if (city == null) {
            OutlinedButton(onClick = onCity, modifier = Modifier.fillMaxWidth()) {
                Text(stringResource(R.string.feed_choose_city))
            }
        } else {
            val name = when (selected) {
                DriverArea.CITY -> "${city.name}, ${city.state.abbreviation}"
                DriverArea.STATE -> city.state.displayName
                DriverArea.BRAZIL -> stringResource(R.string.drivers_brazil)
            }
            Text(name, style = MaterialTheme.typography.titleMedium)
        }
        Text(
            stringResource(R.string.drivers_rules),
            style = MaterialTheme.typography.bodyMedium,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
    }
}

@Composable
private fun RankedDriver(position: Int, driver: DriverProfile, viewModel: CommunityDriversViewModel) {
    val color = MaterialTheme.colorScheme.surfaceContainerLow
    Card(
        onClick = { viewModel.profile(driver) },
        modifier = Modifier.fillMaxWidth(),
        shape = AnpContainerDefaults.containerShape(),
        colors = CardDefaults.cardColors(containerColor = color),
        border = AnpContainerDefaults.borderStroke(color),
    ) {
        Row(
            Modifier.fillMaxWidth().padding(12.dp),
            horizontalArrangement = Arrangement.spacedBy(10.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text(position.toString(), style = MaterialTheme.typography.titleMedium)
            Avatar(driver, true, viewModel)
            Column(Modifier.weight(1f)) {
                Text(driver.alias, style = MaterialTheme.typography.titleSmall)
                Text(
                    stringResource(R.string.drivers_count, NumberFormat.getIntegerInstance().format(driver.contributions)),
                    style = MaterialTheme.typography.bodyMedium,
                )
            }
            Icon(Icons.Default.ChevronRight, null)
        }
    }
}

@Composable
private fun PublicDriver(driver: DriverProfile, viewModel: CommunityDriversViewModel) {
    val color = MaterialTheme.colorScheme.surfaceContainerLow
    Surface(
        modifier = Modifier.fillMaxWidth(),
        color = color,
        shape = AnpContainerDefaults.containerShape(),
        border = AnpContainerDefaults.borderStroke(color),
    ) {
        Column(
            Modifier.padding(20.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
        ) {
            Avatar(driver, false, viewModel)
            Text(driver.alias, style = MaterialTheme.typography.titleMedium)
            Text(NumberFormat.getIntegerInstance().format(driver.contributions), style = MaterialTheme.typography.displaySmall)
            Text(stringResource(R.string.drivers_total), textAlign = TextAlign.Center)
        }
    }
}

@Composable
private fun Avatar(driver: DriverProfile, thumbnail: Boolean, viewModel: CommunityDriversViewModel) {
    var bitmap by remember(driver, thumbnail) { mutableStateOf<Bitmap?>(null) }
    LaunchedEffect(driver, thumbnail) {
        if (driver.hasPhoto) bitmap = try {
            viewModel.image(driver, thumbnail)
        } catch (cancelled: CancellationException) {
            throw cancelled
        } catch (_: Exception) {
            null
        }
    }
    val size = if (thumbnail) 44.dp else 132.dp
    val modifier = Modifier.size(size).clip(CircleShape)
    bitmap?.let {
        Image(it.asImageBitmap(), null, modifier, contentScale = ContentScale.Crop)
    } ?: Box(modifier.background(MaterialTheme.colorScheme.secondaryContainer), contentAlignment = Alignment.Center) {
        Icon(Icons.Default.Person, null, Modifier.size(size / 2), tint = MaterialTheme.colorScheme.onSecondaryContainer)
    }
}

@Composable
private fun ConfirmPhoto(photo: DriverPhoto?, viewModel: CommunityDriversViewModel) {
    var image by remember(photo) { mutableStateOf<Bitmap?>(null) }
    var failed by remember(photo) { mutableStateOf(false) }
    LaunchedEffect(photo) {
        if (photo != null) try {
            image = viewModel.preview(photo)
        } catch (cancelled: CancellationException) {
            throw cancelled
        } catch (_: Exception) {
            failed = true
        }
    }
    Column(
        Modifier.fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(12.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        if (photo != null) {
            when {
                failed -> PhotoFailure()
                image == null -> CircularProgressIndicator()
                else -> Image(
                    requireNotNull(image).asImageBitmap(),
                    stringResource(R.string.drivers_preview),
                    Modifier.fillMaxWidth().height(232.dp),
                    contentScale = ContentScale.Fit,
                )
            }
            Text(stringResource(R.string.drivers_notice))
        } else {
            Text(stringResource(R.string.drivers_remove_confirm))
        }
        Button(onClick = viewModel::confirm, enabled = photo == null || image != null, modifier = Modifier.fillMaxWidth()) {
            Text(stringResource(if (photo == null) R.string.drivers_remove else R.string.drivers_publish))
        }
        OutlinedButton(onClick = { viewModel.back() }, modifier = Modifier.fillMaxWidth()) {
            Text(stringResource(R.string.action_cancel))
        }
    }
}

/** B-BR-DRIVER-PHOTO-02: one reason and no text. The result stays on this page. */
@Composable
private fun ReportPhoto(state: DriversState, viewModel: CommunityDriversViewModel) {
    Column(Modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        state.report?.let { result ->
            Text(
                stringResource(
                    when (result) {
                        DriverPhotoReport.RECEIVED -> R.string.drivers_report_received
                        DriverPhotoReport.REPEATED -> R.string.drivers_report_repeated
                        DriverPhotoReport.OWN -> R.string.drivers_report_own
                        DriverPhotoReport.GONE -> R.string.drivers_report_gone
                        DriverPhotoReport.LIMIT -> R.string.drivers_report_limit
                    },
                ),
                modifier = Modifier.semantics { liveRegion = LiveRegionMode.Polite },
            )
            Button(onClick = { viewModel.back() }, modifier = Modifier.fillMaxWidth()) {
                Text(stringResource(R.string.action_back))
            }
            return@Column
        }
        Text(stringResource(R.string.drivers_report_prompt))
        Column(Modifier.selectableGroup()) {
            for (reason in DriverPhotoReason.entries) {
                Row(
                    Modifier.fillMaxWidth().heightIn(min = 48.dp).selectable(
                        selected = state.reason == reason,
                        role = Role.RadioButton,
                        onClick = { viewModel.reason(reason) },
                    ),
                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    RadioButton(selected = state.reason == reason, onClick = null)
                    Text(stringResource(reasonLabel(reason)))
                }
            }
        }
        Button(onClick = viewModel::report, enabled = state.reason != null, modifier = Modifier.fillMaxWidth()) {
            Text(stringResource(R.string.safety_report_send))
        }
        OutlinedButton(onClick = { viewModel.back() }, modifier = Modifier.fillMaxWidth()) {
            Text(stringResource(R.string.action_cancel))
        }
    }
}

private fun reasonLabel(reason: DriverPhotoReason): Int = when (reason) {
    DriverPhotoReason.SEXUAL -> R.string.drivers_reason_sexual
    DriverPhotoReason.VIOLENCE -> R.string.drivers_reason_violence
    DriverPhotoReason.HATE -> R.string.safety_reason_hate
    DriverPhotoReason.HARASSMENT -> R.string.safety_reason_harassment
    DriverPhotoReason.IMPERSONATION -> R.string.safety_reason_impersonation
    DriverPhotoReason.ILLEGAL -> R.string.safety_reason_illegal
    DriverPhotoReason.SPAM -> R.string.safety_reason_spam
    DriverPhotoReason.OTHER -> R.string.safety_reason_other
}

@Composable
private fun PhotoFailure(message: Int = R.string.drivers_photo_error) {
    Text(stringResource(message), color = MaterialTheme.colorScheme.error)
}
