package com.anpfuel.data.local.auth

import com.anpfuel.application.usecase.privacy.ArchiveGateway
import com.anpfuel.application.usecase.privacy.ArchiveState
import com.anpfuel.domain.portable.PortableAuth
import java.io.IOException
import java.io.OutputStream
import java.security.MessageDigest
import okhttp3.HttpUrl.Companion.toHttpUrl
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import okhttp3.Response
import org.json.JSONException
import org.json.JSONObject

class AccountArchiveHttp(client: OkHttpClient, baseUrl: String) : ArchiveGateway {
    private val origin = baseUrl.toHttpUrl()
    private val http = client.newBuilder()
        .cache(null).followRedirects(false).followSslRedirects(false).retryOnConnectionFailure(false).build()

    override fun check(session: PortableAuth.Session, create: Boolean): ArchiveState =
        exchange(session, if (create) "" else "/status") { response ->
            if (response.code != (if (create) 202 else 200)) return@exchange refusal(response, probe = !create)
            val item = response.metadata().getJSONObject("export")
            require(item.getString("format") == "account-export-v1")
            val id = item.getString("id")
            require(ID.matches(id))
            when (item.getString("status")) {
                "REQUESTED" -> ArchiveState.Pending
                "FAILED" -> ArchiveState.Failed
                "EXPIRED" -> ArchiveState.Expired
                "READY" -> {
                    val size = item.getLong("size_bytes")
                    val hash = item.getString("sha256")
                    require(size in 1L..MAX_FILE && HASH.matches(hash))
                    ArchiveState.Ready(id, size.toInt(), hash)
                }
                else -> ArchiveState.Unavailable
            }
        }

    override fun download(
        session: PortableAuth.Session,
        file: ArchiveState.Ready,
        open: () -> OutputStream,
        current: () -> Boolean,
    ): ArchiveState = exchange(session, "/download", file.id) { response ->
        if (response.code != 200) return@exchange refusal(response, probe = false)
        val body = requireNotNull(response.body)
        val type = body.contentType()
        require(type?.type == "application" && type.subtype == "json")
        require(file.size.toLong() in 1L..MAX_FILE && body.contentLength() == file.size.toLong())
        require(response.header("X-Content-SHA256") == file.sha256)
        // No cache file or partial network response is offered to another app.
        // Keep one bounded copy split into small blocks and clear it even on a failed provider write.
        val chunks = mutableListOf<ByteArray>()
        val digest = MessageDigest.getInstance("SHA-256")
        try {
            var left = file.size
            val source = body.source()
            while (left > 0) {
                if (!current()) return@exchange ArchiveState.SignIn
                val chunk = ByteArray(minOf(left, 512 * 1024))
                chunks.add(chunk)
                source.readFully(chunk)
                digest.update(chunk)
                left -= chunk.size
            }
            require(source.exhausted())
            require(digest.digest().joinToString("") { "%02x".format(it) } == file.sha256)
            if (!current()) return@exchange ArchiveState.SignIn
            open().use { output ->
                for (chunk in chunks) {
                    if (!current()) return@exchange ArchiveState.SignIn
                    output.write(chunk)
                }
            }
            if (current()) ArchiveState.Saved else ArchiveState.SignIn
        } finally {
            chunks.forEach { it.fill(0) }
        }
    }

    private fun refusal(response: Response, probe: Boolean): ArchiveState = when (response.code) {
        401, 403 -> ArchiveState.SignIn
        404 -> {
            val code = if (probe) {
                try {
                    response.metadata().optJSONObject("error")?.optString("code")
                } catch (_: JSONException) {
                    null
                }
            } else null
            if (code == "account.export-not-found") ArchiveState.Available else ArchiveState.Off
        }
        409 -> if (probe) ArchiveState.Unavailable else ArchiveState.Pending
        410 -> if (probe) ArchiveState.Unavailable else ArchiveState.Expired
        429 -> ArchiveState.Limited
        else -> ArchiveState.Unavailable
    }

    private fun Response.metadata(): JSONObject {
        val source = requireNotNull(body).source()
        require(!source.request(16_385))
        return JSONObject(source.readUtf8())
    }

    private fun exchange(
        session: PortableAuth.Session,
        suffix: String,
        exportId: String? = null,
        read: (Response) -> ArchiveState,
    ): ArchiveState = try {
        val body = JSONObject().put("family_id", session.familyId).put("access_token", session.accessToken)
        if (exportId != null) body.put("export_id", exportId)
        val request = Request.Builder().url(origin.newBuilder().addPathSegments("v1/accounts/exports$suffix").build())
            .header("Cache-Control", "no-store")
            .header("Accept-Encoding", "identity")
            .post(body.toString().toRequestBody("application/json".toMediaType())).build()
        http.newCall(request).execute().use(read)
    } catch (_: JSONException) {
        ArchiveState.Unavailable
    } catch (_: IOException) {
        ArchiveState.Unavailable
    } catch (_: IllegalArgumentException) {
        ArchiveState.Unavailable
    }

    private companion object {
        const val MAX_FILE = 32L * 1024 * 1024
        val ID = Regex("[a-fA-F0-9]{8}-(?:[a-fA-F0-9]{4}-){3}[a-fA-F0-9]{12}")
        val HASH = Regex("[a-f0-9]{64}")
    }
}
