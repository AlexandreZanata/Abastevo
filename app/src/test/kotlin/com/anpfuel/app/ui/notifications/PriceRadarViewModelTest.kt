package com.anpfuel.app.ui.notifications

import com.anpfuel.application.usecase.community.GetCityCommunityFeedUseCase
import com.anpfuel.application.usecase.notification.PriceRadars
import com.anpfuel.application.usecase.notification.RadarCoverage
import com.anpfuel.application.usecase.notification.RadarSave
import com.anpfuel.application.usecase.notification.ReadRadarCoverageUseCase
import com.anpfuel.domain.community.FeedCity
import com.anpfuel.domain.map.saved.SavedOwner
import com.anpfuel.domain.radar.PriceRadar
import com.anpfuel.domain.radar.RadarAccount
import com.anpfuel.domain.repository.MunicipalityCatalogRepository
import com.anpfuel.domain.roadcost.RoadCity
import com.anpfuel.domain.roadcost.RoadCostRepository
import com.anpfuel.domain.roadcost.RoadCostUnavailable
import com.anpfuel.domain.valueobject.BrazilianState
import com.anpfuel.domain.valueobject.FuelProduct
import com.anpfuel.domain.valueobject.MunicipalityCatalogEntry
import com.anpfuel.domain.valueobject.SurveyWeek
import io.mockk.coEvery
import io.mockk.coVerify
import io.mockk.mockk
import java.io.IOException
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.test.setMain
import kotlinx.coroutines.withContext
import org.junit.jupiter.api.AfterEach
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNotNull
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.BeforeEach
import org.junit.jupiter.api.Test

/** B-BR-NOTIF-11 on the screen: what anybody sees, what Premium adds and what stays without it. */
@OptIn(ExperimentalCoroutinesApi::class)
class PriceRadarViewModelTest {

    /** [permits] null means that the server could not be asked. */
    private class Account(var owner: SavedOwner?, var permits: Boolean?) : RadarAccount {
        var checks = 0
        override fun current() = owner
        override suspend fun permitted(owner: SavedOwner): Boolean {
            checks++
            return permits ?: throw IOException("offline")
        }
    }

    private val dispatcher = StandardTestDispatcher()
    private val ana = SavedOwner("ana", "origin")
    private val bia = SavedOwner("bia", "origin")
    private val cuiaba = FeedCity("5103403", BrazilianState.MATO_GROSSO, "CUIABÁ")
    private val sorriso = FeedCity("5107925", BrazilianState.MATO_GROSSO, "SORRISO")
    private val found = RadarCoverage.Found(15, 3_590, SurveyWeek.fromIsoDates("2026-12-13", "2026-12-19"))
    private val saved = PriceRadar(cuiaba, FuelProduct.ETHANOL, 3_990)

    private var stored = listOf<PriceRadar>()
    private val account = Account(ana, permits = true)
    private val radars = mockk<PriceRadars> {
        coEvery { list() } answers { if (account.owner == null) emptyList() else stored }
        coEvery { save(any(), any()) } answers { stored = stored + firstArg<PriceRadar>(); RadarSave.SAVED }
        coEvery { remove(any()) } answers { stored = stored - firstArg<PriceRadar>(); true }
    }
    private val coverage = mockk<ReadRadarCoverageUseCase> { coEvery { this@mockk.invoke(any(), any()) } returns found }
    private val chosenCity = mockk<GetCityCommunityFeedUseCase> { coEvery { city() } returns cuiaba }
    private val catalog = mockk<MunicipalityCatalogRepository> {
        coEvery { getCatalogMunicipalities(any()) } returns listOf(MunicipalityCatalogEntry(sorriso.state, sorriso.name, sorriso.code))
    }
    private val roads = mockk<RoadCostRepository> { coEvery { cities() } returns listOf(RoadCity("5107925", "Sorriso", "MT")) }

    @BeforeEach fun setUp() { Dispatchers.setMain(dispatcher) }
    @AfterEach fun tearDown() { Dispatchers.resetMain() }

    private fun viewModel() = PriceRadarViewModel(radars, account, coverage, chosenCity, catalog, roads)
    private val PriceRadarViewModel.draft get() = checkNotNull(state.value.draft)

    private fun five() = FuelProduct.entries.take(5).map { PriceRadar(sorriso, it, 5_000) }

