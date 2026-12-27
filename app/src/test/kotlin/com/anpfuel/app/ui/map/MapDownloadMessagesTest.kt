package com.anpfuel.app.ui.map

import com.anpfuel.app.R
import java.io.File
import javax.xml.parsers.DocumentBuilderFactory
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

/** BUC-MAP-05, B-BR-MAP-DL-PROGRESS-01: package completion and map activation are distinct. */
class MapDownloadMessagesTest {
    private val cases = mapOf(
        "activation-pending" to R.string.map_needs_activation,
        "in-use" to R.string.map_downloads_in_use,
        "map-distribution-unconfigured" to R.string.map_dist_unconfigured,
        "map-region-unknown" to R.string.map_region_unknown,
        "map-region-mismatch" to R.string.map_download_region_mismatch,
        "load-failed" to R.string.map_download_load_failed,
        "network-offline" to R.string.map_download_network,
        "network" to R.string.map_download_network,
        "check-failed" to R.string.map_download_check_failed,
        "map-manifest-failed" to R.string.map_download_check_failed,
        "map-manifest-empty" to R.string.map_download_catalog_invalid,
        "map-manifest-too-large" to R.string.map_download_catalog_invalid,
        "download-failed" to R.string.map_download_failed,
        "observe-failed" to R.string.map_download_status_failed,
        "delete-failed" to R.string.map_download_delete_failed,
        "map-storage-full" to R.string.map_download_storage_full,
        "map-publish-failed" to R.string.map_download_save_failed,
        "package-digest-mismatch" to R.string.map_download_verify_failed,
        "digest-mismatch" to R.string.map_download_verify_failed,
        "package-too-large" to R.string.map_download_verify_failed,
        "package-publish-mismatch" to R.string.map_download_verify_failed,
        "package-range-mismatch" to R.string.map_download_resume_failed,
        "range-mismatch" to R.string.map_download_resume_failed,
        "missing-final" to R.string.map_download_file_missing,
        "unsupported-data-version" to R.string.map_download_incompatible,
        "unsupported-package-layout" to R.string.map_download_incompatible,
        "unknown-generation" to R.string.map_download_version_missing,
        "http-404" to R.string.map_download_version_missing,
        "http-503" to R.string.map_download_service_unavailable,
        "future-condition" to R.string.map_download_action_failed,
    )

    @Test
    fun `the download screen and package rows explain their status in the app language`() {
        cases.forEach { (code, expected) -> assertEquals(expected, mapDownloadMessage(code), code) }
        assertEquals(R.string.map_download_action_failed, mapDownloadMessage(null))
    }

    @Test
    fun `each language distinguishes pending activation from a published map and from a failed download`() {
        val resources = sequenceOf("src/main/res", "app/src/main/res").map(::File).first(File::isDirectory)
        val folders = resources.listFiles { dir -> File(dir, "strings.xml").isFile }!!
        assertEquals(8, folders.size)
        val labels = cases.values.toSet() + setOf(
            R.string.map_published, R.string.map_download_address_missing,
            R.string.map_download_verification_missing, R.string.map_download_verification_invalid,
        )
        val keys = labels.map { id -> R.string::class.java.fields.single { it.getInt(null) == id }.name }
        folders.forEach { dir ->
            val nodes = DocumentBuilderFactory.newInstance().newDocumentBuilder()
                .parse(File(dir, "strings.xml")).getElementsByTagName("string")
            val strings = (0 until nodes.length).associate { index ->
                val row = nodes.item(index)
                row.attributes.getNamedItem("name").nodeValue to row.textContent
            }
            val translations = keys.map { key ->
                strings.getValue(key).also { text ->
                    assertTrue(text.isNotBlank(), "${dir.name}/$key")
                    assertFalse(text in cases || "map_dist_" in text, "${dir.name}/$key")
                }
            }
            assertEquals(keys.size, translations.toSet().size, dir.name)
        }
    }
}
