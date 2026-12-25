package com.anpfuel.data.remote.helpdesk

import com.anpfuel.application.portable.AuthApiResult
import com.anpfuel.application.portable.AuthFlow
import com.anpfuel.domain.helpdesk.HelpdeskError
import com.anpfuel.domain.helpdesk.HelpdeskException
import com.anpfuel.domain.helpdesk.HelpdeskFile
import com.anpfuel.domain.helpdesk.HelpdeskFileDeclaration
import com.anpfuel.domain.helpdesk.HelpdeskGateway
import com.anpfuel.domain.helpdesk.HelpdeskNewReport
import com.anpfuel.domain.helpdesk.HelpdeskReply
import com.anpfuel.domain.helpdesk.HelpdeskReport
import com.anpfuel.domain.helpdesk.HelpdeskReportPage
import com.anpfuel.domain.helpdesk.HelpdeskRules
import com.anpfuel.domain.helpdesk.HelpdeskUpload
import com.anpfuel.domain.helpdesk.HelpdeskWebCode
import com.anpfuel.domain.portable.PortableAuth
import java.io.IOException
import java.io.OutputStream
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import okhttp3.HttpUrl
import okhttp3.HttpUrl.Companion.toHttpUrl
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import okhttp3.Response
import org.json.JSONObject

/**
 * Helpdesk transport. The account session in the body is the only proof; part and content addresses
 * are capabilities and are only followed on the API origin, without redirects.
 */
