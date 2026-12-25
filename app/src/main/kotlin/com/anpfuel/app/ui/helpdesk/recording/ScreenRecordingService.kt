package com.anpfuel.app.ui.helpdesk.recording

import android.app.Activity
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.hardware.display.DisplayManager
import android.hardware.display.VirtualDisplay
import android.media.MediaRecorder
import android.media.projection.MediaProjection
import android.media.projection.MediaProjectionManager
import android.os.Build
import android.os.Handler
import android.os.IBinder
import android.os.Looper
import android.util.DisplayMetrics
import android.view.WindowManager
import androidx.core.app.NotificationCompat
import androidx.core.app.NotificationManagerCompat
import androidx.core.app.ServiceCompat
import com.anpfuel.app.R
import com.anpfuel.app.notification.HelpdeskOpenRequest
import com.anpfuel.domain.helpdesk.HelpdeskRules
import java.io.File

/**
 * Records the screen, without sound, into a private file for a report (B-BR-HELP-09). The system's
 * permission comes first, a notification with a stop button stays while it records, and it stops by
 * itself at the duration or size limit. Nothing leaves the device from here.
 */
class ScreenRecordingService : Service() {
    private val handler = Handler(Looper.getMainLooper())
    private val timeLimit = Runnable { finish() }
    private var projection: MediaProjection? = null
    private var recorder: MediaRecorder? = null
    private var display: VirtualDisplay? = null
    private var target = ""
    private var path = ""
    private var recording = false

