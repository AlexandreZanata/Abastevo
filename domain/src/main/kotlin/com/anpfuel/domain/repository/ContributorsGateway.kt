package com.anpfuel.domain.repository

import com.anpfuel.domain.contributor.ContributorPage
import com.anpfuel.domain.contributor.GitHubContributorsStats

/** CTB-10 public contributors read with opaque cursor paging. */
interface ContributorsGateway {
    suspend fun page(cursor: String?): ContributorPage
}

/** Public repository commit statistics sourced from GitHub via the backend. */
interface GitHubContributorStatsGateway {
    suspend fun stats(): GitHubContributorsStats
}
