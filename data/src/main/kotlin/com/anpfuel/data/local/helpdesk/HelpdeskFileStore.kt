package com.anpfuel.data.local.helpdesk

import android.content.ContentResolver
import android.content.Context
import android.media.MediaExtractor
import android.media.MediaFormat
import android.media.MediaMetadataRetriever
import android.net.Uri
import com.anpfuel.application.port.HelpdeskAttachmentFiles
import com.anpfuel.domain.helpdesk.HelpdeskAttachment
import com.anpfuel.domain.helpdesk.HelpdeskAttachmentRefused
import com.anpfuel.domain.helpdesk.HelpdeskFile
import com.anpfuel.domain.helpdesk.HelpdeskFileKind
import com.anpfuel.domain.helpdesk.HelpdeskRefusal
import com.anpfuel.domain.helpdesk.HelpdeskRules
import com.anpfuel.domain.helpdesk.HelpdeskVideo
import dagger.hilt.android.qualifiers.ApplicationContext
import java.io.ByteArrayOutputStream
import java.io.File
import java.io.IOException
import java.io.InputStream
import java.io.OutputStream
import java.io.RandomAccessFile
import java.security.MessageDigest
import java.util.UUID
import javax.inject.Inject
import javax.inject.Singleton
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.withContext

/**
 * Helpdesk files of this device, all under the cache directory, which the system never backs up.
 * Copies left behind by an unfinished report are removed when the app starts again, and after a day
 * at the latest while it keeps running.
 */
