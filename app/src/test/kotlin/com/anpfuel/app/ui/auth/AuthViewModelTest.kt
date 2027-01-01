package com.anpfuel.app.ui.auth

import app.cash.turbine.test
import com.anpfuel.application.portable.AuthApiResult
import com.anpfuel.application.portable.AuthFlow
import com.anpfuel.application.portable.DeletionPreviewOrganization
import com.anpfuel.application.portable.GoogleLogin
import com.anpfuel.application.portable.GoogleSignInGateway
import com.anpfuel.application.portable.GoogleSignInResult
import com.anpfuel.domain.account.GoogleNonce
import com.anpfuel.domain.portable.PortableAuth.CodePurpose
import com.anpfuel.domain.portable.PortableAuth
import com.anpfuel.data.repository.OwnerLocalErasure
import io.mockk.coEvery
import io.mockk.coVerify
import io.mockk.every
import io.mockk.mockk
import io.mockk.verify
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.test.setMain
import org.junit.jupiter.api.AfterEach
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.BeforeEach
import org.junit.jupiter.api.Test

@OptIn(ExperimentalCoroutinesApi::class)
class AuthViewModelTest {

    private val dispatcher = StandardTestDispatcher()
    private val authFlow = mockk<AuthFlow>()
    private val ownerErasure = mockk<OwnerLocalErasure>(relaxed = true)
    private lateinit var viewModel: AuthViewModel

    private fun session() = PortableAuth.Session(
        familyId = "family-1", accountId = "account-1",
        accessToken = "access-1", refreshToken = "refresh-1",
        accessExpiresAt = 1_000_900L, absoluteExpiresAt = 4_259_200L,
    )

    @BeforeEach
    fun setUp() {
        Dispatchers.setMain(dispatcher)
        every { authFlow.rehydrate() } returns AuthFlow.AuthState.LoggedOut
        every { authFlow.currentKey() } returns null
        every { authFlow.profile() } returns AuthApiResult.Err(PortableAuth.UNAVAILABLE)
        every { authFlow.previewDeletion(any()) } returns AuthApiResult.Ok(emptyList())
        viewModel = AuthViewModel(authFlow, ownerErasure).also { it.ioDispatcher = dispatcher }
        viewModel.ioDispatcher = dispatcher
    }

    @AfterEach
    fun tearDown() {
        Dispatchers.resetMain()
    }

    private val signupBackup = AuthFlow.KeyBackup("Sample Person", "synthetic-key")

    private fun kotlinx.coroutines.test.TestScope.setupSignUp(result: AuthApiResult<AuthFlow.NewKey>) {
        advanceUntilIdle()
        every { authFlow.requestCode("case-01@example.invalid", CodePurpose.SIGNUP, "en") } returns AuthApiResult.Ok(Unit)
        every { authFlow.signUp(signupBackup.username, "case-01@example.invalid", "482916") } returns result
        viewModel.beginSignUp()
        viewModel.onNameChange(signupBackup.username)
        viewModel.onEmailChange("case-01@example.invalid")
        viewModel.onRequestCode("en")
        advanceUntilIdle()
        viewModel.onCodeChange("482916")
    }

    @Test
    fun startsLoggedOutAtEntry() = runTest {
        advanceUntilIdle()
        val state = viewModel.uiState.value
        assertEquals(AuthStep.ENTRY, state.step)
        assertNull(state.error)
    }

    @Test
    fun rehydratesActiveSession() = runTest {
        every { authFlow.rehydrate() } returns AuthFlow.AuthState.Active(session())
        viewModel = AuthViewModel(authFlow, ownerErasure).also { it.ioDispatcher = dispatcher }
        advanceUntilIdle()
        assertEquals(AuthStep.AUTHENTICATED, viewModel.uiState.value.step)
    }

    @Test
    fun rotatesStaleSessionOnStart() = runTest {
        every { authFlow.rehydrate() } returns AuthFlow.AuthState.NeedsRefresh(session())
        every { authFlow.refreshSession() } returns AuthApiResult.Ok(session())
        viewModel = AuthViewModel(authFlow, ownerErasure).also { it.ioDispatcher = dispatcher }
        advanceUntilIdle()
        assertEquals(AuthStep.AUTHENTICATED, viewModel.uiState.value.step)
    }

    @Test
    fun deadSessionReturnsToEntry() = runTest {
        every { authFlow.rehydrate() } returns AuthFlow.AuthState.NeedsRefresh(session())
        every { authFlow.refreshSession() } returns AuthApiResult.Ok(null)
        viewModel = AuthViewModel(authFlow, ownerErasure).also { it.ioDispatcher = dispatcher }
        advanceUntilIdle()
        assertEquals(AuthStep.ENTRY, viewModel.uiState.value.step)
    }

