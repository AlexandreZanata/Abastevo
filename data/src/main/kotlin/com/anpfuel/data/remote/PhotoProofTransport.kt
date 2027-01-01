package com.anpfuel.data.remote

import com.anpfuel.application.portable.AuthFlow
import com.anpfuel.data.local.auth.AndroidAnonymousDeviceKeys
import com.anpfuel.data.local.auth.AnonymousProofCrypto
import com.anpfuel.data.local.auth.DeviceRegistrationStore
import com.anpfuel.domain.portable.PortableAccountBinding
import com.anpfuel.domain.portable.PortableAnonymousProof
import com.anpfuel.domain.repository.ContributionRateLimited
import java.io.IOException
import java.security.MessageDigest
import java.util.Base64
import java.util.concurrent.TimeUnit
import javax.inject.Inject
import javax.inject.Named
import javax.inject.Singleton
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import org.json.JSONObject

/**
 * Signed photo operations; fresh server nonce, exact body digest and no
 * redirects. A request goes out again only when the server refused its key and
 * accepted a new registration of it: the stored one was stale, so the refused
 * request, which changed nothing, is signed once more. The stored registration
 * stays until then, because a server in trouble also refuses keys it knows.
 */
@Singleton
class PhotoProofTransport internal constructor(
    private val keys: AndroidAnonymousDeviceKeys,
    private val identity: AnonymousProofHttpClient,
    private val auth: AuthFlow,
    val origin: String,
    httpClient: okhttp3.OkHttpClient,
    private val registrations: DeviceRegistrationStore = DeviceRegistrationStore.inMemory(),
) {
    @Inject constructor(
        keys: AndroidAnonymousDeviceKeys,
        identity: AnonymousProofHttpClient,
        auth: AuthFlow,
        @Named("apiOrigin") environment: ApiEnvironment,
        registrations: DeviceRegistrationStore,
    ): this(keys, identity, auth, environment.origin, OkHttpClientFactory.create(maxRetries=0), registrations)

    private val client=httpClient.newBuilder()
        .followRedirects(false).followSslRedirects(false).retryOnConnectionFailure(false).callTimeout(20,TimeUnit.SECONDS).build()
    /** [proven]: this process saw the server accept the key, so a later 401 has another cause. */
    private class Registration(val fingerprint: String, val contributorId: String, var proven: Boolean)
    private var registration: Registration?=null
    private var boundScope: String?=null
    @Volatile private var clockOffsetSeconds: Long = 0L

    private fun challengeNow(serverTimeEpochSeconds: Long?): Long {
        val local = System.currentTimeMillis() / 1000
        if (serverTimeEpochSeconds != null) {
            clockOffsetSeconds = serverTimeEpochSeconds - local
            return serverTimeEpochSeconds
        }
        return local + clockOffsetSeconds
    }

    fun ownerScope(): String? = keys.fingerprint()?.let { fingerprint ->
        // Access expiry affects authority, never the retained command's owner identity.
        val account=when(val state=auth.rehydrate()) {
            is AuthFlow.AuthState.Active -> state.session.accountId
            is AuthFlow.AuthState.NeedsRefresh -> state.session.accountId
            is AuthFlow.AuthState.PendingKeyAccount -> return null
            AuthFlow.AuthState.LoggedOut -> null
        }
        (account?.let { "account:$it:" } ?: "anonymous:")+fingerprint
    }

    suspend fun identityScope(): String = withContext(Dispatchers.IO) {
        synchronized(this@PhotoProofTransport) {
            ensureRegistered()
            ownerScope() ?: throw IOException("photo.identity-unavailable")
        }
    }

    suspend fun localScope(): String = withContext(Dispatchers.IO) {
        if (!keys.ensureKey()) throw IOException("photo.identity-unavailable")
        ownerScope() ?: throw IOException("photo.identity-unavailable")
    }

    suspend fun get(path: String, expectedScope: String? = null, query: String? = null): JSONObject = withContext(Dispatchers.IO) {
        require(path.startsWith("/v1/") && !path.contains('?') && !path.contains('#'))
        require(query == null || Regex("decision_sequence=[1-9][0-9]{0,18}").matches(query))
        signedWithKnownKey {
            if (expectedScope != null && ownerScope() != expectedScope) throw IOException("photo.identity-changed")
            ensureRegistered()
            val scope = ownerScope() ?: throw IOException("photo.identity-unavailable")
            if (expectedScope != null && scope != expectedScope) throw IOException("photo.identity-changed")
            val fingerprint = keys.fingerprint() ?: throw IOException("photo.identity-unavailable")
            val challenge = identity.requestChallenge(fingerprint, "SIGN")
            val now = challengeNow(challenge.serverTimeEpochSeconds)
            val lines = PortableAnonymousProof.buildBaseLines("GET", authority(), path, query.orEmpty(), null, null, now, now + 120, fingerprint, challenge.nonce)
            val request = Request.Builder().url(origin.trimEnd('/') + path + (query?.let { "?$it" } ?: "")).get()
                .header("Accept", "application/json").header("Cache-Control", "no-store")
                .header("Signature", sign(lines)).header("Signature-Created", now.toString())
                .header("Signature-Expires", (now + 120).toString()).header("Signature-Keyid", fingerprint)
                .header("Signature-Nonce", challenge.nonce).build()
            if (ownerScope() != scope) throw IOException("photo.identity-changed")
            val result = execute(request)
            if (ownerScope() != scope) throw IOException("photo.identity-changed")
            result
        }
    }

    suspend fun post(path: String, key: String, doc: JSONObject, expectedScope: String? = null): JSONObject = withContext(Dispatchers.IO) {
        require(path.startsWith("/v1/") && !path.contains('?') && key.length in 1..128)
        signedWithKnownKey {
            if (expectedScope != null && ownerScope() != expectedScope) throw IOException("photo.identity-changed")
            ensureRegistered()
            val scope=ownerScope() ?: throw IOException("photo.identity-unavailable")
            if (expectedScope != null && scope != expectedScope) throw IOException("photo.identity-changed")
            val fingerprint=keys.fingerprint() ?: throw IOException("photo.identity-unavailable")
            val challenge=identity.requestChallenge(fingerprint,"SIGN")
            val body=doc.toString().toByteArray(Charsets.UTF_8)
            val now=challengeNow(challenge.serverTimeEpochSeconds)
            val digest="\"sha-512=:${Base64.getEncoder().encodeToString(MessageDigest.getInstance("SHA-512").digest(body))}:\""
            val lines=PortableAnonymousProof.buildBaseLines("POST",authority(),path,"","application/json",digest,now,now+120,fingerprint,challenge.nonce)
            val signature=sign(lines)
            val request=Request.Builder().url(origin.trimEnd('/')+path)
                .post(body.toRequestBody(JSON)).header("Accept","application/json")
                .header("Cache-Control","no-store").header("Idempotency-Key",key)
                .header("Signature",signature).header("Signature-Created",now.toString())
                .header("Signature-Expires",(now+120).toString()).header("Signature-Keyid",fingerprint)
                .header("Signature-Nonce",challenge.nonce).build()
            if (ownerScope()!=scope) throw IOException("photo.identity-changed")
            val result=execute(request)
            if(ownerScope()!=scope) throw IOException("photo.identity-changed")
            result
        }
    }

    /** Proof headers for a POST of exactly [body] that the caller sends itself, without retries. */
    suspend fun postProofHeaders(path: String, body: ByteArray, continuation: ((String) -> String?)? = null): Map<String, String> = withContext(Dispatchers.IO) {
        require(path.startsWith("/v1/") && !path.contains('?') && !path.contains('#'))
        synchronized(this@PhotoProofTransport) {
            ensureRegistered()
            val fingerprint=keys.fingerprint() ?: throw IOException("photo.identity-unavailable")
            val continued = continuation?.invoke(fingerprint)
            val challenge = if (continued == null) identity.requestChallenge(fingerprint,"SIGN") else null
            val nonce = continued ?: challenge!!.nonce
            val now = challengeNow(challenge?.serverTimeEpochSeconds)
            val digest="\"sha-512=:${Base64.getEncoder().encodeToString(MessageDigest.getInstance("SHA-512").digest(body))}:\""
            val lines=PortableAnonymousProof.buildBaseLines("POST",authority(),path,"","application/json",digest,now,now+120,fingerprint,nonce)
            mapOf(
                "Signature" to sign(lines), "Signature-Created" to now.toString(),
                "Signature-Expires" to (now+120).toString(), "Signature-Keyid" to fingerprint,
                "Signature-Nonce" to nonce,
            )
        }
    }

    private fun ensureRegistered() {
        if(!keys.ensureKey()) throw IOException("photo.identity-unavailable")
        val fingerprint=keys.fingerprint() ?: throw IOException("photo.identity-unavailable")
        val owner=ownerScope()
        val known=registration?.takeIf {it.fingerprint==fingerprint}
            ?: registrations.contributorOf(origin,fingerprint)?.let {Registration(fingerprint,it,proven=false)}
        if(known==null) { ensureBound(register(fingerprint),owner); return }
        registration=known
        try { ensureBound(known,owner) }
        catch(refused:AnonymousProofRefused) {
            if(known.proven || refused.code!="account.key-proof-denied") throw refused
            ensureBound(registerAgain(fingerprint,refused),owner)
        }
    }

    @Synchronized
    private fun signedWithKnownKey(request: () -> JSONObject): JSONObject {
        try { return request().also { registration?.proven=true } }
        catch(refused:PhotoOperationRefused) {
            val key=registration
            if(refused.status!=401 || key==null || key.proven) throw refused
            registerAgain(key.fingerprint,refused)
            return request()
        }
    }

    /** Replaces the refused registration, or keeps it and reports [refused] when the server registers nothing now. */
    private fun registerAgain(fingerprint: String, refused: IOException): Registration {
        val registered=try { register(fingerprint) } catch(failed:IOException) {
            refused.addSuppressed(failed)
            throw refused
        }
        boundScope=null
        return registered
    }

    private fun register(fingerprint: String): Registration {
        val jwk=keys.publicJwk() ?: throw IOException("photo.identity-unavailable")
        val challenge=identity.requestChallenge(fingerprint,"REGISTER")
        val now=System.currentTimeMillis()/1000
        val lines=PortableAnonymousProof.buildBaseLines("POST",authority(),"/v1/contributors","",null,null,now,now+120,fingerprint,challenge.nonce)
        val result=JSONObject(identity.register(jwk.first,jwk.second,challenge.challengeId,AnonymousProofHttpClient.Proof(lines,sign(lines))))
        if(result.optString("contributor_id").isBlank() || result.optString("key_id").isBlank()) throw IOException("photo.identity-unavailable")
        val registered=Registration(fingerprint,result.optString("contributor_id"),proven=true)
        registrations.save(origin,fingerprint,registered.contributorId)
        registration=registered
        return registered
    }

    /**
     * P13-T04C: account-owned writes resolve their owner through the
     * contributor binding, so a signed-in device binds its account key
     * before signing. Anonymous and refresh-pending states never bind, and
     * an owner change since [owner] was read refuses instead of binding.
     */
    private fun ensureBound(key: Registration, owner: String?) {
        val fingerprint=key.fingerprint
        val contributorId=key.contributorId
        val session=(auth.rehydrate() as? AuthFlow.AuthState.Active)?.session ?: return
        if(owner!="account:${session.accountId}:$fingerprint" || ownerScope()!=owner) throw IOException("photo.identity-changed")
        val scope=session.accountId+"|"+fingerprint+"|"+contributorId
        if(boundScope==scope) return
        val expiry=System.currentTimeMillis()/1000+PortableAccountBinding.PROOF_LIFETIME_SECONDS
        val statement=PortableAccountBinding.statement(session.accountId,contributorId,expiry)
        val digest=MessageDigest.getInstance("SHA-256").digest(statement.toByteArray(Charsets.UTF_8))
        val signature=keys.signSha256Digest(digest) ?: throw IOException("photo.signing-unavailable")
        val proof=PortableAccountBinding.proof(fingerprint,expiry,AnonymousProofCrypto.b64urlEncode(signature))
            ?: throw IOException("photo.identity-unavailable")
        identity.bind(session.familyId,session.accessToken,contributorId,proof)
        boundScope=scope
        key.proven=true
    }

    private fun sign(lines: List<String>): String {
        val digest=MessageDigest.getInstance("SHA-512").digest(PortableAnonymousProof.buildBase(lines).toByteArray(Charsets.UTF_8))
        val signature=keys.signDigest(digest) ?: throw IOException("photo.signing-unavailable")
        return AnonymousProofCrypto.b64urlEncode(signature)
    }
    private fun authority(): String = java.net.URI(origin).rawAuthority ?: throw IOException("photo.origin-unavailable")
    private fun execute(request: Request): JSONObject {
        client.newCall(request).execute().use { response ->
            if(!response.isSuccessful) {
                val failure = mapErrorStatus(response.code, response.header("Retry-After"))
                if (failure is PhotoOperationRefused) {
                    val source = response.body?.source()
                    val code = try {
                        if (source == null || source.request(65537)) null
                        else JSONObject(source.readUtf8()).optJSONObject("error")?.optString("code")
                            ?.takeIf { it.matches(Regex("[a-z][a-z0-9.-]{0,63}")) }
                    } catch (_: Exception) { null }
                    throw PhotoOperationRefused(response.code, code, failure.retryAfterSeconds)
                }
                throw failure
            }
            val source=response.body?.source() ?: throw IOException("photo.empty-response")
            if(source.request(65537)) throw IOException("photo.response-size")
            return try { JSONObject(source.readUtf8()) } catch (_: Exception) { throw IOException("photo.invalid-response") }
        }
    }
    companion object { private val JSON="application/json".toMediaType() }
}