@Singleton
class HelpdeskFileStore @Inject constructor(
    @ApplicationContext private val context: Context,
) : HelpdeskAttachmentFiles {

    private val root: File get() = File(context.cacheDir, DIRECTORY)

    /**
     * Removes what an earlier run of the app left. Drafts, recordings and viewed files are only
     * remembered in memory, so at start nothing points at them. Only for the start of the app.
     */
    fun removeLeftovers() {
        root.deleteRecursively()
    }

    /** [prepareRecording] accepts only files made here. */
    override fun newRecording(): String = File(directory(), "screen-${UUID.randomUUID()}.mp4").path

    override suspend fun prepare(contentUri: String): HelpdeskAttachment = withContext(Dispatchers.IO) {
        sweep()
        val uri = Uri.parse(contentUri)
        if (uri.scheme != ContentResolver.SCHEME_CONTENT) refuse(HelpdeskRefusal.UNREADABLE)
        try {
            if (context.contentResolver.getType(uri).orEmpty().startsWith("video/")) video(uri) else picture(uri)
        } catch (_: IOException) {
            refuse(HelpdeskRefusal.UNREADABLE)
        } catch (_: SecurityException) {
            refuse(HelpdeskRefusal.UNREADABLE)
        }
    }

    override suspend fun prepareRecording(path: String): HelpdeskAttachment = withContext(Dispatchers.IO) {
        val file = own(path) ?: refuse(HelpdeskRefusal.UNREADABLE)
        if (!file.isFile || file.length() == 0L) refuse(HelpdeskRefusal.UNREADABLE)
        if (file.length() > HelpdeskRules.MAX_RECORDING_BYTES) refuse(HelpdeskRefusal.TOO_LARGE)
        recording(file)
    }

    override suspend fun part(attachment: HelpdeskAttachment, offset: Long, length: Int): ByteArray =
        withContext(Dispatchers.IO) {
            val file = own(attachment.path) ?: throw IOException("helpdesk.attachment-missing")
            ByteArray(length).also { bytes ->
                RandomAccessFile(file, "r").use { input ->
                    input.seek(offset)
                    input.readFully(bytes)
                }
            }
        }

    override suspend fun download(file: HelpdeskFile, fetch: suspend (OutputStream) -> Unit): String =
        withContext(Dispatchers.IO) {
            sweep()
            val extension = if (file.kind == HelpdeskFileKind.PICTURE) "jpg" else "mp4"
            val target = File(directory(), "view-${UUID.randomUUID()}.$extension")
            var complete = false
            try {
                target.outputStream().use { fetch(it) }
                complete = true
                target.path
            } finally {
                if (!complete) target.delete()
            }
        }

    override suspend fun discard(path: String) {
        withContext(Dispatchers.IO) { own(path)?.delete() }
    }

    override suspend fun clear() {
        withContext(Dispatchers.IO) { root.deleteRecursively() }
    }

    private suspend fun picture(uri: Uri): HelpdeskAttachment {
        val source = open(uri).use { input ->
            val output = ByteArrayOutputStream()
            bounded(input, output, MAX_PICTURE_SOURCE_BYTES)
            output.toByteArray()
        }
        val jpeg = HelpdeskPictures.convert(source)
        val file = File(directory(), "picture-${UUID.randomUUID()}.jpg")
        file.writeBytes(jpeg.bytes)
        return HelpdeskAttachment(
            path = file.path,
            kind = HelpdeskFileKind.PICTURE,
            bytes = jpeg.bytes.size.toLong(),
            sha256 = hex(MessageDigest.getInstance("SHA-256").digest(jpeg.bytes)),
            width = jpeg.width,
            height = jpeg.height,
            durationMillis = 0,
        )
    }

    private suspend fun video(uri: Uri): HelpdeskAttachment {
        val file = File(directory(), "video-${UUID.randomUUID()}.mp4")
        var accepted = false
        try {
            open(uri).use { input -> file.outputStream().use { bounded(input, it, HelpdeskRules.MAX_RECORDING_BYTES) } }
            return recording(file).also { accepted = true }
        } finally {
            if (!accepted) file.delete()
        }
    }

    private fun recording(file: File): HelpdeskAttachment {
        if (!HelpdeskMp4.accepts(file)) refuse(HelpdeskRefusal.NOT_SUPPORTED)
        val video = inspect(file)
        HelpdeskRules.refusalOf(video)?.let(::refuse)
        return HelpdeskAttachment(
            path = file.path,
            kind = HelpdeskFileKind.RECORDING,
            bytes = file.length(),
            sha256 = sha256(file),
            width = video.width,
            height = video.height,
            durationMillis = video.durationMillis,
        )
    }

    private fun inspect(file: File): HelpdeskVideo {
        val extractor = MediaExtractor()
        val retriever = MediaMetadataRetriever()
        return try {
            extractor.setDataSource(file.path)
            retriever.setDataSource(file.path)
            val formats = (0 until extractor.trackCount).map(extractor::getTrackFormat)
            fun typed(prefix: String) = formats.filter { it.getString(MediaFormat.KEY_MIME).orEmpty().startsWith(prefix) }
            val video = typed("video/")
            val frame = video.firstOrNull()
            val width = frame?.getInteger(MediaFormat.KEY_WIDTH) ?: 0
            val height = frame?.getInteger(MediaFormat.KEY_HEIGHT) ?: 0
            val rotation = retriever.extractMetadata(MediaMetadataRetriever.METADATA_KEY_VIDEO_ROTATION)?.toIntOrNull() ?: 0
            HelpdeskVideo(
                durationMillis = retriever.extractMetadata(MediaMetadataRetriever.METADATA_KEY_DURATION)?.toLongOrNull() ?: 0,
                videoTypes = video.map { it.getString(MediaFormat.KEY_MIME).orEmpty() },
                audioTypes = typed("audio/").map { it.getString(MediaFormat.KEY_MIME).orEmpty() },
                width = if (rotation % 180 == 0) width else height,
                height = if (rotation % 180 == 0) height else width,
            )
        } catch (_: Exception) {
            refuse(HelpdeskRefusal.UNREADABLE)
        } finally {
            extractor.release()
            retriever.release()
        }
    }

    private fun open(uri: Uri): InputStream =
        context.contentResolver.openInputStream(uri) ?: refuse(HelpdeskRefusal.UNREADABLE)

    private suspend fun bounded(input: InputStream, output: OutputStream, max: Long) {
        val buffer = ByteArray(64 * 1024)
        var total = 0L
        while (true) {
            kotlin.coroutines.coroutineContext.ensureActive()
            val count = input.read(buffer)
            if (count < 0) break
            total += count
            if (total > max) refuse(HelpdeskRefusal.TOO_LARGE)
            output.write(buffer, 0, count)
        }
    }

    private fun sha256(file: File): String {
        val digest = MessageDigest.getInstance("SHA-256")
        file.inputStream().use { input ->
            val buffer = ByteArray(64 * 1024)
            while (true) {
                val count = input.read(buffer)
                if (count < 0) break
                digest.update(buffer, 0, count)
            }
        }
        return hex(digest.digest())
    }

    private fun hex(bytes: ByteArray): String = bytes.joinToString("") { "%02x".format(it) }

    private fun directory(): File = root.also { it.mkdirs() }

    private fun own(path: String): File? =
        File(path).takeIf { it.canonicalFile.parentFile == root.canonicalFile }

    private fun sweep() {
        val oldest = System.currentTimeMillis() - KEEP_MILLIS
        root.listFiles()?.filter { it.lastModified() < oldest }?.forEach { it.delete() }
    }

    private fun refuse(reason: HelpdeskRefusal): Nothing = throw HelpdeskAttachmentRefused(reason)

    private companion object {
        const val DIRECTORY = "helpdesk"
        const val MAX_PICTURE_SOURCE_BYTES = 48L * 1024 * 1024
        const val KEEP_MILLIS = 24L * 60 * 60 * 1000
    }
}
