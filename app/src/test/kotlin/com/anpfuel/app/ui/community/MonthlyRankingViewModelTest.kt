package com.anpfuel.app.ui.community

import com.anpfuel.app.ui.coins.CoinsFixture
import com.anpfuel.application.usecase.community.CommunityDrivers
import com.anpfuel.domain.coins.CoinsFailure
import com.anpfuel.domain.community.DriverArea
import com.anpfuel.domain.community.DriverDirectory
import com.anpfuel.domain.community.DriverProfile
import io.mockk.coEvery
import io.mockk.coVerify
import io.mockk.mockk
import java.io.IOException
import java.time.YearMonth
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.test.setMain
import org.junit.jupiter.api.AfterEach
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNotNull
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.BeforeEach
import org.junit.jupiter.api.Test

/** The dialog of the drivers with the monthly ranking of the coins program (docs/product/community/coins.md). */
@OptIn(ExperimentalCoroutinesApi::class)
class MonthlyRankingViewModelTest {
    private val main = StandardTestDispatcher()
    private val phone = CoinsFixture()
    private val person = DriverProfile("abcd-efgh-jkmn", 8, false)
    private val directory = mockk<DriverDirectory>()
    private val vm = CommunityDriversViewModel(CommunityDrivers(directory), mockk(), phone.missions)

    @BeforeEach fun setup() {
        Dispatchers.setMain(main)
        coEvery { directory.ranking(any()) } returns listOf(person)
        coEvery { directory.profile(any()) } answers { firstArg() }
    }

    @AfterEach fun reset() = Dispatchers.resetMain()

    @Test fun `the month replaces the total ranking in every area`() = runTest(main) {
        vm.open(phone.city, month = true)
        advanceUntilIdle()
        DriverArea.entries.forEach { area ->
            vm.ranking(area)
            advanceUntilIdle()
            val state = vm.state.value
            assertEquals(YearMonth.of(2026, 12), state.month)
            assertEquals(area, state.area)
            assertEquals(3, state.board?.podium?.size)
            assertNull(state.issue)
        }
        coVerify(exactly = 0) { directory.ranking(any()) }
    }

    @Test fun `the own place comes from the standing, also signed out`() = runTest(main) {
        vm.open(phone.city, month = true)
        advanceUntilIdle()
        assertEquals(1, vm.state.value.board?.let { board -> (board.podium + board.rows).count { it.own } })
        phone.accountId = null
        vm.ranking(DriverArea.CITY)
        advanceUntilIdle()
        val board = checkNotNull(vm.state.value.board)
        assertEquals(0, (board.podium + board.rows).count { it.own })
        assertNull(board.ownBelow)
    }

    @Test fun `a profile opens from the month and comes back to it`() = runTest(main) {
        vm.open(phone.city, month = true)
        advanceUntilIdle()
        val first = checkNotNull(vm.state.value.board).podium.first().entry.driver
        vm.profile(first)
        advanceUntilIdle()
        assertEquals(first, vm.state.value.profile)
        vm.ranking(DriverArea.STATE)
        advanceUntilIdle()
        assertNotNull(vm.state.value.board)
        assertEquals(DriverPage.RANKING, vm.state.value.page)
    }

    /** The month and the guardian of a station do not say how many prices a driver sent, only the profile does. */
    @Test fun `the number of contributions comes only from the profile`() = runTest(main) {
        coEvery { directory.profile(any()) } answers { firstArg<DriverProfile>().copy(contributions = 240) }
        vm.open(phone.city, month = true)
        advanceUntilIdle()
        val first = checkNotNull(vm.state.value.board).podium.first().entry.driver
        vm.profile(first)
        assertNull(vm.state.value.profile, "nothing to show while it is read")
        advanceUntilIdle()
        assertEquals(240, vm.state.value.profile?.contributions)
        coEvery { directory.profile(any()) } throws IOException()
        vm.profile(first)
        advanceUntilIdle()
        assertNull(vm.state.value.profile)
        assertEquals(DriverIssue.NETWORK, vm.state.value.issue)
    }

    /** B-BR-COIN-24: the row of the station page opens one profile. */
    @Test fun `the guardian of a station opens as one profile and Back closes it`() = runTest(main) {
        val guardian = person.copy(contributions = 3)
        coEvery { directory.profile(guardian) } returns person.copy(contributions = 240)
        vm.openDriver(guardian)
        advanceUntilIdle()
        assertEquals(DriverPage.PROFILE, vm.state.value.page)
        assertEquals(240, vm.state.value.profile?.contributions)
        vm.openDriver(guardian)
        advanceUntilIdle()
        coVerify(exactly = 1) { directory.profile(any()) }
        assertFalse(vm.back())
        assertEquals(DriversState(), vm.state.value)
        coVerify(exactly = 0) { directory.ranking(any()) }
        // The dialog of Comunidade still goes back to its list.
        vm.open(phone.city, month = true)
        advanceUntilIdle()
        vm.profile(guardian)
        advanceUntilIdle()
        assertTrue(vm.back())
    }

    /** B-BR-COIN-19: the server gives the month also while the program is off. */
    @Test fun `while the program is off the ranking is the one of before`() = runTest(main) {
        vm.open(phone.city)
        assertNull(vm.state.value.month)
        advanceUntilIdle()
        assertNull(vm.state.value.month)
        assertNull(vm.state.value.board)
        assertEquals(listOf(person), vm.state.value.rows)
        // Switched on while the tab was open, the next opening shows the month.
        vm.open(phone.city, month = true)
        advanceUntilIdle()
        assertNotNull(vm.state.value.board)
    }

    @Test fun `without the monthly read the dialog is today's one`() = runTest(main) {
        phone.server.failure = CoinsFailure.OFF
        vm.open(phone.city, month = true)
        advanceUntilIdle()
        assertNull(vm.state.value.month)
        assertNull(vm.state.value.board)
        assertEquals(listOf(person), vm.state.value.rows)
    }

    @Test fun `initials need a public name`() {
        assertEquals("AL", initialsOf(person.copy(publicName = "Ana L.")))
        assertEquals("M", initialsOf(person.copy(publicName = "maria")))
        assertNull(initialsOf(person))
        assertNull(initialsOf(person.copy(publicName = "...")))
    }
}
