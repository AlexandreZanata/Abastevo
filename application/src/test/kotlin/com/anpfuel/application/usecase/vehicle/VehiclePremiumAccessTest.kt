package com.anpfuel.application.usecase.vehicle

import com.anpfuel.application.portable.AuthSessionStore
import com.anpfuel.application.usecase.premium.GetPremiumStatusUseCase
import com.anpfuel.domain.portable.PortableAuth
import com.anpfuel.domain.premium.AdmissionOutcome
import com.anpfuel.domain.premium.PremiumState
import com.anpfuel.domain.premium.PremiumStatus
import com.anpfuel.domain.premium.PremiumStatusException
import com.anpfuel.domain.premium.VehicleCapabilityLease
import com.anpfuel.domain.repository.PremiumStatusGateway
import com.anpfuel.domain.repository.VehicleAdmissionRepository
import io.mockk.coEvery
import io.mockk.coVerify
import io.mockk.every
import io.mockk.mockk
import java.io.IOException
import java.time.Instant
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.async
import kotlinx.coroutines.test.runTest
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Test

class VehiclePremiumAccessTest {
    private val repository = mockk<VehicleAdmissionRepository>()
    private val sessions = mockk<AuthSessionStore>()
    private val gateway = mockk<PremiumStatusGateway>()
    private val origin = "https://api.example.test"
    private var now = Instant.parse("2026-10-20T10:00:00Z")
    private val owner = PortableAuth.Session("family", "owner", "token", "refresh", Long.MAX_VALUE, Long.MAX_VALUE)
    private var current: PortableAuth.Session? = owner
    private val active = PremiumStatus(
        1, PremiumState.ACTIVE, "verified", setOf("vehicles.multiple"),
        now.plusSeconds(172800).toString(), true, true, PremiumStatus.MANAGEMENT_URL,
    )
    private var stored: VehicleCapabilityLease? = null
    private val access = VehiclePremiumAccess(repository, sessions, origin, GetPremiumStatusUseCase(gateway, sessions)) { now }
    private val preview = GetVehicleAdmissionStatusUseCase(repository, access)

    init {
        every { sessions.load() } answers { current }
        coEvery { repository.countVehicles() } returns 1
        coEvery { repository.saveLease(any()) } coAnswers { stored = firstArg() }
        coEvery { repository.loadLease("owner", origin) } coAnswers { stored }
        coEvery { repository.clearLease("owner", origin) } coAnswers { stored = null }
    }

    @Test fun `return after purchase or restore checks again and revocation removes offline access`() = runTest {
        coEvery { gateway.status(any(), any()) } returnsMany listOf(
            active.copy(state = PremiumState.NONE, capabilities = emptySet()),
            active, active.copy(state = PremiumState.REVOKED),
        )
        assertEquals(AdmissionOutcome.PREMIUM_REQUIRED, preview().outcomeForNew)
        assertEquals(AdmissionOutcome.ACCEPT, preview().outcomeForNew)
        assertEquals("owner", stored?.accountId)
        assertEquals(origin, stored?.origin)
        assertEquals(AdmissionOutcome.PREMIUM_REQUIRED, preview().outcomeForNew)
        assertNull(stored)
        coEvery { gateway.status(any(), any()) } throws IOException()
        assertEquals(AdmissionOutcome.PREMIUM_REQUIRED, preview().outcomeForNew)
    }

    @Test fun `extra slots require the exact grant and verified validity`() = runTest {
        for (status in listOf(
            active.copy(capabilities = setOf("cloud.sync")),
            active.copy(state = PremiumState.PENDING),
            active.copy(state = PremiumState.UNKNOWN),
            active.copy(validUntil = null),
            active.copy(validUntil = now.toString()),
            active.copy(validUntil = "invalid"),
        )) {
            coEvery { gateway.status(any(), any()) } returns status
            assertEquals(AdmissionOutcome.PREMIUM_REQUIRED, preview().outcomeForNew)
            assertNull(stored)
        }
    }

    @Test fun `outage can reuse but never extend a verified grant`() = runTest {
        coEvery { gateway.status(any(), any()) } returns active.copy(state = PremiumState.CANCELED)
        assertEquals(AdmissionOutcome.ACCEPT, preview().outcomeForNew)
        coEvery { gateway.status(any(), any()) } throws PremiumStatusException.Unavailable("offline")
        now = now.plusSeconds(86399)
        assertEquals(AdmissionOutcome.ACCEPT, preview().outcomeForNew)
        now = now.plusSeconds(1)
        assertEquals(AdmissionOutcome.PREMIUM_REQUIRED, preview().outcomeForNew)
        coVerify(exactly = 1) { repository.saveLease(any()) }
    }

    @Test fun `invalid or denied replies cannot reuse an active lease`() = runTest {
        for (error in listOf(PremiumStatusException.Denied("denied"), PremiumStatusException.Invalid("invalid"))) {
            coEvery { gateway.status(any(), any()) } returns active.copy(state = PremiumState.GRACE)
            assertEquals(AdmissionOutcome.ACCEPT, preview().outcomeForNew)
            coEvery { gateway.status(any(), any()) } throws error
            assertEquals(AdmissionOutcome.PREMIUM_REQUIRED, preview().outcomeForNew)
            assertNull(stored)
        }
    }

    @Test fun `account or family change during verification never grants the next session a lease`() = runTest {
        for (next in listOf(owner.copy(accountId = "other"), owner.copy(familyId = "new"), null)) {
            current = owner
            coEvery { gateway.status(any(), any()) } coAnswers { current = next; active }
            assertEquals(AdmissionOutcome.PREMIUM_REQUIRED, preview().outcomeForNew)
        }
        coVerify(exactly = 0) { repository.saveLease(any()) }
    }

    @Test fun `concurrent denial wins over an earlier delayed approval`() = runTest {
        val started = CompletableDeferred<Unit>()
        val resume = CompletableDeferred<Unit>()
        var calls = 0
        coEvery { gateway.status(any(), any()) } coAnswers {
            if (++calls == 1) {
                started.complete(Unit)
                resume.await()
                active
            } else {
                active.copy(state = PremiumState.REVOKED)
            }
        }
        val first = async { preview() }
        started.await()
        val second = async { preview() }
        resume.complete(Unit)
        first.await()
        assertEquals(AdmissionOutcome.PREMIUM_REQUIRED, second.await().outcomeForNew)
        assertNull(stored)
    }

    @Test fun `first vehicle capacity limit and guests need no private calls`() = runTest {
        coEvery { repository.countVehicles() } returnsMany listOf(0, 3, 1)
        assertEquals(AdmissionOutcome.ACCEPT, preview().outcomeForNew)
        assertEquals(AdmissionOutcome.CAPACITY_EXCEEDED, preview().outcomeForNew)
        current = null
        assertEquals(AdmissionOutcome.PREMIUM_REQUIRED, preview().outcomeForNew)
        coVerify(exactly = 0) { gateway.status(any(), any()) }
    }
}
