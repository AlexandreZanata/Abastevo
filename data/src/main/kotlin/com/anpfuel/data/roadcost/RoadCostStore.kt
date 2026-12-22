package com.anpfuel.data.roadcost

import java.io.File
import java.io.IOException
import java.security.MessageDigest
import org.json.JSONException
import org.json.JSONObject

/**
 * Last good copy of each public payload. The body and its record are two files;
 * the record carries the body's hash, so an interrupted write reads as no copy.
 */
internal class RoadCostStore(private val directory: File) {

    data class Entry(val body: String, val etag: String?, val checkedAt: Long)

    fun load(name: String): Entry? = synchronized(LOCK) {
        try {
            val record = JSONObject(record(name).readText())
            val body = body(name).readText()
            if (record.getString("sha256") != hash(body)) return null
            Entry(body, record.optString("etag").ifEmpty { null }, record.getLong("checked_at"))
        } catch (_: IOException) {
            null
        } catch (_: JSONException) {
            null
        }
    }

    fun save(name: String, body: String, etag: String?, checkedAt: Long) = synchronized(LOCK) {
        directory.mkdirs()
        write(body(name), body)
        write(record(name), recordOf(body, etag, checkedAt))
        prune()
    }

    /** The server confirmed the copy; only the date changes. */
    fun touch(name: String, entry: Entry, checkedAt: Long) = synchronized(LOCK) {
        write(record(name), recordOf(entry.body, entry.etag, checkedAt))
    }

    private fun recordOf(body: String, etag: String?, checkedAt: Long): String =
        JSONObject().put("sha256", hash(body)).put("checked_at", checkedAt).put("etag", etag.orEmpty()).toString()

    private fun prune() {
        directory.listFiles { file -> file.name.startsWith(TRIP_PREFIX) && file.name.endsWith(BODY_SUFFIX) }
            .orEmpty()
            .sortedWith(compareByDescending<File> { it.lastModified() }.thenByDescending { it.name })
            .drop(MAX_TRIPS)
            .forEach { body ->
                record(body.name.removeSuffix(BODY_SUFFIX)).delete()
                body.delete()
            }
    }

    private fun write(target: File, text: String) {
        val temporary = File(directory, "${target.name}.tmp")
        temporary.writeText(text)
        if (!temporary.renameTo(target)) {
            temporary.delete()
            throw IOException("Road cost copy could not be saved")
        }
    }

    private fun body(name: String) = File(directory, "$name$BODY_SUFFIX")

    private fun record(name: String) = File(directory, "$name.meta")

    private fun hash(text: String): String =
        MessageDigest.getInstance("SHA-256").digest(text.toByteArray()).joinToString("") { "%02x".format(it) }

    companion object {
        const val TRIP_PREFIX = "trip-"
        const val MAX_TRIPS = 20
        private const val BODY_SUFFIX = ".json"
        private val LOCK = Any()
    }
}
