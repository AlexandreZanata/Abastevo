package com.anpfuel.data.repository

import com.anpfuel.application.portable.AuthAccountApi
import com.anpfuel.application.portable.AuthApiResult
import com.anpfuel.application.portable.AuthFlow
import com.anpfuel.application.portable.AuthKeyStore
import com.anpfuel.application.portable.AuthSessionStore
import com.anpfuel.data.di.AuthModule
import com.anpfuel.data.local.preferences.MemoryPreferences
import com.anpfuel.domain.map.saved.SavedOwner
import com.anpfuel.domain.portable.PortableAuth
import io.mockk.every
import io.mockk.mockk
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

/** B-BR-MAP25-01, B-BR-DRV-DAY: only an account that the server erased loses what this phone keeps for it. */
class ErasedAccountDataTest {
    private val origin = "https://api.example.test"
    private val notes = MemoryPreferences()
    private val ana = SavedOwner("ana", origin)
    private val bia = SavedOwner("bia", origin)
    private val guest = SavedOwner(SavedOwner.GUEST, origin)
    private val alerts = mutableSetOf(ana, bia, guest)
    private val estimates = mutableSetOf(ana, bia, guest)
    private val trips = mutableSetOf(ana, bia, guest)
    private var broken = false

    /** Each instance is a new run of the app over the same storage. */
    private fun data() = ErasedAccountData(
        origin, { notes.prefs },
        listOf(
            { owner -> alerts.remove(owner) },
            { owner -> check(!broken); estimates.remove(owner) },
            { owner -> trips.remove(owner) },
        ),
    )

    private var session: PortableAuth.Session? = null
    private val sessions = object : AuthSessionStore {
        override fun save(session: PortableAuth.Session) { this@ErasedAccountDataTest.session = session }
        override fun load() = session
        override fun clear() { session = null }
    }
    private val api = mockk<AuthAccountApi>()

    private fun signedIn(account: String): AuthFlow {
        session = PortableAuth.Session("family", account, "access", "refresh", Long.MAX_VALUE / 2, Long.MAX_VALUE / 2)
        return AuthModule.provideAuthFlow(sessions, mockk<AuthKeyStore>(relaxed = true), api, data())
    }

    private fun assertOnlyAnaIsGone() = listOf(alerts, estimates, trips).forEach { assertEquals(setOf(bia, guest), it) }

    @Test
    fun `deleting the account erases its own data and nobody else's`() {
        every { api.deleteAccount(any()) } returns AuthApiResult.Ok(Unit)
        assertEquals(AuthApiResult.Ok(Unit), signedIn("ana").deleteAccount("ana"))
        assertNull(session)
        assertOnlyAnaIsGone()
        assertEquals(emptySet<String>(), notes.stored[origin])
    }

    @Test
    fun `signing out and a deletion that the server did not confirm erase nothing`() {
        every { api.revokeAll(any(), any()) } returns AuthApiResult.Ok(Unit)
        assertEquals(AuthApiResult.Ok(Unit), signedIn("ana").logout("ana"))
        assertNull(session)
        listOf(PortableAuth.UNAVAILABLE, PortableAuth.Verdict.SESSION_REVOKED).forEach { verdict ->
            every { api.deleteAccount(any()) } returns AuthApiResult.Err(verdict)
            assertEquals(AuthApiResult.Err(verdict), signedIn("ana").deleteAccount("ana"))
        }
        listOf(alerts, estimates, trips).forEach { assertEquals(setOf(ana, bia, guest), it) }
        assertTrue(notes.stored.isEmpty())
    }

    @Test
    fun `an app closed before it erased learns of the deletion at the next renewal`() {
        val flow = signedIn("ana")
        every { api.refresh(any(), any()) } returns AuthApiResult.Err(PortableAuth.Verdict.ACCOUNT_DELETED)
        flow.refreshSession(rejectedAccess = "access")
        assertNull(session)
        assertOnlyAnaIsGone()
    }

    @Test
    fun `a part that fails stops no other and is erased when the app starts again`() {
        every { api.deleteAccount(any()) } returns AuthApiResult.Ok(Unit)
        broken = true
        assertEquals(AuthApiResult.Ok(Unit), signedIn("ana").deleteAccount("ana"))
        assertNull(session)
        assertEquals(listOf(setOf(bia, guest), setOf(ana, bia, guest), setOf(bia, guest)), listOf(alerts, estimates, trips))

        data().finishInterrupted()
        assertTrue(ana in estimates)
        broken = false
        data().finishInterrupted()
        assertOnlyAnaIsGone()
        assertEquals(emptySet<String>(), notes.stored[origin])
    }
}
