package com.anpfuel.app.ui.coins

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.CheckCircle
import androidx.compose.material.icons.filled.NearMe
import androidx.compose.material.icons.filled.PhotoCamera
import androidx.compose.material.icons.outlined.Description
import androidx.compose.material.icons.outlined.ErrorOutline
import androidx.compose.material.icons.outlined.Schedule
import androidx.compose.material.icons.outlined.Sell
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.LocalContentColor
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.hilt.navigation.compose.hiltViewModel
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LifecycleEventEffect
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.anpfuel.app.R
import com.anpfuel.app.location.rememberLocationPermissionRequest
import com.anpfuel.app.ui.accessibility.liveRegionSemantics
import com.anpfuel.app.ui.components.AnpScaffold
import com.anpfuel.app.ui.components.AnpTopAppBar
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.OutlinedButton
import com.anpfuel.app.ui.theme.AbastevoSpacing
import com.anpfuel.app.ui.theme.LocalAbastevoChromeColors
import com.anpfuel.domain.coins.CoinsPolicyV1

/** Explains Abastevo Coins and joins with one explicit command (BUC-COIN-01). */
@Composable
fun CoinsJoinScreen(
    onNavigateBack: () -> Unit,
    onSignIn: () -> Unit,
    onJoined: () -> Unit,
    modifier: Modifier = Modifier,
    viewModel: CoinsJoinViewModel = hiltViewModel(),
) {
    val state by viewModel.state.collectAsStateWithLifecycle()
    val askLocation = rememberLocationPermissionRequest { _, _ -> viewModel.onLocationAnswered() }
    LifecycleEventEffect(Lifecycle.Event.ON_RESUME) { viewModel.onResumed() }
    LaunchedEffect(state.step) {
        when (state.step) {
            CoinsJoinStep.SIGN_IN -> {
                viewModel.onSignInOpened()
                onSignIn()
            }
            CoinsJoinStep.LOCATION -> askLocation()
            CoinsJoinStep.JOINED -> onJoined()
            CoinsJoinStep.READING, CoinsJoinStep.JOINING -> Unit
        }
    }
    CoinsJoinContent(state, onNavigateBack, viewModel::participate, modifier)
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun CoinsJoinContent(
    state: CoinsJoinUiState,
    onNavigateBack: () -> Unit,
    onParticipate: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val terms = rememberCoinsTermsLink()
    var showRules by rememberSaveable { mutableStateOf(false) }
    if (showRules) CoinsRulesDialog(onDismiss = { showRules = false })
    AnpScaffold(
        modifier = modifier.fillMaxSize(),
        topBar = { AnpTopAppBar(title = { CoinsBarTitle() }, onNavigateUp = onNavigateBack) },
    ) { padding ->
        BoxWithConstraints(Modifier.fillMaxSize().padding(padding)) {
            // The actions sit at the bottom while everything fits and follow the text when it does not.
            Column(
                Modifier
                    .fillMaxWidth()
                    .verticalScroll(rememberScrollState())
                    .heightIn(min = maxHeight)
                    .padding(horizontal = AbastevoSpacing.screenGutter, vertical = AbastevoSpacing.md),
                verticalArrangement = Arrangement.SpaceBetween,
            ) {
                Column(verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.md)) {
                    JoinHero()
                    EarningRows()
                    TermsRows()
                    EntryRowCard(
                        Icons.Outlined.Description,
                        stringResource(R.string.coins_terms),
                        stringResource(R.string.coins_terms_hint),
                        onClick = terms.open,
                        onClickLabel = null,
                    )
                    terms.message?.let { NoticeCard(it, Modifier.liveRegionSemantics()) }
                }
                Column(Modifier.padding(top = AbastevoSpacing.lg), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    state.error?.let { NoticeCard(stringResource(failureText(it)), Modifier.liveRegionSemantics()) }
                    Button(onClick = onParticipate, enabled = !state.busy, modifier = Modifier.fillMaxWidth()) {
                        if (state.busy) {
                            CircularProgressIndicator(Modifier.size(20.dp), color = LocalContentColor.current, strokeWidth = 2.dp)
                        } else {
                            ButtonLabel(stringResource(R.string.coins_join_action))
                        }
                    }
                    OutlinedButton(onClick = { showRules = true }, modifier = Modifier.fillMaxWidth()) {
                        ButtonLabel(stringResource(R.string.coins_see_rules))
                    }
                }
            }
        }
    }
}

