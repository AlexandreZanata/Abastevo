package com.anpfuel.app.ui.stations

import androidx.lifecycle.SavedStateHandle
import com.anpfuel.application.portable.AuthApiResult
import com.anpfuel.application.portable.AuthFlow
import com.anpfuel.application.usecase.coins.CommunityMissions
import com.anpfuel.application.usecase.directory.*
import com.anpfuel.application.usecase.price.GetStationPricesUseCase
import com.anpfuel.application.usecase.price.StationPricesOutcome
import com.anpfuel.application.usecase.community.GetCityCommunityFeedUseCase
import com.anpfuel.application.usecase.community.GetCommunityPriceGroupsUseCase
import com.anpfuel.application.usecase.community.CommunityPriceGroupsOutcome
import com.anpfuel.application.usecase.profile.GetStationProfileUseCase
import com.anpfuel.application.usecase.profile.StationProfileOutcome
import com.anpfuel.data.repository.ChargingDiscoveryRepository
import com.anpfuel.data.repository.PlaceDetail
import com.anpfuel.domain.charging.ChargingAccess
import com.anpfuel.domain.charging.ChargingPlace
import com.anpfuel.domain.coins.CoinsFailure
import com.anpfuel.domain.coins.CoinsResult
import com.anpfuel.domain.coins.CommunityMissionsGateway
import com.anpfuel.domain.coins.StationGuardian
import com.anpfuel.domain.community.DriverProfile
import com.anpfuel.domain.discovery.ServerStation
import com.anpfuel.domain.discovery.StationLocationQuality
import com.anpfuel.domain.valueobject.FuelProduct
import io.mockk.*
import java.io.IOException
import java.util.Locale
import kotlinx.coroutines.*
import kotlinx.coroutines.test.*
import org.junit.jupiter.api.*
import org.junit.jupiter.api.Assertions.*

@OptIn(ExperimentalCoroutinesApi::class)
class StationPageViewModelTest {
    private val dispatcher = StandardTestDispatcher()
    private val local = mockk<GetStationPricesUseCase>()
    private val resolve = mockk<ResolveStationByCnpjUseCase>()
    private val detail = mockk<GetServerStationDetailUseCase>()
    private val prices = mockk<GetCommunityPriceGroupsUseCase>()
    private val profile = mockk<GetStationProfileUseCase>()
    private val cityFeed = mockk<GetCityCommunityFeedUseCase>()
    private val auth = mockk<AuthFlow>()
    private val charging = mockk<ChargingDiscoveryRepository>()
    private val community = mockk<CommunityMissionsGateway>()
    private val id = "d6c74c23-63db-4c24-a2e5-408cb23bad26"
    private val station = ServerStation.create(id, "Central", StationLocationQuality.UNKNOWN,
        null, null, "04218406000104", null, "SP", null)
    @BeforeEach fun before() {
        Dispatchers.setMain(dispatcher)
        coEvery { local(any(), any(), any(), any()) } returns StationPricesOutcome.StationDetailMissing(requiresOnDemandDownload = true)
        coEvery { prices(any(), any()) } returns CommunityPriceGroupsOutcome.Fresh(
            com.anpfuel.domain.model.BackendPriceGroups.create(id, null, emptyList(), 1L, 2L))
        coEvery { profile(any()) } returns StationProfileOutcome.Unclaimed
        coEvery { cityFeed.city() } returns null
        coEvery { charging.linkedToStation(any()) } returns emptyList()
        every { auth.refreshSession() } returns AuthApiResult.Ok(null)
        coEvery { community.guardian(any()) } returns CoinsResult.Ok(null)
    }
    @AfterEach fun after() { Dispatchers.resetMain() }
    private fun vm(key: String = id, fuel: String = "ETHANOL", pin: com.anpfuel.application.usecase.directory.FindStationPinUseCase? = null) = StationPageViewModel(
        SavedStateHandle(mapOf("stationKey" to key, "fuelProduct" to fuel)), local, resolve, detail,
        prices, profile, cityFeed, auth, charging, pin, CommunityMissions(community, mockk())).also { it.ioDispatcher = dispatcher }

