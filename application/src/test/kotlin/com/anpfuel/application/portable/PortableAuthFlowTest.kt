package com.anpfuel.application.portable

import com.anpfuel.domain.portable.PortableAuth
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

private class FakeStore : AuthSessionStore {
    var saved: PortableAuth.Session? = null
    var clears: Int = 0

    override fun save(session: PortableAuth.Session) {
        saved = session
    }

    override fun load(): PortableAuth.Session? = saved

    override fun clear() {
        saved = null
        clears += 1
    }
}

private class FakeClock(var now: Long) : AuthWallClock {
    override fun nowEpochSeconds(): Long = now
}

private class FakeKeys : AuthKeyStore {
    var saved: AuthFlow.KeyBackup? = null
    var clears: Int = 0

    override fun saveKey(backup: AuthFlow.KeyBackup) {
        saved = backup
    }

    override fun loadKey(): AuthFlow.KeyBackup? = saved

    override fun clearKey() {
        saved = null
        clears += 1
    }
}

private class FakeNonces(vararg values: String) : PortableNonceSource {
    private val queue = values.toMutableList()
    var calls: Int = 0

    override fun nextNonce(): String {
        calls += 1
        return queue.removeFirstOrNull() ?: "nonce-$calls"
    }
}

private class FakeApi : AuthAccountApi {
    var sessions: Int = 0
    var linkCalls: Int = 0
    var lastLinkedNonce: String? = null
    var verdict: String? = null
    var refreshVerdict: String? = null
    var keyLoginCalls: Int = 0
    var loginAccount: String = "account-1"
    var deletionSession: PortableAuth.Session? = null
    var previewHandler: ((PortableAuth.Session, String) -> AuthApiResult<DeletionPreviewPage>)? = null
    var revocations: Int = 0

    private fun session(): PortableAuth.Session {
        sessions += 1
        return PortableAuth.Session(
            familyId = "family-$sessions", accountId = "account-1",
            accessToken = "access-$sessions", refreshToken = "refresh-$sessions",
            accessExpiresAt = 1_000_900L, absoluteExpiresAt = 4_259_200L,
        )
    }

    override fun requestCode(email: String): AuthApiResult<Unit> = AuthApiResult.Ok(Unit)

    override fun consumeCode(email: String, code: String): AuthApiResult<ConsumeOk> {
        verdict?.let { return AuthApiResult.Err(it) }
        return AuthApiResult.Ok(ConsumeOk(session(), created = sessions == 1))
    }

    override fun refresh(familyId: String, refreshToken: String): AuthApiResult<PortableAuth.Session> {
        refreshVerdict?.let { return AuthApiResult.Err(it) }
        verdict?.let { return AuthApiResult.Err(it) }
        return AuthApiResult.Ok(session())
    }

    override fun revokeAll(familyId: String, accessToken: String): AuthApiResult<Unit> {
        revocations++
        verdict?.let { return AuthApiResult.Err(it) }
        return AuthApiResult.Ok(Unit)
    }

    override fun linkProvider(
        session: PortableAuth.Session,
        provider: String,
        idToken: String,
        nonce: String,
    ): AuthApiResult<Unit> {
        linkCalls += 1
        lastLinkedNonce = nonce
        verdict?.let { return AuthApiResult.Err(it) }
        return AuthApiResult.Ok(Unit)
    }

    override fun previewDeletion(session: PortableAuth.Session, afterOrgId: String): AuthApiResult<DeletionPreviewPage> {
        previewHandler?.let { return it(session, afterOrgId) }
        return AuthApiResult.Ok(DeletionPreviewPage(emptyList(), ""))
    }

    override fun deleteAccount(session: PortableAuth.Session): AuthApiResult<Unit> {
        deletionSession = session
        verdict?.let { return AuthApiResult.Err(it) }
        return AuthApiResult.Ok(Unit)
    }

    override fun createKeyAccount(username: String): AuthApiResult<AuthFlow.KeyIssued> {
        verdict?.let { return AuthApiResult.Err(it) }
        return AuthApiResult.Ok(AuthFlow.KeyIssued(username, "key-for-$username"))
    }