    @Test
    fun recoveryKeyAcknowledgementNavigatesBack() = runTest {
        advanceUntilIdle()
        every { authFlow.requestCode("case-01@example.invalid", CodePurpose.RECOVERY, "en") } returns AuthApiResult.Ok(Unit)
        every { authFlow.recover("case-01@example.invalid", "482916") } returns
            AuthApiResult.Ok(AuthFlow.NewKey(AuthFlow.KeyBackup("Sample Person", "synthetic-key"), true))
        every { authFlow.currentSession() } returns session()
        viewModel.beginRecovery()
        viewModel.onEmailChange("case-01@example.invalid")
        viewModel.onRequestCode("en")
        advanceUntilIdle()
        viewModel.onCodeChange("482916")
        viewModel.navigation.test {
            viewModel.onConsumeCode()
            advanceUntilIdle()
            assertEquals(AuthStep.KEY_ISSUED, viewModel.uiState.value.step)
            expectNoEvents()
            viewModel.onLoginWithKey()
            advanceUntilIdle()
            assertEquals(AuthStep.AUTHENTICATED, viewModel.uiState.value.step)
            assertEquals(AuthNavigation.NavigateBack, awaitItem())
        }
    }

    @Test
    fun wrongCodeKeepsCodeEntryWithMessage() = runTest {
        advanceUntilIdle()
        every { authFlow.requestCode(any(), CodePurpose.RECOVERY, "en") } returns AuthApiResult.Ok(Unit)
        every { authFlow.recover(any(), any()) } returns
            AuthApiResult.Err(PortableAuth.Verdict.CODE_UNKNOWN)
        viewModel.beginRecovery()
        viewModel.onEmailChange("case-01@example.invalid")
        viewModel.onRequestCode("en")
        advanceUntilIdle()
        viewModel.onCodeChange("000000")
        viewModel.onConsumeCode()
        advanceUntilIdle()
        val state = viewModel.uiState.value
        assertEquals(AuthStep.CODE_SENT, state.step)
        assertEquals(AuthUiError.WrongCode, state.error)
    }

    @Test
    fun suspendedMapsToSuspendedMessage() = runTest {
        advanceUntilIdle()
        every { authFlow.requestCode(any(), CodePurpose.RECOVERY, "en") } returns AuthApiResult.Ok(Unit)
        every { authFlow.recover(any(), any()) } returns
            AuthApiResult.Err(PortableAuth.Verdict.ACCOUNT_SUSPENDED)
        viewModel.beginRecovery()
        viewModel.onEmailChange("case-01@example.invalid")
        viewModel.onRequestCode("en")
        advanceUntilIdle()
        viewModel.onCodeChange("482916")
        viewModel.onConsumeCode()
        advanceUntilIdle()
        assertEquals(AuthUiError.Suspended, viewModel.uiState.value.error)
    }

    @Test
    fun credentialManagerUsesHashedNonceAndApiReceivesTheBoundRawNonce() = runTest {
        advanceUntilIdle()
        var claim = ""
        every { authFlow.loginWithGoogle("synthetic-id-token", any()) } answers {
            assertEquals(claim, GoogleNonce.claimFor(secondArg<String>()))
            AuthApiResult.Ok(GoogleLogin(session(), created = false, profileComplete = true))
        }
        viewModel.onGoogle(GoogleSignInGateway {
            claim = it
            GoogleSignInResult.Selected("synthetic-id-token", null)
        })
        advanceUntilIdle()
        assertEquals(AuthStep.AUTHENTICATED, viewModel.uiState.value.step)
        assertNull(viewModel.uiState.value.error)
    }

    @Test
    fun unavailableProviderCredentialDoesNotSendAnApiRequest() = runTest {
        advanceUntilIdle()
        viewModel.onGoogle(GoogleSignInGateway { GoogleSignInResult.Unavailable })
        advanceUntilIdle()
        assertEquals(AuthStep.ENTRY, viewModel.uiState.value.step)
        assertEquals(AuthUiError.GoogleUnavailable, viewModel.uiState.value.error)
        verify(exactly = 0) { authFlow.loginWithGoogle(any(), any()) }
    }

