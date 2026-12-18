package com.anpfuel.data.remote.premium

import com.anpfuel.domain.premium.StoreCatalog
import com.anpfuel.domain.repository.PublicStoreCatalogGateway
import java.io.IOException
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import okhttp3.HttpUrl.Companion.toHttpUrl
import okhttp3.OkHttpClient
import okhttp3.Request
import org.json.JSONException
import org.json.JSONObject

private const val CATALOG_BUDGET = 16L * 1024L + 1

/**
 * B-BR-STORE-14 anonymous catalog read (`GET /v1/premium/catalog`). No
 * session, account or binding travels; a failure only hides the prices.
 */
class PublicStoreCatalogHttpClient(
    http: OkHttpClient,
    baseUrl: String,
) : PublicStoreCatalogGateway {

    private val url = baseUrl.toHttpUrl().newBuilder().addPathSegments("v1/premium/catalog").build()
    private val client = http.newBuilder().followRedirects(false).followSslRedirects(false)
        .callTimeout(15, TimeUnit.SECONDS).build()

    override suspend fun catalogs(): List<StoreCatalog> = withContext(Dispatchers.IO) {
        val request = Request.Builder().url(url).header("Accept", "application/json").get().build()
        client.newCall(request).execute().use { response ->
            if (response.code != 200) throw IOException("premium.catalog-${response.code}")
            val source = response.body?.source() ?: throw IOException("premium.catalog-empty")
            if (source.request(CATALOG_BUDGET)) throw IOException("premium.catalog-over-budget")
            val root = try {
                JSONObject(source.readUtf8())
            } catch (e: JSONException) {
                throw IOException("premium.catalog-invalid", e)
            }
            PremiumStatusJson.catalogs(root)
        }
    }
}
