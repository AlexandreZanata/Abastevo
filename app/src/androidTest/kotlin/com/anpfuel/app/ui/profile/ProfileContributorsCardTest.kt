package com.anpfuel.app.ui.profile

import androidx.activity.ComponentActivity
import androidx.compose.runtime.mutableStateOf
import androidx.compose.ui.test.onAllNodesWithTag
import androidx.compose.foundation.layout.Column
import com.anpfuel.application.portable.AuthApiResult
import com.anpfuel.app.ui.auth.AuthStep
import com.anpfuel.app.ui.auth.AuthUiState
import com.anpfuel.app.ui.account.ACCOUNT_DRIVER_PHOTO_TAG
import com.anpfuel.app.ui.account.SignedInAccountContent
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.lifecycle.viewmodel.compose.viewModel
import androidx.test.ext.junit.runners.AndroidJUnit4
import com.anpfuel.app.R
import com.anpfuel.app.navigation.Routes
import com.anpfuel.app.ui.contributors.CONTRIBUTORS_ENTRY_TEST_TAG
import com.anpfuel.app.ui.premium.PremiumContent
import com.anpfuel.app.ui.premium.PremiumUiState
import com.anpfuel.app.ui.theme.AnpFuelTheme
import com.anpfuel.application.enterprise.EnterpriseAccessBinding
import com.anpfuel.application.enterprise.EnterpriseContextFlow
import com.anpfuel.application.enterprise.EnterpriseContextGateway
import com.anpfuel.application.enterprise.EnterpriseContextSummary
import com.anpfuel.application.enterprise.EnterpriseLocalContext
import com.anpfuel.application.enterprise.EnterpriseMembershipHints
import com.anpfuel.application.enterprise.UnavailableEnterprisePersistence
import com.anpfuel.application.port.NetworkConnectivityGateway
import com.anpfuel.application.portable.AuthAccountApi
import com.anpfuel.application.portable.AuthFlow
import com.anpfuel.application.portable.AuthKeyStore
import com.anpfuel.application.portable.AuthOperationLock
import com.anpfuel.application.portable.AuthPorts
import com.anpfuel.application.portable.AuthSessionStore
import com.anpfuel.application.portable.AuthWallClock
import com.anpfuel.domain.portable.PortableAuth
import com.anpfuel.application.portable.PortableNonceSource
import com.anpfuel.app.ui.auth.AuthViewModel
import com.anpfuel.data.local.dao.PhotoUploadSessionDao
import com.anpfuel.data.local.entity.PhotoUploadSessionEntity
import com.anpfuel.data.repository.OwnerLocalErasure
import com.anpfuel.application.port.ContributionScopeProvider
import com.anpfuel.application.portable.PhotoCache
import com.anpfuel.domain.model.ContributionDraft
import com.anpfuel.domain.repository.ContributionOutboxRepository
import com.anpfuel.domain.repository.OwnedContribution
import com.anpfuel.domain.repository.QueuedContribution
import kotlinx.coroutines.flow.flowOf
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/**
 * B-BR-CTB contributors entry on Perfil.
 *
 * Renders the real [ProfileScreen] with a signed-out session store: no new
 * test dependency, no Hilt, no network. Hand fakes cover only the
 * construction seams; the order assertion runs against production UI code.
 */
@RunWith(AndroidJUnit4::class)
class ProfileContributorsCardTest {
    private val signedProfile = PortableAuth.Profile(
        accountId = "account-test",
        publicName = "Test Person",
        name = "Test Person",
        profileComplete = true,
        recoveryEmailHint = null,
        hasAccountKey = false,
        providers = emptySet(),
    )

    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()

