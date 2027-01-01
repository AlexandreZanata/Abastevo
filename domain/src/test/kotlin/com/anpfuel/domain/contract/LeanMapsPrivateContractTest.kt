package com.anpfuel.domain.contract

import com.anpfuel.domain.map.AssistantPin
import com.anpfuel.domain.map.MapAssistant
import com.anpfuel.domain.map.MapService
import com.anpfuel.domain.map.saved.GeoPoint
import com.anpfuel.domain.map.saved.KmzReader
import com.anpfuel.domain.map.saved.SavedValidationException
import java.io.ByteArrayOutputStream
import java.util.zip.ZipEntry
import java.util.zip.ZipOutputStream
import org.junit.jupiter.api.Test

/** Saved places and the assistant against contracts/lean/Abastevo/Rules/MapsSaved.lean and MapsAssistant.lean. */
class LeanMapsPrivateContractTest {
    /** The other axis is zero, so only the text of the case is judged. */
    @Test
    fun theTextOfACoordinate() = LeanContract.replay("maps/saved-coordinate") {
        val text = it["text"] as String
        mapOf(
            "lat" to accepted { GeoPoint.parse(text, "0").latMicro },
            "lon" to accepted { GeoPoint.parse("0", text).lonMicro },
        )
    }

    /** Each entry holds its own position, so the answer says which one was read. */
    @Test
    fun theDocumentOfAnArchive() = LeanContract.replay("maps/shared-archive") { input ->
        val file = ByteArrayOutputStream()
        ZipOutputStream(file).use { zip ->
            (input["names"] as List<*>).forEachIndexed { at, name ->
                zip.putNextEntry(ZipEntry(name as String))
                if (!name.endsWith("/")) zip.write(at.toString().toByteArray())
                zip.closeEntry()
            }
        }
        try {
            mapOf("read" to KmzReader.readKml(file.toByteArray()).decodeToString().toLong())
        } catch (refused: SavedValidationException) {
            mapOf("refused" to refused.code)
        }
    }

    @Test
    fun theCityThatLeaves() = LeanContract.replay("maps/assistant-city") {
        MapAssistant.city(it["label"] as String, consent = it["consent"] as Boolean)
    }

    @Test
    fun theReplyOfAnAssistant() = LeanContract.replay("maps/assistant-reply") { input ->
        val pins = (input["pins"] as List<*>).map { it as Map<*, *> }.map {
            AssistantPin(
                uuid = it["id"].toString(), name = it["name"] as String, legalName = it["legal"] as String?,
                fuel = it["fuel"] as Boolean, charging = it["charging"] as Boolean,
            )
        }
        val reply = input["reply"] as String
        val service = if (input["charging"] == true) MapService.CHARGING else MapService.FUEL
        mapOf(
            "name" to MapAssistant.placeName(reply),
            "found" to MapAssistant.lookup(reply, service, pins.asSequence())?.map(String::toLong),
        )
    }

    /** Only the refusals of the saved places count: another exception is a defect and stays visible. */
    private fun accepted(build: () -> Long): Long? = try {
        build()
    } catch (_: SavedValidationException) {
        null
    }
}
