package com.anpfuel.data.remote.coins

import com.anpfuel.data.remote.premium.StoreOwnerChanged
import com.anpfuel.domain.community.FeedCity
import com.anpfuel.domain.valueobject.BrazilianState
import java.io.File
import okhttp3.OkHttpClient
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import org.json.JSONArray
import org.json.JSONObject

internal val CITY = FeedCity("5107925", BrazilianState.MATO_GROSSO, "Cidade Modelo")
internal const val STATION = "a0000000-0000-4000-8000-000000000001"

/** Both clients in front of a scripted server, for the account "a". */
internal class CoinsServerFixture {
    val server = MockWebServer().apply { start() }
    var active: String? = "a"
    var signedError: Exception? = null
    var beforeAnswer: () -> Unit = {}

    data class Signed(val path: String, val operationId: String, val owner: String, val body: JSONObject)

    val signed = mutableListOf<Signed>()
    private var signedAnswer = JSONObject()

    private val proofs = object : CoinsOwnerProofs {
        override suspend fun session(owner: String, rejected: String?): JSONObject {
            if (owner != active) throw StoreOwnerChanged()
            return JSONObject().put("family_id", "family").put("access_token", "secret-access")
        }

        override suspend fun signed(path: String, operationId: String, owner: String, body: JSONObject): JSONObject {
            session(owner)
            signed += Signed(path, operationId, owner, body)
            beforeAnswer()
            signedError?.let { throw it }
            return signedAnswer
        }

        override suspend fun isActive(owner: String) = owner == active
    }
    private val http = CoinsHttp(OkHttpClient(), server.url("/").toString())
    val coins = CoinsHttpClient(http, proofs)
    val community = CommunityMissionsHttpClient(http, proofs)

    fun answer(body: Any, status: Int = 200) = server.enqueue(MockResponse().setResponseCode(status).setBody(body.toString()))

    fun refuse(status: Int, code: String) =
        answer(JSONObject().put("error", JSONObject().put("code", code).put("message", "m").put("trace_id", "t")), status)

    fun answerSigned(body: JSONObject) { signedAnswer = body }

    fun stop() = server.shutdown()

    companion object {
        /** An example that the backend checks against the contract. */
        fun example(name: String): JSONObject = JSONObject(File("../contracts/testdata/api/$name.json").readText()).getJSONObject("value")

        /** What the real API process answered; the backend compares it on every run. */
        fun recorded(request: String): JSONObject {
            val answers = JSONArray(File("../backend/cmd/api/testdata/expected_public_reads.json").readText())
            val body = (0 until answers.length()).map(answers::getJSONObject).single { it.getString("request") == request }.getJSONObject("body")
            fun date(name: String, value: String) { if (body.has(name)) body.put(name, value) }
            date("generated_at", "2026-12-22T15:00:00.123456Z")
            date("week_starts_at", "2026-12-21T03:00:00Z")
            date("week_ends_at", "2026-12-28T03:00:00Z")
            date("month", "2026-12")
            return body
        }
    }
}

internal fun JSONObject.edited(edit: JSONObject.() -> Unit): JSONObject = JSONObject(toString()).apply(edit)