    @Test
    fun switchingOwnerBeforeLogoutLeavesTheReplacementSessionAndQueueAlone() = runTest {
        every { authFlow.rehydrate() } returns AuthFlow.AuthState.Active(session())
        every { authFlow.logout("account-1") } returns AuthApiResult.Ok(Unit)
        coEvery { ownerErasure.currentScopeOrNull() } returns "account:account-2:synthetic"
        advanceUntilIdle()
        viewModel.onLogout()
        every { authFlow.rehydrate() } returns AuthFlow.AuthState.Active(session().copy(accountId = "account-2"))
        advanceUntilIdle()
        coVerify(exactly = 0) { ownerErasure.purgeCurrentOwner() }
        coVerify(exactly = 0) { ownerErasure.purgeScope(any()) }
        verify(exactly = 0) { authFlow.logout(any()) }
        assertEquals("account-2", viewModel.uiState.value.accountId)
    }

    @Test
    fun logoutReturnsToEntry() = runTest {
        every { authFlow.rehydrate() } returns AuthFlow.AuthState.Active(session())
        advanceUntilIdle()
        every { authFlow.logout("account-1") } returns AuthApiResult.Ok(Unit)
        viewModel.onLogout()
        advanceUntilIdle()
        val state = viewModel.uiState.value
        assertEquals(AuthStep.ENTRY, state.step)
        assertEquals("", state.email)
    }

    // An offline revoke after a durable local clear is still a completed local logout.
    @Test
    fun offlineRevokeAfterDurableClearStillLogsOut() = runTest {
        every { authFlow.rehydrate() } returns AuthFlow.AuthState.Active(session())
        advanceUntilIdle()
        every { authFlow.logout("account-1") } returns AuthApiResult.Err(PortableAuth.UNAVAILABLE)
        viewModel.onLogout()
        advanceUntilIdle()
        val state = viewModel.uiState.value
        assertEquals(AuthStep.ENTRY, state.step)
        assertNull(state.error)
    }

    // A failed durable clear is never shown as a completed logout.
    @Test
    fun failedDurableClearReportsSecureStorageAndKeepsRetainedSession() = runTest {
        every { authFlow.rehydrate() } returns AuthFlow.AuthState.Active(session())
        advanceUntilIdle()
        every { authFlow.logout("account-1") } returns AuthApiResult.Err(AuthFlow.SECURE_STORAGE_UNAVAILABLE)
        viewModel.onLogout()
        advanceUntilIdle()
        val state = viewModel.uiState.value
        assertEquals(AuthStep.AUTHENTICATED, state.step)
        assertEquals(AuthUiError.SecureStorage, state.error)
    }

    @Test
    fun failedDurableClearWithoutRetainedSessionStillReportsSecureStorage() = runTest {
        every { authFlow.rehydrate() } returns AuthFlow.AuthState.Active(session())
        advanceUntilIdle()
        every { authFlow.logout("account-1") } answers {
            every { authFlow.rehydrate() } returns AuthFlow.AuthState.LoggedOut
            AuthApiResult.Err(AuthFlow.SECURE_STORAGE_UNAVAILABLE)
        }
        viewModel.onLogout()
        advanceUntilIdle()
        val state = viewModel.uiState.value
        assertEquals(AuthStep.ENTRY, state.step)
        assertEquals(AuthUiError.SecureStorage, state.error)
    }

    private fun kotlinx.coroutines.test.TestScope.askForDeletion(): AuthViewModel.DeletionQuestion {
        viewModel.onDeletionAsked(viewModel.uiState.value.accountId)
        advanceUntilIdle()
        return checkNotNull(viewModel.deletionQuestion.value)
    }

    @Test
    fun dismissalAndRapidConfirmationCannotConsumeAnotherDialogOrDeleteTwice() = runTest {
        every { authFlow.rehydrate() } returns AuthFlow.AuthState.Active(session())
        every { authFlow.deleteAccount("account-1") } returns AuthApiResult.Ok(Unit)
        advanceUntilIdle()
        viewModel.onDeletionAsked("account-2")
        assertNull(viewModel.deletionQuestion.value)
        val dismissed = askForDeletion()
        viewModel.dismissDeletion(dismissed)
        val confirmed = askForDeletion()
        viewModel.onDeleteAccount(dismissed)
        assertEquals(confirmed, viewModel.deletionQuestion.value)
        viewModel.onDeleteAccount(confirmed)
        viewModel.onDeleteAccount(confirmed)
        advanceUntilIdle()
        verify(exactly = 1) { authFlow.deleteAccount("account-1") }
        assertNull(viewModel.deletionQuestion.value)
        assertEquals(AuthUiError.Deleted, viewModel.uiState.value.error)
    }

