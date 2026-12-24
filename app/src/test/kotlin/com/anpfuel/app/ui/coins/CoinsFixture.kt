package com.anpfuel.app.ui.coins

import com.anpfuel.app.coins.InMemoryCoins
import com.anpfuel.app.location.LocationPermissionHandler
import com.anpfuel.application.port.CaptureFix
import com.anpfuel.application.port.PresenceEvidence
import com.anpfuel.application.portable.AuthSessionStore
import com.anpfuel.application.usecase.coins.CoinsAccount
import com.anpfuel.application.usecase.coins.CommunityMissions
import com.anpfuel.application.usecase.community.GetCityCommunityFeedUseCase
import com.anpfuel.application.usecase.contribution.CheckContributionValidationUseCase
import com.anpfuel.application.usecase.contribution.GetOwnedContributionsUseCase
import com.anpfuel.application.usecase.contribution.OwnedContributionStatus
import com.anpfuel.domain.coins.CoinsExchange
import com.anpfuel.domain.coins.CoinsExchangeStore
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
import kotlinx.coroutines.CoroutineScope

/** The coins use cases of one phone over the in-memory server. */
internal class CoinsFixture {
    var now: Instant = Instant.parse("2026-12-22T13:00:00Z")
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
    val exchanges = object : CoinsExchangeStore {
        private var open: CoinsExchange? = null
        override fun load() = open
        override fun save(exchange: CoinsExchange) = true.also { open = exchange }
        override fun clear() { open = null }
    }
    val missions = CommunityMissions(server, sessions, { now })

    /** What the queue of the phone says about its rows; the late celebration watches it. */
    var queued: List<OwnedContributionStatus> = emptyList()
    val owned = mockk<GetOwnedContributionsUseCase> { coEvery { this@mockk.invoke() } answers { queued } }

    /** What the server answers when it is asked whether it validated a price of the queue. */
    var validated: suspend (List<String>) -> Boolean = { false }
    val validation = mockk<CheckContributionValidationUseCase> { coEvery { this@mockk.invoke(any()) } coAnswers { validated(firstArg()) } }
    var cameraWatched = 0
    val presence = object : PresenceEvidence {
        override suspend fun fixForReceipt(): CaptureFix? = null
        override suspend fun whileCameraOpen() { cameraWatched++ }
    }

    fun late(account: CoinsAccount, scope: CoroutineScope, community: CommunityMissions = missions) =
        LatePriceSent(account, community, owned, validation, scope) { now }

    fun priceSent(account: CoinsAccount, late: LatePriceSent, community: CommunityMissions = missions) =
        PriceSentViewModel(account, community, location, presence, late, feed, validation).also { it.now = { now } }

    fun account(gateway: CoinsGateway = server) = CoinsAccount(
        gateway, snapshots, exchanges, object : CoinsInstallation { override fun forJoining() = "phone" }, sessions, { now },
    )

    fun allowLocation() {
        every { location.hasLocationPermission() } returns true
        every { location.hasPreciseLocationPermission() } returns true
        coEvery { location.getCurrentLocation(any()) } returns DeviceLocation.of(-12.55, -55.72)
    }
}