class HelpdeskHttpClient(
    http: OkHttpClient,
    baseUrl: String,
    private val auth: AuthFlow,
) : HelpdeskGateway {

    private val origin = baseUrl.toHttpUrl()
    private val client = http.newBuilder().followRedirects(false).followSslRedirects(false)
        .retryOnConnectionFailure(false).callTimeout(30, TimeUnit.SECONDS).build()
    private val transfers = client.newBuilder().callTimeout(5, TimeUnit.MINUTES).build()

    override suspend fun reports(cursor: String?): HelpdeskReportPage =
        HelpdeskJson.page(post("$ROOT/reports/list", 200) { HelpdeskJson.list(it, cursor, PAGE) })

    override suspend fun open(report: HelpdeskNewReport): HelpdeskReport =
        HelpdeskJson.report(post("$ROOT/reports", 201) { HelpdeskJson.create(it, report) })

    override suspend fun read(reportId: String): HelpdeskReport =
        HelpdeskJson.report(post("${reportPath(reportId)}/read", 200) { it })

    override suspend fun reply(reportId: String, reply: HelpdeskReply): HelpdeskReport =
        HelpdeskJson.report(post("${reportPath(reportId)}/messages", 201) { HelpdeskJson.reply(it, reply) })

    override suspend fun close(reportId: String): HelpdeskReport =
        HelpdeskJson.report(post("${reportPath(reportId)}/close", 200) { it })

    override suspend fun reserve(declaration: HelpdeskFileDeclaration): HelpdeskUpload =
        HelpdeskJson.upload(post("$ROOT/files", 201) { HelpdeskJson.reserve(it, declaration) })

    override suspend fun sendPart(url: String, bytes: ByteArray) {
        val request = Request.Builder().url(capability(url))
            .put(bytes.toRequestBody("application/octet-stream".toMediaType()))
            .build()
        exchange(transfers, request) { if (it.code != 204) throw failure(it) }
    }

    override suspend fun complete(fileId: String): HelpdeskFile =
        HelpdeskJson.file(post("${filePath(fileId)}/complete", 202) { it })

    override suspend fun status(fileId: String): HelpdeskFile =
        HelpdeskJson.file(post("${filePath(fileId)}/status", 200) { it })

    override suspend fun download(fileId: String, target: OutputStream) {
        val link = HelpdeskJson.link(post("${filePath(fileId)}/link", 200) { it })
        val request = Request.Builder().url(capability(link)).header("Cache-Control", "no-store").build()
        exchange(transfers, request) { response ->
            if (response.code != 200) throw failure(response)
            val source = response.body?.byteStream() ?: throw HelpdeskException(HelpdeskError.INVALID)
            val buffer = ByteArray(64 * 1024)
            var total = 0L
            while (true) {
                val count = source.read(buffer)
                if (count < 0) break
                total += count
                if (total > MAX_DOWNLOAD_BYTES) throw HelpdeskException(HelpdeskError.INVALID)
                target.write(buffer, 0, count)
            }
        }
    }

    override suspend fun thumbnail(url: String): ByteArray {
        val address = capability(url)
        if (!address.encodedPath.startsWith("$ROOT/content/")) throw HelpdeskException(HelpdeskError.INVALID)
        val request = Request.Builder().url(address).header("Cache-Control", "no-store").build()
        return exchange(client, request) { response ->
            if (response.code != 200) throw failure(response)
            boundedBytes(response, HelpdeskRules.MAX_THUMBNAIL_BYTES.toLong()) ?: throw HelpdeskException(HelpdeskError.INVALID)
        }
    }

    override suspend fun webCode(): HelpdeskWebCode =
        HelpdeskJson.webCode(post("$ROOT/web-codes", 201) { it })

    private fun reportPath(reportId: String) = "$ROOT/reports/${HelpdeskJson.id(reportId)}"

    private fun filePath(fileId: String) = "$ROOT/files/${HelpdeskJson.id(fileId)}"

    /** A relative address resolves against the origin; any other place is refused. */
    private fun capability(address: String): HttpUrl {
        val url = origin.resolve(address)
        if (url == null || url.scheme != origin.scheme || url.host != origin.host || url.port != origin.port ||
            !url.encodedPath.startsWith(ROOT) || url.username.isNotEmpty() || url.password.isNotEmpty()
        ) {
            throw HelpdeskException(HelpdeskError.INVALID)
        }
        return url
    }

    /** One POST with the session proof; a refused access token is renewed once. */
    private suspend fun post(path: String, expected: Int, body: (JSONObject) -> JSONObject): String {
        val session = session(rejected = null)
        return try {
            send(path, expected, body(HelpdeskJson.proof(session.familyId, session.accessToken)))
        } catch (error: HelpdeskException) {
            if (error.error != HelpdeskError.SIGNED_OUT) throw error
            val renewed = session(rejected = session.accessToken)
            send(path, expected, body(HelpdeskJson.proof(renewed.familyId, renewed.accessToken)))
        }
    }

    private suspend fun send(path: String, expected: Int, body: JSONObject): String {
        val request = Request.Builder()
            .url(origin.newBuilder().addPathSegments(path.removePrefix("/")).build())
            .header("Accept", "application/json")
            .header("Cache-Control", "no-store")
            .post(body.toString().toByteArray(Charsets.UTF_8).toRequestBody(JSON))
            .build()
        return exchange(client, request) { response ->
            if (response.code != expected) throw failure(response)
            bounded(response, MAX_JSON_BYTES) ?: throw HelpdeskException(HelpdeskError.INVALID)
        }
    }

    private suspend fun session(rejected: String?): PortableAuth.Session = withContext(Dispatchers.IO) {
        when (val result = auth.refreshSession(rejected)) {
            is AuthApiResult.Err -> throw HelpdeskException(HelpdeskError.OFFLINE)
            is AuthApiResult.Ok -> result.value
                ?.takeIf { PortableAuth.isAccessLive(it, System.currentTimeMillis() / 1000) }
                ?: throw HelpdeskException(HelpdeskError.SIGNED_OUT)
        }
    }

    private suspend fun <T> exchange(with: OkHttpClient, request: Request, read: (Response) -> T): T =
        withContext(Dispatchers.IO) {
            try {
                with.newCall(request).execute().use(read)
            } catch (_: IOException) {
                // The cause would carry a capability address; only the fact is kept.
                throw HelpdeskException(HelpdeskError.OFFLINE)
            }
        }

    private fun failure(response: Response): HelpdeskException {
        val code = bounded(response, MAX_ERROR_BYTES)?.let(HelpdeskJson::errorCode)
        val retryAfter = response.header("Retry-After")?.toLongOrNull()?.takeIf { it >= 0 }
        val error = when (response.code) {
            400 -> HelpdeskError.INVALID
            401 -> HelpdeskError.SIGNED_OUT
            403 -> HelpdeskError.LINK_EXPIRED
            404 -> HelpdeskError.NOT_FOUND
            409 -> if (code == "helpdesk.open-limit") HelpdeskError.OPEN_LIMIT else HelpdeskError.CONFLICT
            413 -> HelpdeskError.TOO_LARGE
            429 -> if (code == "helpdesk.storage-full") HelpdeskError.STORAGE_FULL else HelpdeskError.RATE_LIMITED
            else -> HelpdeskError.UNAVAILABLE
        }
        return HelpdeskException(error, retryAfter)
    }

    private fun bounded(response: Response, max: Long): String? = response.body?.source()?.let { source ->
        if (!source.request(max + 1)) source.readUtf8() else null
    }

    private fun boundedBytes(response: Response, max: Long): ByteArray? = response.body?.source()?.let { source ->
        if (!source.request(max + 1)) source.readByteArray() else null
    }

    private companion object {
        const val ROOT = "/v1/helpdesk"
        const val PAGE = 20
        const val MAX_JSON_BYTES = 6L * 1024 * 1024
        const val MAX_ERROR_BYTES = 8L * 1024
        const val MAX_DOWNLOAD_BYTES = 2 * HelpdeskRules.MAX_RECORDING_BYTES
        val JSON = "application/json; charset=utf-8".toMediaType()
    }
}
