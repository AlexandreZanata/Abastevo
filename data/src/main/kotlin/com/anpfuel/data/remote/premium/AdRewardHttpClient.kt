package com.anpfuel.data.remote.premium

import com.anpfuel.application.portable.AuthFlow
import com.anpfuel.data.remote.PhotoOperationRefused
import com.anpfuel.data.remote.PhotoProofTransport
import com.anpfuel.domain.premium.AdRewardIds
import com.anpfuel.domain.premium.AdRewardOffer
import com.anpfuel.domain.premium.AdRewardRead
import com.anpfuel.domain.premium.AdRewardReason
import com.anpfuel.domain.premium.AdRewardTicket
import com.anpfuel.domain.premium.AdRewardTicketState
import com.anpfuel.domain.premium.AdTicketIssue
import com.anpfuel.domain.repository.AdRewardGateway
import com.anpfuel.domain.repository.ContributionRateLimited
import java.io.IOException
import java.time.Instant
import java.util.concurrent.TimeUnit
import kotlin.coroutines.resume
import kotlin.coroutines.resumeWithException
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.withContext
import okhttp3.Call
import okhttp3.Callback
import okhttp3.HttpUrl.Companion.toHttpUrl
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import okhttp3.Response
import org.json.JSONObject

/** No live session for the owner of an ad request. */
internal class AdSignInRequired : IOException("ads.sign-in-required")

/** The live session belongs to another account than the request's owner. */
internal class AdOwnerChanged : IOException("ads.owner-changed")

private class AdOfferRefused(val status: Int) : IOException("ads.offer-refused:$status")

private val JSON = "application/json; charset=utf-8".toMediaType()
private const val BODY_BUDGET = 64L * 1024L + 1
private const val OFFER_PATH = "v1/premium/ad-rewards/offer"
private const val TICKET_PATH = "/v1/premium/ad-rewards/tickets"
private const val IDENTITY_CHANGED = "photo.identity-changed"

/**
 * Rewarded-ad offer and tickets (docs/product/payments/rewarded-ads.md).
 *
 * The offer read sends only the live session proof and, while confirming an
 * ad, the owner's own ticket ID. A ticket request adds an exact-body
 * signature by the device key bound to the account ([PhotoProofTransport]);
 * its operation ID is the idempotency key. Nothing here grants Premium.
 */
class AdRewardHttpClient internal constructor(
    http: OkHttpClient,
    baseUrl: String,
    private val session: suspend (owner: String) -> Pair<String, String>,
    private val signed: suspend (path: String, operationId: String, owner: String, body: JSONObject) -> JSONObject,
) : AdRewardGateway {

    private val origin = baseUrl.toHttpUrl()
    private val client = http.newBuilder().followRedirects(false).followSslRedirects(false)
        .retryOnConnectionFailure(false).callTimeout(20, TimeUnit.SECONDS).build()

    override suspend fun offer(owner: String, ticketId: String?): AdRewardRead {
        if (owner.isBlank() || (ticketId != null && !AdRewardIds.isValid(ticketId))) return AdRewardRead.Invalid
        val root = try {
            val (familyId, accessToken) = session(owner)
            val body = JSONObject().put("family_id", familyId).put("access_token", accessToken)
            if (ticketId != null) body.put("ticket_id", ticketId)
            post(body)
        } catch (cancelled: CancellationException) {
            throw cancelled
        } catch (_: AdSignInRequired) {
            return AdRewardRead.SignInRequired
        } catch (_: AdOwnerChanged) {
            return AdRewardRead.OwnerChanged
        } catch (refused: AdOfferRefused) {
            return when (refused.status) {
                400 -> AdRewardRead.Invalid
                401 -> AdRewardRead.SignInRequired
                403, 404 -> AdRewardRead.Denied
                else -> AdRewardRead.Unavailable
            }
        } catch (_: AdRewardJson.Malformed) {
            return AdRewardRead.Invalid
        } catch (_: Exception) {
            return AdRewardRead.Unavailable
        }
        return try {
            AdRewardRead.Ok(AdRewardJson.offer(root))
        } catch (_: Exception) {
            AdRewardRead.Invalid
        }
    }

    override suspend fun issueTicket(owner: String, operationId: String): AdTicketIssue {
        if (owner.isBlank() || !AdRewardIds.isValid(operationId)) return AdTicketIssue.Invalid
        val root = try {
            signed(TICKET_PATH, operationId, owner, JSONObject().put("operation_id", operationId))
        } catch (cancelled: CancellationException) {
            throw cancelled
        } catch (_: AdSignInRequired) {
            return AdTicketIssue.SignInRequired
        } catch (_: AdOwnerChanged) {
            return AdTicketIssue.OwnerChanged
        } catch (limited: ContributionRateLimited) {
            return AdTicketIssue.Limited(limited.retryAfterSeconds)
        } catch (refused: PhotoOperationRefused) {
            return when (refused.status) {
                400 -> AdTicketIssue.Invalid
                401 -> AdTicketIssue.SignInRequired
                403, 404, 409 -> AdTicketIssue.Denied
                429 -> AdTicketIssue.Limited(refused.retryAfterSeconds)
                else -> AdTicketIssue.Unavailable
            }
        } catch (failure: IOException) {
            return if (failure.message == IDENTITY_CHANGED) AdTicketIssue.OwnerChanged else AdTicketIssue.Unavailable
        } catch (_: Exception) {
            return AdTicketIssue.Unavailable
        }
        return try {
            val ticketId = root.opt("ticket_id") as? String ?: throw AdRewardJson.Malformed("ticket_id")
            val expiresAt = AdRewardJson.instant(root, "expires_at") ?: throw AdRewardJson.Malformed("expires_at")
            val offer = root.opt("offer") as? JSONObject ?: throw AdRewardJson.Malformed("offer")
            AdTicketIssue.Issued(ticketId, expiresAt, AdRewardJson.offer(offer))
        } catch (_: Exception) {
            AdTicketIssue.Invalid
        }
    }

    private suspend fun post(body: JSONObject): JSONObject = withContext(Dispatchers.IO) {
        val request = Request.Builder().url(origin.newBuilder().addPathSegments(OFFER_PATH).build())
            .header("Accept", "application/json")
            .header("Cache-Control", "no-store")
            .post(body.toString().toByteArray(Charsets.UTF_8).toRequestBody(JSON))
            .build()
        suspendCancellableCoroutine { continuation ->
            val call = client.newCall(request)
            continuation.invokeOnCancellation { call.cancel() }
            call.enqueue(object : Callback {
                override fun onFailure(call: Call, e: IOException) {
                    if (continuation.isActive) continuation.resumeWithException(e)
                }

                override fun onResponse(call: Call, response: Response) {
                    response.use {
                        if (!continuation.isActive) return
                        try {
                            if (response.code != 200) throw AdOfferRefused(response.code)
                            val source = response.body?.source() ?: throw IOException("ads.empty")
                            if (source.request(BODY_BUDGET)) throw AdRewardJson.Malformed("size")
                            val parsed = try {
                                JSONObject(source.readUtf8())
                            } catch (_: Exception) {
                                throw AdRewardJson.Malformed("body")
                            }
                            continuation.resume(parsed)
                        } catch (e: Exception) {
                            if (continuation.isActive) continuation.resumeWithException(e)
                        }
                    }
                }
            })
        }
    }

    companion object {
        /**
         * Production client: every call refreshes the session and refuses a
         * different account; ticket requests are signed with the device key
         * bound to [owner], exactly like store purchase verification.
         */
        fun create(http: OkHttpClient, baseUrl: String, proof: PhotoProofTransport, auth: AuthFlow): AdRewardHttpClient =
            AdRewardHttpClient(
                http = http,
                baseUrl = baseUrl,
                session = { owner ->
                    val live = translated { StorePurchaseHttpClient.liveSession(auth, owner) }
                    live.familyId to live.accessToken
                },
                signed = { path, operationId, owner, body ->
                    val live = translated { StorePurchaseHttpClient.liveSession(auth, owner) }
                    val scope = proof.localScope()
                    if (!scope.startsWith("account:$owner:")) throw AdOwnerChanged()
                    val doc = JSONObject(body.toString())
                        .put("family_id", live.familyId)
                        .put("access_token", live.accessToken)
                    proof.post(path, operationId, doc, scope)
                },
            )

        private inline fun <T> translated(block: () -> T): T = try {
            block()
        } catch (_: StoreSignInRequired) {
            throw AdSignInRequired()
        } catch (_: StoreOwnerChanged) {
            throw AdOwnerChanged()
        }
    }
}

