package com.anpfuel.app.ui.profile

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.AddAPhoto
import androidx.compose.material.icons.filled.AssignmentTurnedIn
import androidx.compose.material.icons.filled.Business
import androidx.compose.material.icons.filled.CalendarMonth
import androidx.compose.material.icons.filled.ChevronRight
import androidx.compose.material.icons.filled.DarkMode
import androidx.compose.material.icons.filled.DirectionsCar
import androidx.compose.material.icons.filled.History
import androidx.compose.material.icons.filled.HelpOutline
import androidx.compose.material.icons.filled.LightMode
import androidx.compose.material.icons.filled.LocalGasStation
import androidx.compose.material.icons.filled.Lock
import androidx.compose.material.icons.filled.PersonOutline
import androidx.compose.material.icons.filled.Settings
import androidx.compose.material.icons.filled.SportsEsports
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.disabled
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import androidx.hilt.navigation.compose.hiltViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.anpfuel.app.R
import com.anpfuel.app.ui.auth.AuthStep
import com.anpfuel.app.ui.auth.AuthViewModel
import com.anpfuel.app.navigation.Routes
import com.anpfuel.app.ui.community.CommunityDriversDialog
import com.anpfuel.app.ui.components.AnpScaffold
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.OutlinedButton
import com.anpfuel.app.ui.header.AbastevoHeader
import com.anpfuel.app.ui.contributors.ProfileContributorsEntry
import com.anpfuel.app.ui.components.SkeletonButton
import com.anpfuel.app.ui.components.SkeletonCard
import com.anpfuel.app.ui.components.SkeletonGroup
import com.anpfuel.app.ui.components.SkeletonLine
import com.anpfuel.app.ui.premium.PremiumEntryCard
import com.anpfuel.app.ui.components.SettingsGroup
import com.anpfuel.app.ui.components.SettingsSwitchRow
import com.anpfuel.app.ui.theme.AnpContainerDefaults
import com.anpfuel.app.ui.theme.PremiumColors

