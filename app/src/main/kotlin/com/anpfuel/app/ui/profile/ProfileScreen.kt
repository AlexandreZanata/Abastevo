package com.anpfuel.app.ui.profile

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.HelpOutline
import androidx.compose.material.icons.filled.AssignmentTurnedIn
import androidx.compose.material.icons.filled.Business
import androidx.compose.material.icons.filled.CalendarMonth
import androidx.compose.material.icons.filled.ChevronRight
import androidx.compose.material.icons.filled.DirectionsCar
import androidx.compose.material.icons.filled.History
import androidx.compose.material.icons.filled.LocalGasStation
import androidx.compose.material.icons.filled.Lock
import androidx.compose.material.icons.filled.SportsEsports
import androidx.compose.material.icons.outlined.AddAPhoto
import androidx.compose.material.icons.outlined.Build
import androidx.compose.material.icons.outlined.DarkMode
import androidx.compose.material.icons.outlined.DirectionsCar
import androidx.compose.material.icons.outlined.LightMode
import androidx.compose.material.icons.outlined.Lock
import androidx.compose.material.icons.outlined.PhotoCamera
import androidx.compose.material.icons.outlined.Settings
import androidx.compose.material.icons.outlined.SupportAgent
import androidx.compose.material.icons.outlined.Verified
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawWithCache
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.disabled
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.hilt.navigation.compose.hiltViewModel
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LifecycleEventEffect
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.anpfuel.app.R
import com.anpfuel.app.navigation.Routes
import com.anpfuel.app.ui.auth.AuthStep
import com.anpfuel.app.ui.auth.AuthViewModel
import com.anpfuel.app.ui.community.CommunityDriversDialog
import com.anpfuel.app.ui.components.AnpScaffold
import com.anpfuel.app.ui.components.SkeletonButton
import com.anpfuel.app.ui.components.SkeletonCard
import com.anpfuel.app.ui.components.SkeletonGroup
import com.anpfuel.app.ui.components.SkeletonLine
import com.anpfuel.app.ui.contributors.ProfileContributorsEntry
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.header.AbastevoHeader
import com.anpfuel.app.ui.theme.AnpContainerDefaults
import com.anpfuel.app.ui.theme.LocalAnpDarkTheme
import kotlinx.coroutines.launch

private val ProfileHeroBgStart = Color(0xFF06100D)
private val ProfileHeroBgMid = Color(0xFF071A13)
private val ProfileHeroBgEnd = Color(0xFF022A19)
private val ProfileHeroBorder = Color(0xFF1A382A)
private val ProfileHeroAccent = Color(0xFF52F4A1)
private val ProfileHeroSubtitle = Color(0xFFC7D1CC)
private val ProfileHeroContour = ProfileHeroAccent.copy(alpha = 0.10f)
private val ProfileConnectedGreenLight = Color(0xFF15803D)
private val ProfileConnectedGreenDark = Color(0xFF4ADE80)
private val ProfilePremiumGoldLight = Color(0xFF9A6B00)
private val ProfilePremiumGoldDark = Color(0xFFFACC15)

