package com.anpfuel.data.remote.coins

import com.anpfuel.data.remote.AnonymousProofRefused
import com.anpfuel.data.remote.PhotoOperationRefused
import com.anpfuel.data.remote.premium.StoreOwnerChanged
import com.anpfuel.data.remote.premium.StoreSignInRequired
import com.anpfuel.domain.coins.CoinsFailure
import com.anpfuel.domain.coins.CoinsResult
import com.anpfuel.domain.repository.ContributionRateLimited
import java.io.IOException
import java.util.concurrent.TimeUnit
import kotlin.coroutines.resumeWithException
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.suspendCancellableCoroutine
import okhttp3.Call
import okhttp3.Callback
import okhttp3.HttpUrl.Companion.toHttpUrl
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import okhttp3.Response
import org.json.JSONObject

/** The server answered with a refusal that has a name in the app. It never carries the request. */
internal class CoinsRefused(val failure: CoinsFailure) : IOException("coins.refused")

/** Stable codes of docs/product/community/coins.md, "HTTP API". */
internal object CoinsFailures {
    private val BY_CODE = mapOf(
        "coins.off" to CoinsFailure.OFF,
        "coins.auth-required" to CoinsFailure.SESSION_REQUIRED,
        "coins.device-in-use" to CoinsFailure.DEVICE_IN_USE,
        "coins.terms-outdated" to CoinsFailure.TERMS_OUTDATED,
        "coins.not-joined" to CoinsFailure.NOT_JOINED,
        "coins.first-exchange" to CoinsFailure.FIRST_EXCHANGE,
        "coins.insufficient" to CoinsFailure.INSUFFICIENT_BALANCE,
        "coins.premium-active" to CoinsFailure.PREMIUM_ACTIVE,
        "coins.premium-bank-full" to CoinsFailure.PREMIUM_BANK_FULL,
        "coins.suspended" to CoinsFailure.SUSPENDED,
    )

    /**
     * A server older than the program has no such route: 404, or 405 where it
     * knows the path for another method. Every other answer without a name,
     * such as `coins.quota` or a code of a newer server, decides nothing.
     */
    fun of(status: Int, code: String?): CoinsFailure = BY_CODE[code] ?: when (status) {
        401 -> CoinsFailure.SESSION_REQUIRED
        404, 405 -> CoinsFailure.OFF
        else -> CoinsFailure.UNAVAILABLE
    }

    fun of(error: Exception): CoinsFailure = when (error) {
        is CoinsRefused -> error.failure
        is PhotoOperationRefused -> of(error.status, error.code)
        // The identity routes are older than the program: their refusals say nothing about it.
        is AnonymousProofRefused ->
            if (error.code?.startsWith("account.session-") == true) CoinsFailure.SESSION_REQUIRED else CoinsFailure.UNAVAILABLE
        is StoreSignInRequired, is StoreOwnerChanged -> CoinsFailure.SESSION_REQUIRED
        is ContributionRateLimited -> CoinsFailure.UNAVAILABLE
        is IOException -> when {
            error.message == IDENTITY_CHANGED -> CoinsFailure.SESSION_REQUIRED
            // Any other failure made by the app is a plain IOException; the network throws its own kinds.
            error.javaClass != IOException::class.java || error.message?.startsWith(CONNECTION_LOST) == true -> CoinsFailure.OFFLINE
            else -> CoinsFailure.UNAVAILABLE
        }
        else -> CoinsFailure.UNAVAILABLE
    }

    private const val IDENTITY_CHANGED = "photo.identity-changed"
    private const val CONNECTION_LOST = "unexpected end of stream"
}

/** Every expected failure becomes a value; only cancellation is thrown. */
internal suspend fun <T> coinsResult(call: suspend () -> T): CoinsResult<T> = try {
    CoinsResult.Ok(call())
} catch (cancelled: CancellationException) {
    throw cancelled
} catch (error: Exception) {
    CoinsResult.Failed(CoinsFailures.of(error))
}

/**
 * The requests of Abastevo Coins without a device signature: no redirects, no
 * repetition of a POST, a bounded body and no cache. No error carries the address or the
 * body of a request, because they hold a position or the session proof.
 */
internal class CoinsHttp(http: OkHttpClient, baseUrl: String) {
    private val origin = baseUrl.toHttpUrl()
    private val client = http.newBuilder().followRedirects(false).followSslRedirects(false)
        .retryOnConnectionFailure(false).cache(null).callTimeout(20, TimeUnit.SECONDS).build()

    /**
     * A reading may be repeated: OkHttp notices only then that the server has
     * closed a connection that it kept open, which ours does after a minute.
     */
    private val reader = client.newBuilder().retryOnConnectionFailure(true).build()

    /** [older] are the statuses, besides 404 and 405, of a server that takes the path for something else. */
    suspend fun get(path: String, query: Map<String, String> = emptyMap(), older: Set<Int> = emptySet()): JSONObject =
        send(path, query, null, older)

    suspend fun post(path: String, body: JSONObject): JSONObject = send(path, emptyMap(), body, emptySet())

    private suspend fun send(path: String, query: Map<String, String>, body: JSONObject?, older: Set<Int>): JSONObject {
        val url = origin.newBuilder().addPathSegments(path.removePrefix("/"))
        query.forEach { (name, value) -> url.addQueryParameter(name, value) }
        val request = Request.Builder().url(url.build()).header("Accept", "application/json").header("Cache-Control", "no-store")
        if (body != null) request.post(body.toString().toByteArray(Charsets.UTF_8).toRequestBody(JSON))
        return suspendCancellableCoroutine { continuation ->
            val call = (if (body == null) reader else client).newCall(request.build())
            continuation.invokeOnCancellation { call.cancel() }
            call.enqueue(object : Callback {
                override fun onFailure(call: Call, e: IOException) = continuation.resumeWithException(e)

                override fun onResponse(call: Call, response: Response) =
                    continuation.resumeWith(runCatching { response.use { read(it, older) } })
            })
        }
    }

    private fun read(response: Response, older: Set<Int>): JSONObject {
        if (response.code != 200) {
            throw CoinsRefused(if (response.code in older) CoinsFailure.OFF else CoinsFailures.of(response.code, errorCode(response)))
        }
        return JSONObject(bounded(response) ?: throw CoinsMalformed("size"))
    }

    private fun errorCode(response: Response): String? =
        runCatching { bounded(response)?.let(::JSONObject)?.optJSONObject("error")?.opt("code") as? String }.getOrNull()

    private fun bounded(response: Response): String? {
        val source = response.body?.source() ?: return null
        return if (source.request(MAX_BODY + 1)) null else source.readUtf8()
    }

    private companion object {
        val JSON = "application/json; charset=utf-8".toMediaType()

        /** Fifty missions with long addresses stay far below it. */
        const val MAX_BODY = 128 * 1024L
    }
}