    @Test
    fun `without an account anybody sees the survey and nothing is saved`() = runTest(dispatcher) {
        account.owner = null
        val vm = viewModel()
        vm.refresh(); advanceUntilIdle()
        vm.create(); advanceUntilIdle()

        assertEquals(cuiaba, vm.draft.city)
        assertEquals(found, vm.draft.coverage)
        assertEquals(false, vm.state.value.premium)
        assertEquals(0, account.checks)

        vm.changePrice("5,99")
        vm.save(); advanceUntilIdle()
        assertNotNull(vm.state.value.draft)
        coVerify(exactly = 0) { radars.save(any(), any()) }
    }

    @Test
    fun `a free account sees the survey and cannot save`() = runTest(dispatcher) {
        account.permits = false
        val vm = viewModel()
        vm.refresh(); advanceUntilIdle()
        vm.create(); advanceUntilIdle()
        vm.changePrice("5,99")
        vm.save(); advanceUntilIdle()

        assertEquals(found, vm.draft.coverage)
        assertEquals(false, vm.state.value.premium)
        assertFalse(vm.state.value.paused, "nothing is saved, so nothing is paused")
        coVerify(exactly = 0) { radars.save(any(), any()) }
    }

    @Test
    fun `Premium bought somewhere else shows when the editor opens again`() = runTest(dispatcher) {
        account.permits = false
        val vm = viewModel()
        vm.refresh(); advanceUntilIdle()
        vm.create(); advanceUntilIdle()
        assertEquals(false, vm.state.value.premium)
        vm.close()

        account.permits = true
        vm.create(); advanceUntilIdle()
        assertEquals(true, vm.state.value.premium)
    }

    @Test
    fun `Premium saves the radar and only then asks for the notification permission`() = runTest(dispatcher) {
        val vm = viewModel()
        vm.refresh(); advanceUntilIdle()
        vm.create(); advanceUntilIdle()
        vm.selectFuel(FuelProduct.CNG)
        vm.changePrice("4,89")
        assertFalse(vm.state.value.askPermission)
        vm.save(); advanceUntilIdle()

        val radar = PriceRadar(cuiaba, FuelProduct.CNG, 4_890)
        coVerify(exactly = 1) { radars.save(radar, null) }
        assertEquals(listOf(radar), vm.state.value.radars)
        assertNull(vm.state.value.draft)
        assertTrue(vm.state.value.askPermission)
        vm.permissionAsked()
        assertFalse(vm.state.value.askPermission)
    }

    @Test
    fun `an existing radar opens with its own values and keeps its place`() = runTest(dispatcher) {
        stored = listOf(PriceRadar(sorriso, FuelProduct.GASOLINE_REGULAR, 5_999))
        val vm = viewModel()
        vm.refresh(); advanceUntilIdle()
        vm.edit(stored.single()); advanceUntilIdle()

        assertEquals(sorriso, vm.draft.city)
        assertEquals("5,999", vm.draft.price)
        coVerify(exactly = 0) { chosenCity.city() }
        val before = stored.single()
        vm.changePrice("6")
        vm.save(); advanceUntilIdle()
        coVerify(exactly = 1) { radars.save(before.copy(limitMilliBrl = 6_000), before) }
    }

    @Test
    fun `the price of a saved radar is typed back with the decimals it needs`() = runTest(dispatcher) {
        val vm = viewModel()
        for ((limit, typed) in listOf(5_990L to "5,99", 5_999L to "5,999", 120_000L to "120,00")) {
            vm.edit(saved.copy(limitMilliBrl = limit))
            assertEquals(typed, vm.draft.price)
            assertEquals(limit, vm.draft.radar?.limitMilliBrl)
        }
    }

    @Test
    fun `a sixth radar cannot be created`() = runTest(dispatcher) {
        stored = five()
        val vm = viewModel()
        vm.refresh(); advanceUntilIdle()
        assertTrue(vm.state.value.full)
        vm.create(); advanceUntilIdle()
        assertNull(vm.state.value.draft)
    }

    @Test
    fun `a list that filled up meanwhile says so and keeps the draft`() = runTest(dispatcher) {
        coEvery { radars.save(any(), any()) } returns RadarSave.FULL
        val vm = viewModel()
        vm.refresh(); vm.create(); advanceUntilIdle()
        vm.changePrice("5,99")
        vm.save(); advanceUntilIdle()
        assertEquals(RadarProblem.FULL, vm.draft.problem)
        assertFalse(vm.draft.busy)
        assertEquals("5,99", vm.draft.price)
    }