/**
 * Profile screen (Perfil):
 * - Compact signed-in card with square photo (or camera placeholder when absent),
 *   name (+ 3D gold crown when Premium), connected/plan status, and Manage account link.
 * - Emerald Abastevo Premium banner (crown/explore when free, verified badge/manage when Premium).
 * - Grouped My activity and Preferences cards above the preserved expert tools.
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
    headerStateOverride: ProfileHeaderUiState? = null,
) {
    val authState by authViewModel.uiState.collectAsStateWithLifecycle()
    val companyModeEnabled by companyModeEntry.enabled.collectAsStateWithLifecycle()
    val resolvedHeaderState = if (headerStateOverride != null) {
        LifecycleEventEffect(Lifecycle.Event.ON_RESUME) {
            authViewModel.refreshAccount()
            companyModeEntry.refresh()
        }
        headerStateOverride
    } else {
        val headerViewModel: ProfileHeaderViewModel = hiltViewModel()
        val liveHeader by headerViewModel.uiState.collectAsStateWithLifecycle()
        val helpdeskEntry: HelpdeskEntryViewModel = hiltViewModel()
        val helpdeskOpen by helpdeskEntry.open.collectAsStateWithLifecycle()
        LifecycleEventEffect(Lifecycle.Event.ON_RESUME) {
            authViewModel.refreshAccount()
            companyModeEntry.refresh()
            headerViewModel.refresh()
            helpdeskEntry.refresh()
        }
        liveHeader.copy(helpdeskOpen = helpdeskOpen)
    }
    val signedIn = authState.step in listOf(AuthStep.AUTHENTICATED, AuthStep.OFFLINE_ACCOUNT)
    var showDriverPhoto by rememberSaveable { mutableStateOf(false) }
    if (showDriverPhoto) {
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
    val scrollState = rememberScrollState()
    val scope = rememberCoroutineScope()
    val isDark = LocalAnpDarkTheme.current
    val surfaceColor = MaterialTheme.colorScheme.surface
    val cardShape = RoundedCornerShape(18.dp)
    val cardBorder = AnpContainerDefaults.borderStroke(surfaceColor)

    AnpScaffold(
        modifier = modifier.fillMaxSize(),
        containerColor = MaterialTheme.colorScheme.background,
        topBar = {
            AbastevoHeader(
                onNotificationsClick = { onNavigate(Routes.NOTIFICATIONS) },
                onProfileClick = {},
                showProfileButton = false,
            )
        },
    ) { innerPadding ->
        Column(
            modifier = Modifier
                .fillMaxSize()
                .padding(innerPadding)
                .verticalScroll(scrollState)
                .padding(horizontal = 16.dp, vertical = 14.dp),
            verticalArrangement = Arrangement.spacedBy(16.dp),
        ) {
            if (authState.step == AuthStep.CHECKING) {
                ProfileSkeleton()
                return@Column
            }

            if (signedIn) {
                val displayName = authState.profile?.publicName?.takeIf { it.isNotBlank() }
                    ?: authState.profile?.name?.takeIf { it.isNotBlank() }
                    ?: stringResource(R.string.profile_default_driver_name)
                ProfileSignedInHeaderCard(
                    displayName = displayName,
                    headerState = resolvedHeaderState,
                    isDark = isDark,
                    onEditPhoto = { showDriverPhoto = true },
                    onManageAccount = { onNavigate(Routes.ACCOUNT) },
                )
            } else {
                val containerColor = MaterialTheme.colorScheme.surfaceContainerLow
                Card(
                    modifier = Modifier.fillMaxWidth(),
                    shape = cardShape,
                    colors = CardDefaults.cardColors(containerColor = containerColor),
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

            ProfilePremiumBannerCard(
                signedIn = signedIn,
                isPremium = signedIn && resolvedHeaderState.isPremium,
                onClick = onOpenPremium,
            )

            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Text(
                    text = stringResource(R.string.profile_activity_section),
                    style = MaterialTheme.typography.titleMedium.copy(fontWeight = FontWeight.Bold),
                    color = MaterialTheme.colorScheme.onBackground,
                    modifier = Modifier.semantics { heading() },
                )
                Card(
                    modifier = Modifier.fillMaxWidth(),
                    shape = cardShape,
                    colors = CardDefaults.cardColors(containerColor = surfaceColor),
                    border = cardBorder,
                ) {
                    Column {
                        ProfileMenuRow(
                            icon = Icons.Outlined.DirectionsCar,
                            title = stringResource(R.string.driver_hub_title),
                            isDark = isDark,
                            onClick = { onNavigate(Routes.DRIVER_HUB) },
                        )
                        HorizontalDivider(color = MaterialTheme.colorScheme.outlineVariant)
                        ProfileMenuRow(
                            icon = Icons.Outlined.Lock,
                            title = stringResource(R.string.quality_reports_own),
                            isDark = isDark,
                            onClick = { onNavigate(Routes.qualityReportHistory()) },
                        )
                        if (signedIn && resolvedHeaderState.helpdeskOpen) {
                            HorizontalDivider(color = MaterialTheme.colorScheme.outlineVariant)
                            ProfileMenuRow(
                                icon = Icons.Outlined.SupportAgent,
                                title = stringResource(R.string.helpdesk_title),
                                isDark = isDark,
                                onClick = { onNavigate(Routes.HELPDESK) },
                                modifier = Modifier.testTag(PROFILE_HELPDESK_TEST_TAG),
                            )
                        }
                    }
                }
            }

            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Text(
                    text = stringResource(R.string.profile_preferences_section),
                    style = MaterialTheme.typography.titleMedium.copy(fontWeight = FontWeight.Bold),
                    color = MaterialTheme.colorScheme.onBackground,
                    modifier = Modifier.semantics { heading() },
                )
                Card(
                    modifier = Modifier.fillMaxWidth(),
                    shape = cardShape,
                    colors = CardDefaults.cardColors(containerColor = surfaceColor),
                    border = cardBorder,
                ) {
                    Column {
                        ProfileDarkThemeRow(
                            darkTheme = darkTheme,
                            isDark = isDark,
                            onToggleTheme = onToggleTheme,
                        )
                        HorizontalDivider(color = MaterialTheme.colorScheme.outlineVariant)
                        ProfileMenuRow(
                            icon = Icons.Outlined.Settings,
                            title = stringResource(R.string.profile_tool_settings_title),
                            isDark = isDark,
                            onClick = { onNavigate(Routes.SETTINGS) },
                        )
                        HorizontalDivider(color = MaterialTheme.colorScheme.outlineVariant)
                        ProfileMenuRow(
                            icon = Icons.Outlined.Build,
                            title = stringResource(R.string.profile_expert_tools_section),
                            isDark = isDark,
                            onClick = { scope.launch { scrollState.animateScrollTo(scrollState.maxValue) } },
                        )
                    }
                }
            }

            // Preserved Expert Tools section below the fold.
            Text(
                text = stringResource(R.string.profile_expert_tools_section),
                style = MaterialTheme.typography.titleSmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                modifier = Modifier
                    .padding(top = 4.dp)
                    .semantics { heading() },
            )

            Card(
                modifier = Modifier.fillMaxWidth(),
                shape = cardShape,
                colors = CardDefaults.cardColors(containerColor = surfaceColor),
                border = cardBorder,
            ) {
                Column {
                    ProfileToolItem(
                        icon = Icons.Default.DirectionsCar,
                        title = stringResource(R.string.profile_tool_vehicles_title),
                        subtitle = stringResource(R.string.profile_tool_vehicles_subtitle),
                        onClick = { onNavigate(Routes.VEHICLES) },
                    )
                    HorizontalDivider(color = MaterialTheme.colorScheme.outlineVariant)
                    ProfileToolItem(
                        icon = Icons.Default.AssignmentTurnedIn,
                        title = stringResource(R.string.profile_tool_contributions_title),
                        subtitle = stringResource(R.string.profile_tool_contributions_subtitle),
                        onClick = { onNavigate(Routes.CONTRIBUTIONS) },
                    )
                    HorizontalDivider(color = MaterialTheme.colorScheme.outlineVariant)
                    ProfileToolItem(
                        icon = Icons.Default.History,
                        title = stringResource(R.string.profile_tool_history_title),
                        subtitle = stringResource(R.string.profile_tool_history_subtitle),
                        onClick = { onNavigate(Routes.HISTORY) },
                    )
                    HorizontalDivider(color = MaterialTheme.colorScheme.outlineVariant)
                    ProfileToolItem(
                        icon = Icons.Default.LocalGasStation,
                        title = stringResource(R.string.profile_tool_stations_title),
                        subtitle = stringResource(R.string.profile_tool_stations_subtitle),
                        onClick = { onNavigate(Routes.STATIONS) },
                    )
                    HorizontalDivider(color = MaterialTheme.colorScheme.outlineVariant)
                    ProfileToolItem(
                        icon = Icons.Default.CalendarMonth,
                        title = stringResource(R.string.profile_tool_week_picker_title),
                        subtitle = stringResource(R.string.profile_tool_week_picker_subtitle),
                        onClick = { onNavigate(Routes.WEEK_PICKER) },
                    )
                    HorizontalDivider(color = MaterialTheme.colorScheme.outlineVariant)
                    ProfileToolItem(
                        icon = Icons.Default.SportsEsports,
                        title = stringResource(R.string.games_title),
                        subtitle = stringResource(R.string.games_profile_subtitle),
                        onClick = { onNavigate(Routes.GAMES) },
                    )
                    HorizontalDivider(color = MaterialTheme.colorScheme.outlineVariant)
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
                    HorizontalDivider(color = MaterialTheme.colorScheme.outlineVariant)
                    ProfileToolItem(
                        icon = Icons.Default.Business,
                        title = stringResource(R.string.enterprise_invitation_entry),
                        subtitle = stringResource(R.string.enterprise_invitation_entry_hint),
                        onClick = { onNavigate(Routes.ENTERPRISE_INVITATION) },
                        modifier = Modifier.testTag("enterprise-invitation-entry"),
                    )
                    HorizontalDivider(color = MaterialTheme.colorScheme.outlineVariant)
                    ProfileToolItem(
                        icon = Icons.AutoMirrored.Filled.HelpOutline,
                        title = stringResource(R.string.profile_tool_help_title),
                        subtitle = stringResource(R.string.profile_tool_help_subtitle),
                        onClick = { onNavigate(Routes.HELP) },
                    )
                    HorizontalDivider(color = MaterialTheme.colorScheme.outlineVariant)
                    ProfileToolItem(
                        icon = Icons.Default.Lock,
                        title = stringResource(R.string.profile_tool_privacy_title),
                        subtitle = stringResource(R.string.profile_tool_privacy_subtitle),
                        onClick = { onNavigate(Routes.PRIVACY) },
                        modifier = Modifier.testTag(PROFILE_TOOL_PRIVACY_TEST_TAG),
                    )
                }
            }

            ProfileContributorsEntry(onClick = onOpenContributors)
        }
    }
}

const val PROFILE_TOOL_PRIVACY_TEST_TAG = "profile_tool_privacy"
const val PROFILE_HELPDESK_TEST_TAG = "profile-helpdesk"
const val PROFILE_DRIVER_PHOTO_TAG = "profile-driver-photo"
const val PROFILE_PREMIUM_ENTRY_TEST_TAG = "profile_premium_entry"

@Composable
private fun ProfileSignedInHeaderCard(
    displayName: String,
    headerState: ProfileHeaderUiState,
    isDark: Boolean,
    onEditPhoto: () -> Unit,
    onManageAccount: () -> Unit,
) {
    val surfaceColor = MaterialTheme.colorScheme.surface
    val placeholderBg = if (isDark) Color(0xFF2B2E30) else Color(0xFFEDEDEB)
    val placeholderIcon = if (isDark) Color(0xFFB8BCBA) else Color(0xFF6E7270)
    val connectedColor = if (isDark) ProfileConnectedGreenDark else ProfileConnectedGreenLight
    val premiumColor = if (isDark) ProfilePremiumGoldDark else ProfilePremiumGoldLight
    val photoDescription = stringResource(R.string.drivers_photo_entry)
    val photoBitmap = headerState.avatarBitmap

    Card(
        modifier = Modifier.fillMaxWidth(),
        shape = RoundedCornerShape(18.dp),
        colors = CardDefaults.cardColors(containerColor = surfaceColor),
        border = AnpContainerDefaults.borderStroke(surfaceColor),
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(16.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(16.dp),
        ) {
            Box(
                modifier = Modifier
                    .size(84.dp)
                    .testTag(PROFILE_DRIVER_PHOTO_TAG)
                    .semantics { contentDescription = photoDescription }
                    .clickable(role = Role.Button, onClick = onEditPhoto),
            ) {
                if (photoBitmap != null) {
                    Image(
                        bitmap = photoBitmap.asImageBitmap(),
                        contentDescription = null,
                        modifier = Modifier
                            .size(84.dp)
                            .clip(RoundedCornerShape(16.dp)),
                        contentScale = ContentScale.Crop,
                    )
                    Box(
                        modifier = Modifier
                            .align(Alignment.BottomEnd)
                            .offset(x = 2.dp, y = 2.dp)
                            .size(28.dp)
                            .clip(CircleShape)
                            .background(Color(0xFF0C0F0E))
                            .border(2.dp, surfaceColor, CircleShape),
                        contentAlignment = Alignment.Center,
                    ) {
                        Icon(
                            imageVector = Icons.Outlined.PhotoCamera,
                            contentDescription = null,
                            tint = Color.White,
                            modifier = Modifier.size(15.dp),
                        )
                    }
                } else {
                    Box(
                        modifier = Modifier
                            .size(84.dp)
                            .clip(RoundedCornerShape(16.dp))
                            .background(placeholderBg),
                        contentAlignment = Alignment.Center,
                    ) {
                        Icon(
                            imageVector = Icons.Outlined.AddAPhoto,
                            contentDescription = null,
                            tint = placeholderIcon,
                            modifier = Modifier.size(32.dp),
                        )
                    }
                }
            }

            Column(
                modifier = Modifier.weight(1f),
                verticalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    Text(
                        text = displayName,
                        modifier = Modifier.weight(1f, fill = false).semantics { heading() },
                        style = MaterialTheme.typography.headlineSmall.copy(
                            fontSize = 22.sp,
                            fontWeight = FontWeight.ExtraBold,
                        ),
                        color = MaterialTheme.colorScheme.onSurface,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                    if (headerState.isPremium) {
                        Image(
                            painter = painterResource(R.drawable.ic_premium_crown_3d),
                            contentDescription = null,
                            modifier = Modifier.size(26.dp),
                        )
                    }
                }

                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    Box(
                        modifier = Modifier
                            .size(8.dp)
                            .background(Color(0xFF22C55E), CircleShape),
                    )
                    Text(
                        text = buildAnnotatedString {
                            pushStyle(SpanStyle(color = connectedColor, fontWeight = FontWeight.Medium))
                            append(stringResource(R.string.profile_status_connected))
                            pop()
                            append(" · ")
                            if (headerState.isPremium) {
                                pushStyle(SpanStyle(color = premiumColor, fontWeight = FontWeight.SemiBold))
                                append(stringResource(R.string.premium_section_title))
                                pop()
                            } else {
                                append(stringResource(R.string.profile_plan_free))
                            }
                        },
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }

                Row(
                    modifier = Modifier
                        .heightIn(min = 32.dp)
                        .clickable(role = Role.Button, onClick = onManageAccount)
                        .padding(top = 2.dp, end = 6.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(2.dp),
                ) {
                    Text(
                        text = stringResource(R.string.profile_action_manage_account),
                        style = MaterialTheme.typography.bodyMedium.copy(fontWeight = FontWeight.Bold),
                        color = MaterialTheme.colorScheme.onSurface,
                    )
                    Icon(
                        imageVector = Icons.Default.ChevronRight,
                        contentDescription = null,
                        tint = MaterialTheme.colorScheme.onSurface,
                        modifier = Modifier.size(18.dp),
                    )
                }
            }
        }
    }
}

private fun Modifier.profileHeroBackground(): Modifier = drawWithCache {
    val w = size.width
    val h = size.height
    val gradient = Brush.linearGradient(
        0.0f to ProfileHeroBgStart,
        0.52f to ProfileHeroBgMid,
        1.0f to ProfileHeroBgEnd,
        start = Offset.Zero,
        end = Offset(w, h * 0.65f),
    )
    val contours = listOf(
        Path().apply {
            moveTo(w * 0.68f, -h * 0.12f)
            cubicTo(w * 0.62f, h * 0.30f, w * 0.78f, h * 0.56f, w * 0.74f, h * 1.12f)
        },
        Path().apply {
            moveTo(w * 0.78f, -h * 0.10f)
            cubicTo(w * 0.73f, h * 0.28f, w * 0.89f, h * 0.52f, w * 0.87f, h * 1.12f)
        },
        Path().apply {
            moveTo(w * 0.88f, -h * 0.10f)
            cubicTo(w * 0.83f, h * 0.24f, w * 0.96f, h * 0.48f, w * 1.06f, h * 0.82f)
        },
    )
    val stroke = Stroke(width = 1.dp.toPx(), cap = StrokeCap.Round)
    onDrawBehind {
        drawRect(gradient)
        contours.forEach { path ->
            drawPath(path = path, color = ProfileHeroContour, style = stroke)
        }
    }
}

@Composable
private fun ProfilePremiumBannerCard(
    signedIn: Boolean,
    isPremium: Boolean,
    onClick: () -> Unit,
) {
    val brandPrefix = stringResource(R.string.premium_brand_prefix)
    val premiumWord = stringResource(R.string.premium_section_title)
    val subtitle = when {
        isPremium -> stringResource(R.string.profile_premium_manage)
        !signedIn -> stringResource(R.string.premium_vehicle_benefit)
        else -> stringResource(R.string.profile_premium_explore)
    }

    Card(
        onClick = onClick,
        modifier = Modifier
            .fillMaxWidth()
            .testTag(PROFILE_PREMIUM_ENTRY_TEST_TAG),
        shape = RoundedCornerShape(18.dp),
        border = BorderStroke(1.dp, ProfileHeroBorder),
        colors = CardDefaults.cardColors(containerColor = ProfileHeroBgStart, contentColor = Color.White),
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .profileHeroBackground()
                .padding(horizontal = 16.dp, vertical = 14.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(14.dp),
        ) {
            if (isPremium) {
                Icon(
                    imageVector = Icons.Outlined.Verified,
                    contentDescription = null,
                    tint = ProfileHeroAccent,
                    modifier = Modifier.size(34.dp),
                )
            } else {
                Image(
                    painter = painterResource(R.drawable.ic_premium_crown_3d),
                    contentDescription = null,
                    modifier = Modifier.size(40.dp),
                )
            }
            Column(
                modifier = Modifier.weight(1f),
                verticalArrangement = Arrangement.spacedBy(1.dp),
            ) {
                Text(
                    text = buildAnnotatedString {
                        append(brandPrefix)
                        append(' ')
                        pushStyle(SpanStyle(color = ProfileHeroAccent))
                        append(premiumWord)
                        pop()
                    },
                    style = MaterialTheme.typography.titleLarge.copy(
                        fontSize = 19.sp,
                        fontWeight = FontWeight.ExtraBold,
                    ),
                    color = Color.White,
                )
                Text(
                    text = subtitle,
                    style = MaterialTheme.typography.bodySmall,
                    color = ProfileHeroSubtitle,
                )
            }
            Icon(
                imageVector = Icons.Default.ChevronRight,
                contentDescription = null,
                tint = Color.White,
                modifier = Modifier.size(22.dp),
            )
        }
    }
}

@Composable
private fun ProfileMenuRow(
    icon: ImageVector,
    title: String,
    isDark: Boolean,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val tileBg = if (isDark) Color(0xFF2B2E30) else Color(0xFFF0F0EE)
    val iconTint = if (isDark) Color(0xFFE0E3E1) else Color(0xFF1F2120)
    Row(
        modifier = modifier
            .fillMaxWidth()
            .heightIn(min = 56.dp)
            .clickable(role = Role.Button, onClick = onClick)
            .padding(horizontal = 14.dp, vertical = 10.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(14.dp),
    ) {
        Box(
            modifier = Modifier
                .size(36.dp)
                .background(tileBg, RoundedCornerShape(10.dp)),
            contentAlignment = Alignment.Center,
        ) {
            Icon(
                imageVector = icon,
                contentDescription = null,
                tint = iconTint,
                modifier = Modifier.size(20.dp),
            )
        }
        Text(
            text = title,
            modifier = Modifier.weight(1f),
            style = MaterialTheme.typography.bodyLarge.copy(fontWeight = FontWeight.Medium),
            color = MaterialTheme.colorScheme.onSurface,
        )
        Icon(
            imageVector = Icons.Default.ChevronRight,
            contentDescription = null,
            tint = MaterialTheme.colorScheme.onSurfaceVariant,
            modifier = Modifier.size(20.dp),
        )
    }
}

@Composable
private fun ProfileDarkThemeRow(
    darkTheme: Boolean,
    isDark: Boolean,
    onToggleTheme: () -> Unit,
) {
    val tileBg = if (isDark) Color(0xFF2B2E30) else Color(0xFFF0F0EE)
    val iconTint = if (isDark) Color(0xFFE0E3E1) else Color(0xFF1F2120)
    val stateLabel = stringResource(if (darkTheme) R.string.profile_dark_theme_on else R.string.profile_dark_theme_off)
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .heightIn(min = 56.dp)
            .clickable(role = Role.Switch, onClick = onToggleTheme)
            .semantics { stateDescription = stateLabel }
            .padding(horizontal = 14.dp, vertical = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(14.dp),
    ) {
        Box(
            modifier = Modifier
                .size(36.dp)
                .background(tileBg, RoundedCornerShape(10.dp)),
            contentAlignment = Alignment.Center,
        ) {
            Icon(
                imageVector = if (darkTheme) Icons.Outlined.DarkMode else Icons.Outlined.LightMode,
                contentDescription = null,
                tint = iconTint,
                modifier = Modifier.size(20.dp),
            )
        }
        Text(
            text = stringResource(R.string.profile_dark_theme_title),
            modifier = Modifier.weight(1f),
            style = MaterialTheme.typography.bodyLarge.copy(fontWeight = FontWeight.Medium),
            color = MaterialTheme.colorScheme.onSurface,
        )
        Switch(
            checked = darkTheme,
            onCheckedChange = { onToggleTheme() },
        )
    }
}

@Composable
private fun ProfileSkeleton() {
    SkeletonGroup(modifier = Modifier.fillMaxWidth()) {
        SkeletonCard(height = 112.dp)
        SkeletonCard(height = 72.dp)
        SkeletonButton()
        SkeletonLine(width = 180.dp, height = 20.dp)
        SkeletonCard(height = 240.dp)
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
