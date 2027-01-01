package com.anpfuel.app.ui.occurrence

import androidx.lifecycle.SavedStateHandle
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.anpfuel.domain.occurrence.OccurrenceLease
import com.anpfuel.domain.occurrence.OccurrenceRecord
import com.anpfuel.domain.occurrence.RecordCoverage
import com.anpfuel.domain.repository.OccurrenceGateway
import dagger.hilt.android.lifecycle.HiltViewModel
import javax.inject.Inject
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Job
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

data class OccurrenceFilter(
    val uf: String? = null,
    val segment: String? = null,
    val subjectKind: String? = null,
    val fromDay: String? = null,
    val toDay: String? = null,
) {
    fun isEmpty(): Boolean =
        uf == null && segment == null && subjectKind == null && fromDay == null && toDay == null
}

/** Timeline section: company-kind records (potentially company-linked,
 * verified separately) versus source-global records (never linked).
 * Items are date-descending within the loaded window; a windowed view,
 * never a global sort claim. */
data class TimelineSection(
    val companyKind: Boolean,
    val items: List<OccurrenceRecord>,
)

fun timelineSections(items: List<OccurrenceRecord>): List<TimelineSection> {
    val company = items.filter { it.subjectKind == "company-shaped" }.sortedByDescending { it.documentDay }
    val global = items.filter { it.subjectKind != "company-shaped" }.sortedByDescending { it.documentDay }
    return buildList {
        if (company.isNotEmpty()) add(TimelineSection(true, company))
        if (global.isNotEmpty()) add(TimelineSection(false, global))
    }
}

data class OccurrenceUiState(
    val filter: OccurrenceFilter = OccurrenceFilter(),
    val items: List<OccurrenceRecord> = emptyList(),
    val cursor: String? = null,
    val loading: Boolean = false,
    val loadingMore: Boolean = false,
    val unavailable: Boolean = false,
    val stale: Boolean = false,
    val coverage: RecordCoverage? = null,
    val lease: OccurrenceLease? = null,
)

@HiltViewModel
class OccurrenceExplorerViewModel @Inject constructor(
    private val savedStateHandle: SavedStateHandle,
    private val gateway: OccurrenceGateway,
) : ViewModel() {
    private val enabled = com.anpfuel.app.BuildConfig.OCCURRENCE_UI_ENABLED
    private val mutable = MutableStateFlow(OccurrenceUiState(
        filter = OccurrenceFilter(
            uf = savedStateHandle["uf"],
            segment = savedStateHandle["segment"],
            subjectKind = savedStateHandle["subjectKind"],
            fromDay = savedStateHandle["fromDay"],
            toDay = savedStateHandle["toDay"],
        ),
        unavailable = !enabled,
    ))
    val state = mutable.asStateFlow()
    private var generation = 0L
    private var readJob: Job? = null
    private var loadedPages = 0

    init { if (enabled) refresh() }

    /**
     * MEX-32/EE-26: repeated refresh triggers while one equivalent first
     * page is active do not restart it. A filter/scope change still owns
     * cancellation because it is a different query.
     */
    fun refresh() {
        if (!enabled) return
        if (readJob?.isActive == true) return
        load(first = true)
    }

    fun selectFilter(filter: OccurrenceFilter) {
        if (!enabled) return
        savedStateHandle["uf"] = filter.uf
        savedStateHandle["segment"] = filter.segment
        savedStateHandle["subjectKind"] = filter.subjectKind
        savedStateHandle["fromDay"] = filter.fromDay
        savedStateHandle["toDay"] = filter.toDay
        loadedPages = 0
        mutable.value = OccurrenceUiState(filter = filter)
        load(first = true)
    }

    fun clearFilters() {
        selectFilter(OccurrenceFilter())
    }

    fun nextPage() {
        if (!enabled) return
        val current = mutable.value
        if (current.loading || current.loadingMore || current.cursor == null) return
        load(first = false)
    }

    private fun load(first: Boolean) {
        readJob?.cancel()
        val myGeneration = ++generation
        readJob = viewModelScope.launch {
            mutable.update { if (first) it.copy(loading = true, loadingMore = false, unavailable = false) else it.copy(loadingMore = true, unavailable = false) }
            try {
                val before = mutable.value
                val filter = before.filter
                val revision = if (first) null else before.lease?.revision?.revisionId
                val page = gateway.records(
                    uf = filter.uf, segment = filter.segment, subjectKind = filter.subjectKind,
                    fromDay = filter.fromDay, toDay = filter.toDay,
                    limit = 20, cursor = if (first) null else before.cursor, revisionId = revision)
                if (myGeneration != generation) return@launch
                if (revision != null && page.lease.revision?.revisionId != revision) throw java.io.IOException("occurrence revision changed")
                // Rebuild the window from its first page. Cursors belong to a
                // single revision, and no partial replacement reaches the screen.
                if (!page.lease.available && before.items.isNotEmpty()) throw java.io.IOException("source unavailable")
                val rows = if (first) page.items.toMutableList() else (before.items + page.items).toMutableList()
                var cursor = page.nextCursor
                var pages = if (first) 1 else loadedPages + 1
                var stale = page.stale || page.lease.stale || (!first && before.stale)
                val visited = mutableSetOf<String>()
                while (first && pages < loadedPages && cursor != null) {
                    val version = page.lease.revision?.revisionId ?: throw java.io.IOException("missing revision")
                    if (!visited.add(cursor)) throw java.io.IOException("repeated cursor")
                    val tail = gateway.records(
                        uf = filter.uf, segment = filter.segment, subjectKind = filter.subjectKind,
                        fromDay = filter.fromDay, toDay = filter.toDay,
                        limit = 20, cursor = cursor, revisionId = version,
                    )
                    if (myGeneration != generation) return@launch
                    if (!tail.lease.available || tail.lease.revision != page.lease.revision || tail.nextCursor in visited) {
                        throw java.io.IOException("inconsistent occurrence window")
                    }
                    rows.addAll(tail.items)
                    stale = stale || tail.stale || tail.lease.stale
                    cursor = tail.nextCursor
                    pages++
                }
                // Individual pages can be valid while their windows overlap. Compose and
                // the timeline both require one stable key per official record.
                val ids = HashSet<String>(rows.size)
                if (rows.any { !ids.add(it.id) }) throw java.io.IOException("overlapping occurrence pages")
                val (coverage, coverageLease) = try {
                    if (first) gateway.recordCoverage(page.lease.revision?.revisionId)
                    else before.coverage to before.lease
                } catch (e: CancellationException) { throw e }
                catch (_: Exception) { null to null }
                val matchingCoverage = coverageLease?.revision == page.lease.revision
                if (myGeneration != generation) return@launch
                loadedPages = pages
                mutable.update {
                    it.copy(
                        items = rows,
                        cursor = cursor, loading = false, loadingMore = false,
                        stale = stale,
                        coverage = if (matchingCoverage) coverage else null,
                        lease = page.lease,
                        unavailable = !page.lease.available,
                    )
                }
            } catch (e: CancellationException) { throw e }
            catch (_: Exception) {
                if (myGeneration != generation) return@launch
                mutable.update { it.copy(loading = false, loadingMore = false, unavailable = it.items.isEmpty(), stale = it.items.isNotEmpty()) }
            }
        }
    }
}