    @Test fun malformedRouteDoesNotReadOrInventStation() = runTest(dispatcher) {
        val vm = vm("../auth"); vm.load(Locale.US); advanceUntilIdle()
        assertTrue(vm.state.value.unavailable)
        coVerify(exactly = 0) { detail(any()) }
        coVerify(exactly = 0) { resolve(any()) }
    }
    @Test fun legacyCnpjResolvesExactlyAndSurvivesRouteRestoration() = runTest(dispatcher) {
        coEvery { resolve("04218406000104") } returns ServerStationDetailOutcome.Fresh(station)
        val vm = vm("04218406000104"); vm.load(Locale.US); advanceUntilIdle()
        assertEquals(id, vm.state.value.canonical?.stationId)
        assertEquals(FuelProduct.ETHANOL, vm.state.value.fuel)
        assertFalse(vm.state.value.unavailable)
        coVerify(exactly = 1) { charging.linkedToStation(id) }
    }
    @Test fun canonicalRouteShowsCachedLinksWhenDirectoryIsOffline() = runTest(dispatcher) {
        coEvery { detail(id) } throws IOException()
        val place = ChargingPlace(
            id = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", entityKey = "a".repeat(64),
            externalId = "synthetic", name = "Synthetic Charge", country = "BR", latitude = null, longitude = null,
            publicAccess = ChargingAccess.PUBLIC, reportedPoints = 0, groups = emptyList(),
        )
        val linked = PlaceDetail(place, ChargingDiscoveryRepository.NATIONAL_PROFILE, "synthetic", 1, 1)
        coEvery { charging.linkedToStation(id) } returns listOf(linked)
        val vm = vm(); vm.load(Locale.US); advanceUntilIdle()
        assertEquals(listOf(linked), vm.state.value.linkedChargers)
        assertFalse(vm.state.value.canParticipate)
        coVerify(exactly = 1) { charging.linkedToStation(id) }
    }

    @Test fun unresolvedLegacyRouteNeverQueriesLinks() = runTest(dispatcher) {
        coEvery { resolve("04218406000104") } throws IOException()
        val vm = vm("04218406000104"); vm.load(Locale.US); advanceUntilIdle()
        assertTrue(vm.state.value.linkedChargers.isEmpty())
        coVerify(exactly = 0) { charging.linkedToStation(any()) }
    }

    @Test fun staleLegacyIdentityCannotEnableParticipation() = runTest(dispatcher) {
        coEvery { resolve(any()) } returns ServerStationDetailOutcome.StaleCache(station, IOException())
        val vm = vm("04218406000104"); vm.load(Locale.US); advanceUntilIdle()
        assertTrue(vm.state.value.identityStale)
        assertFalse(vm.state.value.canParticipate)
    }
    @Test fun selectingFuelRejectsLateResponseForPreviousFuel() = runTest(dispatcher) {
        coEvery { detail(id) } returns ServerStationDetailOutcome.Fresh(station)
        val entered = CompletableDeferred<Unit>()
        val release = CompletableDeferred<Unit>()
        coEvery { prices(id, FuelProduct.ETHANOL) } coAnswers {
            entered.complete(Unit)
            withContext(NonCancellable) { release.await() }
            CommunityPriceGroupsOutcome.Unavailable(IOException())
        }
        val vm = vm(); vm.load(Locale.US); runCurrent(); assertTrue(entered.isCompleted)
        vm.selectFuel(FuelProduct.DIESEL_S10, Locale.US); runCurrent()
        release.complete(Unit); advanceUntilIdle()
        assertEquals(FuelProduct.DIESEL_S10, vm.state.value.fuel)
        assertFalse(vm.state.value.priceUnavailable)
    }
    @Test fun foreignDirectoryIdentityCannotEnableRatingsOrPrices() = runTest(dispatcher) {
        coEvery { detail("aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa") } returns ServerStationDetailOutcome.Fresh(station)
        val vm = vm("aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"); vm.load(Locale.US); advanceUntilIdle()
        assertNull(vm.state.value.canonical)
        assertFalse(vm.state.value.canParticipate)
        coVerify(exactly = 0) { prices(any(), any()) }
    }
    private val ethanolGroup = mockk<com.anpfuel.domain.model.BackendPriceGroup> {
        every { stationId } returns id
        every { fuelProductWire } returns "ETHANOL"
    }
    private val claimed = mockk<com.anpfuel.domain.profile.StationProfile> { every { stationId } returns id }

