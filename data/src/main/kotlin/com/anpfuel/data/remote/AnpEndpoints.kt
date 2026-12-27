package com.anpfuel.data.remote

import okhttp3.HttpUrl.Companion.toHttpUrlOrNull

/**
 * ANP public endpoints (UC-001 discovery).
 * See `docs/architecture/data-sources.md`. The values are pinned by the shared
 * source contract `contracts/testdata/anp-source/source-v1.json`
 * (`AnpSourceContractTest`). ANP had the survey in `arquivos-precos/` for two
 * days in December 2026 and went back to `precos/`; that second root is asked
 * only while the first page is gone (B-BR-APP-SURVEY-06).
 *
 * SEC06-A approved origins: only the gov.br ANP hierarchy may supply
 * listing/download bytes — HTTPS, exact host, path under the listing
 * or arquivos hierarchy. Anything else (foreign hosts, private IPs,
 * plaintext, userinfo, off-hierarchy paths) refuses before any fetch,
 * and the downloader re-checks the FINAL URL after redirects for the
 * same policy, so a listing compromise cannot bounce the client
 * elsewhere. Malformed URLs refuse closed.
 */
object AnpEndpoints {

    private const val ROOT = "/anp/pt-br/assuntos/precos-e-defesa-da-concorrencia/precos/"
    private const val SECOND_ROOT = "/anp/pt-br/assuntos/precos-e-defesa-da-concorrencia/arquivos-precos/"
    private const val LISTING_PAGE = "levantamento-de-precos-de-combustiveis-ultimas-semanas-pesquisadas"

    const val LISTING_PAGE_URL = "https://www.gov.br$ROOT$LISTING_PAGE"

    const val SECOND_LISTING_PAGE_URL = "https://www.gov.br$SECOND_ROOT$LISTING_PAGE"

    const val DOWNLOAD_BASE_PATH = "https://www.gov.br${ROOT}arquivos-lpc/"

    val APPROVED_HOSTS: Set<String> = setOf("www.gov.br")

    /** Path prefixes (decoded) approved for listing and download fetches. */
    val APPROVED_PATH_PREFIXES: List<String> = listOf(ROOT, SECOND_ROOT)

    fun isApprovedUrl(rawUrl: String): Boolean {
        val url = rawUrl.trim().toHttpUrlOrNull() ?: return false
        if (url.scheme != "https") return false
        if (url.username.isNotEmpty() || url.password.isNotEmpty()) return false
        if (url.host !in APPROVED_HOSTS) return false
        val path = url.encodedPath
        return APPROVED_PATH_PREFIXES.any { prefix -> path.startsWith(prefix) }
    }
}
