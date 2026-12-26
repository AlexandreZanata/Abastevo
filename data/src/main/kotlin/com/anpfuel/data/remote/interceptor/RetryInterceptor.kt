package com.anpfuel.data.remote.interceptor

import com.anpfuel.data.remote.parsePrivacyRetryAfter
import java.io.EOFException
import java.io.IOException
import java.io.InterruptedIOException
import java.net.ConnectException
import java.net.HttpURLConnection
import java.net.NoRouteToHostException
import java.net.ProtocolException
import java.net.SocketException
import java.net.UnknownHostException
import java.util.concurrent.TimeUnit
import kotlin.random.Random
import okhttp3.Call
import okhttp3.Interceptor
import okhttp3.Request
import okhttp3.RequestBody
import okhttp3.Response
import okio.BufferedSink

/**
 * Repeats a read that failed for a passing reason, up to [maxRetries] more times.
 *
 * Every repetition waits first: an exponential delay with a random part, so that
 * phones refused together do not come back together, plus the `Retry-After` of the
 * answer. A server that asks for more than [MAX_RETRY_AFTER_SECONDS], or a wait
 * that does not fit in the call timeout, ends the attempts. A write is never
 * repeated, not even by OkHttp when a connection it used before breaks: the
 * answer may have been lost after the server applied it.
 *
 * The wait runs on the thread of the call, which is never the main thread, and
 * stops when the call is cancelled or its thread interrupted.
 */
class RetryInterceptor(
    private val maxRetries: Int = DEFAULT_MAX_RETRIES,
    private val retryableStatuses: Set<Int> = SOURCE_STATUSES,
    private val recoverDisconnect: Boolean = false,
    private val sleep: (Long) -> Unit = Thread::sleep,
) : Interceptor {

    init {
        require(maxRetries >= 0) { "maxRetries must be non-negative" }
    }

    override fun intercept(chain: Interceptor.Chain): Response {
        val asked = chain.request()
        val repeatable = asked.repeatableRead()
        val allowed = if (repeatable) maxRetries else 0
        val request = if (repeatable) asked else asked.newBuilder()
            .method(asked.method, asked.body?.let(::SentOnce))
            .tag(SingleExchange::class.java, SingleExchange())
            .build()
        val startedNanos = System.nanoTime()
        var retry = 0
        while (true) {
            val waitMillis = try {
                val response = chain.proceed(request)
                if (retry >= allowed || response.code !in retryableStatuses) return response
                val wait = waitMillis(retry, response.header("Retry-After"))
                if (wait == null || !fits(chain.call(), startedNanos, wait)) return response
                response.close()
                wait
            } catch (offline: UnknownHostException) {
                // No name lookup means no network: waiting would only delay the stored data.
                throw offline
            } catch (error: IOException) {
                val wait = backoffMillis(retry)
                val recover = recoverDisconnect && repeatable && retry == 0 && error.disconnected()
                if ((!recover && retry >= allowed) || chain.call().isCanceled() || !fits(chain.call(), startedNanos, wait)) throw error
                wait
            }
            pause(chain.call(), waitMillis)
            retry++
        }
    }

    // Unknown proof headers fail closed. Helpdesk content links carry the capability in the path.
    private fun Request.repeatableRead(): Boolean =
        method in REPEATABLE_METHODS && body == null &&
            !url.encodedPath.startsWith("/v1/helpdesk/") &&
            headers.names().all { it.lowercase() in READ_HEADERS } &&
            headers("Accept").none { it.contains("text/event-stream", ignoreCase = true) }

    // OkHttp wraps a peer's EOF before the status line in IOException.
    private fun IOException.disconnected(): Boolean =
        this is EOFException || cause is EOFException ||
            (this is SocketException && this !is ConnectException && this !is NoRouteToHostException)

    /** Null when the server asks for a longer wait than a person at the screen can be given. */
    private fun waitMillis(retry: Int, retryAfter: String?): Long? {
        val asked = parsePrivacyRetryAfter(retryAfter, System.currentTimeMillis()) ?: 0L
        return if (asked > MAX_RETRY_AFTER_SECONDS) null else asked * 1_000L + backoffMillis(retry)
    }

    private fun backoffMillis(retry: Int): Long =
        Random.nextLong(MIN_DELAY_MILLIS, (BASE_DELAY_MILLIS shl retry.coerceAtMost(MAX_DOUBLINGS)) + 1)

    private fun fits(call: Call, startedNanos: Long, waitMillis: Long): Boolean {
        val limit = call.timeout().timeoutNanos()
        return limit == 0L || System.nanoTime() - startedNanos + TimeUnit.MILLISECONDS.toNanos(waitMillis) < limit
    }

    private fun pause(call: Call, millis: Long) {
        var left = millis
        while (left > 0 && !call.isCanceled()) {
            val step = minOf(left, CANCEL_CHECK_MILLIS)
            try {
                sleep(step)
            } catch (_: InterruptedException) {
                Thread.currentThread().interrupt()
                throw InterruptedIOException("interrupted")
            }
            left -= step
        }
        if (call.isCanceled()) throw IOException("Canceled")
    }

    companion object {
        /** The government site answers irregularly and serves static files: three more attempts. */
        const val DEFAULT_MAX_RETRIES = 3

        /** Our own API: one more attempt, so an overloaded server gets at most two requests per read. */
        const val API_MAX_RETRIES = 1

        /** `Retry-After` beyond this gives the refusal to the screen, which offers "try again". */
        const val MAX_RETRY_AFTER_SECONDS = 5L

        private const val MIN_DELAY_MILLIS = 300L
        private const val BASE_DELAY_MILLIS = 1_500L
        private const val MAX_DOUBLINGS = 2
        private const val CANCEL_CHECK_MILLIS = 50L

        private val READ_HEADERS = setOf(
            "accept", "accept-language", "cache-control", "if-none-match", "if-range", "range", "user-agent",
        )

        // OkHttp can follow a 503 with Retry-After: 0 even when connection retries
        // are disabled. Bodyless signed reads have no RequestBody.isOneShot flag.
        internal val singleExchangeGuard = Interceptor { chain ->
            val attempt = chain.request().tag(SingleExchange::class.java)
            if (attempt != null) {
                if (attempt.started) throw ProtocolException("request already sent")
                attempt.started = true
            }
            chain.proceed(chain.request())
        }

        private val REPEATABLE_METHODS = setOf("GET", "HEAD")

        private val SOURCE_STATUSES = setOf(
            HttpURLConnection.HTTP_CLIENT_TIMEOUT,
            HttpURLConnection.HTTP_UNAVAILABLE,
            429,
            502,
            504,
        )

        /**
         * Without 429: the limiter already said that this address asks for too much.
         * Without 500: the same request fails again.
         */
        val API_STATUSES = setOf(502, HttpURLConnection.HTTP_UNAVAILABLE, 504)
    }
}

/** Each call owns a new tag. Follow-ups on that call run sequentially. */
private class SingleExchange(var started: Boolean = false)

/** OkHttp cannot automatically replay a write after it starts sending the body. */
private class SentOnce(private val body: RequestBody) : RequestBody() {
    override fun contentType() = body.contentType()
    override fun contentLength() = body.contentLength()
    override fun isOneShot() = true
    override fun writeTo(sink: BufferedSink) = body.writeTo(sink)
}
