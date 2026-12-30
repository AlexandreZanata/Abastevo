package com.anpfuel.app.ui.enterprise

import com.anpfuel.domain.enterprise.EnterpriseDataMode
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class EnterpriseFieldControlsTest {

    @Test fun `an organization GPS lease never opens a pilot or enables camera access on Play`() {
        for (mode in EnterpriseDataMode.entries + null) {
            val controls = EnterpriseFieldControls.forContext(mode, true, true, true, authorized = true)
            assertFalse(controls.capture)
            if (mode == EnterpriseDataMode.SYNTHETIC) assertTrue(controls.tracking) else assertFalse(controls.tracking)
            assertFalse(EnterpriseFieldControls.forContext(mode, true, false, true, authorized = true).tracking)
        }
    }

    @Test fun `play pilot and absent context never enable staff tracking or receipt capture`() {
        for (play in listOf(false, true)) for (mode in EnterpriseDataMode.entries + null) {
            val controls = EnterpriseFieldControls.forContext(mode, play, trackingEnabled = true, captureEnabled = true)
            if (!play && mode == EnterpriseDataMode.SYNTHETIC) {
                assertTrue(controls.tracking)
                assertTrue(controls.capture)
            } else {
                assertFalse(controls.tracking)
                assertFalse(controls.capture)
            }
        }
    }

    @Test fun `internal demonstration still respects each independent rollback`() {
        val mode = EnterpriseDataMode.SYNTHETIC
        val cameraOnly = EnterpriseFieldControls.forContext(mode, false, trackingEnabled = false, captureEnabled = true)
        assertFalse(cameraOnly.tracking)
        assertTrue(cameraOnly.capture)
        val trackingOnly = EnterpriseFieldControls.forContext(mode, false, trackingEnabled = true, captureEnabled = false)
        assertTrue(trackingOnly.tracking)
        assertFalse(trackingOnly.capture)
    }
}
