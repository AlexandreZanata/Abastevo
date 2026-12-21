package com.anpfuel.app.ui.contributors

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.anpfuel.application.usecase.contributor.GetContributorsUseCase
import com.anpfuel.application.usecase.contributor.GetGitHubContributorStatsUseCase
import com.anpfuel.domain.contributor.Contributor
import com.anpfuel.domain.contributor.ContributorException
import com.anpfuel.domain.contributor.GitHubContributorsStats
import dagger.hilt.android.lifecycle.HiltViewModel
import java.io.IOException
import javax.inject.Inject
import kotlinx.coroutines.async
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.launch

/** Honest public-list states; loading, empty, error-with-retry and offline. */
enum class ContributorsNotice { OFFLINE, DENIED, ERROR }

data class ContributorsUiState(
    val loading: Boolean = true,
    val items: List<Contributor> = emptyList(),
    val stats: GitHubContributorsStats? = null,
    val notice: ContributorsNotice? = null,
    val hasMore: Boolean = false,
    val loadingMore: Boolean = false,
)

/**
 * B-BR-CTB public contributors list (CTB-09/10) plus GitHub repository
 * commit statistics from `GET /v1/contributors/stats`.
 *
 * Manual cursor paging: pages accumulate, `next_cursor` drives the next
 * fetch. Late responses are fenced by generation; nothing here needs a
 * session because both endpoints are anonymous.
 */
@HiltViewModel
class ContributorsViewModel @Inject constructor(
    private val contributors: GetContributorsUseCase,
    private val githubStats: GetGitHubContributorStatsUseCase,
) : ViewModel() {
    private val state = MutableStateFlow(ContributorsUiState())
    val uiState = state.asStateFlow()
    private var generation = 0L
    private var cursor: String? = null

    fun refresh() {
        val request = ++generation
        cursor = null
        state.value = ContributorsUiState(loading = true)
        viewModelScope.launch {
            val statsDeferred = async {
                runCatching { githubStats() }.getOrNull()
            }
            val pageResult = runCatching { contributors(null) }
            val fetchedStats = statsDeferred.await()
            if (request != generation) return@launch

            pageResult.onSuccess { page ->
                state.value = ContributorsUiState(
                    loading = false,
                    items = page.items,
                    stats = fetchedStats,
                    hasMore = page.nextCursor.isNotEmpty(),
                )
                cursor = page.nextCursor.ifEmpty { null }
            }.onFailure { err ->
                state.value = ContributorsUiState(
                    loading = false,
                    stats = fetchedStats,
                    notice = if (fetchedStats == null) noticeOf(err) else null,
                )
            }
        }
    }

    fun loadMore() {
        val current = state.value
        if (current.loading || current.loadingMore || !current.hasMore || current.notice != null) return
        val request = ++generation
        state.value = current.copy(loadingMore = true)
        viewModelScope.launch {
            try {
                val page = contributors(cursor)
                if (request != generation) return@launch
                state.value = current.copy(
                    items = current.items + page.items,
                    hasMore = page.nextCursor.isNotEmpty(),
                    loadingMore = false,
                )
                cursor = page.nextCursor.ifEmpty { null }
            } catch (e: Exception) {
                if (request != generation) return@launch
                state.value = current.copy(loadingMore = false, notice = noticeOf(e))
            }
        }
    }

    private fun noticeOf(e: Throwable): ContributorsNotice = when (e) {
        is ContributorException.Offline, is IOException -> ContributorsNotice.OFFLINE
        is ContributorException.Denied -> ContributorsNotice.DENIED
        else -> ContributorsNotice.ERROR
    }
}
