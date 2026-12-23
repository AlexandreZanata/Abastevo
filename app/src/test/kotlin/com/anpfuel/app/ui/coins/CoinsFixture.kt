package com.anpfuel.app.ui.coins

import com.anpfuel.app.coins.InMemoryCoins
import com.anpfuel.app.location.LocationPermissionHandler
import com.anpfuel.application.portable.AuthSessionStore
import com.anpfuel.application.usecase.coins.CoinsAccount
import com.anpfuel.application.usecase.coins.CommunityMissions
import com.anpfuel.application.usecase.community.GetCityCommunityFeedUseCase
import com.anpfuel.domain.coins.CoinsGateway
import com.anpfuel.domain.coins.CoinsInstallation
import com.anpfuel.domain.coins.CoinsSnapshot
import com.anpfuel.domain.coins.CoinsSnapshotStore
import com.anpfuel.domain.community.FeedCity
import com.anpfuel.domain.valueobject.BrazilianState
import com.anpfuel.domain.valueobject.DeviceLocation
import io.mockk.coEvery
import io.mockk.every
import io.mockk.mockk
import java.time.Instant

/** The coins use cases of one phone over the in-memory server. */
internal class CoinsFixture {
    val now: Instant = Instant.parse("2026-12-22T13:00:00Z")
    val server = InMemoryCoins(now)
    var accountId: String? = "a"
    var city: FeedCity? = FeedCity("5107925", BrazilianState.MATO_GROSSO, "Sorriso")

    val sessions = mockk<AuthSessionStore> {
        every { load() } answers { accountId?.let { id -> mockk { every { accountId } returns id } } }
    }
    val feed = mockk<GetCityCommunityFeedUseCase> { coEvery { city() } answers { this@CoinsFixture.city } }
    val location = mockk<LocationPermissionHandler> {
        every { hasLocationPermission() } returns false
        every { hasPreciseLocationPermission() } returns false
        coEvery { getCurrentLocation(any()) } returns null
    }
    val snapshots = object : CoinsSnapshotStore {
        private var kept: CoinsSnapshot? = null
        override fun load(accountId: String) = kept?.takeIf { it.accountId == accountId }
        override fun save(snapshot: CoinsSnapshot) { kept = snapshot }
        override fun clear() { kept = null }
    }
    val missions = CommunityMissions(server, sessions, { now })

    fun account(gateway: CoinsGateway = server) = CoinsAccount(
        gateway, snapshots, object : CoinsInstallation { override fun forJoining() = "phone" }, sessions, { now },
    )

    fun allowLocation() {
        every { location.hasLocationPermission() } returns true
        every { location.hasPreciseLocationPermission() } returns true
        coEvery { location.getCurrentLocation(any()) } returns DeviceLocation.of(-12.55, -55.72)
    }
}