    @Test
    fun `an invalid price is pointed out and never saved`() = runTest(dispatcher) {
        val vm = viewModel()
        vm.refresh(); vm.create(); advanceUntilIdle()
        for (typed in listOf("0", "1000,01", "5,9999", "5,99,", "5,,", "abc")) {
            vm.changePrice(typed)
            assertTrue(vm.draft.priceInvalid, typed)
            assertNull(vm.draft.radar, typed)
            vm.save()
        }
        // Not typed yet, or in the middle of the decimals: no complaint, and still nothing to save.
        for (typed in listOf("", "5,", "5.")) {
            vm.changePrice(typed)
            assertFalse(vm.draft.priceInvalid, typed)
            assertNull(vm.draft.radar, typed)
            vm.save()
        }
        advanceUntilIdle()
        coVerify(exactly = 0) { radars.save(any(), any()) }
    }

    @Test
    fun `an answer about another city or fuel is never shown`() = runTest(dispatcher) {
        val slow = CompletableDeferred<RadarCoverage>()
        // The reading ignores the cancellation, as a call that already left the device can.
        coEvery { coverage(cuiaba, FuelProduct.GASOLINE_REGULAR) } coAnswers { withContext(NonCancellable) { slow.await() } }
        coEvery { coverage(cuiaba, FuelProduct.ETHANOL) } returns RadarCoverage.None
        val vm = viewModel()
        vm.refresh(); vm.create(); advanceUntilIdle()
        assertNull(vm.draft.coverage, "still reading")

        vm.selectFuel(FuelProduct.ETHANOL); advanceUntilIdle()
        assertEquals(RadarCoverage.None, vm.draft.coverage)
        slow.complete(found); advanceUntilIdle()
        assertEquals(RadarCoverage.None, vm.draft.coverage)
    }

    @Test
    fun `a failed survey can be read again`() = runTest(dispatcher) {
        coEvery { coverage(any(), any()) } returns RadarCoverage.Failed andThen found
        val vm = viewModel()
        vm.refresh(); vm.create(); advanceUntilIdle()
        assertEquals(RadarCoverage.Failed, vm.draft.coverage)
        vm.readCoverage()
        assertNull(vm.draft.coverage)
        advanceUntilIdle()
        assertEquals(found, vm.draft.coverage)
    }

    @Test
    fun `a city from the list gets the name that the app uses`() = runTest(dispatcher) {
        val vm = viewModel()
        vm.refresh(); vm.create(); advanceUntilIdle()
        vm.loadCities(); advanceUntilIdle()
        vm.selectCity(vm.state.value.cities!!.single()); advanceUntilIdle()
        assertEquals(sorriso, vm.draft.city)
        coVerify(exactly = 1) { coverage(sorriso, FuelProduct.GASOLINE_REGULAR) }

        coEvery { catalog.getCatalogMunicipalities(any()) } throws IOException("closed")
        vm.selectCity(RoadCity("5107925", "Sorriso", "MT")); advanceUntilIdle()
        assertEquals("Sorriso", vm.draft.city?.name)
    }

    @Test
    fun `the city list that did not load can be asked again`() = runTest(dispatcher) {
        coEvery { roads.cities() } throws RoadCostUnavailable() andThen listOf(RoadCity("5107925", "Sorriso", "MT"))
        val vm = viewModel()
        vm.loadCities(); advanceUntilIdle()
        assertTrue(vm.state.value.citiesFailed)
        vm.loadCities(); advanceUntilIdle()
        assertFalse(vm.state.value.citiesFailed)
        assertEquals(1, vm.state.value.cities?.size)
    }

    @Test
    fun `radars of an ended subscription are paused and can still be removed`() = runTest(dispatcher) {
        stored = listOf(saved)
        account.permits = false
        val vm = viewModel()
        vm.refresh(); advanceUntilIdle()
        assertTrue(vm.state.value.paused)

        vm.edit(saved); advanceUntilIdle()
        vm.remove(); advanceUntilIdle()
        assertTrue(vm.state.value.radars.isEmpty())
        assertNull(vm.state.value.draft)
        assertFalse(vm.state.value.paused)
        assertFalse(vm.state.value.askPermission)
    }

