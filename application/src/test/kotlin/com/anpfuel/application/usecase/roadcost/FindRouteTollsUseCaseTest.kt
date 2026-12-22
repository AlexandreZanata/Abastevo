package com.anpfuel.application.usecase.roadcost

import com.anpfuel.domain.roadcost.RoadCostRepository
import com.anpfuel.domain.roadcost.Toll
import com.anpfuel.domain.roadcost.TollCatalog
import com.anpfuel.domain.roadcost.TollKind
import com.anpfuel.domain.roadcost.TollPoint
import com.anpfuel.domain.routing.RoutePoint
import io.mockk.coEvery
import io.mockk.mockk
import java.time.LocalDate
import kotlinx.coroutines.test.runTest
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class FindRouteTollsUseCaseTest {
    private val repository = mockk<RoadCostRepository>()
    private val north = listOf(RoutePoint(-25.0, -49.0, ""), RoutePoint(-24.8, -49.0, ""))

    @Test
    fun `one-way tolls stay on their own leg`() = runTest {
        coEvery { repository.tolls() } returns catalog(toll("up", 0), toll("down", 180), toll("both", null))

        val tolls = FindRouteTollsUseCase(repository)(north)

        assertEquals(setOf("up", "both"), tolls.outbound.map { it.id }.toSet())
        assertEquals(setOf("down", "both"), tolls.returning.map { it.id }.toSet())
        assertEquals(LocalDate.parse("2026-12-21"), tolls.generatedOn)
        assertTrue(tolls.catalogAvailable)
    }

    @Test
    fun `a new catalog replaces the index`() = runTest {
        coEvery { repository.tolls() } returnsMany listOf(catalog(toll("old", 0)), catalog(toll("new", 0)))
        val find = FindRouteTollsUseCase(repository)

        assertEquals(listOf("old"), find(north).outbound.map { it.id })
        assertEquals(listOf("new"), find(north).outbound.map { it.id })
    }

    @Test
    fun `an empty catalog is not a route without tolls`() = runTest {
        coEvery { repository.tolls() } returns TollCatalog(null, null, emptyList())

        assertFalse(FindRouteTollsUseCase(repository)(north).catalogAvailable)
    }

    private fun catalog(vararg tolls: Toll) = TollCatalog(LocalDate.parse("2026-12-21"), "OSM", tolls.toList())

    private fun toll(id: String, bearing: Int?) =
        Toll(id, id, TollKind.PLAZA, -24.9, -49.0, listOf(TollPoint(-24.9, -49.0, bearing)))
}
