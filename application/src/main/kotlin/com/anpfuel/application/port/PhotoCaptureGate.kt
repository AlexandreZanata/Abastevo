package com.anpfuel.application.port

/** Transient OS fix: never persisted, logged or queued. */
data class CaptureFix(
    val latitude: Double,
    val longitude: Double,
    val accuracyMeters: Double,
    val capturedAtMillis: Long,
    val permissionGranted: Boolean,
    val sourceInfoPresent: Boolean,
    val simulated: Boolean,
)

fun interface CaptureLocationSource {
    suspend fun freshFix(): CaptureFix?
}

data class PhotoCapturePermission(
    val captureId: String,
    val stationId: String,
    val issuedAtMillis: Long,
    val cameraExpiresAtMillis: Long,
    val expiresAtMillis: Long,
    val ownerScope: String,
    val origin: String,
    val developmentPreview: Boolean = false,
    /** The server accepted location evidence with this receipt; it is not the band that it derived. */
    val locationSent: Boolean = false,
) {
    /** Only the phone's own camera app gets a window longer than two minutes. */
    val forSystemCamera: Boolean get() = cameraExpiresAtMillis - issuedAtMillis > 120_000L
}

/** The current position for a receipt, waiting at most [waitMillis]; null without permission or fix. */
fun interface PresenceFixSource {
    suspend fun currentFix(waitMillis: Long): CaptureFix?

    /** Keeps the phone looking for its position until it is cancelled, so that [currentFix] has one. It hands out nothing. */
    suspend fun keepLooking() = Unit
}

/**
 * B-BR-COIN-03: the fix that goes with a photo receipt, or null when the
 * request must stay without location. It never throws for a missing fix.
 */
fun interface PresenceEvidence {
    suspend fun fixForReceipt(): CaptureFix?

    /** [fixForReceipt] would give a fix at once. */
    suspend fun ready(): Boolean = false

    /**
     * Runs while the camera is open and ends with it: a first fix often takes
     * longer than the shutter may wait. Nothing happens for who sends no location.
     */
    suspend fun whileCameraOpen() = Unit

    companion object {
        val NONE = PresenceEvidence { null }
    }
}

interface PhotoCaptureGate {
    suspend fun authorizeCommunity(stationId: String, clientCaptureId: String): PhotoCapturePermission =
        throw UnsupportedOperationException("community capture unavailable")
    /** The system camera cannot recheck a receipt at its own shutter. */
    suspend fun authorizeSystemCamera(stationId: String, clientCaptureId: String): PhotoCapturePermission =
        authorizeCommunity(stationId, clientCaptureId)
    fun isCurrent(permission: PhotoCapturePermission): Boolean
    /** A receipt asked for now would carry a location, without waiting for one. */
    suspend fun locationReady(): Boolean = false
    suspend fun authorize(stationId: String, clientCaptureId: String, fix: CaptureFix): PhotoCapturePermission
}

/** Client rejection only; the signed backend/PostGIS decision remains authoritative. */
fun CaptureFix.isEligibleForPhotoCapture(nowMillis: Long): Boolean =
    permissionGranted && sourceInfoPresent && !simulated &&
        latitude.isFinite() && latitude in -90.0..90.0 &&
        longitude.isFinite() && longitude in -180.0..180.0 &&
        accuracyMeters.isFinite() && accuracyMeters in 0.0..100.0 &&
        capturedAtMillis > 0 && capturedAtMillis <= nowMillis &&
        nowMillis - capturedAtMillis <= 120_000
