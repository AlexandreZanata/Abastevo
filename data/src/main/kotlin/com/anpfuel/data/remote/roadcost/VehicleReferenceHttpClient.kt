package com.anpfuel.data.remote.roadcost

import com.anpfuel.domain.vehicleeconomy.DatedReference
import com.anpfuel.domain.vehicleeconomy.ReferenceSource
import java.io.File
import java.io.IOException
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import okhttp3.HttpUrl.Companion.toHttpUrl
import okhttp3.OkHttpClient
import okhttp3.Request
import org.json.JSONObject

/**
 * Anonymous read of one public road costs document, kept on disk with its
 * ETag. Nothing about the person or the vehicle travels: the whole document is
 * read and the choice happens on the device.
 *
 * [edition] orders the copy shipped with the app against the downloaded one,
 * so an app update never shows data older than what it carries.
 */
class VehicleReferenceHttpClient<T : Any>(
    http: OkHttpClient,
    url: String,
    private val cacheFile: File,
    private val budgetBytes: Long,
    private val parse: (JSONObject) -> T,
    private val bundled: () -> String? = { null },
    private val edition: (T) -> String = { "" },
    private val nowMillis: () -> Long = System::currentTimeMillis,
) : ReferenceSource<T> {

    private class Entry<T : Any>(val value: T, val body: String, val etag: String?, val checkedAt: Long?)

    private val url = url.toHttpUrl()
    private val client = http.newBuilder().followRedirects(false).followSslRedirects(false)
        .callTimeout(30, TimeUnit.SECONDS).build()
    private val mutex = Mutex()
    private var current: Entry<T>? = null

    override suspend fun local(): DatedReference<T>? = locked { entry()?.dated() }

    override suspend fun refresh(): DatedReference<T>? = locked {
        val known = entry()
        val age = known?.checkedAt?.let { nowMillis() - it }
        if (age != null && age in 0 until MAX_AGE_MILLIS) return@locked null
        try {
            fetch(known)?.dated()
        } catch (_: IOException) {
            null
        }
    }

    private fun Entry<T>.dated() = DatedReference(value, checkedAt)

    private fun entry(): Entry<T>? {
        current?.let { return it }
        val cached = runCatching { readCache() }.getOrNull()
        val shipped = runCatching { bundled()?.let { Entry(parse(JSONObject(it)), it, null, null) } }.getOrNull()
        val newest = when {
            cached == null -> shipped
            shipped != null && edition(shipped.value) > edition(cached.value) -> shipped
            else -> cached
        }
        current = newest
        return newest
    }

    private fun fetch(known: Entry<T>?): Entry<T>? {
        val request = Request.Builder().url(url).header("Accept", "application/json")
        known?.etag?.let { request.header("If-None-Match", it) }
        client.newCall(request.get().build()).execute().use { response ->
            if (response.code == 304 && known?.etag != null) {
                return keep(Entry(known.value, known.body, known.etag, nowMillis()))
            }
            if (response.code != 200) return null
            val source = response.body?.source() ?: return null
            if (source.request(budgetBytes + 1)) return null
            val body = source.readUtf8()
            // An unreadable answer never replaces a good copy.
            val value = runCatching { parse(JSONObject(body)) }.getOrNull() ?: return null
            return keep(Entry(value, body, response.header("ETag")?.takeIf(::storable), nowMillis()))
        }
    }

    private fun keep(entry: Entry<T>): Entry<T> {
        current = entry
        // A full disk only costs the offline copy.
        runCatching {
            cacheFile.parentFile?.mkdirs()
            val pending = File(cacheFile.path + ".tmp")
            pending.writeText("${entry.checkedAt}\n${entry.etag.orEmpty()}\n${entry.body}")
            if (!pending.renameTo(cacheFile)) pending.delete()
        }
        return entry
    }

    private fun readCache(): Entry<T>? {
        if (!cacheFile.isFile || cacheFile.length() > budgetBytes + HEADER_BYTES) return null
        val parts = cacheFile.readText().split('\n', limit = 3)
        if (parts.size != 3) return null
        return Entry(parse(JSONObject(parts[2])), parts[2], parts[1].ifEmpty { null }, parts[0].toLong())
    }

    private fun storable(etag: String) = etag.length <= MAX_ETAG && etag.none { it.isISOControl() }

    private suspend fun <R> locked(block: () -> R): R = withContext(Dispatchers.IO) { mutex.withLock { block() } }

    private companion object {
        const val MAX_AGE_MILLIS = 60 * 60 * 1_000L
        const val MAX_ETAG = 200
        const val HEADER_BYTES = 256L
    }
}
