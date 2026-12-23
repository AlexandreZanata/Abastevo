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
import org.junit.jupiter.api.Assertions.assertNotNull
import org.junit.jupiter.api.Assertions.assertNull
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
        vm.open(phone.city)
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
        vm.open(phone.city)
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
        vm.open(phone.city)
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

    @Test fun `without the monthly read the dialog is today's one`() = runTest(main) {
        phone.server.failure = CoinsFailure.OFF
        vm.open(phone.city)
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
