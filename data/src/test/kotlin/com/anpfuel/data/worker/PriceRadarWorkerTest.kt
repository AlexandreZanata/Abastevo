package com.anpfuel.data.worker

import androidx.work.ListenableWorker.Result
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

    @Test
    fun `a check with a failed reading is tried twice more, then waits for the next period`() {
        assertEquals(Result.success(), PriceRadarWorker.resultOf(complete = true, earlierAttempts = 0))
        assertEquals(
            listOf(Result.retry(), Result.retry(), Result.success()),
            (0..2).map { PriceRadarWorker.resultOf(complete = false, earlierAttempts = it) },
        )
        assertEquals(30_000L, PriceRadarWorker.once().workSpec.backoffDelayDuration)
        assertEquals(30_000L, PriceRadarWorker.periodic().workSpec.backoffDelayDuration)
    }
}