/**
 * P19-T04: Profile screen (Perfil).
 *
 * Implements the frozen IA Perfil hub (P19-T02 / B-BR-C05 / BUC-C01 / BUC-C03):
 * - Free account / guest exploration status and sign-in entry point
 * - Public Premium overview below the guest or signed-in account card
 * - Preserves all legacy expert tools under clearly named entries:
 *   - Vehicles (one free vehicle, up to three with Premium) -> Routes.VEHICLES
 *   - ANP historical series -> Routes.HISTORY
 *   - Surveyed stations -> Routes.STATIONS
 *   - Survey week picker -> Routes.WEEK_PICKER
 *   - App settings & offline cache -> Routes.SETTINGS
 * - Rights & privacy information (no public precise GPS, temporary evidence, no paid ranking)
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun ProfileScreen(
    darkTheme: Boolean,
    onToggleTheme: () -> Unit,
    onNavigate: (String) -> Unit,
    onOpenPremium: () -> Unit,
    onOpenContributors: () -> Unit,
    modifier: Modifier = Modifier,
    authViewModel: AuthViewModel = hiltViewModel(),
    companyModeEntry: CompanyModeEntryViewModel = hiltViewModel(),
) {
    // P22-T01: same shared session store as the auth flow; rehydrate runs
    // again on resume so Perfil reflects shared sign-in/logout changes.
    val authState by authViewModel.uiState.collectAsStateWithLifecycle()
    // B-BR-EMP-ENTRY-01: Company mode opens only once the account has a company link.
    val companyModeEnabled by companyModeEntry.enabled.collectAsStateWithLifecycle()
    androidx.lifecycle.compose.LifecycleEventEffect(androidx.lifecycle.Lifecycle.Event.ON_RESUME) {
        authViewModel.refreshAccount()
        companyModeEntry.refresh()
    }
    val signedIn = authState.step in listOf(AuthStep.AUTHENTICATED, AuthStep.OFFLINE_ACCOUNT)
    var showDriverPhoto by rememberSaveable { mutableStateOf(false) }
    if (showDriverPhoto) {
        // B-BR-DRIVER-PHOTO-05: the same page as Community › Contributor ranking › My public profile.
        CommunityDriversDialog(
            city = null,
            onClose = { showDriverPhoto = false },
            onNavigate = { route ->
                showDriverPhoto = false
                onNavigate(route)
            },
            mine = true,
        )
    }
    AnpScaffold(
        modifier = modifier.fillMaxSize(),
        containerColor = MaterialTheme.colorScheme.background,
        topBar = {
            AbastevoHeader(
                onNotificationsClick = { onNavigate(Routes.NOTIFICATIONS) },
                onProfileClick = {},
            )
        },
    ) { innerPadding ->
        Column(
            modifier = Modifier
                .fillMaxSize()
                .padding(innerPadding)
                .verticalScroll(rememberScrollState())
                .padding(horizontal = 16.dp, vertical = 12.dp),
            verticalArrangement = Arrangement.spacedBy(16.dp),
        ) {
            if (authState.step == AuthStep.CHECKING) {
                ProfileSkeleton()
                return@Column
            }

            if (signedIn) {
                val containerColor = MaterialTheme.colorScheme.primaryContainer
                Card(
                    modifier = Modifier.fillMaxWidth(),
                    shape = AnpContainerDefaults.containerShape(),
                    colors = CardDefaults.cardColors(
                        containerColor = containerColor,
                    ),
                    border = AnpContainerDefaults.borderStroke(containerColor),
                ) {
                    Row(
                        modifier = Modifier.padding(16.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(12.dp),
                    ) {
                        Icon(
                            imageVector = Icons.Default.PersonOutline,
                            contentDescription = null,
                            tint = MaterialTheme.colorScheme.onPrimaryContainer,
                        )
                        Column(
                            modifier = Modifier.weight(1f),
                            verticalArrangement = Arrangement.spacedBy(2.dp),
                        ) {
                            Text(
                                text = stringResource(R.string.profile_signed_in_title),
                                style = MaterialTheme.typography.titleMedium,
                                color = MaterialTheme.colorScheme.onPrimaryContainer,
                                modifier = Modifier.semantics { heading() },
                            )
                            Text(
                                text = stringResource(R.string.profile_signed_in_subtitle),
                                style = MaterialTheme.typography.bodySmall,
                                color = MaterialTheme.colorScheme.onPrimaryContainer,
                            )
                        }
                    }
                }
                val photoContainer = MaterialTheme.colorScheme.surface
                Card(
                    modifier = Modifier.fillMaxWidth(),
                    shape = AnpContainerDefaults.containerShape(),
                    colors = CardDefaults.cardColors(containerColor = photoContainer),
                    border = AnpContainerDefaults.borderStroke(photoContainer),
                ) {
                    ProfileToolItem(
                        icon = Icons.Default.AddAPhoto,
                        title = stringResource(R.string.drivers_photo_entry),
                        subtitle = stringResource(R.string.drivers_photo_entry_hint),
                        onClick = { showDriverPhoto = true },
                        modifier = Modifier.testTag(PROFILE_DRIVER_PHOTO_TAG),
                    )
                }
            } else {
                val containerColor = MaterialTheme.colorScheme.surfaceContainerLow
                Card(
                    modifier = Modifier.fillMaxWidth(),
                    shape = AnpContainerDefaults.containerShape(),
                    colors = CardDefaults.cardColors(
                        containerColor = containerColor,
                    ),
                    border = AnpContainerDefaults.borderStroke(containerColor),
                ) {
                    Column(
                        modifier = Modifier.padding(16.dp),
                        verticalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        Text(
                            text = stringResource(R.string.profile_guest_title),
                            style = MaterialTheme.typography.titleMedium,
                            modifier = Modifier.semantics { heading() },
                        )
                        Text(
                            text = stringResource(R.string.profile_guest_subtitle),
                            style = MaterialTheme.typography.bodyMedium,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                        Button(
                            onClick = { onNavigate(Routes.AUTH) },
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(top = 4.dp),
                        ) {
                            Text(stringResource(R.string.profile_action_sign_in))
                        }
                    }
                }
            }

            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Text(
                    text = stringResource(R.string.premium_section_title),
                    style = MaterialTheme.typography.titleSmall,
                    color = PremiumColors.current().accent,
                    modifier = Modifier.semantics { heading() },
                )
                PremiumEntryCard(onClick = onOpenPremium, showBenefit = !signedIn)
            }

            Card(
                modifier = Modifier.fillMaxWidth(),
                shape = AnpContainerDefaults.containerShape(),
                colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surface),
                border = AnpContainerDefaults.borderStroke(MaterialTheme.colorScheme.surface),
            ) {
                ProfileToolItem(
                    icon = Icons.Default.DirectionsCar,
                    title = stringResource(R.string.driver_hub_title),
                    subtitle = stringResource(R.string.driver_hub_profile_subtitle),
                    onClick = { onNavigate(Routes.DRIVER_HUB) },
                )
            }

            OutlinedButton(
                onClick = { onNavigate(Routes.qualityReportHistory()) },
                modifier = Modifier.fillMaxWidth(),
                shape = AnpContainerDefaults.containerShape(),
            ) {
                Text(stringResource(R.string.quality_reports_own))
            }

            SettingsGroup(title = stringResource(R.string.profile_appearance_section)) {
                SettingsSwitchRow(
                    icon = if (darkTheme) Icons.Default.DarkMode else Icons.Default.LightMode,
                    title = stringResource(R.string.profile_dark_theme_title),
                    subtitle = stringResource(
                        if (darkTheme) R.string.profile_dark_theme_on else R.string.profile_dark_theme_off,
                    ),
                    checked = darkTheme,
                    onCheckedChange = { onToggleTheme() },
                )
            }

            // Preserved Expert Tools section (contributions now live here
            // as a dedicated page instead of an inline card).
            Text(
                text = stringResource(R.string.profile_expert_tools_section),
                style = MaterialTheme.typography.titleSmall,
                color = MaterialTheme.colorScheme.primary,
                modifier = Modifier
                    .padding(top = 8.dp)
                    .semantics { heading() },
            )

            val toolsContainer = MaterialTheme.colorScheme.surface
            Card(
                modifier = Modifier.fillMaxWidth(),
                shape = AnpContainerDefaults.containerShape(),
                colors = CardDefaults.cardColors(
                    containerColor = toolsContainer,
                ),
                border = AnpContainerDefaults.borderStroke(toolsContainer),
            ) {
                Column {
                    ProfileToolItem(
                        icon = Icons.Default.Settings,
                        title = stringResource(R.string.profile_tool_settings_title),
                        subtitle = stringResource(R.string.profile_tool_settings_subtitle),
                        onClick = { onNavigate(Routes.SETTINGS) },
                    )
                    HorizontalDivider()
                    ProfileToolItem(
                        icon = Icons.Default.DirectionsCar,
                        title = stringResource(R.string.profile_tool_vehicles_title),
                        subtitle = stringResource(R.string.profile_tool_vehicles_subtitle),
                        onClick = { onNavigate(Routes.VEHICLES) },
                    )
                    HorizontalDivider()
                    ProfileToolItem(
                        icon = Icons.Default.AssignmentTurnedIn,
                        title = stringResource(R.string.profile_tool_contributions_title),
                        subtitle = stringResource(R.string.profile_tool_contributions_subtitle),
                        onClick = { onNavigate(Routes.CONTRIBUTIONS) },
                    )
                    HorizontalDivider()
                    ProfileToolItem(
                        icon = Icons.Default.History,
                        title = stringResource(R.string.profile_tool_history_title),
                        subtitle = stringResource(R.string.profile_tool_history_subtitle),
                        onClick = { onNavigate(Routes.HISTORY) },
                    )
                    HorizontalDivider()
                    ProfileToolItem(
                        icon = Icons.Default.LocalGasStation,
                        title = stringResource(R.string.profile_tool_stations_title),
                        subtitle = stringResource(R.string.profile_tool_stations_subtitle),
                        onClick = { onNavigate(Routes.STATIONS) },
                    )
                    HorizontalDivider()
                    ProfileToolItem(
                        icon = Icons.Default.CalendarMonth,
                        title = stringResource(R.string.profile_tool_week_picker_title),
                        subtitle = stringResource(R.string.profile_tool_week_picker_subtitle),
                        onClick = { onNavigate(Routes.WEEK_PICKER) },
                    )
                    HorizontalDivider()
                    if (signedIn) {
                        ProfileToolItem(
                            icon = Icons.Default.PersonOutline,
                            title = stringResource(R.string.profile_action_manage_account),
                            subtitle = stringResource(R.string.profile_signed_in_title),
                            onClick = { onNavigate(Routes.ACCOUNT) },
                        )
                        HorizontalDivider()
                    }
                    ProfileToolItem(
                        icon = Icons.Default.SportsEsports,
                        title = stringResource(R.string.games_title),
                        subtitle = stringResource(R.string.games_profile_subtitle),
                        onClick = { onNavigate(Routes.GAMES) },
                    )
                    HorizontalDivider()
                    ProfileToolItem(
                        icon = Icons.Default.Business,
                        title = stringResource(R.string.enterprise_context_entry),
                        subtitle = stringResource(
                            if (companyModeEnabled) R.string.enterprise_context_intro else R.string.enterprise_context_entry_locked,
                        ),
                        onClick = { onNavigate(Routes.ENTERPRISE_CONTEXT) },
                        enabled = companyModeEnabled,
                        modifier = Modifier.testTag("enterprise-context-entry"),
                    )
                    HorizontalDivider()
                    ProfileToolItem(
                        icon = Icons.Default.Business,
                        title = stringResource(R.string.enterprise_invitation_entry),
                        subtitle = stringResource(R.string.enterprise_invitation_entry_hint),
                        onClick = { onNavigate(Routes.ENTERPRISE_INVITATION) },
                        modifier = Modifier.testTag("enterprise-invitation-entry"),
                    )
                    HorizontalDivider()
                    ProfileToolItem(
                        icon = Icons.Default.HelpOutline,
                        title = stringResource(R.string.profile_tool_help_title),
                        subtitle = stringResource(R.string.profile_tool_help_subtitle),
                        onClick = { onNavigate(Routes.HELP) },
                    )
                    HorizontalDivider()
                    ProfileToolItem(
                        icon = Icons.Default.Lock,
                        title = stringResource(R.string.profile_tool_privacy_title),
                        subtitle = stringResource(R.string.profile_tool_privacy_subtitle),
                        onClick = { onNavigate(Routes.PRIVACY) },
                        modifier = Modifier.testTag(PROFILE_TOOL_PRIVACY_TEST_TAG),
                    )
                }
            }

            // B-BR-CTB project contributors entry: highlighted last card.
            ProfileContributorsEntry(
                onClick = onOpenContributors,
            )
        }
    }
}

const val PROFILE_TOOL_PRIVACY_TEST_TAG = "profile_tool_privacy"
const val PROFILE_DRIVER_PHOTO_TAG = "profile-driver-photo"

@Composable
private fun ProfileSkeleton() {
    SkeletonGroup(modifier = Modifier.fillMaxWidth()) {
        SkeletonCard(height = 96.dp)
        SkeletonCard(height = 64.dp)
        SkeletonButton()
        SkeletonLine(width = 180.dp, height = 20.dp)
        SkeletonCard(height = 320.dp)
    }
}

@Composable
private fun ProfileToolItem(
    icon: ImageVector,
    title: String,
    subtitle: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
) {
    // A closed entry stays readable but grays out and takes no tap.
    val disabledAlpha = 0.38f
    val contentColor = MaterialTheme.colorScheme.onSurface.let { if (enabled) it else it.copy(alpha = disabledAlpha) }
    val mutedColor = MaterialTheme.colorScheme.onSurfaceVariant.let { if (enabled) it else it.copy(alpha = disabledAlpha) }
    Row(
        modifier = modifier
            .fillMaxWidth()
            .clickable(enabled = enabled, onClick = onClick)
            .semantics { if (!enabled) disabled() }
            .padding(horizontal = 16.dp, vertical = 12.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(16.dp),
    ) {
        Icon(
            imageVector = icon,
            contentDescription = null,
            tint = mutedColor,
        )
        Column(
            modifier = Modifier.weight(1f),
            verticalArrangement = Arrangement.spacedBy(2.dp),
        ) {
            Text(
                text = title,
                style = MaterialTheme.typography.bodyLarge,
                color = contentColor,
            )
            Text(
                text = subtitle,
                style = MaterialTheme.typography.bodySmall,
                color = mutedColor,
            )
        }
        Icon(
            imageVector = if (enabled) Icons.Default.ChevronRight else Icons.Default.Lock,
            contentDescription = null,
            tint = if (enabled) MaterialTheme.colorScheme.outline else mutedColor,
        )
    }
}