    /** A guest, or with [session] a signed account whose profile read succeeds offline. */
    private fun guestAuth(session: PortableAuth.Session? = null) = AuthViewModel(
        AuthFlow(
            AuthPorts(
                store = object : AuthSessionStore {
                    override fun save(session: PortableAuth.Session) = Unit
                    override fun load(): PortableAuth.Session? = session
                    override fun clear() = Unit
                },
                keys = object : AuthKeyStore {
                    override fun saveKey(backup: AuthFlow.KeyBackup) = Unit
                    override fun loadKey(): AuthFlow.KeyBackup? = null
                    override fun clearKey() = Unit
                },
                clock = AuthWallClock { 0L },
                nonces = PortableNonceSource { "nonce" },
                api = object : AuthAccountApi {
                    override fun requestCode(email: String) = TODO("unused")
                    override fun consumeCode(email: String, code: String) = TODO("unused")
                    override fun createKeyAccount(username: String) = TODO("unused")
                    override fun loginWithKey(accountKey: String) = TODO("unused")
                    override fun refresh(familyId: String, refreshToken: String) = TODO("unused")
                    override fun revokeAll(familyId: String, accessToken: String) = TODO("unused")
                    override fun linkProvider(
                        session: PortableAuth.Session,
                        provider: String,
                        idToken: String,
                        nonce: String,
                    ) = TODO("unused")

                    override fun deleteAccount(session: PortableAuth.Session) = TODO("unused")
                    override fun profile(session: PortableAuth.Session) = AuthApiResult.Ok(signedProfile)
                },
                lock = object : AuthOperationLock {
                    override fun <T> withLock(operation: () -> T): T = operation()
                },
            ),
        ),
        OwnerLocalErasure(
            outbox = object : ContributionOutboxRepository {
                override suspend fun markDispatched(commandId: String, nonce: String) = TODO("unused")
                override suspend fun markAcknowledged(commandId: String, revision: Int) = TODO("unused")
                override suspend fun markFailed(commandId: String, nowMillis: Long) = TODO("unused")
                override suspend fun cancel(commandId: String) = TODO("unused")
                override suspend fun listOwnedPage(limit: Int, offset: Int): List<OwnedContribution> = TODO("unused")
                override suspend fun findOwned(commandId: String): OwnedContribution? = TODO("unused")
                override suspend fun purgeTerminalHistory(): Int = TODO("unused")
                override suspend fun purgeOwned(ownerScope: String): Int = TODO("unused")
                override suspend fun enqueue(
                    draft: ContributionDraft,
                    payloadJson: String,
                ): QueuedContribution = TODO("unused")

                override suspend fun findDispatchable(commandId: String, nowMillis: Long): QueuedContribution? =
                    TODO("unused")

                override suspend fun listDispatchablePage(nowMillis: Long, limit: Int): List<QueuedContribution> =
                    TODO("unused")

                override suspend fun loadPayload(commandId: String): String? = TODO("unused")
            },
            photoSessions = object : PhotoUploadSessionDao {
                override suspend fun find(captureId: String): PhotoUploadSessionEntity? = null
                override suspend fun insert(session: PhotoUploadSessionEntity): Long = 0L
                override suspend fun ready(captureId: String, sessionId: String, evidenceId: String): Int = 0
                override suspend fun listByOwner(ownerScope: String): List<PhotoUploadSessionEntity> = emptyList()
                override suspend fun deleteByOwner(ownerScope: String): Int = 0
            },
            photoCache = object : PhotoCache {
                override fun put(id: String, bytes: ByteArray, capturedAtMillis: Long) = Unit
                override fun get(id: String): ByteArray? = null
                override fun delete(id: String) = Unit
                override fun sweepExpired(nowMillis: Long): Int = 0
            },
            scopeProvider = ContributionScopeProvider { TODO("unused") },
        ),
    )

    private fun guestCompanyEntry(): CompanyModeEntryViewModel {
        val gateway = object : EnterpriseContextGateway {
            override fun currentBinding() = null
            override suspend fun open() = error("Guest cannot open a company session")
            override suspend fun list(binding: EnterpriseAccessBinding, afterOrganizationId: String?) =
                error("Guest cannot list companies")
            override suspend fun read(binding: EnterpriseAccessBinding, context: EnterpriseContextSummary) =
                error("Guest cannot read a company")
            override fun invalidate() = Unit
        }
        val local = EnterpriseLocalContext({ null }, { "https://example.invalid" }, UnavailableEnterprisePersistence)
        return CompanyModeEntryViewModel(
            EnterpriseContextFlow(gateway, local),
            gateway,
            object : EnterpriseMembershipHints {
                override fun linked(accountId: String, origin: String) = null
                override fun record(accountId: String, origin: String, linked: Boolean) = error("Guest has no account")
            },
            object : NetworkConnectivityGateway {
                override fun observeIsConnected() = flowOf(false)
            },
        )
    }

    private fun render(
        opened: () -> Unit = {},
        navigate: (String) -> Unit = {},
        session: PortableAuth.Session? = null,
        headerState: ProfileHeaderUiState = ProfileHeaderUiState(),
    ) {
        val premium = mutableStateOf(false)
        compose.setContent {
            AnpFuelTheme(darkTheme = false) {
                if (premium.value) {
                    PremiumContent(
                        state = PremiumUiState(signedOut = true),
                        onBack = { premium.value = false },
                        onSignIn = { navigate(Routes.AUTH) },
                        onManageSubscription = { error("Guest cannot manage subscriptions") },
                        onRefresh = { error("Guest cannot request a private status") },
                        onRestoreUnavailable = { error("Guest cannot restore purchases") },
                        onClearNotice = {},
                        onSubscribe = { error("Guest cannot start a purchase") },
                    )
                } else {
                    ProfileScreen(
                        darkTheme = false,
                        onToggleTheme = {},
                        onNavigate = navigate,
                        onOpenPremium = { premium.value = true },
                        onOpenContributors = opened,
                        authViewModel = viewModel { guestAuth(session) },
                        companyModeEntry = viewModel { guestCompanyEntry() },
                        headerStateOverride = headerState,
                    )
                }
            }
        }
        compose.waitUntil(timeoutMillis = 10_000) {
            try {
                compose.onNodeWithTag(PROFILE_TOOL_PRIVACY_TEST_TAG).fetchSemanticsNode()
                true
            } catch (_: AssertionError) {
                false
            }
        }
    }