    @Test
    fun accountSwitchDuringDeletionKeepsReplacementCredentialsAndLocalQueue() = runTest {
        every { authFlow.rehydrate() } returns AuthFlow.AuthState.Active(session())
        advanceUntilIdle()
        coEvery { ownerErasure.currentScopeOrNull() } returns "account:account-2:other"
        every { authFlow.deleteAccount("account-1") } returns AuthApiResult.Err(AuthFlow.OTHER_ACCOUNT)
        viewModel.onDeleteAccount(askForDeletion())
        every { authFlow.rehydrate() } returns AuthFlow.AuthState.Active(session().copy(accountId = "account-2"))
        advanceUntilIdle()
        coVerify(exactly = 0) { ownerErasure.purgeScope(any()) }
        verify(exactly = 0) { authFlow.deleteAccount("account-2") }
        assertEquals("account-2", viewModel.uiState.value.accountId)
        assertEquals(AuthStep.AUTHENTICATED, viewModel.uiState.value.step)
    }

    /** BUC-A04: the owner of a deletion prompt cannot change while the dialog is open. */
    @Test
    fun switchingAccountWhileTheDeletionDialogIsOpenDiscardsConfirmation() = runTest {
        every { authFlow.rehydrate() } returns AuthFlow.AuthState.Active(session())
        every { authFlow.deleteAccount("account-1") } returns AuthApiResult.Ok(Unit)
        advanceUntilIdle()
        val original = askForDeletion()
        every { authFlow.rehydrate() } returns AuthFlow.AuthState.Active(session().copy(accountId = "account-2"))
        viewModel.refreshAccount()
        advanceUntilIdle()
        assertNull(viewModel.deletionQuestion.value)
        viewModel.onDeleteAccount(original)
        advanceUntilIdle()
        verify(exactly = 0) { authFlow.deleteAccount(any()) }
        coVerify(exactly = 0) { ownerErasure.purgeScope(any()) }
        assertEquals(AuthStep.AUTHENTICATED, viewModel.uiState.value.step)
    }

    @Test
    fun deleteAccountReturnsToEntryWithNotice() = runTest {
        every { authFlow.rehydrate() } returns AuthFlow.AuthState.Active(session())
        advanceUntilIdle()
        every { authFlow.deleteAccount("account-1") } returns AuthApiResult.Ok(Unit)
        viewModel.onDeleteAccount(askForDeletion())
        advanceUntilIdle()
        val state = viewModel.uiState.value
        assertEquals(AuthStep.ENTRY, state.step)
        assertEquals(AuthUiError.Deleted, state.error)
        verify(exactly = 1) { authFlow.deleteAccount("account-1") }
    }

    /** B-BR-COIN-20: only who has a wallet reads that the deletion ends it. */
    @Test
    fun theDeletionNamesTheCoinsOfWhoHasThem() = runTest {
        val phone = com.anpfuel.app.ui.coins.CoinsFixture()
        every { authFlow.rehydrate() } returns AuthFlow.AuthState.Active(session())
        viewModel = AuthViewModel(authFlow, ownerErasure, coins = phone.account()).also { it.ioDispatcher = dispatcher }
        advanceUntilIdle()
        val question = askForDeletion()
        advanceUntilIdle()
        assertEquals(true, viewModel.coinsToErase.value)
        phone.accountId = "b"
        phone.server.membership = com.anpfuel.domain.coins.CoinsMembership(joined = false)
        phone.server.balance = 0
        phone.server.pendingCoins = 0
        viewModel.dismissDeletion(question)
        askForDeletion()
        advanceUntilIdle()
        assertEquals(false, viewModel.coinsToErase.value)
    }

    @Test
    fun deniedDeletionClearsDisplayedAuthority() = runTest {
        every { authFlow.rehydrate() } returns AuthFlow.AuthState.Active(session())
        advanceUntilIdle()
        every { authFlow.deleteAccount("account-1") } returns
            AuthApiResult.Err(PortableAuth.Verdict.ACCOUNT_SUSPENDED)
        every { authFlow.rehydrate() } returns AuthFlow.AuthState.LoggedOut
        viewModel.onDeleteAccount(askForDeletion())
        advanceUntilIdle()
        assertEquals(AuthUiError.Suspended, viewModel.uiState.value.error)
        assertEquals(AuthStep.ENTRY, viewModel.uiState.value.step)
        assertNull(viewModel.uiState.value.keyBackup)
    }