/** Strict decoding of the offer shape; unknown extra fields are ignored. */
internal object AdRewardJson {
    class Malformed(part: String) : IOException("ads.invalid-$part")

    private const val MAX_WIRE_CHARS = 64

    fun offer(root: JSONObject): AdRewardOffer {
        val reason = string(root, "reason")
        val ticket = when {
            !root.has("ticket") || root.isNull("ticket") -> null
            else -> ticket(root.opt("ticket") as? JSONObject ?: throw Malformed("ticket"))
        }
        return try {
            AdRewardOffer(
                enabled = boolean(root, "enabled"),
                minutesPerAd = int(root, "minutes_per_ad"),
                dailyLimit = int(root, "daily_limit"),
                creditedToday = int(root, "credited_today"),
                openTickets = int(root, "open_tickets"),
                canRequest = boolean(root, "can_request"),
                reason = AdRewardReason.parse(reason),
                earnedUntil = instant(root, "earned_until"),
                dayResetsAt = instant(root, "day_resets_at"),
                ticket = ticket,
            )
        } catch (e: IllegalArgumentException) {
            throw Malformed("offer")
        }
    }

    private fun ticket(obj: JSONObject): AdRewardTicket = try {
        AdRewardTicket(
            id = string(obj, "ticket_id"),
            state = AdRewardTicketState.parse(string(obj, "state")),
            creditedMinutes = int(obj, "credited_minutes"),
        )
    } catch (e: IllegalArgumentException) {
        throw Malformed("ticket")
    }

    fun instant(obj: JSONObject, name: String): Instant? {
        if (!obj.has(name) || obj.isNull(name)) return null
        val raw = obj.opt(name) as? String ?: throw Malformed(name)
        return try {
            Instant.parse(raw)
        } catch (_: Exception) {
            throw Malformed(name)
        }
    }

    private fun string(obj: JSONObject, name: String): String {
        val value = obj.opt(name) as? String ?: throw Malformed(name)
        if (value.isEmpty() || value.length > MAX_WIRE_CHARS) throw Malformed(name)
        return value
    }

    private fun boolean(obj: JSONObject, name: String): Boolean = obj.opt(name) as? Boolean ?: throw Malformed(name)

    /** JSON integers only: strings, fractions and out-of-range numbers are refused. */
    private fun int(obj: JSONObject, name: String): Int = when (val value = obj.opt(name)) {
        is Int -> value
        is Long -> if (value in Int.MIN_VALUE..Int.MAX_VALUE) value.toInt() else throw Malformed(name)
        else -> throw Malformed(name)
    }
}