    override fun loginWithKey(accountKey: String): AuthApiResult<KeyLogin> {
        keyLoginCalls += 1
        verdict?.let { return AuthApiResult.Err(it) }
        return AuthApiResult.Ok(KeyLogin(session().copy(accountId = loginAccount), "ana123"))
    }
}

private fun flow(
    now: Long = 1_000_000L,
    nonces: FakeNonces = FakeNonces(),
    api: FakeApi = FakeApi(),
    store: FakeStore = FakeStore(),
    keys: FakeKeys = FakeKeys(),
): AuthFlow {
    return AuthFlow(AuthPorts(store, keys, FakeClock(now), nonces, api))
}

private fun signup(flow: AuthFlow, email: String = "case-01@example.invalid"): PortableAuth.Session {
    val login = flow.consumeEmailCode(email, "482916")
    check(login is AuthApiResult.Ok)
    return login.value.session
}

/** The shared parity vectors exercise the real refresh code through these test ports. */
internal fun reusesAccessToken(phoneSkew: Long, elapsed: Long): Boolean {
    val clock = FakeClock(1_000_000L + phoneSkew)
    val auth = AuthFlow(AuthPorts(FakeStore(), FakeKeys(), clock, FakeNonces(), FakeApi()))
    val session = signup(auth)
    clock.now += elapsed
    val result = auth.refreshSession()
    check(result is AuthApiResult.Ok)
    return result.value?.accessToken == session.accessToken
}

class PortableAuthFlowTest {

    @Test
    fun failedEmailSessionWriteReportsStorageErrorWithoutGrantingLogin() {
        val store = object : AuthSessionStore {
            override fun save(session: PortableAuth.Session) { error("disk unavailable") }
            override fun load(): PortableAuth.Session? = null
            override fun clear() = Unit
        }
        val f = AuthFlow(AuthPorts(store, FakeKeys(), FakeClock(1_000_000L), FakeNonces(), FakeApi()))
        assertEquals(AuthApiResult.Err(AuthFlow.SECURE_STORAGE_UNAVAILABLE), f.consumeEmailCode("test@example.invalid", "482916"))
        assertNull(f.currentSession())
    }

    @Test
    fun failedDurableSessionWriteReturnsStorageErrorAndRetainsIssuedKey() {
        val keys = FakeKeys()
        val store = object : AuthSessionStore {
            override fun save(session: PortableAuth.Session) { error("disk unavailable") }
            override fun load(): PortableAuth.Session? = null
            override fun clear() = Unit
        }
        val f = AuthFlow(AuthPorts(store, keys, FakeClock(1_000_000L), FakeNonces(), FakeApi()))
        val issued = f.createKeyAccount("ana123") as AuthApiResult.Ok
        assertEquals(AuthApiResult.Err(AuthFlow.SECURE_STORAGE_UNAVAILABLE), f.loginWithKey(issued.value.accountKey))
        assertEquals(AuthFlow.KeyBackup("ana123", issued.value.accountKey), f.currentKey())
        assertNull(f.currentSession())
    }

    @Test
    fun keyStorageFailureStillReturnsOnlyIssuedRecoveryCredential() {
        val keys = object : AuthKeyStore {
            override fun saveKey(backup: AuthFlow.KeyBackup) { error("disk unavailable") }
            override fun loadKey(): AuthFlow.KeyBackup? = null
            override fun clearKey() = Unit
        }
        val f = AuthFlow(AuthPorts(FakeStore(), keys, FakeClock(1_000_000L), FakeNonces(), FakeApi()))
        val issued = f.createKeyAccount("ana123") as AuthApiResult.Ok
        assertEquals("key-for-ana123", issued.value.accountKey)
        assertEquals(AuthApiResult.Err(AuthFlow.SECURE_STORAGE_UNAVAILABLE), f.loginWithKey(issued.value.accountKey))
        assertNull(f.currentSession())
    }