    @Test
    fun mapsProviderVerdicts() {
        assertEquals(
            AuthUiError.ProviderDenied,
            AuthViewModel.mapError("oidc-nonce-reused"),
        )
        assertEquals(
            AuthUiError.ProviderDenied,
            AuthViewModel.mapError("link-cross-account-refused"),
        )
        assertEquals(AuthUiError.Offline, AuthViewModel.mapError(PortableAuth.UNAVAILABLE))
        assertEquals(AuthUiError.Unknown, AuthViewModel.mapError("something-new"))
        assertEquals(AuthUiError.ServerUnavailable, AuthViewModel.mapError(PortableAuth.SERVER_UNAVAILABLE))
        assertEquals(AuthUiError.UsedCode, AuthViewModel.mapError("code-consumed"))
        assertEquals(AuthUiError.SignupsFull, AuthViewModel.mapError("admission-exhausted"))
        assertEquals(AuthUiError.DeviceLimit, AuthViewModel.mapError("session-budget-exhausted"))
        assertEquals(AuthUiError.LastOwner, AuthViewModel.mapError("last-owner"))
        assertEquals(AuthUiError.OtherAccount, AuthViewModel.mapError(AuthFlow.OTHER_ACCOUNT))
        assertEquals(AuthUiError.InvalidEmail, AuthViewModel.mapError("email-invalid"))
        assertEquals(AuthUiError.WrongKey, AuthViewModel.mapError("key-invalid"))
        assertEquals(AuthUiError.InvalidName, AuthViewModel.mapError("name-invalid"))
        assertEquals(AuthUiError.AddressLinked, AuthViewModel.mapError("address-linked"))
        assertEquals(AuthUiError.RecoveryNoAccount, AuthViewModel.mapError("recovery-no-account"))
        assertEquals(AuthUiError.ProviderEmailInUse, AuthViewModel.mapError("provider-email-in-use"))
        assertEquals(AuthUiError.ReauthenticationRequired, AuthViewModel.mapError("reauthentication-required"))
        assertEquals(AuthUiError.EmailLoginRetired, AuthViewModel.mapError("email-login-retired"))
    }

    @Test
    fun signupSignsInAndKeepsBackupStepVisible() = runTest {
        setupSignUp(AuthApiResult.Ok(AuthFlow.NewKey(signupBackup, true)))
        viewModel.onConsumeCode()
        advanceUntilIdle()
        val state = viewModel.uiState.value
        assertEquals(AuthStep.KEY_ISSUED, state.step)
        assertEquals(signupBackup.username, state.issuedUsername)
        assertEquals(signupBackup.accountKey, state.issuedKey)
        verify(exactly = 0) { authFlow.loginWithKey(any()) }
    }

    @Test
    fun continueAfterSignupDoesNotIssueAnotherSession() = runTest {
        setupSignUp(AuthApiResult.Ok(AuthFlow.NewKey(signupBackup, true)))
        every { authFlow.currentSession() } returns session()
        viewModel.onConsumeCode()
        advanceUntilIdle()
        viewModel.navigation.test {
            viewModel.onLoginWithKey()
            advanceUntilIdle()
            assertEquals(AuthStep.AUTHENTICATED, viewModel.uiState.value.step)
            assertEquals("", viewModel.uiState.value.issuedKey)
            assertEquals(AuthNavigation.NavigateBack, awaitItem())
        }
        verify(exactly = 0) { authFlow.loginWithKey(any()) }
    }

    @Test
    fun signupStorageFailureKeepsRecoveryKeyAndDoesNotNavigate() = runTest {
        setupSignUp(AuthApiResult.Ok(AuthFlow.NewKey(signupBackup, false)))
        every { authFlow.loginWithKey(signupBackup.accountKey) } returns AuthApiResult.Err(AuthFlow.SECURE_STORAGE_UNAVAILABLE)
        every { authFlow.currentSession() } returns null
        viewModel.navigation.test {
            viewModel.onConsumeCode()
            advanceUntilIdle()
            assertEquals(AuthStep.KEY_ISSUED, viewModel.uiState.value.step)
            assertEquals(AuthUiError.SecureStorage, viewModel.uiState.value.error)
            assertEquals(signupBackup.accountKey, viewModel.uiState.value.issuedKey)
            expectNoEvents()
            viewModel.onLoginWithKey()
            advanceUntilIdle()
            assertEquals(AuthStep.KEY_ISSUED, viewModel.uiState.value.step)
            assertEquals(signupBackup.accountKey, viewModel.uiState.value.issuedKey)
            expectNoEvents()
        }
    }

    @Test
    fun linkedRecoveryEmailKeepsSignupCodeStepWithError() = runTest {
        setupSignUp(AuthApiResult.Err("address-linked"))
        viewModel.onConsumeCode()
        advanceUntilIdle()
        val state = viewModel.uiState.value
        assertEquals(AuthStep.CODE_SENT, state.step)
        assertEquals(AuthUiError.AddressLinked, state.error)
    }

