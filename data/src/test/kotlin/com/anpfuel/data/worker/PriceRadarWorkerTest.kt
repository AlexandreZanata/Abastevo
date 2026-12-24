package com.anpfuel.data.worker

import androidx.work.NetworkType
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

/** B-BR-NOTIF-11. */
class PriceRadarWorkerTest {

    @Test
    fun `checks every three hours, online and with battery, after the check of the save`() {
        val spec = PriceRadarWorker.periodic().workSpec
        val threeHours = 3 * 60 * 60 * 1_000L
        assertEquals(threeHours, spec.intervalDuration)
        assertEquals(threeHours, spec.initialDelay)
        assertEquals(NetworkType.CONNECTED, spec.constraints.requiredNetworkType)
        assertTrue(spec.constraints.requiresBatteryNotLow())
    }

    @Test
    fun `the check of a save runs once as soon as there is a connection`() {
        val spec = PriceRadarWorker.once().workSpec
        assertFalse(spec.isPeriodic)
        assertEquals(0L, spec.initialDelay)
        assertEquals(NetworkType.CONNECTED, spec.constraints.requiredNetworkType)
        assertFalse(spec.constraints.requiresBatteryNotLow())
    }
}