    /** Everything a full read shows for [station], as the server answers it when it is not busy. */
    private fun answersEverything() {
        val city = com.anpfuel.domain.community.FeedCity("3550308",
            com.anpfuel.domain.valueobject.BrazilianState.SAO_PAULO, "São Paulo")
        val now = java.time.Instant.parse("2026-10-06T12:00:00Z")
        coEvery { detail(id) } returns ServerStationDetailOutcome.Fresh(station)
        coEvery { prices(any(), any()) } returns CommunityPriceGroupsOutcome.Fresh(
            com.anpfuel.domain.model.BackendPriceGroups.create(id, null, listOf(ethanolGroup), 1L, 2L))
        coEvery { profile(id) } returns StationProfileOutcome.Found(claimed)
        coEvery { cityFeed.city() } returns city
        coEvery { cityFeed(any(), any()) } returns com.anpfuel.domain.community.CommunityFeedPage(
            listOf(com.anpfuel.domain.community.CommunityFeedItem(id, "Central", FuelProduct.ETHANOL, 4440L,
                now, now.plusSeconds(3600), 3, 2, "LOW", 1L)), null, now)
    }
    private fun refusesEverything() {
        val busy = IOException("HTTP 503")
        coEvery { detail(id) } returns ServerStationDetailOutcome.Unavailable(busy)
        coEvery { prices(any(), any()) } returns CommunityPriceGroupsOutcome.Unavailable(busy)
        coEvery { profile(any()) } throws busy
        coEvery { cityFeed(any(), any()) } throws busy
    }

    @Test fun aBusyServerKeepsWhatThePageShowsAndOffersToTryAgain() = runTest(dispatcher) {
        answersEverything()
        val vm = vm(); vm.now = { java.time.Instant.parse("2026-10-06T12:10:00Z") }
        vm.load(Locale.US); advanceUntilIdle()
        val shown = vm.state.value
        assertEquals(1, shown.officialGroups.size)

        refusesEverything()
        vm.load(Locale.US)
        assertEquals(shown.officialGroups, vm.state.value.officialGroups, "a reload must not blank the page while it waits")
        assertEquals(shown.communityItem, vm.state.value.communityItem)
        advanceUntilIdle()

        val busy = vm.state.value
        assertEquals("Central", busy.name)
        assertEquals(shown.canonical, busy.canonical)
        assertEquals(shown.officialGroups, busy.officialGroups)
        assertEquals(shown.communityItem, busy.communityItem)
        assertEquals(shown.profile, busy.profile)
        assertTrue(busy.priceUnavailable)
        assertTrue(busy.pricesStale)
        assertTrue(busy.communityStale)
        assertTrue(busy.identityStale)
        assertFalse(busy.canParticipate)
        assertFalse(busy.unavailable)
        assertFalse(busy.loading)

        answersEverything()
        vm.load(Locale.US); advanceUntilIdle()
        assertEquals(shown, vm.state.value)
    }

    @Test fun aBusyServerNeverKeepsAnExpiredCommunityPriceOrAnotherFuel() = runTest(dispatcher) {
        answersEverything()
        val vm = vm(); vm.now = { java.time.Instant.parse("2026-10-06T12:10:00Z") }
        vm.load(Locale.US); advanceUntilIdle()

        refusesEverything()
        vm.now = { java.time.Instant.parse("2026-10-06T13:00:01Z") }
        vm.load(Locale.US); advanceUntilIdle()
        assertNull(vm.state.value.communityItem)
        assertEquals(1, vm.state.value.officialGroups.size)

        vm.selectFuel(FuelProduct.DIESEL_S10, Locale.US); advanceUntilIdle()
        assertTrue(vm.state.value.officialGroups.isEmpty())
        assertNull(vm.state.value.communityItem)
    }

    /** The rate limit of the server covers the city feed and not the station, so this is the usual 429. */
    @Test fun aRefusedCityFeedAloneMarksTheKeptCommunityPriceAsOld() = runTest(dispatcher) {
        for (status in listOf(429, 503)) {
            answersEverything()
            val vm = vm(); vm.now = { java.time.Instant.parse("2026-10-06T12:10:00Z") }
            vm.load(Locale.US); advanceUntilIdle()
            val shown = vm.state.value
            assertFalse(shown.communityStale)

            coEvery { cityFeed(any(), any()) } throws IOException("HTTP $status")
            vm.load(Locale.US); advanceUntilIdle()

            val busy = vm.state.value
            assertEquals(4440L, busy.communityItem?.amountMilliBrl)
            assertTrue(busy.communityStale, "HTTP $status: the kept price is shown as current")
            assertTrue(busy.priceUnavailable, "HTTP $status: the page offers no new attempt")
            assertFalse(busy.pricesStale, "the official prices are fresh")
            assertFalse(busy.identityStale)

            answersEverything()
            vm.load(Locale.US); advanceUntilIdle()
            assertEquals(shown, vm.state.value)
        }
    }

