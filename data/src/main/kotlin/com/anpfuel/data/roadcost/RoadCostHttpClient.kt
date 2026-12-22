package com.anpfuel.data.roadcost

import com.anpfuel.domain.roadcost.NoRoadRoute
import com.anpfuel.domain.roadcost.RoadCostUnavailable
import java.io.IOException
import java.util.concurrent.TimeUnit
import kotlin.coroutines.resume
import kotlin.coroutines.resumeWithException
import kotlinx.coroutines.suspendCancellableCoroutine
import okhttp3.Call
import okhttp3.Callback
import okhttp3.HttpUrl.Companion.toHttpUrl
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.Response

/** Anonymous, bounded and origin-fixed reads of the public road cost catalogs. */
internal class RoadCostHttpClient(http: OkHttpClient, baseUrl: String) {

    /** A null [body] means the copy named by the sent ETag is still current. */
    data class Answer(val body: String?, val etag: String?)

    private val origin = baseUrl.toHttpUrl()
    private val client = http.newBuilder()
        .followRedirects(false)
        .followSslRedirects(false)
        .retryOnConnectionFailure(false)
        .callTimeout(CALL_TIMEOUT_SECONDS, TimeUnit.SECONDS)
        .build()

    suspend fun get(route: String, query: Map<String, String> = emptyMap(), etag: String? = null): Answer {
        val url = origin.newBuilder().addPathSegments("v1/road-costs/$route")
            .apply { query.forEach(::addQueryParameter) }
            .build()
        val request = Request.Builder().url(url).header("Accept", "application/json")
            .apply { etag?.let { header("If-None-Match", it) } }
            .build()
        return suspendCancellableCoroutine { continuation ->
            val call = client.newCall(request)
            continuation.invokeOnCancellation { call.cancel() }
            call.enqueue(object : Callback {
                override fun onFailure(call: Call, e: IOException) {
                    if (continuation.isActive) continuation.resumeWithException(RoadCostUnavailable())
                }

                override fun onResponse(call: Call, response: Response) {
                    val result = runCatching { response.use { read(it, etag) } }
                    if (!continuation.isActive) return
                    result.fold(continuation::resume) { failure ->
                        continuation.resumeWithException(if (failure is NoRoadRoute) failure else RoadCostUnavailable())
                    }
                }
            })
        }
    }

    private fun read(response: Response, sentEtag: String?): Answer {
        if (response.code == NOT_MODIFIED && sentEtag != null) return Answer(null, sentEtag)
        val source = response.body?.source() ?: throw RoadCostUnavailable()
        if (source.request(MAX_BODY_BYTES + 1)) throw RoadCostUnavailable()
        val body = source.readUtf8()
        if (response.code == NOT_FOUND && NO_ROUTE_CODES.any { it in body }) throw NoRoadRoute()
        if (!response.isSuccessful) throw RoadCostUnavailable()
        val etag = response.header("ETag")?.takeIf { it.length <= MAX_ETAG_CHARS }
        return Answer(body, etag)
    }

    private companion object {
        const val CALL_TIMEOUT_SECONDS = 30L
        const val MAX_BODY_BYTES = 4L * 1024 * 1024
        const val MAX_ETAG_CHARS = 256
        const val NOT_MODIFIED = 304
        const val NOT_FOUND = 404

        /** The second one answers for a city without any road in the graph. */
        val NO_ROUTE_CODES = listOf("road-costs.no-route", "road-costs.unknown-municipality")
    }
}
