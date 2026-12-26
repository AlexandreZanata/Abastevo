package com.anpfuel.data.diagnostics

import com.anpfuel.data.remote.ApiEnvironment
import com.anpfuel.data.remote.OkHttpClientFactory
import java.io.IOException
import java.util.concurrent.TimeUnit
import javax.inject.Inject
import javax.inject.Named
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody
import okio.BufferedSink

class CrashUpload internal constructor(client: OkHttpClient, origin: String) {
    @Inject constructor(@Named("apiOrigin") environment: ApiEnvironment) :
        this(OkHttpClientFactory.create(maxRetries = 0), environment.origin)

    private val endpoint = origin.trimEnd('/') + "/v1/diagnostics/crashes"
    private val http = client.newBuilder()
        .callTimeout(10, TimeUnit.SECONDS)
        .retryOnConnectionFailure(false)
        .followRedirects(false)
        .followSslRedirects(false)
        .build()

    fun submit(payload: String, enabled: Boolean, consent: Boolean): Boolean {
        if (!enabled || !consent || payload.toByteArray().size > 8192) return false
        val body = object : RequestBody() {
            override fun isOneShot() = true
            override fun contentType() = "application/json".toMediaType()
            override fun writeTo(sink: BufferedSink) { sink.writeUtf8(payload) }
        }
        val request = Request.Builder().url(endpoint).post(body).build()
        return try {
            http.newCall(request).execute().use { it.code == 204 }
        } catch (_: IOException) {
            false
        }
    }
}