    @Test fun aRefusedCityFeedNeverSaysThatThereIsNoCommunityPrice() = runTest(dispatcher) {
        answersEverything()
        coEvery { cityFeed(any(), any()) } throws IOException("HTTP 429")
        val vm = vm(); vm.load(Locale.US); advanceUntilIdle()
        assertNull(vm.state.value.communityItem)
        assertFalse(vm.state.value.communityStale)
        assertTrue(vm.state.value.priceUnavailable)
    }

    @Test fun aCommunityPriceThatExpiresDuringTheReloadIsNotKept() = runTest(dispatcher) {
        answersEverything()
        val vm = vm(); vm.now = { java.time.Instant.parse("2026-10-06T12:59:59Z") }
        vm.load(Locale.US); advanceUntilIdle()

        for (refusal in listOf({ coEvery { cityFeed(any(), any()) } coAnswers { expire(vm) } }, {
            refusesEverything()
            coEvery { detail(id) } coAnswers { expire(vm) }
        })) {
            answersEverything()
            vm.now = { java.time.Instant.parse("2026-10-06T12:59:59Z") }
            vm.load(Locale.US); advanceUntilIdle()
            assertEquals(4440L, vm.state.value.communityItem?.amountMilliBrl)
            refusal()
            vm.load(Locale.US); advanceUntilIdle()
            assertNull(vm.state.value.communityItem)
            assertFalse(vm.state.value.communityStale)
        }
    }

    private fun expire(vm: StationPageViewModel): Nothing {
        vm.now = { java.time.Instant.parse("2026-10-06T13:00:05Z") }
        throw IOException("HTTP 503")
    }

    @Test fun refusedOfficialPricesDoNotAgeAFreshCommunityPrice() = runTest(dispatcher) {
        answersEverything()
        val vm = vm(); vm.now = { java.time.Instant.parse("2026-10-06T12:10:00Z") }
        vm.load(Locale.US); advanceUntilIdle()
        coEvery { prices(any(), any()) } returns CommunityPriceGroupsOutcome.Unavailable(IOException("HTTP 503"))
        vm.load(Locale.US); advanceUntilIdle()
        assertTrue(vm.state.value.pricesStale)
        assertTrue(vm.state.value.priceUnavailable)
        assertFalse(vm.state.value.communityStale)
    }

    @Test fun anAnswerWithoutTheProfileOrThePriceRemovesThem() = runTest(dispatcher) {
        answersEverything()
        val vm = vm(); vm.now = { java.time.Instant.parse("2026-10-06T12:10:00Z") }
        vm.load(Locale.US); advanceUntilIdle()

        coEvery { prices(any(), any()) } returns CommunityPriceGroupsOutcome.Fresh(
            com.anpfuel.domain.model.BackendPriceGroups.create(id, null, emptyList(), 1L, 2L))
        coEvery { profile(any()) } returns StationProfileOutcome.Unclaimed
        coEvery { cityFeed(any(), any()) } returns com.anpfuel.domain.community.CommunityFeedPage(
            emptyList(), null, java.time.Instant.parse("2026-10-06T12:10:00Z"))
        vm.load(Locale.US); advanceUntilIdle()

        assertTrue(vm.state.value.officialGroups.isEmpty())
        assertNull(vm.state.value.profile)
        assertNull(vm.state.value.communityItem)
        assertFalse(vm.state.value.priceUnavailable)
    }

    private val guardian = StationGuardian(DriverProfile("rph3-qv4s-7ckw", 9, false, "Ana L."), 9)