@Composable
private fun JoinHero() {
    BlackCoinCard {
        Text(
            stringResource(R.string.coins_join_title),
            style = MaterialTheme.typography.headlineSmall,
            fontWeight = FontWeight.ExtraBold,
            modifier = Modifier.semantics { heading() },
        )
        Text(
            stringResource(R.string.coins_join_value, CoinsPolicyV1.EXCHANGE_COINS, CoinsPolicyV1.EXCHANGE_DAYS),
            style = CoinsType.support,
            color = LocalAbastevoChromeColors.current.contentMuted,
            modifier = Modifier.padding(top = AbastevoSpacing.xs),
        )
    }
}

/** The black card of the program: text on the left, the big coin on the right. */
@Composable
internal fun BlackCoinCard(modifier: Modifier = Modifier, below: (@Composable () -> Unit)? = null, texts: @Composable () -> Unit) {
    val chrome = LocalAbastevoChromeColors.current
    Surface(modifier.fillMaxWidth(), shape = MaterialTheme.shapes.large, color = chrome.hero, contentColor = chrome.content) {
        Column(Modifier.padding(horizontal = AbastevoSpacing.lg, vertical = 18.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(14.dp)) {
                Column(Modifier.weight(1f)) { texts() }
                Coin(if (isLargeText) 64.dp else 92.dp)
            }
            below?.invoke()
        }
    }
}

@Composable
private fun EarningRows() = CoinsCard {
    InfoRow(
        Icons.Default.PhotoCamera,
        stringResource(R.string.coins_join_photo),
        stringResource(R.string.coins_join_photo_hint, CoinsPolicyV1.STALE_STATION_COINS, CoinsPolicyV1.STATION_STALE_DAYS),
    )
    CoinsDivider()
    InfoRow(
        Icons.Outlined.Sell,
        stringResource(R.string.coins_join_update),
        stringResource(R.string.coins_join_update_hint, CoinsPolicyV1.UPDATED_PRICE_COINS),
    )
    CoinsDivider()
    InfoRow(
        Icons.Default.CheckCircle,
        stringResource(R.string.coins_join_confirm),
        stringResource(R.string.coins_join_confirm_hint, CoinsPolicyV1.CONFIRMATION_COINS),
    )
}

@Composable
private fun TermsRows() = CoinsCard {
    InfoRow(Icons.Default.NearMe, stringResource(R.string.coins_join_location), stringResource(R.string.coins_join_location_hint))
    CoinsDivider()
    InfoRow(
        Icons.Outlined.Schedule,
        pluralStringResource(R.plurals.coins_join_limits, CoinsPolicyV1.DAY_VISITS, CoinsPolicyV1.DAY_VISITS),
        stringResource(R.string.coins_join_limits_hint, CoinsPolicyV1.WEEK_COINS),
    )
}

/** Something the person must know now, in words, with an icon. */
@Composable
internal fun NoticeCard(text: String, modifier: Modifier = Modifier, action: (@Composable () -> Unit)? = null) {
    CoinsCard(modifier) {
        Column(Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.md)) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(AbastevoSpacing.md)) {
                Icon(Icons.Outlined.ErrorOutline, contentDescription = null, tint = MaterialTheme.colorScheme.tertiary)
                Text(text, style = CoinsType.support, modifier = Modifier.weight(1f))
            }
            action?.invoke()
        }
    }
}