    @Test
    fun deletionRenewsExpiredAccessBeforeSendingProof() {
        val store = FakeStore()
        val api = FakeApi()
        val f = flow(store = store, api = api)
        val initial = signup(f)
        val expired = flow(now = initial.accessExpiresAt, store = store, api = api)

        assertEquals(AuthApiResult.Ok(Unit), expired.deleteAccount())
        assertEquals("access-2", api.deletionSession?.accessToken)
        assertNull(store.saved)
    }

    @Test
    fun deletionRenewalOutagePreservesKeyAndDoesNotSubmitExpiredProof() {
        val store = FakeStore()
        val keys = FakeKeys()
        val api = FakeApi()
        val f = flow(store = store, keys = keys, api = api)
        val login = f.loginWithKey("synthetic-key") as AuthApiResult.Ok
        api.refreshVerdict = PortableAuth.UNAVAILABLE
        val expired = flow(now = login.value.session.accessExpiresAt, store = store, keys = keys, api = api)

        assertEquals(AuthApiResult.Err(PortableAuth.UNAVAILABLE), expired.deleteAccount())
        assertNull(api.deletionSession)
        assertEquals(login.value.session, store.saved)
        assertEquals("synthetic-key", keys.saved?.accountKey)
    }

    @Test
    fun emailSignupPersistsSession() {
        val store = FakeStore()
        val api = FakeApi()
        val f = flow(store = store, api = api)
        val res = f.consumeEmailCode("case-01@example.invalid", "482916")
        check(res is AuthApiResult.Ok)
        assertTrue(res.value.created)
        assertEquals(res.value.session, store.saved)
        assertEquals(res.value.session, f.currentSession())
    }

    @Test
    fun malformedEmailAndCodeRefuseLocally() {
        val api = FakeApi()
        val f = flow(api = api)
        for (bad in listOf("", "not-an-address", "a@b c.invalid")) {
            val res = f.requestEmailCode(bad)
            check(res is AuthApiResult.Err)
            assertEquals(AuthFlow.CLIENT_INVALID, res.verdict)
        }
        val res = f.consumeEmailCode("case-01@example.invalid", "12")
        check(res is AuthApiResult.Err)
        assertEquals(AuthFlow.CLIENT_INVALID, res.verdict)
    }

    @Test
    fun serverVerdictsPassThroughVerbatim() {
        val api = FakeApi()
        val f = flow(api = api)
        api.verdict = PortableAuth.Verdict.CODE_UNKNOWN
        val res = f.consumeEmailCode("nobody@example.invalid", "000000")
        check(res is AuthApiResult.Err)
        assertEquals(PortableAuth.Verdict.CODE_UNKNOWN, res.verdict)
        api.verdict = PortableAuth.Verdict.ACCOUNT_SUSPENDED
        val res2 = f.consumeEmailCode("case-01@example.invalid", "482916")
        check(res2 is AuthApiResult.Err)
        assertEquals(PortableAuth.Verdict.ACCOUNT_SUSPENDED, res2.verdict)
    }

    @Test
    fun refreshRotatesWhenAccessExpires() {
        val store = FakeStore()
        val api = FakeApi()
        val f = flow(now = 1_000_000L, store = store, api = api)
        val first = signup(f)
        val rotated = f.refreshSession()
        check(rotated is AuthApiResult.Ok)
        assertEquals(first, rotated.value)
        val late = AuthFlow(AuthPorts(store, FakeKeys(), FakeClock(1_000_901L), FakeNonces(), api))
        val res = late.refreshSession()
        check(res is AuthApiResult.Ok)
        assertTrue(res.value != null && res.value != first)
        assertEquals(res.value, store.saved)
    }

    @Test
    fun aRefusedAccessTokenIsRotatedOnceWhateverTheClockSays() {
        val store = FakeStore()
        val api = FakeApi()
        val f = flow(now = 1_000_000L, store = store, api = api)
        val first = signup(f)
        val rotated = f.refreshSession(rejectedAccess = first.accessToken)
        check(rotated is AuthApiResult.Ok)
        assertTrue(rotated.value != first)
        // Another reader of the same refused token takes the session that replaced it.
        assertEquals(rotated, f.refreshSession(rejectedAccess = first.accessToken))
        assertEquals(2, api.sessions)
    }