    override fun onBind(intent: Intent?): IBinder? = null

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        if (intent?.action == ACTION_START && !recording) {
            start(intent)
        } else if (intent?.action == ACTION_STOP) {
            finish()
        }
        if (!recording) stopSelf()
        return START_NOT_STICKY
    }

    private fun start(intent: Intent) {
        target = intent.getStringExtra(EXTRA_TARGET).orEmpty()
        path = intent.getStringExtra(EXTRA_PATH).orEmpty()
        val resultCode = intent.getIntExtra(EXTRA_RESULT_CODE, Activity.RESULT_CANCELED)
        @Suppress("DEPRECATION")
        val grant = intent.getParcelableExtra<Intent>(EXTRA_RESULT_DATA)
        try {
            // The projection may only be taken while this service is in the foreground with its type.
            ServiceCompat.startForeground(
                this,
                NOTIFICATION_ID,
                recordingNotification(),
                if (Build.VERSION.SDK_INT >= 29) ServiceInfo.FOREGROUND_SERVICE_TYPE_MEDIA_PROJECTION else 0,
            )
            val manager = getSystemService(MediaProjectionManager::class.java)
            val granted = checkNotNull(manager.getMediaProjection(resultCode, checkNotNull(grant)))
            projection = granted
            granted.registerCallback(object : MediaProjection.Callback() {
                override fun onStop() = finish()
            }, handler)
            record(granted)
            recording = true
            ScreenRecordingState.set(ScreenRecordingStatus.Recording(target))
            handler.postDelayed(timeLimit, HelpdeskRules.MAX_RECORDING_MILLIS)
        } catch (_: Exception) {
            release()
            File(path).delete()
            ScreenRecordingState.set(ScreenRecordingStatus.Failed(target))
            ServiceCompat.stopForeground(this, ServiceCompat.STOP_FOREGROUND_REMOVE)
        }
    }

    private fun record(granted: MediaProjection) {
        val screen = screenSize()
        val (width, height) = HelpdeskRules.recordingFrame(screen.first, screen.second)
        @Suppress("DEPRECATION")
        val encoder = if (Build.VERSION.SDK_INT >= 31) MediaRecorder(this) else MediaRecorder()
        recorder = encoder
        encoder.setVideoSource(MediaRecorder.VideoSource.SURFACE)
        encoder.setOutputFormat(MediaRecorder.OutputFormat.MPEG_4)
        encoder.setVideoEncoder(MediaRecorder.VideoEncoder.H264)
        encoder.setVideoSize(width, height)
        encoder.setVideoFrameRate(FRAME_RATE)
        encoder.setVideoEncodingBitRate(BIT_RATE)
        encoder.setMaxDuration(HelpdeskRules.MAX_RECORDING_MILLIS.toInt())
        encoder.setMaxFileSize(HelpdeskRules.RECORDER_MAX_BYTES)
        encoder.setOutputFile(path)
        encoder.setOnInfoListener { _, what, _ ->
            if (what == MediaRecorder.MEDIA_RECORDER_INFO_MAX_DURATION_REACHED ||
                what == MediaRecorder.MEDIA_RECORDER_INFO_MAX_FILESIZE_REACHED
            ) {
                finish()
            }
        }
        encoder.setOnErrorListener { _, _, _ -> finish() }
        encoder.prepare()
        display = granted.createVirtualDisplay(
            "abastevo-report", width, height, resources.configuration.densityDpi,
            DisplayManager.VIRTUAL_DISPLAY_FLAG_AUTO_MIRROR, encoder.surface, null, null,
        )
        encoder.start()
    }

    private fun screenSize(): Pair<Int, Int> {
        val window = getSystemService(WindowManager::class.java)
        if (Build.VERSION.SDK_INT >= 30) {
            val bounds = window.maximumWindowMetrics.bounds
            return bounds.width() to bounds.height()
        }
        val metrics = DisplayMetrics()
        @Suppress("DEPRECATION")
        window.defaultDisplay.getRealMetrics(metrics)
        return metrics.widthPixels to metrics.heightPixels
    }

    private fun finish() {
        if (!recording) return
        recording = false
        handler.removeCallbacks(timeLimit)
        // Stopping before the first frame throws and leaves an unplayable file.
        val playable = runCatching { checkNotNull(recorder).stop() }.isSuccess && File(path).length() > 0
        release()
        if (playable) {
            ScreenRecordingState.set(ScreenRecordingStatus.Finished(target, path))
        } else {
            File(path).delete()
            ScreenRecordingState.set(ScreenRecordingStatus.Failed(target))
        }
        ServiceCompat.stopForeground(this, ServiceCompat.STOP_FOREGROUND_REMOVE)
        if (playable) announce()
        stopSelf()
    }

    private fun release() {
        runCatching { display?.release() }
        runCatching { recorder?.release() }
        runCatching { projection?.stop() }
        display = null
        recorder = null
        projection = null
    }

    override fun onDestroy() {
        finish()
        super.onDestroy()
    }

    private fun recordingNotification(): Notification {
        val stop = PendingIntent.getService(
            this, 0, stopIntent(this), PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
        )
        return builder()
            .setContentTitle(getString(R.string.helpdesk_record_active))
            .setOngoing(true)
            .setContentIntent(open())
            .addAction(0, getString(R.string.helpdesk_record_stop), stop)
            .setForegroundServiceBehavior(NotificationCompat.FOREGROUND_SERVICE_IMMEDIATE)
            .build()
    }

    private fun announce() {
        val notification = builder()
            .setContentTitle(getString(R.string.helpdesk_record_ready_title))
            .setContentText(getString(R.string.helpdesk_record_ready_notification))
            .setContentIntent(open())
            .setAutoCancel(true)
            .build()
        try {
            NotificationManagerCompat.from(this).notify(READY_NOTIFICATION_ID, notification)
        } catch (_: SecurityException) {
            // The permission may have been withdrawn while recording; the screen still shows the result.
        }
    }

    private fun builder(): NotificationCompat.Builder {
        if (Build.VERSION.SDK_INT >= 26) {
            getSystemService(NotificationManager::class.java).createNotificationChannel(
                NotificationChannel(CHANNEL_ID, getString(R.string.helpdesk_record_channel), NotificationManager.IMPORTANCE_LOW),
            )
        }
        return NotificationCompat.Builder(this, CHANNEL_ID).setSmallIcon(android.R.drawable.presence_video_online)
    }

    private fun open(): PendingIntent = PendingIntent.getActivity(
        this, OPEN_REQUEST_CODE, HelpdeskOpenRequest.intent(this, target),
        PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
    )

    companion object {
        private const val ACTION_START = "com.anpfuel.action.SCREEN_RECORDING_START"
        private const val ACTION_STOP = "com.anpfuel.action.SCREEN_RECORDING_STOP"
        private const val EXTRA_TARGET = "target"
        private const val EXTRA_PATH = "path"
        private const val EXTRA_RESULT_CODE = "result_code"
        private const val EXTRA_RESULT_DATA = "result_data"
        private const val CHANNEL_ID = "helpdesk-recording"
        private const val NOTIFICATION_ID = 4203
        private const val READY_NOTIFICATION_ID = 4204
        private const val OPEN_REQUEST_CODE = 0x4844
        private const val FRAME_RATE = 30

        /** 90 seconds at this rate stay well under the size limit. */
        private const val BIT_RATE = 1_500_000

        /** [resultCode] and [grant] are what the system's screen capture dialog answered. */
        fun startIntent(context: Context, target: String, path: String, resultCode: Int, grant: Intent): Intent =
            Intent(context, ScreenRecordingService::class.java).setAction(ACTION_START)
                .putExtra(EXTRA_TARGET, target)
                .putExtra(EXTRA_PATH, path)
                .putExtra(EXTRA_RESULT_CODE, resultCode)
                .putExtra(EXTRA_RESULT_DATA, grant)

        fun stopIntent(context: Context): Intent =
            Intent(context, ScreenRecordingService::class.java).setAction(ACTION_STOP)
    }
}