    @Test fun guestCanExplorePremiumBeforeChoosingFreeSignInWithoutOpeningCheckout() {
        val routes = mutableListOf<String>()
        render(navigate = { routes.add(it) })
        fun text(id: Int) = compose.onNodeWithText(compose.activity.getString(id))
        text(R.string.profile_guest_title).assertIsDisplayed()
        text(R.string.profile_action_sign_in).performScrollTo().assertIsDisplayed()
        text(R.string.profile_action_manage_account).assertDoesNotExist()
        compose.onNodeWithTag(PROFILE_DRIVER_PHOTO_TAG).assertDoesNotExist()
        compose.onNodeWithTag("enterprise-context-entry").assertIsNotEnabled()
        text(R.string.premium_vehicle_benefit).performScrollTo().assertIsDisplayed()
        text(R.string.premium_entry_subtitle).assertDoesNotExist()
        compose.onNodeWithTag(PROFILE_PREMIUM_ENTRY_TEST_TAG).performScrollTo().performClick()

        text(R.string.premium_signed_out_title).performScrollTo().assertIsDisplayed()
        text(R.string.premium_vehicle_benefit_detail).performScrollTo().assertIsDisplayed()
        text(R.string.premium_status_active).assertDoesNotExist()
        text(R.string.premium_manage).assertDoesNotExist()
        text(R.string.premium_restore).assertDoesNotExist()
        text(R.string.premium_store_subscribe).assertDoesNotExist()
        text(R.string.premium_trial_title).assertDoesNotExist()
        compose.runOnIdle { assertTrue(routes.isEmpty()) }
        text(R.string.profile_action_sign_in).performScrollTo().performClick()
        compose.runOnIdle { assertEquals(listOf(Routes.AUTH), routes) }
    }

    /** B-BR-DRIVER-PHOTO-05: the photo entry sits on the signed-in square avatar without the legacy connected card. */
    @Test fun signedAccountSeesThePublicProfilePhotoEntryOnProfile() {
        render(
            session = PortableAuth.Session("family", signedProfile.accountId, "access", "refresh", 3_600, 86_400),
            headerState = ProfileHeaderUiState(isPremium = false),
        )
        compose.waitUntil(10_000) {
            compose.onAllNodesWithTag(PROFILE_DRIVER_PHOTO_TAG).fetchSemanticsNodes().isNotEmpty()
        }
        compose.onNodeWithTag(PROFILE_DRIVER_PHOTO_TAG).assertIsDisplayed()
        compose.onNodeWithText(compose.activity.getString(R.string.profile_signed_in_subtitle)).assertDoesNotExist()
        compose.onNodeWithText(compose.activity.getString(R.string.profile_premium_explore)).assertIsDisplayed()
    }

    @Test fun premiumAccountShowsManageSubscriptionBanner() {
        render(
            session = PortableAuth.Session("family", signedProfile.accountId, "access", "refresh", 3_600, 86_400),
            headerState = ProfileHeaderUiState(isPremium = true),
        )
        compose.waitUntil(10_000) {
            compose.onAllNodesWithTag(PROFILE_DRIVER_PHOTO_TAG).fetchSemanticsNodes().isNotEmpty()
        }
        compose.onNodeWithText(compose.activity.getString(R.string.profile_premium_manage)).assertIsDisplayed()
    }

    @Test fun accountDetailsOpenThePublicProfilePhotoButLoginCompletionDoesNot() {
        var opened = 0
        val withEntry = mutableStateOf(true)
        compose.setContent {
            AnpFuelTheme(darkTheme = false) {
                Column {
                    SignedInAccountContent(
                        state = AuthUiState(step = AuthStep.AUTHENTICATED, profile = signedProfile),
                        viewModel = viewModel { guestAuth() },
                        onDelete = {},
                        googleEnabled = false,
                        onOpenDriverPhoto = if (withEntry.value) ({ opened++ }) else null,
                    )
                }
            }
        }
        compose.onNodeWithText(compose.activity.getString(R.string.drivers_photo_entry_account)).assertIsDisplayed()
        compose.onNodeWithTag(ACCOUNT_DRIVER_PHOTO_TAG).performClick()
        compose.runOnIdle { assertEquals(1, opened) }
        // Login completion reuses this content without the entry.
        withEntry.value = false
        compose.onNodeWithTag(ACCOUNT_DRIVER_PHOTO_TAG).assertDoesNotExist()
    }

    @Test fun contributorsEntryIsDisplayedLastAfterPrivacy() {
        render()
        val entry = compose.onNodeWithTag(CONTRIBUTORS_ENTRY_TEST_TAG)
        entry.performScrollTo()
        entry.assertIsDisplayed()
        val privacyTop = compose.onNodeWithTag(PROFILE_TOOL_PRIVACY_TEST_TAG)
            .performScrollTo()
            .fetchSemanticsNode().boundsInRoot.top
        val entryTop = entry.fetchSemanticsNode().boundsInRoot.top
        assertTrue("contributors entry must be the last Profile item", entryTop > privacyTop)
    }

    @Test fun contributorsEntryClickOpensContributors() {
        var opened = false
        render(opened = { opened = true })
        compose.onNodeWithTag(CONTRIBUTORS_ENTRY_TEST_TAG)
            .performScrollTo()
            .performClick()
        assertTrue(opened)
    }
}
