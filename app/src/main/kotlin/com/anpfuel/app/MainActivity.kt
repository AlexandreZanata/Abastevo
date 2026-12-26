package com.anpfuel.app

import android.content.Context
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.asPaddingValues
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.core.view.WindowCompat
import com.anpfuel.app.ui.components.LocalBottomSafePadding
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.lifecycleScope
import androidx.lifecycle.repeatOnLifecycle
import androidx.navigation.compose.rememberNavController
import com.anpfuel.app.capture.PrivateCaptureFiles
import com.anpfuel.app.locale.AppLocaleApplier
import com.anpfuel.app.locale.AppLocaleHolder
import com.anpfuel.app.navigation.AnpAppNavHost
import com.anpfuel.app.ui.terms.TermsGate
import com.anpfuel.app.ui.theme.AbastevoStatusBarBand
import com.anpfuel.app.ui.theme.AnpFuelTheme
import com.anpfuel.application.portable.AuthFlow
import com.anpfuel.domain.repository.OutboxBudgets
import dagger.hilt.android.AndroidEntryPoint
import javax.inject.Inject
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

@AndroidEntryPoint
class MainActivity : ComponentActivity() {

    @Inject lateinit var outbox: com.anpfuel.domain.repository.ContributionOutboxRepository
    @Inject lateinit var contributionScope: com.anpfuel.application.port.ContributionScopeProvider
    @Inject lateinit var contributionScheduler: com.anpfuel.data.worker.ContributionWorkScheduler
    @Inject lateinit var authFlow: AuthFlow
    @Inject lateinit var photoFlow: com.anpfuel.application.portable.PhotoFlow
    @Inject lateinit var enterpriseFence: com.anpfuel.application.enterprise.EnterpriseSessionFence
    @Inject lateinit var storeRecovery: com.anpfuel.application.usecase.premium.RecoverStorePurchasesUseCase
    @Inject lateinit var premiumStatusCache: com.anpfuel.app.ui.premium.PremiumStatusCache
    @Inject lateinit var crashUpload: dagger.Lazy<com.anpfuel.data.diagnostics.CrashUpload>

    override fun onStop() {
        // A rotation recreates the activity without leaving the app; it keeps enterprise handles.
        if (::enterpriseFence.isInitialized && !isChangingConfigurations) enterpriseFence.markBackground()
        super.onStop()
    }

    override fun onDestroy() {
        if (!isChangingConfigurations) com.anpfuel.app.ui.auth.AccountKeyUnlockSession.grant.reset()
        super.onDestroy()
    }

    override fun attachBaseContext(newBase: Context) {
        super.attachBaseContext(AppLocaleApplier.wrap(newBase, AppLocaleHolder.localeTag))
    }

    override fun onNewIntent(intent: android.content.Intent) {
        super.onNewIntent(intent)
        com.anpfuel.app.notification.NotificationOpenRequest.from(intent)
        com.anpfuel.app.notification.HelpdeskOpenRequest.from(intent)
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        if (savedInstanceState == null) {
            com.anpfuel.app.notification.NotificationOpenRequest.from(intent)
            com.anpfuel.app.notification.HelpdeskOpenRequest.from(intent)
        }
        // Resume and maintain short-lived tokens while the app is visible.
        // AuthFlow serializes rotations with logout; failures retain no live grant.
        lifecycleScope.launch {
            repeatOnLifecycle(Lifecycle.State.STARTED) {
                withContext(Dispatchers.IO) { PrivateCaptureFiles(applicationContext).sweep(); photoFlow.sweepExpired() }
                withContext(Dispatchers.IO) {
                    runCatching {
                        val scope = contributionScope.currentScope()
                        outbox.listOwnedPage(OutboxBudgets.HISTORY_PAGE_SIZE, 0).filter { it.scope == scope &&
                            it.phase != com.anpfuel.domain.repository.OwnedContributionPhase.CANCELLED &&
                            it.remoteStatus !in setOf(com.anpfuel.domain.repository.ContributionRemoteStatus.VALIDATED,
                                com.anpfuel.domain.repository.ContributionRemoteStatus.REJECTED,
                                com.anpfuel.domain.repository.ContributionRemoteStatus.EXPIRED) }
                            .forEach { contributionScheduler.enqueueContribution(it.commandId) }
                    }
                }
                while (true) {
                    withContext(Dispatchers.IO) { authFlow.refreshSession() }
                    delay(30_000L)
                }
            }
        }
        // B-BR-STORE-08: on every start, resend completed Play purchases the server has not
        // acknowledged yet, so a server outage never loses one. Nothing leaves the device when
        // no such purchase exists.
        lifecycleScope.launch {
            repeatOnLifecycle(Lifecycle.State.STARTED) {
                val result = withContext(Dispatchers.IO) {
                    try {
                        storeRecovery()
                    } catch (cancelled: kotlinx.coroutines.CancellationException) {
                        throw cancelled
                    } catch (_: Exception) {
                        null
                    }
                }
                val submitted = result as? com.anpfuel.application.usecase.premium.StoreRecoveryResult.Submitted
                if (submitted?.outcome is com.anpfuel.domain.premium.StoreVerification.Verified) premiumStatusCache.clear()
            }
        }
        enableEdgeToEdge()
        WindowCompat.setDecorFitsSystemWindows(window, false)
        setContent {
            // Light is the default theme; the Perfil toggle switches it for the session.
            var darkTheme by rememberSaveable { mutableStateOf(false) }
            val navController = rememberNavController()

            AnpFuelTheme(
                darkTheme = darkTheme,
                dynamicColor = false,
            ) {
                // Capture the bottom system inset before the nav shell and
                // screen scaffolds consume it; bottom-anchored surfaces
                // (dialogs) read it back via LocalBottomSafePadding.
                val bottomSafePadding = WindowInsets.navigationBars
                    .asPaddingValues()
                    .calculateBottomPadding()
                CompositionLocalProvider(
                    LocalBottomSafePadding provides bottomSafePadding,
                ) {
                    Box(Modifier.fillMaxSize()) {
                        // B-BR-TA01: nothing of the app is composed before the
                        // current terms were accepted on this device.
                        TermsGate(onDecline = { finish() }) {
                            com.anpfuel.app.diagnostics.CrashConsent(navController, crashUpload)
                            AnpAppNavHost(
                                navController = navController,
                                darkTheme = darkTheme,
                                onToggleTheme = { darkTheme = !darkTheme },
                            )
                        }
                        // Solid chrome behind the status bar on every screen.
                        AbastevoStatusBarBand()
                    }
                }
            }
        }
    }
}