class PhotoOperationRefused(val status: Int, val code: String? = null, val retryAfterSeconds: Long? = null): IOException("photo.operation-refused:$status")

/**
 * SEC06-D: map an error status to its refusal. A 429 with a valid
 * Retry-After becomes a rate-limit hint; 503 retains its hint on the
 * structured refusal. Malformed/absent values fall back to the
 * plain refusal (existing backoff applies).
 */
internal fun mapErrorStatus(code: Int, retryAfter: String?, nowMillis:Long=System.currentTimeMillis()): IOException {
    val parsed = if(code==429 || code==503) parsePrivacyRetryAfter(retryAfter,nowMillis) else null
    if(code==429 && parsed!=null) return ContributionRateLimited(parsed)
    return PhotoOperationRefused(code,retryAfterSeconds=parsed)
}

internal fun parsePrivacyRetryAfter(value:String?,nowMillis:Long):Long? {
    val raw=value?.trim()?.takeIf {it.length in 1..128} ?: return null
    if(raw.all {it in '0'..'9'}) return raw.toLongOrNull() ?: Long.MAX_VALUE
    return try {
        val at=java.time.ZonedDateTime.parse(raw,java.time.format.DateTimeFormatter.RFC_1123_DATE_TIME).toInstant().epochSecond
        maxOf(0,at-Math.floorDiv(nowMillis,1000))
    } catch(_:Exception) {null}
}