    @Test
    fun aSessionThatJustArrivedIsLiveOnAWrongClock() {
        // The fake server issues sessions at 1_000_000 for 900 s.
        for (phone in listOf(1_003_600L, 996_400L)) {
            val api = FakeApi()
            val clock = FakeClock(phone)
            val f = AuthFlow(AuthPorts(FakeStore(), FakeKeys(), clock, FakeNonces(), api))
            val first = signup(f)
            clock.now += 839
            assertEquals(AuthApiResult.Ok(first), f.refreshSession(), "clock $phone")
            clock.now += 1
            assertTrue(f.refreshSession() != AuthApiResult.Ok(first), "clock $phone")
            assertEquals(2, api.sessions)
            // A clock that was moved back proves nothing about the session.
            clock.now -= 10
            f.refreshSession()
            assertEquals(3, api.sessions)
        }
    }

    @Test
    fun deadSessionNeedsRelogin() {
        val store = FakeStore()
        val f = flow(now = 1_000_000L, store = store)
        signup(f)
        val late = AuthFlow(AuthPorts(store, FakeKeys(), FakeClock(9_999_999L), FakeNonces(), FakeApi()))
        assertNull(late.currentSession())
        val res = late.refreshSession()
        check(res is AuthApiResult.Ok)
        assertNull(res.value)
        assertNull(store.saved)
    }

    @Test
    fun logoutAlwaysClearsEvenOffline() {
        val store = FakeStore()
        val api = FakeApi()
        val f = flow(store = store, api = api)
        signup(f)
        api.verdict = "unavailable"
        val res = f.logout()
        check(res is AuthApiResult.Err)
        assertNull(store.saved)
        assertEquals(1, store.clears)
    }

    @Test
    fun rehydrateSurvivesProcessDeath() {
        val store = FakeStore()
        val early = flow(now = 1_000_000L, store = store)
        val session = signup(early)
        // New flow instance over the same store: process death simulation.
        val restarted = flow(now = 1_000_100L, store = store)
        val state = restarted.rehydrate()
        check(state is AuthFlow.AuthState.Active)
        assertEquals(session, state.session)
        val expired = AuthFlow(AuthPorts(store, FakeKeys(), FakeClock(1_000_901L), FakeNonces(), FakeApi()))
        val needsRefresh = expired.rehydrate()
        check(needsRefresh is AuthFlow.AuthState.NeedsRefresh)
        val dead = AuthFlow(AuthPorts(store, FakeKeys(), FakeClock(9_999_999L), FakeNonces(), FakeApi()))
        assertTrue(dead.rehydrate() is AuthFlow.AuthState.LoggedOut)
    }

    @Test
    fun rehydrateRefusesCorruptBlobs() {
        val store = FakeStore()
        store.save(
            PortableAuth.Session("", "", "", "", 9_999_999L, 9_999_999L),
        )
        val f = flow(store = store)
        assertTrue(f.rehydrate() is AuthFlow.AuthState.LoggedOut)
    }

    @Test
    fun providerLinkBindsNonceAndSendsOnce() {
        val api = FakeApi()
        val f = flow(api = api, nonces = FakeNonces("n-1", "s-1"))
        val session = signup(f)
        val attempt = f.beginProviderLogin("google")
        check(attempt is AuthApiResult.Ok)
        assertEquals("n-1", attempt.value.nonce)
        val callback = PortableAuth.ProviderCallback("google", "tok", "n-1", "s-1")
        val res = f.completeProviderLogin(session, attempt.value, callback)
        check(res is AuthApiResult.Ok)
        assertEquals(1, api.linkCalls)
        assertEquals("n-1", api.lastLinkedNonce)
        // Replay of the same callback refuses without touching the API.
        val replay = f.completeProviderLogin(session, attempt.value, callback)
        check(replay is AuthApiResult.Err)
        assertEquals(1, api.linkCalls)
    }

