package com.anpfuel.data.remote

import com.anpfuel.application.portable.AuthApiResult
import com.anpfuel.application.portable.AuthFlow
import com.anpfuel.domain.community.DriverDirectory
import com.anpfuel.domain.community.DriverOwner
import com.anpfuel.domain.community.DriverPhoto
import com.anpfuel.domain.community.DriverPhotoReason
import com.anpfuel.domain.community.DriverPhotoRemoved
import com.anpfuel.domain.community.DriverPhotoReport
import com.anpfuel.domain.community.DriverProfile
import com.anpfuel.domain.community.DriverRanking
import com.anpfuel.domain.community.DriverSessionRequired
import com.anpfuel.domain.portable.PortableAuth
import java.io.IOException
import java.util.Base64
import java.util.UUID
import java.util.concurrent.TimeUnit
import kotlin.coroutines.resumeWithException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.withContext
import okhttp3.Call
import okhttp3.Callback
import okhttp3.HttpUrl
import okhttp3.HttpUrl.Companion.toHttpUrl
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.Response
import org.json.JSONObject

private const val ROOT = "/v1/community/drivers"

class DriverDirectoryHttpClient(
    private val proof: PhotoProofTransport,
    private val auth: AuthFlow,
    http: OkHttpClient,
) : DriverDirectory {
    private val base = (proof.origin.trimEnd('/') + ROOT).toHttpUrl()
    private val client = http.newBuilder().followRedirects(false).followSslRedirects(false)
        .retryOnConnectionFailure(false).callTimeout(15, TimeUnit.SECONDS).build()

    override suspend fun ranking(query: DriverRanking): List<DriverProfile> {
        val url = base.newBuilder().addPathSegment("ranking").apply {
            query.stateCode?.let { addQueryParameter("state", it) }
            query.cityCode?.let { addQueryParameter("municipality_code", it) }
            addQueryParameter("limit", DriverRanking.LIMIT.toString())
        }.build()
        val items = JSONObject(get(url).decodeToString()).getJSONArray("items")
        require(items.length() <= DriverRanking.LIMIT)
        return List(items.length()) { parse(items.getJSONObject(it)) }
    }

    override suspend fun profile(driver: DriverProfile): DriverProfile {
        val url = base.newBuilder().addPathSegment(driver.alias).build()
        return parse(JSONObject(get(url).decodeToString()))
    }

    override suspend fun photo(driver: DriverProfile): ByteArray =
        get(base.newBuilder().addPathSegment(driver.alias).addPathSegment("photo").build(), image = true)

    private suspend fun get(url: HttpUrl, image: Boolean = false): ByteArray =
        suspendCancellableCoroutine { continuation ->
            val accept = if (image) "image/jpeg" else "application/json"
            val budget = if (image) DriverPhoto.MAX_BYTES else 64 * 1024
            val request = Request.Builder().url(url).header("Accept", accept).header("Cache-Control", "no-store").build()
            val call = client.newCall(request)
            continuation.invokeOnCancellation { call.cancel() }
            call.enqueue(object : Callback {
                override fun onFailure(call: Call, e: IOException) {
                    continuation.resumeWithException(IOException("drivers.offline"))
                }

                override fun onResponse(call: Call, response: Response) {
                    val result = runCatching {
                        response.use {
                            if (!it.isSuccessful || (image && it.header("Content-Type")?.substringBefore(';') != accept)) {
                                throw IOException("drivers.unavailable")
                            }
                            val source = it.body?.source() ?: throw IOException("drivers.empty")
                            if (source.request(budget + 1L)) throw IOException("drivers.oversized")
                            source.readByteArray()
                        }
                    }
                    continuation.resumeWith(result)
                }
            })
        }

    private class Owner(override val profile: DriverProfile, val scope: String, val family: String) : DriverOwner

    override suspend fun mine(): DriverOwner = command("")

    override suspend fun publish(owner: DriverOwner, photo: DriverPhoto): DriverOwner = try {
        command("/photo", owner as Owner) {
            put("jpeg_base64", Base64.getEncoder().encodeToString(photo.jpeg())).put("publish", true)
        }
    } catch (refused: PhotoOperationRefused) {
        throw if (refused.status == 409 && refused.code == "driver-profile.photo-removed") DriverPhotoRemoved() else refused
    }

    override suspend fun remove(owner: DriverOwner): DriverOwner = command("/photo/remove", owner as Owner)

    override suspend fun report(driver: DriverProfile, reason: DriverPhotoReason): DriverPhotoReport = try {
        val answer = signed("/${driver.alias}/photo/report", extra = { put("reason", reason.name) }) { body, _, _ ->
            body.getJSONObject("receipt")
        }
        if (answer.getBoolean("replayed")) DriverPhotoReport.REPEATED else DriverPhotoReport.RECEIVED
    } catch (refused: PhotoOperationRefused) {
        when (refused.code) {
            "driver-profile.own-photo" -> DriverPhotoReport.OWN
            "driver-profile.not-found" -> DriverPhotoReport.GONE
            "driver-profile.rate-limited" -> DriverPhotoReport.LIMIT
            else -> throw refused
        }
    }

    private suspend fun command(suffix: String, expected: Owner? = null, extra: JSONObject.() -> Unit = {}): DriverOwner =
        signed("/me$suffix", expected, extra) { body, scope, family -> Owner(parse(body), scope, family) }

    private suspend fun <T> signed(
        suffix: String,
        expected: Owner? = null,
        extra: JSONObject.() -> Unit = {},
        read: (body: JSONObject, scope: String, family: String) -> T,
    ): T = withContext(Dispatchers.IO) {
        val session = when (val refreshed = auth.refreshSession()) {
            is AuthApiResult.Ok -> refreshed.value ?: throw DriverSessionRequired()
            is AuthApiResult.Err -> throw IOException("drivers.session-unavailable")
        }
        if (!PortableAuth.isAccessLive(session, System.currentTimeMillis() / 1000L)) throw DriverSessionRequired()
        val scope = proof.localScope()
        if (!scope.startsWith("account:${session.accountId}:") ||
            (expected != null && (expected.scope != scope || expected.family != session.familyId))
        ) throw DriverSessionRequired()

        val body = JSONObject().put("family_id", session.familyId).put("access_token", session.accessToken).apply(extra)
        read(proof.post(ROOT + suffix, UUID.randomUUID().toString(), body, expectedScope = scope), scope, session.familyId)
    }

    private fun parse(raw: JSONObject): DriverProfile {
        val count = raw.get("contributions")
        require(count is Int || count is Long)
        // An older server omits public_name; JSON null keeps the alias as well.
        val name = raw.opt("public_name") as? String
        return DriverProfile(raw.get("public_alias") as String, (count as Number).toLong(), raw.get("has_photo") as Boolean, name)
    }
}
