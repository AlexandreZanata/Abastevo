package com.anpfuel.app.ui.occurrence

import com.anpfuel.domain.occurrence.*
import com.anpfuel.domain.repository.OccurrenceGateway
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.*
import org.junit.jupiter.api.AfterEach
import org.junit.jupiter.api.Assertions.*
import org.junit.jupiter.api.BeforeEach
import org.junit.jupiter.api.Test

@OptIn(ExperimentalCoroutinesApi::class)
class OccurrenceExplorerViewModelTest {
    private val dispatcher = StandardTestDispatcher()

    @BeforeEach
    fun before() {
        Dispatchers.setMain(dispatcher)
    }

    @AfterEach
    fun after() {
        Dispatchers.resetMain()
    }

    private val record = OccurrenceRecord("eeeeeeee-6666-4666-8666-000000000002", "enforcement-source:abc",
        "company-shaped", "DF", "BRASILIA", "Revenda", "2026-10-04", "document_day",
        "712508", "Inspection", "Resultado", "synthetic.xlsx#row:2")
    private val lease = OccurrenceLease(null, true, false)
    private fun gateway(
        items: List<OccurrenceRecord> = listOf(record),
        next: String? = null,
        stale: Boolean = false,
        fail: Boolean = false,
    ) = object : OccurrenceGateway {
        override suspend fun records(uf: String?, municipality: String?, segment: String?, subjectKind: String?, fromDay: String?, toDay: String?, limit: Int, cursor: String?, revisionId: String?): OccurrencePage<OccurrenceRecord> {
            if (fail) throw java.io.IOException("down")
            return OccurrencePage(items, next, lease, stale)
        }
        override suspend fun recordCoverage(revisionId: String?): Pair<RecordCoverage, OccurrenceLease> =
            RecordCoverage(items.size.toLong(), 1, "2026-10-04", "2026-10-04", "document_day") to lease
        override suspend fun stations(state: String?, segment: String?, fromDay: String?, toDay: String?, limit: Int, cursor: String?, revisionId: String?): OccurrencePage<OccurrenceStation> =
            OccurrencePage(emptyList(), null, lease)
        override suspend fun stationCoverage(revisionId: String?): Pair<StationCoverage, OccurrenceLease> =
            StationCoverage(0, 0) to lease
        override suspend fun record(id: String, revisionId: String?): Pair<OccurrenceRecord, OccurrenceLease> =
            record to lease
    }

    @Test fun `loads first page with coverage and preserves state`() = runTest(dispatcher) {
        val viewModel = OccurrenceExplorerViewModel(fakeSavedState(), gateway())
        advanceUntilIdle()
        val state = viewModel.state.value
        assertEquals(1, state.items.size)
        assertEquals(1L, state.coverage?.observations)
        assertFalse(state.loading)
        assertFalse(state.unavailable)
    }

    @Test fun `filter change resets list and reloads`() = runTest(dispatcher) {
        val viewModel = OccurrenceExplorerViewModel(fakeSavedState(), gateway())
        advanceUntilIdle()
        viewModel.selectFilter(OccurrenceFilter(uf = "SP", segment = "Revenda de GLP", subjectKind = "company-shaped"))
        advanceUntilIdle()
        assertEquals("SP", viewModel.state.value.filter.uf)
        assertEquals("Revenda de GLP", viewModel.state.value.filter.segment)
        assertEquals(1, viewModel.state.value.items.size)
        viewModel.clearFilters()
        advanceUntilIdle()
        assertTrue(viewModel.state.value.filter.isEmpty())
    }

    @Test fun `repeated refresh does not restart an active equivalent read`() = runTest(dispatcher) {
        val gate = kotlinx.coroutines.CompletableDeferred<Unit>()
        var calls = 0
        val slow = object : OccurrenceGateway by gateway() {
            override suspend fun records(uf: String?, municipality: String?, segment: String?, subjectKind: String?, fromDay: String?, toDay: String?, limit: Int, cursor: String?, revisionId: String?): OccurrencePage<OccurrenceRecord> {
                calls++
                gate.await()
                return OccurrencePage(listOf(record), null, lease, false)
            }
        }
        val viewModel = OccurrenceExplorerViewModel(fakeSavedState(), slow)
        runCurrent()
        viewModel.refresh()
        runCurrent()
        viewModel.refresh()
        runCurrent()
        assertEquals(1, calls)
        gate.complete(Unit)
        advanceUntilIdle()
        assertEquals(1, viewModel.state.value.items.size)
    }

    @Test fun `manual refresh keeps the loaded window and commits only a coherent revision`() = runTest(dispatcher) {
        var generation = 1
        var failTail = false
        val reads = mutableListOf<String?>()
        val api = object : OccurrenceGateway by gateway() {
            override suspend fun records(uf: String?, municipality: String?, segment: String?, subjectKind: String?, fromDay: String?, toDay: String?, limit: Int, cursor: String?, revisionId: String?): OccurrencePage<OccurrenceRecord> {
                reads += cursor
                val version = "eeeeeeee-6666-4666-8666-00000000001$generation"
                if (cursor != null) {
                    assertEquals("page-$generation", cursor)
                    assertEquals(version, revisionId)
                    if (failTail) throw java.io.IOException("synthetic timeout")
                }
                val snapshot = lease.copy(revision = SourceRevision("enforcement", "enforcement-v1", "enforcement-source-v1", version))
                val row = record.copy(id = if (cursor == null) record.id else "eeeeeeee-6666-4666-8666-000000000003", result = "batch-$generation")
                return OccurrencePage(listOf(row), if (cursor == null) "page-$generation" else null, snapshot)
            }
        }
        val vm = OccurrenceExplorerViewModel(fakeSavedState(), api)
        advanceUntilIdle()
        vm.nextPage()
        advanceUntilIdle()
        assertEquals(2, vm.state.value.items.size)
        generation = 2
        failTail = true
        vm.refresh()
        assertEquals(2, vm.state.value.items.size)
        advanceUntilIdle()
        assertEquals(listOf("batch-1", "batch-1"), vm.state.value.items.map { it.result })
        assertTrue(vm.state.value.stale)
        failTail = false
        vm.refresh()
        advanceUntilIdle()
        assertEquals(listOf("batch-2", "batch-2"), vm.state.value.items.map { it.result })
        assertEquals(listOf(null, "page-1", null, "page-2", null, "page-2"), reads)
        assertFalse(vm.state.value.stale)
    }

