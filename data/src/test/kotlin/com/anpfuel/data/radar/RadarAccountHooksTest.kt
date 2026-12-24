package com.anpfuel.data.radar

import com.anpfuel.application.portable.AuthAccountApi
import com.anpfuel.application.portable.AuthApiResult
import com.anpfuel.application.portable.AuthSessionStore
import com.anpfuel.domain.portable.PortableAuth
import io.mockk.every
import io.mockk.mockk
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

/** B-BR-NOTIF-11: leaving an account hides its radars; only an erased account loses them. */
class RadarAccountHooksTest {
    private var stored: PortableAuth.Session? = null
    private val sessions = object : AuthSessionStore {
        override fun save(session: PortableAuth.Session) { stored = session }
        override fun load() = stored
        override fun clear() { stored = null }
    }

    private fun session(account: String, token: String = "token") =
        PortableAuth.Session("family", account, token, "refresh", Long.MAX_VALUE, Long.MAX_VALUE)

    @Test
    fun `the check follows a new account and not a renewed session`() {
        val seen = mutableListOf<String?>()
        val store = RadarSessionStore(sessions) { seen += stored?.accountId }

        store.save(session("ana"))
        store.save(session("ana", token = "renewed"))
        assertEquals("renewed", store.load()?.accessToken)
        store.save(session("bia"))
        store.clear()

        assertEquals(listOf("ana", "bia", null), seen)
    }

    @Test
    fun `a check that cannot be scheduled never blocks signing in or out`() {
        val store = RadarSessionStore(sessions) { error("no work manager") }
        store.save(session("ana"))
        assertEquals("ana", store.load()?.accountId)
        store.clear()
        assertNull(store.load())
    }

    @Test
    fun `only an account that the server erased loses its radars`() {
        val server = mockk<AuthAccountApi>()
        val erased = mutableListOf<String>()
        val api = RadarErasingAccountApi(server) { erased += it }

        every { server.deleteAccount(any()) } returns AuthApiResult.Err(PortableAuth.UNAVAILABLE)
        api.deleteAccount(session("ana"))
        every { server.revokeAll(any(), any()) } returns AuthApiResult.Ok(Unit)
        api.revokeAll("family", "token")
        assertTrue(erased.isEmpty())

        every { server.deleteAccount(any()) } returns AuthApiResult.Ok(Unit)
        assertEquals(AuthApiResult.Ok(Unit), api.deleteAccount(session("ana")))
        assertEquals(listOf("ana"), erased)

        val failing = RadarErasingAccountApi(server) { error("disk") }
        assertEquals(AuthApiResult.Ok(Unit), failing.deleteAccount(session("ana")))
    }
}
