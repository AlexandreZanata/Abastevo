package com.anpfuel.data.roadcost

import com.anpfuel.data.remote.roadcost.VehicleReferenceJson
import java.io.File
import org.json.JSONObject
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

/** A missing or unreadable seed is silent on the device, so it must fail here. */
class ShippedRoadCostsTest {
    private fun shipped(name: String) = File("src/main/assets/${ShippedRoadCosts.asset(name)}").readText()

    @Test
    fun `every shipped catalog is readable by the app`() {
        val tolls = shipped("tolls")
        val operators = shipped("operators")
        val vehicles = JSONObject(shipped("vehicles"))

        assertEquals(JSONObject(tolls).getJSONArray("tolls").length(), RoadCostJson.tolls(tolls).tolls.size)
        assertTrue(RoadCostJson.tolls(tolls).tolls.size > 400)
        assertEquals(JSONObject(operators).getJSONArray("operators").length(), RoadCostJson.operators(operators).operators.size)
        assertEquals(vehicles.getJSONArray("vehicles").length(), VehicleReferenceJson.vehicles(vehicles).vehicles.size)
    }

    @Test
    fun `the shipped catalogs stay compressed in the APK`() {
        val build = File("../app/build.gradle.kts").readText()
        val rule = Regex("""noCompress \+= listOf\(([^)]*)\)""").find(build)
        val stored = Regex("\"([^\"]+)\"").findAll(rule!!.groupValues[1]).map { it.groupValues[1] }.toList()
        val catalog = ShippedRoadCosts.asset("tolls")

        assertTrue("mwm" in stored, "this is the rule of the map engine")
        assertFalse(stored.any { catalog.endsWith(it) })
        // JSON is stored only by the names of the engine's own files, and the catalogs have another ending.
        assertTrue("""include("**/*.json")""" in build)
        assertFalse(catalog.endsWith(".json"))
    }
}
