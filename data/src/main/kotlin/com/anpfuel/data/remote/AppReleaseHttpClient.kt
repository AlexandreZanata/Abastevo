package com.anpfuel.data.remote

import com.anpfuel.domain.rule.UpdateHighlight
import com.anpfuel.domain.rule.UpdateHighlightIcon
import java.io.IOException
import java.util.Locale
import java.util.concurrent.TimeUnit
import javax.inject.Inject
import kotlin.coroutines.resumeWithException
import kotlinx.coroutines.suspendCancellableCoroutine
import okhttp3.Call
import okhttp3.Callback
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.Response
import org.json.JSONArray
import org.json.JSONObject

/**
 * B-BR-UPDATE-01: what is published outside the app about newer versions. Both
 * reads are anonymous and carry nothing about the driver or the device.
 */
class AppReleaseHttpClient internal constructor(
    http: OkHttpClient,
    private val highlightsUrl: String,
    private val releasesUrl: String,
) {
    @Inject constructor(http: OkHttpClient) : this(http, HIGHLIGHTS_URL, RELEASES_URL)

    private val client = http.newBuilder().callTimeout(10, TimeUnit.SECONDS).build()

    /** Improvements announced on the site. An entry this version cannot read is skipped. */
    suspend fun highlights(): List<UpdateHighlight> {
        val items = JSONObject(get(highlightsUrl, "application/json")).getJSONArray("highlights")
        return (0 until items.length()).mapNotNull { index -> items.optJSONObject(index)?.let(::highlight) }
    }

    /** Version code of the newest signed GitHub build; null when no release states one. */
    suspend fun latestGithubVersionCode(): Int? {
        val releases = JSONArray(get(releasesUrl, "application/vnd.github+json"))
        return (0 until releases.length()).mapNotNull { index ->
            val release = releases.getJSONObject(index)
            if (release.optBoolean("draft") || !release.optString("tag_name").startsWith(ANDROID_TAG)) null
            else RELEASE_CODE.find(release.optString("body"))?.groupValues?.get(1)?.toIntOrNull()
        }.maxOrNull()
    }

    private fun highlight(json: JSONObject): UpdateHighlight? {
        val since = json.optInt("since")
        val texts = json.optJSONObject("text") ?: return null
        val text = texts.keys().asSequence()
            .associateWith { texts.optString(it).trim() }
            .filterValues { it.length in 1..MAX_TEXT }
        if (since <= 0 || text.isEmpty()) return null
        val icon = UpdateHighlightIcon.entries.firstOrNull { it.name == json.optString("icon").uppercase(Locale.ROOT) }
        return UpdateHighlight(since, icon ?: UpdateHighlightIcon.OTHER, text)
    }

    private suspend fun get(url: String, accept: String): String = suspendCancellableCoroutine { continuation ->
        val call = client.newCall(Request.Builder().url(url).header("Accept", accept).build())
        continuation.invokeOnCancellation { call.cancel() }
        call.enqueue(object : Callback {
            override fun onFailure(call: Call, e: IOException) = continuation.resumeWithException(e)

            override fun onResponse(call: Call, response: Response) = continuation.resumeWith(
                runCatching {
                    response.use {
                        if (!it.isSuccessful) throw IOException("release.unavailable")
                        val source = it.body?.source() ?: throw IOException("release.empty")
                        if (source.request(MAX_BYTES + 1)) throw IOException("release.oversized")
                        source.readUtf8()
                    }
                },
            )
        })
    }

    private companion object {
        const val HIGHLIGHTS_URL = "https://abastevo.com.br/app-novidades.json"

        /** Every Android release is a prerelease, which `/releases/latest` leaves out. */
        const val RELEASES_URL = "https://api.github.com/repos/AlexandreZanata/Abastevo/releases?per_page=5"
        const val ANDROID_TAG = "android-v"
        const val MAX_BYTES = 256 * 1024L
        const val MAX_TEXT = 80

        /** Written by scripts/android/publish.py: "Version 3.1.85 · code 89". */
        val RELEASE_CODE = Regex("Version [0-9.]+ · code ([0-9]{1,9})")
    }
}