    @Test
    fun `without a connection the last answer about Premium still counts`() = runTest(dispatcher) {
        stored = listOf(saved)
        account.permits = false
        val vm = viewModel()
        vm.refresh(); advanceUntilIdle()
        account.permits = null
        vm.edit(saved); advanceUntilIdle()
        assertTrue(vm.state.value.paused)
        vm.refresh(); advanceUntilIdle()
        assertTrue(vm.state.value.paused)
    }

    @Test
    fun `without a connection the radars are not called paused and can be removed`() = runTest(dispatcher) {
        stored = listOf(saved)
        account.permits = null
        val vm = viewModel()
        vm.refresh(); advanceUntilIdle()
        assertNull(vm.state.value.premium)
        assertFalse(vm.state.value.paused)

        vm.edit(saved); advanceUntilIdle()
        vm.remove(); advanceUntilIdle()
        assertTrue(vm.state.value.radars.isEmpty())
    }

    @Test
    fun `a radar that could not be removed stays and says so`() = runTest(dispatcher) {
        stored = listOf(saved)
        coEvery { radars.remove(any()) } returns false
        val vm = viewModel()
        vm.refresh(); advanceUntilIdle()
        vm.edit(saved); vm.remove(); advanceUntilIdle()
        assertEquals(RadarProblem.NOT_REMOVED, vm.draft.problem)
        assertEquals(listOf(saved), vm.state.value.radars)
    }

    @Test
    fun `a slow save runs once and holds the draft`() = runTest(dispatcher) {
        val answer = CompletableDeferred<RadarSave>()
        coEvery { radars.save(any(), any()) } coAnswers { answer.await() }
        val vm = viewModel()
        vm.refresh(); vm.create(); advanceUntilIdle()
        vm.changePrice("5,99")
        vm.save(); runCurrent()
        assertTrue(vm.draft.busy)
        vm.save(); vm.changePrice("1"); vm.selectFuel(FuelProduct.CNG); vm.close(); runCurrent()
        assertEquals("5,99", vm.draft.price)
        assertEquals(FuelProduct.GASOLINE_REGULAR, vm.draft.fuel)

        answer.complete(RadarSave.FAILED); advanceUntilIdle()
        assertEquals(RadarProblem.NOT_SAVED, vm.draft.problem)
        assertFalse(vm.draft.busy)
        coVerify(exactly = 1) { radars.save(any(), any()) }
        vm.changePrice("5,89")
        assertNull(vm.draft.problem, "the next change clears the message")
    }

    @Test
    fun `a server that refuses the save leads to Premium`() = runTest(dispatcher) {
        coEvery { radars.save(any(), any()) } returns RadarSave.NOT_PERMITTED
        val vm = viewModel()
        vm.refresh(); vm.create(); advanceUntilIdle()
        vm.changePrice("5,99")
        vm.save(); advanceUntilIdle()
        assertEquals(false, vm.state.value.premium)
        assertEquals("5,99", vm.draft.price)
        assertFalse(vm.draft.busy)
    }

    @Test
    fun `the draft waits for the purchase and then can be saved`() = runTest(dispatcher) {
        account.permits = false
        val vm = viewModel()
        vm.refresh(); vm.create(); advanceUntilIdle()
        vm.changePrice("5,99")
        account.permits = true
        vm.refresh(); advanceUntilIdle()
        assertEquals(true, vm.state.value.premium)
        assertEquals("5,99", vm.draft.price)
        vm.save(); advanceUntilIdle()
        assertEquals(1, vm.state.value.radars.size)
    }

    @Test
    fun `a guest keeps the draft after signing in and another account never sees it`() = runTest(dispatcher) {
        account.owner = null
        val vm = viewModel()
        vm.refresh(); vm.create(); advanceUntilIdle()
        vm.changePrice("5,99")
        account.owner = ana
        vm.refresh(); advanceUntilIdle()
        assertEquals("5,99", vm.draft.price)

        stored = listOf(saved)
        vm.refresh(); advanceUntilIdle()
        vm.edit(saved); advanceUntilIdle()
        account.owner = bia
        stored = emptyList()
        vm.refresh(); advanceUntilIdle()
        assertNull(vm.state.value.draft)
        assertTrue(vm.state.value.radars.isEmpty())
    }

    @Test
    fun `the plan is not asked while there is no radar and no draft`() = runTest(dispatcher) {
        val vm = viewModel()
        vm.refresh(); advanceUntilIdle()
        assertEquals(0, account.checks)
        vm.create(); advanceUntilIdle()
        assertEquals(1, account.checks)
    }
}