    /** B-BR-COIN-24. */
    @Test fun thePageShowsTheGuardianAfterOneReadAndNeverWaitsForIt() = runTest(dispatcher) {
        answersEverything()
        val answer = CompletableDeferred<CoinsResult<StationGuardian?>>()
        coEvery { community.guardian(id) } coAnswers { answer.await() }
        val vm = vm(); vm.load(Locale.US); advanceUntilIdle()
        assertFalse(vm.state.value.loading)
        assertTrue(vm.state.value.canParticipate)
        assertNotNull(vm.state.value.communityItem)
        assertNull(vm.state.value.guardian)
        vm.selectFuel(FuelProduct.DIESEL_S10, Locale.US); advanceUntilIdle()
        answer.complete(CoinsResult.Ok(guardian)); advanceUntilIdle()
        assertEquals(guardian, vm.state.value.guardian)
        vm.load(Locale.US); advanceUntilIdle()
        assertEquals(guardian, vm.state.value.guardian)
        coVerify(exactly = 1) { community.guardian(any()) }
    }

    /** B-BR-COIN-24: nobody, a closed program or an older server, no network, a busy server: all alike. */
    @Test fun withoutAGuardianThePageIsTheSame() = runTest(dispatcher) {
        answersEverything()
        val quiet = listOf(CoinsResult.Ok(null)) +
            listOf(CoinsFailure.OFF, CoinsFailure.OFFLINE, CoinsFailure.UNAVAILABLE).map { CoinsResult.Failed(it) }
        val pages = quiet.map { answer ->
            coEvery { community.guardian(id) } returns answer
            vm().also { it.load(Locale.US); advanceUntilIdle() }.state.value
        }
        assertEquals(1, pages.toSet().size)
        assertNull(pages.first().guardian)
        assertFalse(pages.first().priceUnavailable)
        assertFalse(pages.first().unavailable)
    }

    /** B-BR-COIN-24: the title belongs to the station that the server names, and the one read is kept for it. */
    @Test fun theGuardianIsReadOnlyForAStationThatTheServerJustConfirmed() = runTest(dispatcher) {
        coEvery { community.guardian(id) } returns CoinsResult.Ok(guardian)
        coEvery { resolve(any()) } returns ServerStationDetailOutcome.StaleCache(station, IOException())
        val vm = vm("04218406000104"); vm.load(Locale.US); advanceUntilIdle()
        coVerify(exactly = 0) { community.guardian(any()) }
        coEvery { resolve(any()) } returns ServerStationDetailOutcome.Fresh(station)
        vm.load(Locale.US); advanceUntilIdle()
        assertEquals(guardian, vm.state.value.guardian)
        coEvery { resolve(any()) } returns ServerStationDetailOutcome.Disabled
        vm.load(Locale.US); advanceUntilIdle()
        assertNull(vm.state.value.canonical)
        assertNull(vm.state.value.guardian)
    }

