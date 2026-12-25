package com.anpfuel.data.remote.coins

import com.anpfuel.application.portable.AuthApiResult
import com.anpfuel.application.portable.AuthFlow
import com.anpfuel.data.remote.PhotoProofTransport
import com.anpfuel.data.remote.premium.StoreOwnerChanged
import com.anpfuel.data.remote.premium.StoreSignInRequired
import com.anpfuel.domain.portable.PortableAuth
import io.mockk.coEvery
import io.mockk.coVerify
import io.mockk.every
import io.mockk.mockk
import io.mockk.slot
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.test.runTest
import org.json.JSONObject
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import org.junit.jupiter.api.assertThrows

/** The session and the device key of the account that asked, and of no other. */
class AccountCoinsProofsTest {
    private val session = PortableAuth.Session("family", "a", "access", "refresh", Long.MAX_VALUE, Long.MAX_VALUE)
    private val transport = mockk<PhotoProofTransport>()
    private val auth = mockk<AuthFlow> {
        every { rehydrate() } returns AuthFlow.AuthState.Active(session)
        every { refreshSession() } returns AuthApiResult.Ok(session)
    }
    private val proofs = AccountCoinsProofs(transport, auth)

    @Test
    fun `a command carries the session and is signed in the scope of its account`() = runTest {
        val body = slot<JSONObject>()
        coEvery { transport.localScope() } returns "account:a:fp"
        coEvery { transport.post("/v1/coins/leave", "op", capture(body), "account:a:fp") } returns JSONObject().put("ok", true)
        assertTrue(proofs.signed("/v1/coins/leave", "op", "a", JSONObject().put("show_guardian", true)).getBoolean("ok"))
        assertEquals(mapOf("family_id" to "family", "access_token" to "access", "show_guardian" to true), body.captured.toMap())
    }

    @Test
    fun `another account or another device scope signs nothing`() {
        coEvery { transport.localScope() } returnsMany listOf("account:b:fp", "anonymous:fp", "account:ab:fp")
        repeat(3) { assertThrows<StoreOwnerChanged> { runBlocking { proofs.signed("/v1/coins/leave", "op", "a", JSONObject()) } } }
        assertThrows<StoreOwnerChanged> { runBlocking { proofs.session("b") } }
        every { auth.refreshSession() } returns AuthApiResult.Ok(null)
        assertThrows<StoreSignInRequired> { runBlocking { proofs.session("a") } }
        coVerify(exactly = 0) { transport.post(any(), any(), any(), any()) }
    }

    @Test
    fun `only the account on the phone is active, also while its access has to be refreshed`() = runTest {
        assertTrue(proofs.isActive("a"))
        assertFalse(proofs.isActive("b"))
        every { auth.rehydrate() } returns AuthFlow.AuthState.NeedsRefresh(session)
        assertTrue(proofs.isActive("a"))
        every { auth.rehydrate() } returns AuthFlow.AuthState.LoggedOut
        assertFalse(proofs.isActive("a"))
    }
}