    @Test fun `timeline separates company and source-global records`() = runTest(dispatcher) {
        val company = record
        val global = record.copy(id = "eeeeeeee-6666-4666-8666-000000000003", subjectKind = "personal-shaped", documentDay = "2019-01-02")
        val sections = timelineSections(listOf(global, company))
        assertEquals(2, sections.size)
        assertTrue(sections[0].companyKind)
        assertEquals(listOf(company.id), sections[0].items.map { it.id })
        assertEquals(listOf(global.id), sections[1].items.map { it.id })
    }

    @Test fun `failure with empty list marks unavailable without crashing`() = runTest(dispatcher) {
        val viewModel = OccurrenceExplorerViewModel(fakeSavedState(), gateway(fail = true))
        advanceUntilIdle()
        assertTrue(viewModel.state.value.unavailable)
        assertTrue(viewModel.state.value.items.isEmpty())
    }

    @Test fun `stale gateway surfaces stale flag`() = runTest(dispatcher) {
        val viewModel = OccurrenceExplorerViewModel(fakeSavedState(), gateway(stale = true))
        advanceUntilIdle()
        assertTrue(viewModel.state.value.stale)
    }

    @Test fun `coverage and continuation use the page revision and filter survives recreation`() = runTest(dispatcher) {
        val revision = "eeeeeeee-6666-4666-8666-000000000010"
        val scopedLease = lease.copy(revision = SourceRevision("enforcement", "enforcement-v1", "enforcement-source-v1", revision))
        val saved = fakeSavedState()
        val calls = mutableListOf<Pair<String?, String?>>()
        val base = gateway(next = "next")
        val api = object : OccurrenceGateway by base {
            override suspend fun records(uf: String?, municipality: String?, segment: String?, subjectKind: String?, fromDay: String?, toDay: String?, limit: Int, cursor: String?, revisionId: String?): OccurrencePage<OccurrenceRecord> {
                calls.add(cursor to revisionId)
                return OccurrencePage(listOf(record), if (cursor == null) "next" else null, scopedLease)
            }
            override suspend fun recordCoverage(revisionId: String?): Pair<RecordCoverage, OccurrenceLease> {
                assertEquals(revision, revisionId, "coverage must describe the displayed revision")
                return RecordCoverage(1, 1, null, null, "document_day") to scopedLease
            }
        }
        val vm = OccurrenceExplorerViewModel(saved, api)
        advanceUntilIdle()
        assertNotNull(vm.state.value.coverage)
        vm.nextPage(); advanceUntilIdle()
        assertEquals("next" to revision, calls.last())
        vm.selectFilter(OccurrenceFilter(uf = "SP")); advanceUntilIdle()
        assertEquals("SP", saved.get<String>("uf"))
    }

    @Test fun `overlapping pages never publish duplicate keys or discard a loaded window`() = runTest(dispatcher) {
        val version = "eeeeeeee-6666-4666-8666-000000000010"
        val snapshot = lease.copy(revision = SourceRevision("enforcement", "enforcement-v1", "enforcement-source-v1", version))
        var overlap = true
        val second = record.copy(id = "eeeeeeee-6666-4666-8666-000000000003")
        val api = object : OccurrenceGateway by gateway() {
            override suspend fun records(uf: String?, municipality: String?, segment: String?, subjectKind: String?, fromDay: String?, toDay: String?, limit: Int, cursor: String?, revisionId: String?): OccurrencePage<OccurrenceRecord> {
                val row = if (cursor == null || overlap) record else second
                return OccurrencePage(listOf(row), if (cursor == null) "next" else null, snapshot)
            }
        }
        val vm = OccurrenceExplorerViewModel(fakeSavedState(), api)
        advanceUntilIdle()
        vm.nextPage()
        advanceUntilIdle()
        assertEquals(listOf(record.id), vm.state.value.items.map { it.id })
        assertEquals("next", vm.state.value.cursor)
        assertTrue(vm.state.value.stale)
        overlap = false
        vm.nextPage()
        advanceUntilIdle()
        assertEquals(listOf(record.id, second.id), vm.state.value.items.map { it.id })
        overlap = true
        vm.refresh()
        advanceUntilIdle()
        assertEquals(listOf(record.id, second.id), vm.state.value.items.map { it.id })
        assertTrue(vm.state.value.stale)
    }

    @Test fun `unavailable source is not an empty successful search`() = runTest(dispatcher) {
        val base = gateway()
        val api = object : OccurrenceGateway by base {
            override suspend fun records(uf: String?, municipality: String?, segment: String?, subjectKind: String?, fromDay: String?, toDay: String?, limit: Int, cursor: String?, revisionId: String?) =
                OccurrencePage<OccurrenceRecord>(emptyList(), null, lease.copy(available = false))
        }
        val vm = OccurrenceExplorerViewModel(fakeSavedState(), api)
        advanceUntilIdle()
        assertTrue(vm.state.value.unavailable)
    }

    private fun fakeSavedState(): androidx.lifecycle.SavedStateHandle = androidx.lifecycle.SavedStateHandle()
}