    @Test
    fun substitutedCallbackNeverReachesApi() {
        val api = FakeApi()
        val f = flow(api = api, nonces = FakeNonces("n-1", "s-1"))
        val session = signup(f)
        val attempt = f.beginProviderLogin("google")
        check(attempt is AuthApiResult.Ok)
        val swapped = PortableAuth.ProviderCallback("google", "tok", "n-2", "s-1")
        val res = f.completeProviderLogin(session, attempt.value, swapped)
        check(res is AuthApiResult.Err)
        assertEquals(AuthFlow.CLIENT_INVALID, res.verdict)
        assertEquals(0, api.linkCalls)
        val badProvider = f.beginProviderLogin("github")
        check(badProvider is AuthApiResult.Err)
    }

    @Test
    fun deletionWaitingForTheOperationLockRejectsTheReplacementOwner() {
        val store = FakeStore()
        val keys = FakeKeys()
        val api = FakeApi()
        val original = signup(flow(store = store, keys = keys, api = api))
        val replacement = original.copy(accountId = "account-2", familyId = "family-2")
        keys.saved = AuthFlow.KeyBackup("synthetic", "synthetic-replacement-key")
        // Deterministic interleaving: a login won the operation lock while deletion was waiting.
        val lock = object : AuthOperationLock {
            override fun <T> withLock(operation: () -> T): T {
                store.saved = replacement
                return operation()
            }
        }
        val f = AuthFlow(AuthPorts(store, keys, FakeClock(1_000_000L), FakeNonces(), api, lock))
        assertEquals(AuthApiResult.Err(AuthFlow.OTHER_ACCOUNT), f.deleteAccount())
        assertNull(api.deletionSession)
        assertEquals(replacement, store.saved)
        assertEquals(0, store.clears)
        assertEquals(0, keys.clears)
    }

    @Test
    fun logoutWaitingForTheOperationLockCannotRevokeTheNextOwner() {
        val store = FakeStore()
        val keys = FakeKeys()
        val api = FakeApi()
        val original = signup(flow(store = store, keys = keys, api = api))
        val replacement = original.copy(accountId = "account-2", familyId = "family-2")
        val lock = object : AuthOperationLock {
            override fun <T> withLock(operation: () -> T): T {
                store.saved = replacement
                return operation()
            }
        }
        val f = AuthFlow(AuthPorts(store, keys, FakeClock(1_000_000L), FakeNonces(), api, lock))
        assertEquals(AuthApiResult.Err(AuthFlow.OTHER_ACCOUNT), f.logout())
        assertEquals(0, api.revocations)
        assertEquals(replacement, store.saved)
        assertEquals(0, store.clears)
        assertEquals(0, keys.clears)
    }

    @Test
    fun deleteAccountClearsLocal() {
        val store = FakeStore()
        val f = flow(store = store)
        signup(f)
        val res = f.deleteAccount()
        check(res is AuthApiResult.Ok)
        assertNull(store.saved)
        assertTrue(f.rehydrate() is AuthFlow.AuthState.LoggedOut)
    }

    @Test
    fun keySignupPersistsBackupWithoutSession() {
        val store = FakeStore()
        val keys = FakeKeys()
        val f = flow(store = store, keys = keys)
        val res = f.createKeyAccount("Ana123")
        check(res is AuthApiResult.Ok)
        assertEquals("ana123", res.value.username)
        assertEquals("key-for-ana123", res.value.accountKey)
        assertEquals(res.value.username, keys.saved?.username)
        assertEquals(res.value.accountKey, keys.saved?.accountKey)
        assertNull(store.saved)
        assertEquals(keys.saved, f.currentKey())
    }

    @Test
    fun malformedUsernamesRefuseLocally() {
        val f = flow()
        for (bad in listOf("", "ab", "1abc", "ana!", "ana sorriso", "averylongusernamethatexceeds")) {
            val res = f.createKeyAccount(bad)
            check(res is AuthApiResult.Err)
            assertEquals(AuthFlow.CLIENT_INVALID, res.verdict)
        }
        val blank = f.loginWithKey("   ")
        check(blank is AuthApiResult.Err)
        assertEquals(AuthFlow.CLIENT_INVALID, blank.verdict)
    }

