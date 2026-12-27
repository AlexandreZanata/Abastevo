package com.anpfuel.app.ui.map

import java.io.ByteArrayOutputStream
import java.io.InputStream
import java.io.OutputStream
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.withContext

/** The system picker can return an unreadable URI or a provider can fail on close. */
internal object SavedDocument {
    suspend fun read(limit: Int, open: () -> InputStream?): ByteArray? = withContext(Dispatchers.IO) {
        try {
            open()?.use { input ->
                val bytes = ByteArrayOutputStream()
                val buffer = ByteArray(16 * 1024)
                while (true) {
                    ensureActive()
                    val size = input.read(buffer)
                    if (size == -1) break
                    if (size <= 0 || size > limit - bytes.size()) return@use null
                    bytes.write(buffer, 0, size)
                }
                if (bytes.size() == 0) null else bytes.toByteArray()
            }
        } catch (cancelled: CancellationException) {
            throw cancelled
        } catch (_: Exception) {
            null
        }
    }

    suspend fun write(bytes: ByteArray, open: () -> OutputStream?): Boolean = withContext(Dispatchers.IO) {
        try {
            val stream = open() ?: return@withContext false
            stream.use {
                ensureActive()
                it.write(bytes)
            }
            true
        } catch (cancelled: CancellationException) {
            throw cancelled
        } catch (_: Exception) {
            false
        }
    }
}
