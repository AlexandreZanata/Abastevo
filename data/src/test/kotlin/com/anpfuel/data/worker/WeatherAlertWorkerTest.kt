package com.anpfuel.data.worker

import androidx.work.NetworkType
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

/** B-BR-NOTIF-10. */
class WeatherAlertWorkerTest {

    @Test
    fun `reads at most every three hours, online and with battery`() {
        val spec = WeatherAlertWorker.request().workSpec
        assertEquals(3 * 60 * 60 * 1_000L, spec.intervalDuration)
        assertEquals(NetworkType.CONNECTED, spec.constraints.requiredNetworkType)
        assertTrue(spec.constraints.requiresBatteryNotLow())
    }

    @Test
    fun `background work exists only while the switch is on`() {
        var stored = false
        val calls = mutableListOf<String>()
        val switch = WeatherAlertSwitchStore({ stored }, { stored = it }, { calls += "start" }, { calls += "stop" })

        assertFalse(switch.isOn())
        assertTrue(calls.isEmpty())
        switch.set(true)
        assertTrue(switch.isOn())
        switch.set(false)
        assertFalse(switch.isOn())
        assertEquals(listOf("start", "stop"), calls)
    }
}