    @Test
    fun keyLoginPersistsSessionAndBackup() {
        val store = FakeStore()
        val keys = FakeKeys()
        val f = flow(store = store, keys = keys)
        val res = f.loginWithKey("key-for-ana123")
        check(res is AuthApiResult.Ok)
        assertEquals(res.value.session, store.saved)
        assertEquals("ana123", keys.saved?.username)
        assertEquals("key-for-ana123", keys.saved?.accountKey)
    }

    @Test
    fun keyVerdictsPassThroughAndLogoutClearsKey() {
        val store = FakeStore()
        val keys = FakeKeys()
        val api = FakeApi()
        val f = flow(store = store, keys = keys, api = api)
        api.verdict = "key-invalid"
        val res = f.loginWithKey("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
        check(res is AuthApiResult.Err)
        assertEquals("key-invalid", res.verdict)
        assertNull(store.saved)
        api.verdict = null
        f.loginWithKey("key-for-ana123")
        f.logout()
        assertNull(store.saved)
        assertNull(keys.saved)
        assertEquals(1, keys.clears)
    }
    @Test
    fun verifiedAbsoluteExpiryUsesSavedKeyAndPreservesAccount() {
        val store = FakeStore()
        val keys = FakeKeys()
        val api = FakeApi()
        flow(store = store, keys = keys, api = api).loginWithKey("key-for-ana123")
        val late = flow(now = 9_999_999L, store = store, keys = keys, api = api)
        assertTrue(late.rehydrate() is AuthFlow.AuthState.NeedsRefresh)
        api.refreshVerdict = PortableAuth.Verdict.SESSION_EXPIRED
        val result = late.refreshSession()
        check(result is AuthApiResult.Ok)
        assertEquals("account-1", result.value?.accountId)
        assertEquals(2, api.keyLoginCalls)
        assertEquals(result.value, store.saved)
    }

    @Test
    fun deniedRefreshNeverUsesKeyAndClearsLocalAuthority() {
        for (verdict in listOf(PortableAuth.Verdict.SESSION_REVOKED,
            PortableAuth.Verdict.SESSION_REUSE, PortableAuth.Verdict.SESSION_INVALID,
            PortableAuth.Verdict.ACCOUNT_SUSPENDED,
            PortableAuth.Verdict.ACCOUNT_DELETED, PortableAuth.Verdict.CODE_UNKNOWN)) {
            val store = FakeStore()
            val keys = FakeKeys()
            val api = FakeApi()
            flow(store = store, keys = keys, api = api).loginWithKey("key-for-ana123")
            api.refreshVerdict = verdict
            val result = flow(now = 9_999_999L, store = store, keys = keys, api = api).refreshSession()
            assertEquals(AuthApiResult.Err(verdict), result)
            assertEquals(1, api.keyLoginCalls)
            assertNull(store.saved)
            assertNull(keys.saved)
        }
    }

    @Test
    fun offlineExpiryRetainsCredentialsWithoutGrantingLiveSession() {
        val store = FakeStore()
        val keys = FakeKeys()
        val api = FakeApi()
        flow(store = store, keys = keys, api = api).loginWithKey("key-for-ana123")
        val original = store.saved
        api.refreshVerdict = PortableAuth.UNAVAILABLE
        val late = flow(now = 9_999_999L, store = store, keys = keys, api = api)
        assertEquals(AuthApiResult.Err(PortableAuth.UNAVAILABLE), late.refreshSession())
        assertEquals(original, store.saved)
        assertEquals("key-for-ana123", keys.saved?.accountKey)
        assertNull(late.currentSession())
        assertEquals(1, api.keyLoginCalls)
    }

    @Test
    fun expiryWithoutBackupStillRequiresExplicitLogin() {
        val store = FakeStore()
        val api = FakeApi()
        signup(flow(store = store, api = api))
        api.refreshVerdict = PortableAuth.Verdict.SESSION_EXPIRED
        val late = flow(now = 9_999_999L, store = store, api = api)
        assertEquals(AuthApiResult.Ok<PortableAuth.Session?>(null), late.refreshSession())
        assertNull(store.saved)
        assertEquals(0, api.keyLoginCalls)
    }

    @Test
    fun expiredFamilyCannotSwitchToAccountFromForeignBackup() {
        val store = FakeStore()
        val keys = FakeKeys()
        val api = FakeApi()
        flow(store = store, keys = keys, api = api).loginWithKey("key-for-ana123")
        api.refreshVerdict = PortableAuth.Verdict.SESSION_EXPIRED
        api.loginAccount = "account-2"
        val late = flow(now = 9_999_999L, store = store, keys = keys, api = api)
        assertEquals(AuthApiResult.Err(AuthFlow.CLIENT_INVALID), late.refreshSession())
        assertNull(store.saved)
        assertNull(keys.saved)
    }

    @Test
    fun rejectedKeyReauthenticationClearsAuthorityWithoutRetry() {
        val store = FakeStore()
        val keys = FakeKeys()
        val api = FakeApi()
        flow(store = store, keys = keys, api = api).loginWithKey("key-for-ana123")
        api.refreshVerdict = PortableAuth.Verdict.SESSION_EXPIRED
        api.verdict = "key-invalid"
        val late = flow(now = 9_999_999L, store = store, keys = keys, api = api)
        assertEquals(AuthApiResult.Err("key-invalid"), late.refreshSession())
        assertEquals(AuthApiResult.Ok<PortableAuth.Session?>(null), late.refreshSession())
        assertEquals(2, api.keyLoginCalls)
        assertNull(keys.saved)
    }

    @Test
    fun silentSessionWriteFailurePreservesPreviouslyIssuedKey() {
        val keys = FakeKeys().apply { saved = AuthFlow.KeyBackup("ana123", "key-for-ana123") }
        val unavailableStore = object : AuthSessionStore {
            override fun save(session: PortableAuth.Session) = Unit
            override fun load(): PortableAuth.Session? = null
            override fun clear() = Unit
        }
        val f = AuthFlow(AuthPorts(unavailableStore, keys, FakeClock(1_000_000L), FakeNonces(), FakeApi()))
        assertEquals(AuthApiResult.Err(AuthFlow.SECURE_STORAGE_UNAVAILABLE), f.loginWithKey("key-for-ana123"))
        assertEquals("key-for-ana123", keys.saved?.accountKey)
        assertTrue(f.rehydrate() is AuthFlow.AuthState.PendingKeyAccount)
    }

    @Test
    fun legacyEmailLoginCannotOverwriteKeyAccountBackup() {
        val keys = FakeKeys().apply { saved = AuthFlow.KeyBackup("ana123", "key-for-ana123") }
        val store = FakeStore()
        val f = flow(store = store, keys = keys)
        assertEquals(AuthApiResult.Err(AuthFlow.CLIENT_INVALID), f.consumeEmailCode("case-01@example.invalid", "482916"))
        assertEquals("key-for-ana123", keys.saved?.accountKey)
        assertNull(store.saved)
    }

    @Test
    fun renewalConflictKeepsCredentialsAndAllowsAnExplicitRetryAfterCancellation() {
        val store = FakeStore()
        val keys = FakeKeys()
        val api = FakeApi()
        val flow = flow(store = store, keys = keys, api = api)
        flow.loginWithKey("key-for-ana123")
        val before = store.saved
        api.verdict = "revendas_renewal"
        assertEquals(AuthApiResult.Err("revendas_renewal"), flow.deleteAccount())
        assertEquals(before, store.saved)
        assertEquals("key-for-ana123", keys.saved?.accountKey)
        assertTrue(flow.rehydrate() is AuthFlow.AuthState.Active)
        api.verdict = null
        assertEquals(AuthApiResult.Ok(Unit), flow.deleteAccount())
        assertNull(store.saved)
        assertNull(keys.saved)
    }

    @Test
    fun deletionOutagePreservesAccountAndRecoveryKey() {
        val store = FakeStore()
        val keys = FakeKeys()
        val api = FakeApi()
        val f = flow(store = store, keys = keys, api = api)
        f.loginWithKey("key-for-ana123")
        val originalSession = store.saved
        api.verdict = PortableAuth.UNAVAILABLE
        assertEquals(AuthApiResult.Err(PortableAuth.UNAVAILABLE), f.deleteAccount())
        assertEquals(originalSession, store.saved)
        assertEquals("key-for-ana123", keys.saved?.accountKey)
        assertTrue(f.rehydrate() is AuthFlow.AuthState.Active)
    }

    @Test
    fun `an account that the server erased is told once, however the phone learns it`() {
        val gone = mutableListOf<String>()
        fun signedIn(now: Long, api: FakeApi, erased: (String) -> Unit = { gone += it }): AuthFlow {
            val store = FakeStore()
            signup(AuthFlow(AuthPorts(store, FakeKeys(), FakeClock(1_000_000L), FakeNonces(), api)))
            return AuthFlow(AuthPorts(store, FakeKeys(), FakeClock(now), FakeNonces(), api, onAccountErased = erased))
        }
        val live = 1_000_000L
        val expired = 1_000_901L
        listOf(
            PortableAuth.UNAVAILABLE, PortableAuth.Verdict.SESSION_REVOKED, PortableAuth.Verdict.ACCOUNT_SUSPENDED,
        ).forEach { verdict ->
            val api = FakeApi()
            val flows = listOf(signedIn(live, api), signedIn(live, api), signedIn(expired, api))
            api.verdict = verdict
            flows[0].deleteAccount(); flows[1].logout(); flows[2].refreshSession()
        }
        assertTrue(gone.isEmpty())

        val api = FakeApi()
        val flows = listOf(signedIn(live, api), signedIn(live, api), signedIn(expired, api), signedIn(live, api))
        assertEquals(AuthApiResult.Ok(Unit), flows[0].deleteAccount())
        api.verdict = PortableAuth.Verdict.ACCOUNT_DELETED
        flows[1].deleteAccount(); flows[2].refreshSession(); flows[3].logout()
        assertEquals(List(4) { "account-1" }, gone)

        assertEquals(AuthApiResult.Ok(Unit), signedIn(live, FakeApi()) { error("disk") }.deleteAccount())
    }

    @Test
    fun `deletion preview pages all organizations and fails closed on cycles or errors`() {
        val org1 = DeletionPreviewOrganization("11111111-1111-4111-8111-111111111111", "Alpha", false, listOf("EMPLOYEE_RECORD"))
        val org2 = DeletionPreviewOrganization("22222222-2222-4222-8222-222222222222", "Beta", true, listOf("EMPLOYEE_RECORD", "BUSINESS_RECORDS"))
        val api = FakeApi()
        val f = flow(api = api)
        f.loginWithKey("key-for-ana123")
        api.previewHandler = { _, after ->
            when (after) {
                "" -> AuthApiResult.Ok(DeletionPreviewPage(listOf(org1), org1.organizationId))
                org1.organizationId -> AuthApiResult.Ok(DeletionPreviewPage(listOf(org2), ""))
                else -> error("unexpected cursor $after")
            }
        }
        assertEquals(AuthApiResult.Ok(listOf(org1, org2)), f.previewDeletion("account-1"))

        // Cursor cycle fails closed.
        api.previewHandler = { _, _ -> AuthApiResult.Ok(DeletionPreviewPage(listOf(org1), org1.organizationId)) }
        assertEquals(AuthApiResult.Err(PortableAuth.UNAVAILABLE), f.previewDeletion("account-1"))

        // Partial page failure fails closed (never returns page 1 alone).
        api.previewHandler = { _, after ->
            if (after == "") AuthApiResult.Ok(DeletionPreviewPage(listOf(org1), org1.organizationId))
            else AuthApiResult.Err(PortableAuth.UNAVAILABLE)
        }
        assertEquals(AuthApiResult.Err(PortableAuth.UNAVAILABLE), f.previewDeletion("account-1"))
    }
}