    @Test
    fun keyLoginNavigatesBack() = runTest {
        advanceUntilIdle()
        every { authFlow.loginWithKey("abcdefgh".repeat(4)) } returns
            AuthApiResult.Ok(AuthFlow.Login(session(), created = false))
        every { authFlow.currentKey() } returns AuthFlow.KeyBackup("ana123", "key-for-ana123")
        viewModel.onGoToKeyEntry()
        viewModel.onKeyChange("abcdefgh".repeat(4))
        viewModel.navigation.test {
            viewModel.onLoginWithKey()
            advanceUntilIdle()
            val state = viewModel.uiState.value
            assertEquals(AuthStep.AUTHENTICATED, state.step)
            assertEquals("ana123", state.keyBackup?.username)
            assertEquals(AuthNavigation.NavigateBack, awaitItem())
        }
    }

    @Test
    fun wrongKeyMapsError() = runTest {
        advanceUntilIdle()
        every { authFlow.loginWithKey(any()) } returns AuthApiResult.Err("key-invalid")
        viewModel.onGoToKeyEntry()
        viewModel.onKeyChange("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
        viewModel.onLoginWithKey()
        advanceUntilIdle()
        val state = viewModel.uiState.value
        assertEquals(AuthStep.KEY_ENTRY, state.step)
        assertEquals(AuthUiError.WrongKey, state.error)
    }

    @Test
    fun anImpossibleKeyIsExplainedWithoutAskingTheServer() = runTest {
        advanceUntilIdle()
        viewModel.onGoToKeyEntry()
        for (typed in listOf("short", "abcdefgh".repeat(4) + "a", "ilo01".padEnd(32, 'a'))) {
            viewModel.onKeyChange(typed)
            viewModel.onLoginWithKey()
            advanceUntilIdle()
            assertEquals(AuthStep.KEY_ENTRY, viewModel.uiState.value.step)
            assertEquals(AuthUiError.InvalidKeyFormat, viewModel.uiState.value.error)
            assertEquals(typed, viewModel.uiState.value.accountKey)
        }
        verify(exactly = 0) { authFlow.loginWithKey(any(), any()) }
    }

    @Test
    fun aFailureThatIsNotAboutTheKeyKeepsWhatWasTyped() = runTest {
        advanceUntilIdle()
        val key = "abcdefgh".repeat(4)
        viewModel.onGoToKeyEntry()
        for ((refusal, shown) in listOf(
            AuthApiResult.Err(PortableAuth.UNAVAILABLE) to AuthUiError.Offline,
            AuthApiResult.Err(PortableAuth.SERVER_UNAVAILABLE) to AuthUiError.ServerUnavailable,
            AuthApiResult.Err("client-rate-limited", 61L) to AuthUiError.TooManyRequests(2),
            AuthApiResult.Err("client-rate-limited") to AuthUiError.TooManyRequests(null),
            AuthApiResult.Err("session-budget-exhausted") to AuthUiError.DeviceLimit,
        )) {
            every { authFlow.loginWithKey(any()) } returns refusal
            viewModel.onKeyChange(key)
            viewModel.onLoginWithKey()
            advanceUntilIdle()
            assertEquals(shown, viewModel.uiState.value.error)
            assertEquals(key, viewModel.uiState.value.accountKey)
        }
        every { authFlow.loginWithKey(any()) } returns AuthApiResult.Err("key-invalid")
        viewModel.onLoginWithKey()
        advanceUntilIdle()
        assertEquals("", viewModel.uiState.value.accountKey)
    }

    @Test
    fun aMistypedEmailIsExplainedWithoutAskingTheServer() = runTest {
        advanceUntilIdle()
        viewModel.beginRecovery()
        viewModel.onEmailChange("case-01@example")
        viewModel.onRequestCode("en")
        advanceUntilIdle()
        assertEquals(AuthStep.RECOVERY_FORM, viewModel.uiState.value.step)
        assertEquals(AuthUiError.InvalidEmail, viewModel.uiState.value.error)
        viewModel.onEmailChange("case-01@example.invalid")
        assertEquals(null, viewModel.uiState.value.error)
        verify(exactly = 0) { authFlow.requestCode(any(), any(), any()) }
    }

    @Test
    fun errorsSitUnderTheFieldOnlyWhileThatFieldIsOnScreen() {
        assertEquals(AuthField.NAME, AuthUiError.InvalidName.fieldAt(AuthStep.SIGNUP_FORM))
        assertEquals(AuthField.NAME, AuthUiError.InvalidName.fieldAt(AuthStep.EDIT_NAME))
        assertEquals(null, AuthUiError.InvalidName.fieldAt(AuthStep.CODE_SENT))
        assertEquals(AuthField.EMAIL, AuthUiError.InvalidEmail.fieldAt(AuthStep.ATTACH_EMAIL))
        assertEquals(null, AuthUiError.AddressLinked.fieldAt(AuthStep.CODE_SENT))
        assertEquals(AuthField.CODE, AuthUiError.UsedCode.fieldAt(AuthStep.CODE_SENT))
        assertEquals(AuthField.KEY, AuthUiError.WrongKey.fieldAt(AuthStep.REAUTHENTICATION))
        assertEquals(null, AuthUiError.WrongKey.fieldAt(AuthStep.ENTRY))
        assertEquals(null, AuthUiError.Offline.fieldAt(AuthStep.KEY_ENTRY))
    }

    @Test
    fun offlineRefreshKeepsLocalAccountInsteadOfSignup() = runTest {
        every { authFlow.rehydrate() } returns AuthFlow.AuthState.NeedsRefresh(session())
        every { authFlow.refreshSession() } returns AuthApiResult.Err(PortableAuth.UNAVAILABLE)
        every { authFlow.currentKey() } returns AuthFlow.KeyBackup("ana123", "key-for-ana123")
        viewModel = AuthViewModel(authFlow, ownerErasure).also { it.ioDispatcher = dispatcher }
        advanceUntilIdle()
        assertEquals(AuthStep.OFFLINE_ACCOUNT, viewModel.uiState.value.step)
        assertEquals(AuthUiError.Offline, viewModel.uiState.value.error)
        assertEquals("ana123", viewModel.uiState.value.keyBackup?.username)
    }

    @Test
    fun signupLoginOutageKeepsIssuedKeyForRetry() = runTest {
        setupSignUp(AuthApiResult.Ok(AuthFlow.NewKey(signupBackup, false)))
        every { authFlow.loginWithKey(signupBackup.accountKey) } returns AuthApiResult.Err(PortableAuth.UNAVAILABLE)
        every { authFlow.currentSession() } returns null
        viewModel.onConsumeCode()
        viewModel.onConsumeCode()
        advanceUntilIdle()
        assertEquals(AuthStep.KEY_ISSUED, viewModel.uiState.value.step)
        assertEquals(signupBackup.accountKey, viewModel.uiState.value.issuedKey)
        viewModel.onLoginWithKey()
        advanceUntilIdle()
        assertEquals(AuthStep.KEY_ISSUED, viewModel.uiState.value.step)
        assertEquals(signupBackup.accountKey, viewModel.uiState.value.issuedKey)
        verify(exactly = 1) { authFlow.signUp(any(), any(), any()) }
    }

    @Test
    fun resumeReflectsLogoutFromAnotherDestination() = runTest {
        every { authFlow.rehydrate() } returns AuthFlow.AuthState.Active(session())
        viewModel = AuthViewModel(authFlow, ownerErasure).also { it.ioDispatcher = dispatcher }
        advanceUntilIdle()
        every { authFlow.rehydrate() } returns AuthFlow.AuthState.LoggedOut
        viewModel.refreshAccount()
        advanceUntilIdle()
        assertEquals(AuthStep.ENTRY, viewModel.uiState.value.step)
        assertNull(viewModel.uiState.value.keyBackup)
    }

    @Test
    fun renewalConflictShowsCancellationGuidanceWithoutClearingTheAccountOrQueue() = runTest {
        val backup = AuthFlow.KeyBackup("ana123", "key-for-ana123")
        every { authFlow.rehydrate() } returns AuthFlow.AuthState.Active(session())
        every { authFlow.currentKey() } returns backup
        every { authFlow.deleteAccount("account-1") } returns AuthApiResult.Err("revendas_renewal")
        coEvery { ownerErasure.currentScopeOrNull() } returns "account:account-1:synthetic"
        viewModel = AuthViewModel(authFlow, ownerErasure).also { it.ioDispatcher = dispatcher }
        advanceUntilIdle()
        val profile = viewModel.uiState.value.profile
        viewModel.onDeleteAccount(askForDeletion())
        advanceUntilIdle()
        val state = viewModel.uiState.value
        assertEquals(AuthStep.AUTHENTICATED, state.step)
        assertEquals(backup, state.keyBackup)
        assertEquals(profile, state.profile)
        assertEquals(AuthUiError.RevendasRenewal, state.error)
        verify(exactly = 1) { authFlow.deleteAccount("account-1") }
        coVerify(exactly = 0) { ownerErasure.purgeScope(any()) }
    }
    @Test
    fun pautaRenewalConflictNamesPautaAndKeepsTheAccount() = runTest {
        every { authFlow.rehydrate() } returns AuthFlow.AuthState.Active(session())
        every { authFlow.deleteAccount("account-1") } returns AuthApiResult.Err("pauta_renewal")
        viewModel = AuthViewModel(authFlow, ownerErasure).also { it.ioDispatcher = dispatcher }
        advanceUntilIdle()
        viewModel.onDeleteAccount(askForDeletion())
        advanceUntilIdle()
        assertEquals(AuthStep.AUTHENTICATED, viewModel.uiState.value.step)
        assertEquals(AuthUiError.PautaRenewal, viewModel.uiState.value.error)
    }


    @Test
    fun deletionOutageKeepsSignedInStateAndBackup() = runTest {
        val backup = AuthFlow.KeyBackup("ana123", "key-for-ana123")
        every { authFlow.rehydrate() } returns AuthFlow.AuthState.Active(session())
        every { authFlow.currentKey() } returns backup
        every { authFlow.deleteAccount("account-1") } returns AuthApiResult.Err(PortableAuth.UNAVAILABLE)
        viewModel = AuthViewModel(authFlow, ownerErasure).also { it.ioDispatcher = dispatcher }
        advanceUntilIdle()
        viewModel.onDeleteAccount(askForDeletion())
        advanceUntilIdle()
        assertEquals(AuthStep.AUTHENTICATED, viewModel.uiState.value.step)
        assertEquals(backup, viewModel.uiState.value.keyBackup)
        assertEquals(AuthUiError.Offline, viewModel.uiState.value.error)
    }

    // SEC04-D: logout purges the owner's queue and private media copies
    // before identity clears; deletion purges only when local
    // authority is gone, never on transport failure.
    @Test
    fun logoutPurgesOwnerQueue() = runTest {
        every { authFlow.rehydrate() } returns AuthFlow.AuthState.Active(session())
        advanceUntilIdle()
        every { authFlow.logout("account-1") } returns AuthApiResult.Ok(Unit)
        coEvery { ownerErasure.currentScopeOrNull() } returns "account:account-1:synthetic"
        viewModel.onLogout()
        advanceUntilIdle()
        coVerify(exactly = 1) { ownerErasure.purgeScope("account:account-1:synthetic") }
    }

    @Test
    fun deleteAccountPurgesCapturedScope() = runTest {
        every { authFlow.rehydrate() } returns AuthFlow.AuthState.Active(session())
        advanceUntilIdle()
        coEvery { ownerErasure.currentScopeOrNull() } returns "account:account-1:synthetic"
        coEvery { ownerErasure.purgeScope("account:account-1:synthetic") } returns OwnerLocalErasure.Report(2, 1, 2)
        every { authFlow.deleteAccount("account-1") } returns AuthApiResult.Ok(Unit)
        viewModel.onDeleteAccount(askForDeletion())
        advanceUntilIdle()
        coVerify(exactly = 1) { ownerErasure.purgeScope("account:account-1:synthetic") }
    }

    @Test
    fun failedDeletionKeepsQueue() = runTest {
        every { authFlow.rehydrate() } returns AuthFlow.AuthState.Active(session())
        advanceUntilIdle()
        coEvery { ownerErasure.currentScopeOrNull() } returns "account:account-1:synthetic"
        every { authFlow.deleteAccount("account-1") } returns AuthApiResult.Err(PortableAuth.UNAVAILABLE)
        viewModel.onDeleteAccount(askForDeletion())
        advanceUntilIdle()
        coVerify(exactly = 0) { ownerErasure.purgeScope(any()) }
    }

    @Test
    fun deletionPreviewBlocksLastOwnerAndFailedPreview() = runTest {
        every { authFlow.rehydrate() } returns AuthFlow.AuthState.Active(session())
        advanceUntilIdle()
        val org = DeletionPreviewOrganization(
            organizationId = "203426b6-7ccb-4f63-b0d9-a3afcc525f52",
            name = "Fleet",
            lastOwner = true,
            retains = listOf("EMPLOYEE_RECORD", "BUSINESS_RECORDS"),
        )
        every { authFlow.previewDeletion("account-1") } returns AuthApiResult.Ok(listOf(org))
        val blocked = askForDeletion()
        viewModel.onDeleteAccount(blocked)
        advanceUntilIdle()
        verify(exactly = 0) { authFlow.deleteAccount(any()) }
        assertEquals(AuthViewModel.DeletionPreviewState.Ready(listOf(org)), viewModel.deletionPreview.value)
        viewModel.dismissDeletion(blocked)

        every { authFlow.previewDeletion("account-1") } returns AuthApiResult.Err(PortableAuth.UNAVAILABLE)
        val failed = askForDeletion()
        viewModel.onDeleteAccount(failed)
        advanceUntilIdle()
        verify(exactly = 0) { authFlow.deleteAccount(any()) }
        assertEquals(AuthViewModel.DeletionPreviewState.Failed(AuthUiError.Offline), viewModel.deletionPreview.value)
    }
}
