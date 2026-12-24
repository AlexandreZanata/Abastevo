package com.anpfuel.application.usecase.notification

import com.anpfuel.application.portable.AuthApiResult
import com.anpfuel.application.portable.AuthSessionStore
import com.anpfuel.application.usecase.mapsaved.SavedOwnerResolver
import com.anpfuel.application.usecase.premium.GetPremiumStatusUseCase
import com.anpfuel.domain.map.saved.SavedOwner
import com.anpfuel.domain.portable.PortableAuth
import com.anpfuel.domain.premium.PremiumState
import com.anpfuel.domain.premium.PremiumStatus
import com.anpfuel.domain.premium.PremiumStatusException
import com.anpfuel.domain.repository.PremiumStatusGateway
import io.mockk.coEvery
import io.mockk.coVerify
import io.mockk.every
import io.mockk.mockk
import java.io.IOException
import java.time.Instant
import kotlinx.coroutines.test.runTest
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import org.junit.jupiter.api.assertThrows

/** B-BR-NOTIF-11: only the signed-in account with a live `alerts.advanced` has radars that check. */
class PriceRadarAccountTest {
    private val origin = "https://api.example.test"
    private val now = Instant.parse("2026-12-24T12:00:00Z")
    private val ana = SavedOwner("ana", origin)
    private val active = PremiumStatus(
        1, PremiumState.ACTIVE, "verified", setOf("alerts.advanced"), now.plusSeconds(60).toString(), true, true, PremiumStatus.MANAGEMENT_URL,
    )
    private var session: PortableAuth.Session? = session("ana")
    private val sessions = mockk<AuthSessionStore> { every { load() } answers { session } }
    private val gateway = mockk<PremiumStatusGateway>()
    private var renewal: () -> AuthApiResult<PortableAuth.Session?> = { AuthApiResult.Ok(session) }
    private val account =
        PriceRadarAccount(SavedOwnerResolver(sessions, origin), GetPremiumStatusUseCase(gateway, sessions), { renewal() }) { now }

    private fun session(id: String) = PortableAuth.Session("family", id, "token", "refresh", Long.MAX_VALUE, Long.MAX_VALUE)

    @Test
    fun `a guest has no radar account`() {
        assertEquals(ana, account.current())
        session = null
        assertNull(account.current())
    }

    @Test
    fun `needs the exact capability, a current period and the same account`() = runTest {
        coEvery { gateway.status(any(), any()) } returns active
        assertTrue(account.permitted(ana))
        assertFalse(account.permitted(SavedOwner("bia", origin)))

        for (status in listOf(
            active.copy(capabilities = setOf("vehicles.multiple")), active.copy(state = PremiumState.EXPIRED), active.copy(validUntil = now.toString()),
        )) {
            coEvery { gateway.status(any(), any()) } returns status
            assertFalse(account.permitted(ana))
        }

        coEvery { gateway.status(any(), any()) } coAnswers { session = session("bia"); active }
        assertFalse(account.permitted(ana))
    }

    @Test
    fun `an access that ended in the background is renewed before the question`() = runTest {
        renewal = { session = session("ana").copy(accessToken = "renewed"); AuthApiResult.Ok(session) }
        coEvery { gateway.status("family", "token") } throws IOException("401")
        coEvery { gateway.status("family", "renewed") } returns active
        assertTrue(account.permitted(ana))

        renewal = { AuthApiResult.Err(PortableAuth.UNAVAILABLE) }
        assertThrows<PremiumStatusException> { account.permitted(ana) }
        renewal = { session = null; AuthApiResult.Ok(null) }
        assertFalse(account.permitted(ana))
        coVerify(exactly = 1) { gateway.status(any(), any()) }
    }

    @Test
    fun `an entitlement that cannot be verified is not a denial`() = runTest {
        coEvery { gateway.status(any(), any()) } throws IOException("offline")
        assertThrows<IOException> { account.permitted(ana) }
    }
}
