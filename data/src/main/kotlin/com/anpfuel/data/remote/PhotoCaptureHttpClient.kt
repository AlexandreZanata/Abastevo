package com.anpfuel.data.remote

import com.anpfuel.application.port.CaptureFix
import com.anpfuel.application.port.PhotoCaptureGate
import com.anpfuel.application.port.PhotoCapturePermission
import com.anpfuel.application.port.PresenceEvidence
import java.io.IOException
import java.time.Instant
import java.util.UUID
import javax.inject.Inject
import javax.inject.Singleton
import org.json.JSONObject

@Singleton
class PhotoCaptureHttpClient @Inject constructor(
    private val transport: PhotoProofTransport,
    private val presence: PresenceEvidence = PresenceEvidence.NONE,
): PhotoCaptureGate {
    companion object {
        /**
         * Phones may trail the server clock by seconds (observed ~2s on
         * device while staging had just issued the receipt). Without
         * leeway a valid server-signed receipt is refused as invalid and
         * the UI reports a misleading proximity block. 60s mirrors JWT
         * issuance leeway; expiry and currency checks stay strict.
         */
        const val ISSUED_AT_LEEWAY_MILLIS = 60_000L
        private const val STANDARD_WINDOW_MILLIS = 120_000L
        private const val SYSTEM_WINDOW_MILLIS = 600_000L
        private const val REQUEST_INVALID = "community.capture-invalid"
        private const val LOCATION_REFUSED = "community.location-forged"
    }
    override fun isCurrent(permission: PhotoCapturePermission): Boolean =
        permission.origin == transport.origin && permission.ownerScope == transport.ownerScope()

    override suspend fun locationReady(): Boolean = presence.ready()

    override suspend fun authorizeCommunity(stationId: String, clientCaptureId: String): PhotoCapturePermission =
        request(stationId, clientCaptureId, systemCamera = false)

    override suspend fun authorizeSystemCamera(stationId: String, clientCaptureId: String): PhotoCapturePermission =
        request(stationId, clientCaptureId, systemCamera = true)

    private suspend fun request(stationId: String, clientCaptureId: String, systemCamera: Boolean): PhotoCapturePermission {
        require(UUID.fromString(stationId).toString() == stationId.lowercase())
        val scope = transport.identityScope()
        suspend fun post(system: Boolean, fix: CaptureFix?): PhotoCapturePermission {
            val body = JSONObject().put("client_capture_id", clientCaptureId).put("station_id", stationId)
            if (system) body.put("system_camera", true)
            if (fix != null) body.put("location", evidence(fix))
            val response = transport.post("/v1/photo-captures", clientCaptureId, body, scope)
            return decode(response, stationId, scope, system).copy(locationSent = fix != null)
        }
        // Old servers reject unknown fields before reserving the idempotency key.
        // Neither an uncertain outcome nor an authorization error permits a second write.
        fun refusedField(failure: PhotoOperationRefused, vararg codes: String) =
            failure.status == 400 && failure.code in codes && transport.ownerScope() == scope

        val fix = presence.fixForReceipt()
        if (fix != null) {
            try {
                return post(systemCamera, fix)
            } catch (failure: PhotoOperationRefused) {
                // B-BR-COIN-03: a position never costs the photo. A refused one also reserved nothing.
                if (!refusedField(failure, REQUEST_INVALID, LOCATION_REFUSED)) throw failure
            }
        }
        return try {
            post(systemCamera, null)
        } catch (failure: PhotoOperationRefused) {
            if (!systemCamera || !refusedField(failure, REQUEST_INVALID)) throw failure
            post(false, null)
        }
    }

    /** The server derives a band from it and keeps nothing else. */
    private fun evidence(fix: CaptureFix): JSONObject =
        JSONObject().put("verdict","VERIFIED").put("permission_granted",fix.permissionGranted)
            .put("has_fix",true).put("source_info_present",fix.sourceInfoPresent).put("simulated",fix.simulated)
            .put("accuracy_m",fix.accuracyMeters).put("manual",false)
            .put("captured_at",Instant.ofEpochMilli(fix.capturedAtMillis).toString())
            .put("lat",fix.latitude).put("lon",fix.longitude)

    override suspend fun authorize(stationId: String,clientCaptureId: String,fix: CaptureFix): PhotoCapturePermission {
        require(UUID.fromString(stationId).toString()==stationId.lowercase())
        val scope=transport.identityScope()
        val result=transport.post("/v1/photo-captures",clientCaptureId,JSONObject()
            .put("client_capture_id",clientCaptureId).put("station_id",stationId).put("location",evidence(fix)))
        return decode(result, stationId, scope)
    }

    private fun decode(
        result: JSONObject,
        stationId: String,
        scope: String,
        systemCamera: Boolean = false,
    ): PhotoCapturePermission {
        val expectedPolicy = "photo-capture-community-v2"
        if(result.optString("policy_version")!=expectedPolicy) throw PhotoCapturePolicyUnavailable()
        val receipt=PhotoCapturePermission(result.getString("capture_id"),result.getString("station_id"),
            Instant.parse(result.getString("issued_at")).toEpochMilli(),Instant.parse(result.getString("camera_expires_at")).toEpochMilli(),
            Instant.parse(result.getString("expires_at")).toEpochMilli(),scope,transport.origin)
        val cameraWindow = receipt.cameraExpiresAtMillis - receipt.issuedAtMillis
        val validWindow = cameraWindow in 1..STANDARD_WINDOW_MILLIS ||
            (systemCamera && cameraWindow == SYSTEM_WINDOW_MILLIS)
        if(!isCurrent(receipt) || receipt.stationId!=stationId || !validWindow ||
            receipt.expiresAtMillis-receipt.issuedAtMillis !in 1..86400000 ||
            receipt.expiresAtMillis <= receipt.cameraExpiresAtMillis ||
            receipt.issuedAtMillis - System.currentTimeMillis() > ISSUED_AT_LEEWAY_MILLIS ||
            System.currentTimeMillis()>=receipt.cameraExpiresAtMillis) throw IOException("photo.invalid-permission")
        UUID.fromString(receipt.captureId)
        return receipt
    }
}

/** Old/unknown fresh policies are recoverable service incompatibility, never a GPS refusal. */
class PhotoCapturePolicyUnavailable: IOException("photo.policy-unavailable")