    @Test fun directoryExceptionLeavesRecoverableUnavailableState() = runTest(dispatcher) {
        coEvery { detail(id) } throws IOException()
        val vm = vm(); vm.load(Locale.US); advanceUntilIdle()
        assertTrue(vm.state.value.unavailable)
        assertFalse(vm.state.value.loading)
    }
    @Test fun communityFeedPriceAppearsWhenStationMatches() = runTest(dispatcher) {
        coEvery { detail(id) } returns ServerStationDetailOutcome.Fresh(station)
        val city = com.anpfuel.domain.community.FeedCity("3550308",
            com.anpfuel.domain.valueobject.BrazilianState.SAO_PAULO, "São Paulo")
        val now = java.time.Instant.parse("2026-10-06T12:00:00Z")
        val item = com.anpfuel.domain.community.CommunityFeedItem(id, "Central",
            FuelProduct.ETHANOL, 4440L, now, now.plusSeconds(3600), 3, 2, "LOW", 1L)
        coEvery { cityFeed.city() } returns city
        coEvery { cityFeed(any(), any()) } returns com.anpfuel.domain.community.CommunityFeedPage(
            listOf(item), null, now)
        val vm = vm(); vm.load(Locale.US); advanceUntilIdle()
        assertEquals(4440L, vm.state.value.communityItem?.amountMilliBrl)
        assertEquals(3, vm.state.value.communityItem?.supporters)
    }
    @Test fun communityFeedMissKeepsHonestEmptyState() = runTest(dispatcher) {
        coEvery { detail(id) } returns ServerStationDetailOutcome.Fresh(station)
        val city = com.anpfuel.domain.community.FeedCity("3550308",
            com.anpfuel.domain.valueobject.BrazilianState.SAO_PAULO, "São Paulo")
        val now = java.time.Instant.parse("2026-10-06T12:00:00Z")
        coEvery { cityFeed.city() } returns city
        coEvery { cityFeed(any(), any()) } returns com.anpfuel.domain.community.CommunityFeedPage(
            emptyList(), null, now)
        val vm = vm(); vm.load(Locale.US); advanceUntilIdle()
        assertNull(vm.state.value.communityItem)
    }
    @Test fun offlineResolutionPreservesDatedAnpButNeverEnablesSocialWrites() = runTest(dispatcher) {
        val week = com.anpfuel.domain.valueobject.SurveyWeek.fromIsoDates("2026-09-27", "2026-10-03")
        val row = com.anpfuel.domain.model.StationPrice.create(
            priceSurveyId = com.anpfuel.domain.valueobject.DomainId.forSurveyWeek(week), surveyWeek = week,
            station = com.anpfuel.domain.model.RetailStation.create(
                com.anpfuel.domain.valueobject.Cnpj.parse("04218406000104"), "Example Legal", "Example",
                "Example Avenue, 10", "Curitiba", com.anpfuel.domain.valueobject.BrazilianState.PARANA, "BR"),
            fuelProduct = FuelProduct.ETHANOL, price = com.anpfuel.domain.valueobject.PriceAmount.of("3.85"),
            collectedAt = java.time.LocalDate.of(2026, 9, 29))
        coEvery { local(FuelProduct.ETHANOL, any(), any(), any()) } returns StationPricesOutcome.Success(
            week, com.anpfuel.domain.valueobject.BrazilianState.PARANA, "Curitiba", FuelProduct.ETHANOL, listOf(row))
        coEvery { resolve(any()) } returns ServerStationDetailOutcome.Unavailable(IOException())
        val vm = vm("04218406000104"); vm.load(Locale.US); advanceUntilIdle()
        assertEquals("Example", vm.state.value.name)
        assertNotNull(vm.state.value.localDetail)
        val datedDetail = vm.state.value.localDetail
        assertNotNull(vm.state.value.navigationQuery)
        assertFalse(vm.state.value.canParticipate)
        vm.selectFuel(FuelProduct.DIESEL_S10, Locale.US); advanceUntilIdle()
        assertNull(vm.state.value.localDetail)
        assertEquals("Example", vm.state.value.name)
        assertNotNull(vm.state.value.navigationQuery)

        // Resolving current identity must replace the historical price heading
        // without changing the dated ANP price or its collection period.
        coEvery { resolve(any()) } returns ServerStationDetailOutcome.Fresh(
            ServerStation.create(id, "Current Trade", StationLocationQuality.UNKNOWN,
                null, null, "04218406000104", null, "PR", null,
                legalName = "Current Legal", address = mapOf("street" to "Current Street", "number" to "12")))
        vm.selectFuel(FuelProduct.ETHANOL, Locale.US); advanceUntilIdle()
        assertEquals("Current Trade", vm.state.value.name)
        assertEquals("Current Legal", vm.state.value.canonical?.secondaryLegalName)
        assertEquals("Current Street, 12", vm.state.value.address)
        assertEquals(datedDetail?.surveyWeekLabel, vm.state.value.localDetail?.surveyWeekLabel)
        assertEquals(datedDetail?.station?.priceFormatted, vm.state.value.localDetail?.station?.priceFormatted)
    }

    /** B-BR-MAP-ROUTE-04: "Rota e ir" never waits for the directory when the device knows the position. */
    @Test fun aStoredPositionRoutesBeforeTheDirectoryAnswers() = runTest(dispatcher) {
        val pin = mockk<com.anpfuel.application.usecase.directory.FindStationPinUseCase>()
        coEvery { pin.stored("04218406000104") } returns com.anpfuel.domain.valueobject.GeoCoordinates.of(-23.55, -46.63)
        val answer = CompletableDeferred<ServerStationDetailOutcome>()
        coEvery { resolve("04218406000104") } coAnswers { answer.await() }
        val vm = vm("04218406000104", pin = pin); vm.load(Locale.US); advanceUntilIdle()
        assertNull(vm.state.value.canonical)
        assertEquals("-23.55,-46.63", vm.state.value.navigationQuery)
        answer.complete(ServerStationDetailOutcome.Unavailable(IOException())); advanceUntilIdle()
        assertEquals("-23.55,-46.63", vm.state.value.navigationQuery)
    }
}
