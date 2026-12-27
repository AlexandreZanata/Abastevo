package com.anpfuel.app.ui.auth

import android.content.Context
import androidx.activity.ComponentActivity
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.getUnclippedBoundsInRoot
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.test.performTextInput
import androidx.compose.ui.test.performTextReplacement
import androidx.lifecycle.ViewModelStore
import androidx.test.core.app.ApplicationProvider
import androidx.test.ext.junit.runners.AndroidJUnit4
import com.anpfuel.app.R
import com.anpfuel.app.ui.account.AccountScreen
import com.anpfuel.app.ui.theme.AnpFuelTheme
import com.anpfuel.application.portable.*
import com.anpfuel.data.local.auth.AndroidKeystoreKeys
import com.anpfuel.data.local.auth.KeystoreAccountKey
import com.anpfuel.data.local.auth.KeystoreSessionStore
import com.anpfuel.data.local.auth.SerializedAuthOperations
import com.anpfuel.domain.portable.PortableAuth
import java.security.KeyStore
import java.util.UUID
import org.junit.Assert.*
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/** Real screen + portable flow + real Keystore. The server port is synthetic/offline. */
@RunWith(AndroidJUnit4::class)
class AuthAccountContinuityDeviceTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()

    @Test
    fun createContinueReopenAndExplicitLogoutKeepCredentialCustody() {
        val context = ApplicationProvider.getApplicationContext<Context>()
        val scope = "signup-regression-" + UUID.randomUUID()
        val prefs = context.getSharedPreferences(scope, Context.MODE_PRIVATE)
        val sessionAlias = "$scope-session"
        val keyAlias = "$scope-key"
        val api = SyntheticAccountApi()
        val holder = ViewModelStore()
        val database=androidx.room.Room.inMemoryDatabaseBuilder(context,com.anpfuel.data.local.AnpFuelDatabase::class.java).build()
        val erasure=com.anpfuel.data.repository.OwnerLocalErasure(
            com.anpfuel.data.repository.RoomContributionOutboxRepository(database.contributionOutboxDao()),
            database.photoUploadSessionDao(),
            object:PhotoCache {
                override fun put(id:String,bytes:ByteArray,capturedAtMillis:Long)=error("unexpected photo")
                override fun get(id:String):ByteArray?=null
                override fun delete(id:String)=Unit
                override fun sweepExpired(nowMillis:Long)=0
            },
            com.anpfuel.application.port.ContributionScopeProvider {
                com.anpfuel.domain.model.ContributionScope("account:account-test:synthetic-key","https://test.invalid")
            },
        )
        fun restoredFlow() = AuthFlow(AuthPorts(
            KeystoreSessionStore(prefs, AndroidKeystoreKeys(), sessionAlias),
            KeystoreAccountKey(prefs, AndroidKeystoreKeys(), keyAlias),
            AuthWallClock { 100L }, PortableNonceSource { "synthetic-nonce" }, api, SerializedAuthOperations(),
        ))
        val flow = restoredFlow()
        lateinit var model: AuthViewModel
        var navigated = false
        try {
            compose.setContent {
                model = remember { AuthViewModel(flow,erasure).also { holder.put("auth", it) } }
                AnpFuelTheme(dynamicColor = false) {
                    AuthRoute(onNavigateBack = { navigated = true }, viewModel = model)
                }
            }
            compose.waitUntil(10_000L) { model.uiState.value.step == AuthStep.ENTRY }
            fun field(resource: Int) = compose.onNodeWithText(compose.activity.getString(resource))
            field(R.string.auth_create_with_email).performScrollTo().performClick()
            field(R.string.auth_public_name).performScrollTo().performTextInput("Test Person")
            field(R.string.auth_email_label).performScrollTo().performTextInput("test@example.invalid")
            field(R.string.auth_send_code).performScrollTo().performClick()
            compose.waitUntil(10_000L) { model.uiState.value.step == AuthStep.CODE_SENT }
            field(R.string.auth_code_label).performScrollTo().performTextInput("012345")
            field(R.string.auth_verify_code).performScrollTo().performClick()
            compose.waitUntil(10_000L) { model.uiState.value.step == AuthStep.KEY_ISSUED }
            assertNull(model.uiState.value.error)
            assertNotNull(flow.currentSession())
            assertEquals("Test Person", flow.currentKey()?.username)
            compose.onNodeWithText(compose.activity.getString(R.string.auth_saved_enter)).performScrollTo().performClick()
            compose.waitUntil(10_000L) { navigated }
            assertEquals(AuthStep.AUTHENTICATED, model.uiState.value.step)
            assertEquals(1, api.signupCalls)
            assertEquals(0, api.loginCalls)
            assertTrue(restoredFlow().rehydrate() is AuthFlow.AuthState.Active)
            compose.onNodeWithText(compose.activity.getString(R.string.auth_logout)).performScrollTo().performClick()
            compose.waitUntil(10_000L) { model.uiState.value.step == AuthStep.ENTRY }
            assertNull(flow.currentKey())
            assertNull(flow.currentSession())
            assertEquals(AuthFlow.AuthState.LoggedOut, restoredFlow().rehydrate())

            field(R.string.auth_key_login).performScrollTo().performClick()
            field(R.string.auth_lost_key).performScrollTo().performClick()
            field(R.string.auth_recovery_address_hint).performScrollTo().assertIsDisplayed()
            field(R.string.auth_email_label).performScrollTo().performTextInput("test@example.invalid")
            field(R.string.auth_send_code).performScrollTo().performClick()
            compose.waitUntil(10_000L) { model.uiState.value.error == AuthUiError.MailDeliveryUnavailable }
            field(R.string.auth_error_mail_delivery).performScrollTo().assertIsDisplayed()
            field(R.string.auth_code_label).assertDoesNotExist()
            field(R.string.auth_send_code).performScrollTo().performClick()
            compose.waitUntil(10_000L) { model.uiState.value.step == AuthStep.CODE_SENT }
            field(R.string.auth_recovery_warning).performScrollTo().assertIsDisplayed()
            field(R.string.auth_code_label).performScrollTo().performTextInput("012345")
            field(R.string.auth_verify_code).performScrollTo().performClick()
            compose.waitUntil(10_000L) { model.uiState.value.step == AuthStep.KEY_ISSUED }
            field(R.string.auth_new_key_title).performScrollTo().assertIsDisplayed()
            assertEquals("new-synthetic-key", flow.currentKey()?.accountKey)
            assertEquals(1, api.signupCalls)
        } finally {
            compose.runOnUiThread { holder.clear() }
            database.close()
            prefs.edit().clear().commit()
            KeyStore.getInstance("AndroidKeyStore").apply { load(null) }.also {
                it.deleteEntry(keyAlias)
                it.deleteEntry(sessionAlias)
            }
        }
    }

    @Test
    fun signupFormGoogleOptionsCancellationConflictAndProfileLinkingWithKeystore() {
        val context = ApplicationProvider.getApplicationContext<Context>()
        val scope = "google-ui-regression-" + UUID.randomUUID()
        val prefs = context.getSharedPreferences(scope, Context.MODE_PRIVATE)
        val sessionAlias = "$scope-session"
        val keyAlias = "$scope-key"
        val api = GoogleContinuityApi()
        val holder = ViewModelStore()
        val database = androidx.room.Room.inMemoryDatabaseBuilder(context, com.anpfuel.data.local.AnpFuelDatabase::class.java).build()
        val erasure = com.anpfuel.data.repository.OwnerLocalErasure(
            com.anpfuel.data.repository.RoomContributionOutboxRepository(database.contributionOutboxDao()),
            database.photoUploadSessionDao(),
            object : PhotoCache {
                override fun put(id: String, bytes: ByteArray, capturedAtMillis: Long) = error("unexpected photo")
                override fun get(id: String): ByteArray? = null
                override fun delete(id: String) = Unit
                override fun sweepExpired(nowMillis: Long) = 0
            },
            com.anpfuel.application.port.ContributionScopeProvider {
                com.anpfuel.domain.model.ContributionScope("account:account-test:synthetic-key", "https://test.invalid")
            },
        )
        fun newFlow() = AuthFlow(AuthPorts(
            KeystoreSessionStore(prefs, AndroidKeystoreKeys(), sessionAlias),
            KeystoreAccountKey(prefs, AndroidKeystoreKeys(), keyAlias),
            AuthWallClock { 100L }, PortableNonceSource { "synthetic-nonce" }, api, SerializedAuthOperations(),
        ))
        val flow = newFlow()
        lateinit var model: AuthViewModel
        var googleEnabled by mutableStateOf(false)
        var showAccountScreen by mutableStateOf(false)
        var gatewayOutcome: GoogleSignInResult = GoogleSignInResult.Cancelled
        val gateway = GoogleSignInGateway { gatewayOutcome }
        try {
            compose.setContent {
                model = remember { AuthViewModel(flow, erasure).also { holder.put("auth", it) } }
                AnpFuelTheme(dynamicColor = false) {
                    if (showAccountScreen) {
                        AccountScreen(
                            onNavigateBack = {},
                            onNavigateToAuth = {},
                            onOpenPremium = {},
                            authViewModel = model,
                            googleEnabled = googleEnabled,
                            googleGateway = gateway,
                        )
                    } else {
                        AuthRoute(
                            onNavigateBack = {},
                            viewModel = model,
                            googleEnabled = googleEnabled,
                            googleGateway = gateway,
                        )
                    }
                }
            }
            fun text(resource: Int) = compose.activity.getString(resource)
            compose.waitUntil(10_000L) { model.uiState.value.step == AuthStep.ENTRY }
            assertTrue(compose.onAllNodesWithText(text(R.string.auth_continue_google)).fetchSemanticsNodes().isEmpty())
            compose.onNodeWithContentDescription(text(R.string.auth_brand_wordmark)).assertIsDisplayed()
            compose.onNodeWithText(text(R.string.auth_create_with_email)).performScrollTo().performClick()
            compose.waitUntil(10_000L) { model.uiState.value.step == AuthStep.SIGNUP_FORM }
            assertTrue(compose.onAllNodesWithText(text(R.string.auth_continue_google)).fetchSemanticsNodes().isEmpty())
            compose.onNodeWithText(text(R.string.auth_signup_with_email)).assertDoesNotExist()

            googleEnabled = true
            compose.waitForIdle()
            val googleButton = compose.onNodeWithText(text(R.string.auth_continue_google)).getUnclippedBoundsInRoot()
            val emailOption = compose.onNodeWithText(text(R.string.auth_signup_with_email)).getUnclippedBoundsInRoot()
            val publicName = compose.onNodeWithText(text(R.string.auth_public_name)).getUnclippedBoundsInRoot()
            assertTrue(googleButton.bottom <= emailOption.top)
            assertTrue(emailOption.bottom <= publicName.top)
            compose.onNodeWithText(text(R.string.auth_send_code)).performScrollTo().assertIsDisplayed()
            compose.onNodeWithText(text(R.string.auth_continue_google)).performScrollTo().assertIsDisplayed()
            compose.onNodeWithText(text(R.string.auth_public_name)).performScrollTo().performTextInput("Maria Teste")
            compose.onNodeWithText(text(R.string.auth_email_label)).performScrollTo().performTextInput("maria@example.invalid")

            gatewayOutcome = GoogleSignInResult.Cancelled
            compose.onNodeWithText(text(R.string.auth_continue_google)).performScrollTo().performClick()
            compose.waitUntil(10_000L) { model.uiState.value.step == AuthStep.SIGNUP_FORM }
            assertEquals("Maria Teste", model.uiState.value.name)
            assertEquals("maria@example.invalid", model.uiState.value.email)
            assertNull(model.uiState.value.error)

            gatewayOutcome = GoogleSignInResult.Selected("taken-email-token", null)
            compose.onNodeWithText(text(R.string.auth_continue_google)).performScrollTo().performClick()
            compose.waitUntil(10_000L) { model.uiState.value.error == AuthUiError.ProviderEmailInUse }
            compose.onNodeWithText(text(R.string.auth_error_provider_email_in_use)).performScrollTo().assertIsDisplayed()
            assertEquals("Maria Teste", model.uiState.value.name)
            assertEquals("maria@example.invalid", model.uiState.value.email)

            gatewayOutcome = GoogleSignInResult.Selected("new-google-token", "Google Name")
            compose.onNodeWithText(text(R.string.auth_continue_google)).performScrollTo().performClick()
            compose.waitUntil(10_000L) { model.uiState.value.step == AuthStep.CONFIRM_NAME }
            compose.onNodeWithText(text(R.string.auth_save_name)).performScrollTo().performClick()
            compose.waitUntil(10_000L) { model.uiState.value.step == AuthStep.AUTHENTICATED }

            compose.runOnIdle {
                googleEnabled = false
                model.beginRecoveryEmailChange()
            }
            compose.onNodeWithText(text(R.string.auth_google_proof_unavailable)).performScrollTo().assertIsDisplayed()
            compose.onNodeWithText(text(R.string.auth_continue_google)).assertDoesNotExist()
            compose.onNodeWithTag("account-key-entry").assertDoesNotExist()
            compose.runOnIdle {
                model.onCancelProfileEdit()
                googleEnabled = true
            }
            compose.onNodeWithText(text(R.string.auth_logout)).performScrollTo().performClick()
            compose.waitUntil(10_000L) { model.uiState.value.step == AuthStep.ENTRY }

            val google = compose.onNode(hasText(text(R.string.auth_continue_google)) and hasClickAction())
            val signup = compose.onNode(hasText(text(R.string.auth_create_with_email)) and hasClickAction())
            val googleBounds = google.getUnclippedBoundsInRoot()
            val signupBounds = signup.getUnclippedBoundsInRoot()
            assertTrue(googleBounds.bottom <= signupBounds.top)
            assertEquals(googleBounds.left, signupBounds.left)
            assertEquals(googleBounds.right, signupBounds.right)
            signup.performScrollTo().performClick()
            compose.waitUntil(10_000L) { model.uiState.value.step == AuthStep.SIGNUP_FORM }
            compose.onNodeWithText(text(R.string.auth_continue_google)).performScrollTo().performClick()
            compose.waitUntil(10_000L) { model.uiState.value.step == AuthStep.AUTHENTICATED }
            assertEquals("Maria Teste", model.uiState.value.profile?.publicName)

            compose.onNodeWithText(text(R.string.auth_logout)).performScrollTo().performClick()
            compose.waitUntil(10_000L) { model.uiState.value.step == AuthStep.ENTRY }
            compose.onNodeWithText(text(R.string.auth_key_login)).performScrollTo().performClick()
            compose.waitUntil(10_000L) { model.uiState.value.step == AuthStep.KEY_ENTRY }
            compose.onNodeWithTag("account-key-entry").performScrollTo().performTextInput("synthetic-only-key")
            compose.onNodeWithTag("account-key-submit").performScrollTo().performClick()
            compose.waitUntil(10_000L) { model.uiState.value.error == AuthUiError.InvalidKeyFormat }
            assertEquals(AuthStep.KEY_ENTRY, model.uiState.value.step)
            compose.onNodeWithTag("account-key-entry").performScrollTo().performTextReplacement(TEST_KEY)
            compose.onNodeWithTag("account-key-submit").performScrollTo().performClick()
            compose.waitUntil(10_000L) { model.uiState.value.step == AuthStep.AUTHENTICATED }

            showAccountScreen = true
            compose.waitForIdle()
            compose.onNodeWithText(text(R.string.auth_google)).performScrollTo().performClick()
            compose.waitUntil(10_000L) { model.uiState.value.step == AuthStep.REAUTHENTICATION }
            compose.onNodeWithTag("account-key-entry").performScrollTo().performTextInput(TEST_KEY)
            compose.onNodeWithTag("account-key-submit").performScrollTo().performClick()
            compose.waitUntil(10_000L) { model.uiState.value.step == AuthStep.LINK_GOOGLE }
            gatewayOutcome = GoogleSignInResult.Selected("link-google-token", null)
            compose.onNodeWithText(text(R.string.auth_continue_google)).performScrollTo().performClick()
            compose.waitUntil(10_000L) { model.uiState.value.step == AuthStep.AUTHENTICATED }
            compose.onNodeWithText(text(R.string.auth_google_linked)).performScrollTo().assertIsDisplayed()
            assertNotNull(flow.currentKey())
        } finally {
            compose.runOnUiThread { holder.clear() }
            database.close()
            prefs.edit().clear().commit()
            KeyStore.getInstance("AndroidKeyStore").apply { load(null) }.also {
                it.deleteEntry(keyAlias)
                it.deleteEntry(sessionAlias)
            }
        }
    }

    private companion object {
        // Valid shape only. No account or server outside this test uses the value.
        val TEST_KEY = "abcd2345".repeat(4)
    }

    private class GoogleContinuityApi : AuthAccountApi {
        private val googleSession = PortableAuth.Session("family-google", "account-google", "access-g", "refresh-g", 1000L, 2000L)
        private val keySession = PortableAuth.Session("family-key", "account-key", "access-k", "refresh-k", 1000L, 2000L)
        private var googleComplete = false
        private var keyLinked = false

        override fun loginWithGoogle(idToken: String, rawNonce: String): AuthApiResult<GoogleLogin> = when (idToken) {
            "taken-email-token" -> AuthApiResult.Err(PortableAuth.Verdict.PROVIDER_EMAIL_IN_USE)
            "new-google-token" -> AuthApiResult.Ok(GoogleLogin(googleSession, !googleComplete, googleComplete))
            else -> AuthApiResult.Err("oidc-wrong-audience")
        }

        override fun updateName(session: PortableAuth.Session, name: String): AuthApiResult<PortableAuth.Profile> {
            googleComplete = true
            return profile(session)
        }

        override fun loginWithKey(accountKey: String): AuthApiResult<KeyLogin> =
            if (accountKey == TEST_KEY) AuthApiResult.Ok(KeyLogin(keySession, "Key Owner"))
            else AuthApiResult.Err("key-invalid")

        override fun linkGoogle(session: PortableAuth.Session, idToken: String, rawNonce: String): AuthApiResult<Unit> {
            if (session.accountId == keySession.accountId && idToken == "link-google-token") {
                keyLinked = true
                return AuthApiResult.Ok(Unit)
            }
            return AuthApiResult.Err("link-cross-account-refused")
        }

        override fun profile(session: PortableAuth.Session): AuthApiResult<PortableAuth.Profile> =
            if (session.accountId == googleSession.accountId) {
                AuthApiResult.Ok(
                    PortableAuth.Profile(
                        accountId = googleSession.accountId,
                        name = if (googleComplete) "Maria Teste" else null,
                        publicName = if (googleComplete) "Maria Teste" else "Pessoa",
                        profileComplete = googleComplete,
                        recoveryEmailHint = "m***@example.invalid",
                        hasAccountKey = false,
                        providers = setOf(PortableAuth.PROVIDER_GOOGLE),
                    ),
                )
            } else {
                AuthApiResult.Ok(
                    PortableAuth.Profile(
                        accountId = keySession.accountId,
                        name = "Key Owner",
                        publicName = "Key Owner",
                        profileComplete = true,
                        recoveryEmailHint = "k***@example.invalid",
                        hasAccountKey = true,
                        providers = if (keyLinked) setOf(PortableAuth.PROVIDER_GOOGLE) else emptySet(),
                    ),
                )
            }

        override fun refresh(familyId: String, refreshToken: String) =
            AuthApiResult.Ok(if (familyId == googleSession.familyId) googleSession else keySession)

        override fun revokeAll(familyId: String, accessToken: String) = AuthApiResult.Ok(Unit)
        override fun requestCode(email: String) = error("Unexpected")
        override fun consumeCode(email: String, code: String) = error("Unexpected")
        override fun createKeyAccount(username: String) = error("Unexpected")
        override fun linkProvider(session: PortableAuth.Session, provider: String, idToken: String, nonce: String) = error("Unexpected")
        override fun deleteAccount(session: PortableAuth.Session) = error("Unexpected")
    }

    private class SyntheticAccountApi : AuthAccountApi {
        var loginCalls = 0
        var signupCalls = 0
        private var recoveryRequests = 0
        private val session = PortableAuth.Session("family-test", "account-test", "access-test", "refresh-test", 1000L, 2000L)
        override fun createKeyAccount(username: String): AuthApiResult<AuthFlow.KeyIssued> = error("Unexpected legacy signup")
        override fun requestCode(email: String, purpose: PortableAuth.CodePurpose, locale: String): AuthApiResult<Unit> {
            assertEquals("test@example.invalid", email)
            if (purpose == PortableAuth.CodePurpose.RECOVERY) {
                return if (recoveryRequests++ == 0) AuthApiResult.Err("mail-delivery-unavailable") else AuthApiResult.Ok(Unit)
            }
            assertEquals(PortableAuth.CodePurpose.SIGNUP, purpose)
            return AuthApiResult.Ok(Unit)
        }
        override fun recover(email: String, code: String): AuthApiResult<IssuedAccountKey> {
            assertEquals("test@example.invalid", email)
            assertEquals("012345", code)
            return AuthApiResult.Ok(IssuedAccountKey(session, "Test Person", "new-synthetic-key"))
        }
        override fun signUp(name: String, email: String, code: String): AuthApiResult<IssuedAccountKey> {
            signupCalls++
            assertEquals("Test Person", name)
            assertEquals("test@example.invalid", email)
            assertEquals("012345", code)
            return AuthApiResult.Ok(IssuedAccountKey(session, name, TEST_KEY))
        }
        override fun loginWithKey(accountKey: String): AuthApiResult<KeyLogin> {
            loginCalls++
            return if (accountKey == TEST_KEY) AuthApiResult.Ok(KeyLogin(session, "Test Person"))
            else AuthApiResult.Err("key-invalid")
        }
        override fun refresh(familyId: String, refreshToken: String) = AuthApiResult.Ok(session)
        // Explicit logout must clear disk custody even when server revocation is offline.
        override fun revokeAll(familyId: String, accessToken: String) = AuthApiResult.Err(PortableAuth.UNAVAILABLE)
        override fun requestCode(email: String): AuthApiResult<Unit> = error("Unexpected email ceremony")
        override fun consumeCode(email: String, code: String): AuthApiResult<ConsumeOk> = error("Unexpected email ceremony")
        override fun linkProvider(session: PortableAuth.Session, provider: String, idToken: String, nonce: String): AuthApiResult<Unit> = error("Unexpected provider ceremony")
        override fun deleteAccount(session: PortableAuth.Session): AuthApiResult<Unit> = error("Unexpected deletion")
    }
}
